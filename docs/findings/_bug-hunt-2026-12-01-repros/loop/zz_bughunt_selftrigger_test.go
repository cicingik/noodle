package loop

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/poteto/noodle/monitor"
)

type countingMonitor struct{ n *atomic.Int64 }

func (m countingMonitor) RunOnce(_ context.Context) ([]monitor.SessionMeta, error) {
	m.n.Add(1)
	return nil, nil
}

// End-to-end: an idle, paused loop with nothing to do should cycle about once
// per poll tick (1s). Because each cycle rewrites control.ndjson and the
// watcher re-triggers on it, the loop spins back-to-back instead.
func TestBugHuntIdleRunHotLoops(t *testing.T) {
	l := newControlTestLoop(t, &fakeWorktree{}, newMockRuntime())
	var cycles atomic.Int64
	l.deps.Monitor = countingMonitor{n: &cycles}
	l.logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	controlPath, _, _ := l.controlPaths()
	if err := os.WriteFile(controlPath, []byte(`{"id":"p1","action":"pause"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- l.Run(ctx) }()
	<-ctx.Done()
	if err := <-done; err != nil {
		t.Fatalf("run: %v", err)
	}
	got := cycles.Load()
	t.Logf("cycles in 3s while paused and idle: %d (poll interval 1s)", got)
	if got > 10 {
		t.Fatalf("idle loop ran %d cycles in 3s; expected ~4 (startup + 1/s ticker)", got)
	}
}

// Running loop, no control.ndjson at all: flushState rewrites orders.json
// (atomic rename => CREATE event) every cycle, which re-triggers the cycle.
func TestBugHuntRunningRunHotLoopsViaOrdersJSON(t *testing.T) {
	l := newControlTestLoop(t, &fakeWorktree{}, newMockRuntime())
	var cycles atomic.Int64
	l.deps.Monitor = countingMonitor{n: &cycles}
	l.logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	controlPath, _, _ := l.controlPaths()
	if _, err := os.Stat(controlPath); !os.IsNotExist(err) {
		t.Fatalf("control.ndjson should not exist: %v", err)
	}

	w, err := fsnotify.NewWatcher()
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Add(l.runtimeDir); err != nil {
		t.Fatal(err)
	}
	tally := map[string]int{}
	tallyDone := make(chan struct{})
	go func() {
		defer close(tallyDone)
		for ev := range w.Events {
			if shouldTriggerRuntimeCycle(ev.Name) {
				tally[filepath.Base(ev.Name)+" "+ev.Op.String()]++
			}
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- l.Run(ctx) }()
	<-ctx.Done()
	got := cycles.Load()
	if err := <-done; err != nil {
		t.Fatalf("run: %v", err)
	}
	w.Close()
	<-tallyDone
	t.Logf("cycles in 3s, running, no control file: %d (poll interval 1s), state=%s; trigger events=%v", got, l.state, tally)
	if got > 10 {
		t.Fatalf("loop ran %d cycles in 3s; expected ~4 (startup + 1/s ticker)", got)
	}
}

// processControlCommands rewrites control.ndjson on every cycle even when it
// is already empty. The loop's own watcher treats any event on control.ndjson
// as a cycle trigger, so each cycle schedules the next one.
func TestBugHuntEmptyControlFileProcessingSelfTriggersCycle(t *testing.T) {
	l := newControlTestLoop(t, &fakeWorktree{}, newMockRuntime())
	controlPath, _, _ := l.controlPaths()
	if err := os.WriteFile(controlPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	w, err := fsnotify.NewWatcher()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if err := w.Add(l.runtimeDir); err != nil {
		t.Fatal(err)
	}

	triggers := 0
	for i := 0; i < 5; i++ {
		if err := l.processControlCommands(); err != nil { // no commands pending
			t.Fatal(err)
		}
		deadline := time.After(200 * time.Millisecond)
	drain:
		for {
			select {
			case ev := <-w.Events:
				if shouldTriggerRuntimeCycle(ev.Name) {
					triggers++
					t.Logf("cycle %d: event %s on %s would trigger another cycle", i, ev.Op, ev.Name)
				}
			case <-deadline:
				break drain
			}
		}
	}
	if triggers > 0 {
		t.Fatalf("%d idle processControlCommands calls produced %d self-triggered cycle events (empty control file, no commands)", 5, triggers)
	}
}
