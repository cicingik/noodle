package loop

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/poteto/noodle/adapter"
	"github.com/poteto/noodle/config"
	"github.com/poteto/noodle/mise"
	loopruntime "github.com/poteto/noodle/runtime"
)

// Steering the scheduler while no schedule cook is alive replaces orders.json
// with a lone schedule order, but leaves the running cooks in place. When one
// of those cooks finishes, completion handling cannot find its order and the
// cycle returns a hard error, which ends Loop.Run.
func TestBugHuntSteerScheduleWhileCookRunningCrashesCycleOnCompletion(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	ordersPath := filepath.Join(runtimeDir, "orders.json")
	if err := writeOrdersAtomic(ordersPath, OrdersFile{Orders: []Order{
		testOrder("42", "execute", "execute", "claude", "claude-opus-4-6"),
	}}); err != nil {
		t.Fatalf("write orders: %v", err)
	}

	rt := newMockRuntime()
	wt := &fakeWorktree{}
	cfg := config.DefaultConfig()
	cfg.Mode = "auto"
	l := New(projectDir, "noodle", cfg, Dependencies{
		Runtimes: map[string]loopruntime.Runtime{"process": rt},
		Worktree: wt,
		Adapter:  &fakeAdapterRunner{},
		Mise: &fakeMise{brief: mise.Brief{
			Backlog: []adapter.BacklogItem{{ID: "42", Title: "Fix", Status: adapter.BacklogStatusOpen}},
		}},
		Monitor:    fakeMonitor{},
		Registry:   testLoopRegistry(),
		Now:        time.Now,
		OrdersFile: ordersPath,
	})

	if err := l.Cycle(context.Background()); err != nil {
		t.Fatalf("cycle 1: %v", err)
	}
	cook, ok := l.cooks.activeCooksByOrder["42"]
	if !ok {
		t.Fatalf("precondition: order 42 not dispatched; calls=%d", len(rt.calls))
	}
	if l.hasActiveScheduleCook() {
		t.Fatal("precondition: schedule cook should not be active")
	}

	// Chef steers the scheduler while it is idle.
	if err := l.steer(ScheduleTaskKey(), "focus on auth"); err != nil {
		t.Fatalf("steer: %v", err)
	}

	// The execute cook finishes normally.
	cook.session.(*mockSession).complete("completed")

	if err := l.Cycle(context.Background()); err != nil {
		t.Fatalf("cycle after cook completion returned hard error (Loop.Run would exit): %v\nmerged worktrees: %v", err, wt.merged)
	}
}
