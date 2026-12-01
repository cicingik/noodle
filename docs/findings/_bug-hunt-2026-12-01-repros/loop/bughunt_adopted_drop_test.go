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

// An adopted session whose PID dies after the monitor pass wrote
// meta.status=running is pruned by refreshAdoptedTargets without its
// completion ever being processed. Once meta.json later reports a terminal
// status, nothing tracks the session any more, so the order never advances.
func TestBugHuntAdoptedSessionDyingAfterMonitorPassIsNeverCompleted(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	sessionID := "sess-42"
	sessionDir := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("mkdir session: %v", err)
	}
	// meta.json as written by the monitor while the process was still alive.
	if err := os.WriteFile(filepath.Join(sessionDir, "meta.json"), []byte(`{"status":"running"}`), 0o644); err != nil {
		t.Fatalf("write meta: %v", err)
	}
	// The process has since died.
	writeProcessJSON(t, sessionDir, 2147483647)

	ordersPath := filepath.Join(runtimeDir, "orders.json")
	if err := writeOrdersAtomic(ordersPath, OrdersFile{Orders: []Order{{
		ID:     "42",
		Title:  "test",
		Status: OrderStatusActive,
		Stages: []Stage{{TaskKey: "execute", Skill: "execute", Provider: "claude", Model: "opus", Runtime: "process", Status: StageStatusActive}},
	}}}); err != nil {
		t.Fatalf("write orders: %v", err)
	}

	rt := newMockRuntime()
	rt.recovered = []loopruntime.RecoveredSession{{
		OrderID:       "42",
		SessionHandle: &mockSession{id: sessionID, status: "running", done: make(chan struct{})},
		RuntimeName:   "process",
	}}
	wt := &fakeWorktree{}
	ar := &fakeAdapterRunner{}
	cfg := config.DefaultConfig()
	cfg.Mode = "auto"
	l := New(projectDir, "noodle", cfg, Dependencies{
		Runtimes:   map[string]loopruntime.Runtime{"process": rt},
		Worktree:   wt,
		Adapter:    ar,
		Mise:       &fakeMise{brief: mise.Brief{Backlog: []adapter.BacklogItem{{ID: "42", Title: "test", Status: "open"}}}},
		Monitor:    fakeMonitor{},
		Registry:   testLoopRegistry(),
		Now:        time.Now,
		OrdersFile: ordersPath,
	})
	if err := l.loadOrdersState(); err != nil {
		t.Fatalf("load orders: %v", err)
	}
	if err := l.reconcile(context.Background()); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if l.cooks.adoptedTargets["42"] != sessionID {
		t.Fatalf("precondition: order 42 not adopted: %#v", l.cooks.adoptedTargets)
	}

	if err := l.Cycle(context.Background()); err != nil {
		t.Fatalf("cycle 1: %v", err)
	}

	// Next monitor pass marks the dead session terminal.
	if err := os.WriteFile(filepath.Join(sessionDir, "meta.json"), []byte(`{"status":"exited"}`), 0o644); err != nil {
		t.Fatalf("write meta: %v", err)
	}
	for i := 0; i < 3; i++ {
		if err := l.Cycle(context.Background()); err != nil {
			t.Fatalf("cycle %d: %v", i+2, err)
		}
	}

	orders, err := l.currentOrders()
	if err != nil {
		t.Fatalf("current orders: %v", err)
	}
	for _, order := range orders.Orders {
		if order.ID != "42" {
			continue
		}
		var execDispatches int
		for _, call := range rt.calls {
			if call.TaskKey == "execute" {
				execDispatches++
			}
		}
		t.Fatalf("order 42 stuck after its adopted session exited: stage status=%q canonical=%q merged=%v done=%v adopted=%v execute redispatches=%d",
			order.Stages[0].Status, l.canonical.Orders["42"].Stages[0].Status, wt.merged, ar.doneCalls, l.cooks.adoptedTargets, execDispatches)
	}
}
