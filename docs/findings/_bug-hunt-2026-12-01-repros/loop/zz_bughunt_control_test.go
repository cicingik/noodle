package loop

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// appendLikeServer mirrors server.appendControlCommand: O_APPEND write, no control.lock.
func appendLikeServer(t *testing.T, path string, cmd ControlCommand) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Errorf("open: %v", err)
		return
	}
	defer f.Close()
	line, _ := json.Marshal(cmd)
	if _, err := f.Write(append(line, '\n')); err != nil {
		t.Errorf("write: %v", err)
	}
}

func ackIDs(t *testing.T, path string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var ack ControlAck
		if json.Unmarshal([]byte(sc.Text()), &ack) == nil && ack.ID != "" {
			out[ack.ID] = true
		}
	}
	return out
}

// A command appended (by the web server) while the loop is between reading
// control.ndjson and truncating it is silently dropped, though the server
// already returned status "ok" to the client.
func TestBugHuntControlCommandAppendedDuringProcessingIsLost(t *testing.T) {
	l := newControlTestLoop(t, &fakeWorktree{}, newMockRuntime())
	controlPath, ackPath, _ := l.controlPaths()

	appendLikeServer(t, controlPath, ControlCommand{ID: "web-1", Action: "pause", At: time.Now().UTC()})
	l.TestControlAckBarrier = func() {
		// Simulates POST /api/control landing while the loop applies commands.
		appendLikeServer(t, controlPath, ControlCommand{ID: "web-2", Action: "resume", At: time.Now().UTC()})
	}
	if err := l.processControlCommands(); err != nil {
		t.Fatalf("process 1: %v", err)
	}
	l.TestControlAckBarrier = nil
	if err := l.processControlCommands(); err != nil {
		t.Fatalf("process 2: %v", err)
	}

	acks := ackIDs(t, ackPath)
	if !acks["web-2"] {
		t.Fatalf("command web-2 (resume) was acknowledged to the client but never applied; loop state=%q acks=%v", l.state, acks)
	}
}

// Commands written without an id (direct appends; the loop explicitly supports
// this via deterministicControlID) are hashed on content only. Repeating an
// identical command later (pause, resume, pause) is acked "ok" and skipped.
func TestBugHuntRepeatedIDlessCommandSilentlyDropped(t *testing.T) {
	l := newControlTestLoop(t, &fakeWorktree{}, newMockRuntime())
	controlPath, _, _ := l.controlPaths()
	for i, action := range []string{"pause", "resume", "pause"} {
		if err := os.WriteFile(controlPath, []byte(`{"action":"`+action+`"}`+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := l.processControlCommands(); err != nil {
			t.Fatal(err)
		}
		t.Logf("step %d %s -> state=%s", i, action, l.state)
	}
	if l.state != StatePaused {
		t.Fatalf("after pause, resume, pause: state=%q, want paused", l.state)
	}
}

// Same race without any test hook: a concurrent writer and the cycle's
// processControlCommands. Counts commands that were never acked.
func TestBugHuntControlCommandConcurrentAppendLoss(t *testing.T) {
	l := newControlTestLoop(t, &fakeWorktree{}, newMockRuntime())
	controlPath, ackPath, _ := l.controlPaths()

	const n = 2000
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < n; i++ {
			appendLikeServer(t, controlPath, ControlCommand{ID: fmt.Sprintf("web-%d", i), Action: "pause", At: time.Now().UTC()})
		}
	}()
	stop := make(chan struct{})
	doneProc := make(chan struct{})
	go func() {
		defer close(doneProc)
		for {
			select {
			case <-stop:
				return
			default:
			}
			_ = l.processControlCommands()
		}
	}()
	wg.Wait()
	close(stop)
	<-doneProc
	_ = l.processControlCommands()

	acks := ackIDs(t, ackPath)
	var lost []string
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("web-%d", i)
		if !acks[id] {
			lost = append(lost, id)
		}
	}
	if len(lost) > 0 {
		t.Fatalf("%d/%d appended control commands were never applied (first: %s)", len(lost), n, strings.Join(lost[:min(5, len(lost))], ","))
	}
}
