package dispatcher

import (
	"context"
	"io"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/poteto/noodle/event"
	"github.com/poteto/noodle/stamp"
)

type lockedBuf struct {
	mu  sync.Mutex
	buf []byte
}

func (b *lockedBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	return len(p), nil
}

// A Claude turn that ends in an error result (is_error:true, e.g. an API
// error; real fixture parse/testdata/claude-error-object) is parsed as
// canonical "error", so the controller never leaves turnActive. Later steers
// queue forever and Interrupt waits for a result that never comes.
func TestBughuntControllerStuckAfterErrorResult(t *testing.T) {
	c := newClaudeController(&lockedBuf{})
	if err := c.SendMessage(context.Background(), "first"); err != nil {
		t.Fatal(err)
	}
	_, events, err := stamp.NewProcessor().ProcessLine([]byte(`{"type":"result","subtype":"success","is_error":true,"error":{"message":"Provider internal error","type":"api_error"}}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		c.NotifyEvent(string(ev.Type)) // same call processSession.processHook makes
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := c.SendMessage(ctx, "steer"); err != nil {
		t.Fatalf("steer after errored turn (canonical type %q): %v", events[0].Type, err)
	}
}

// ProcessHandle.wait calls cmd.Wait concurrently with stdout readers. Wait
// closes the stdout pipe once the child exits, discarding unread output.
func TestBughuntStdoutLostAfterExit(t *testing.T) {
	h, err := StartProcess(exec.Command("echo", "hello"))
	if err != nil {
		t.Fatalf("StartProcess: %v", err)
	}
	<-h.Done()
	data, err := io.ReadAll(h.Stdout())
	if string(data) != "hello\n" {
		t.Fatalf("stdout = %q (err=%v), want %q", data, err, "hello\n")
	}
}

type slowSink struct{ once sync.Once }

func (s *slowSink) PublishSessionEvent(string, event.Event) {
	s.once.Do(func() { time.Sleep(500 * time.Millisecond) })
}
func (s *slowSink) PublishSessionDelta(string, string, time.Time) {}

// A consumer that lags one line behind when the child exits loses the final
// result line, so a completed session is classified as failed.
func TestBughuntFinalResultLostWhenReaderLags(t *testing.T) {
	script := `printf '%s\n' '{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"working"}]}}'
sleep 0.1
printf '%s\n' '{"type":"result","subtype":"success","result":"ok","total_cost_usd":0.01}'`
	process, err := StartProcess(exec.Command("sh", "-c", script))
	if err != nil {
		t.Fatalf("StartProcess: %v", err)
	}
	dir := t.TempDir()
	s := newProcessSession(processSessionConfig{
		id:            "lag",
		process:       process,
		canonicalPath: filepath.Join(dir, "canonical.ndjson"),
		stampedPath:   filepath.Join(dir, "raw.ndjson"),
		sink:          &slowSink{},
	})
	s.start(context.Background())
	go func() {
		for ev := range s.Events() {
			t.Logf("event: %s %s", ev.Type, ev.Message)
		}
	}()
	select {
	case <-s.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("session never done")
	}
	if got := s.Outcome(); got.Status != StatusCompleted {
		t.Fatalf("outcome = %+v, want completed (child printed a success result and exited 0)", got)
	}
}

// One stdout line that starts with '{' but is not valid JSON aborts
// stamp.Processor.Process, after which nobody reads stdout. A chatty child
// then blocks on a full pipe forever and the session never reaches Done.
func TestBughuntMalformedLineStallsSession(t *testing.T) {
	script := `echo '{not json'
i=0; while [ $i -lt 3000 ]; do echo '{"type":"system","subtype":"noop","pad":"xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"}'; i=$((i+1)); done
echo '{"type":"result","subtype":"success","result":"ok"}'`
	process, err := StartProcess(exec.Command("sh", "-c", script))
	if err != nil {
		t.Fatalf("StartProcess: %v", err)
	}
	t.Cleanup(func() { _ = process.ForceKill() })
	dir := t.TempDir()
	s := newProcessSession(processSessionConfig{
		id:            "stall",
		process:       process,
		canonicalPath: filepath.Join(dir, "canonical.ndjson"),
		stampedPath:   filepath.Join(dir, "raw.ndjson"),
	})
	s.start(context.Background())
	go func() {
		for ev := range s.Events() {
			t.Logf("event: %s %s", ev.Type, ev.Message)
		}
	}()
	select {
	case <-s.Done():
		t.Logf("outcome = %+v", s.Outcome())
	case <-time.After(5 * time.Second):
		t.Fatal("session never reached Done: child blocked writing to an undrained stdout pipe")
	}
}
