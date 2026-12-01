package loop

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/poteto/noodle/adapter"
	"github.com/poteto/noodle/config"
	"github.com/poteto/noodle/internal/state"
	"github.com/poteto/noodle/mise"
	loopruntime "github.com/poteto/noodle/runtime"
)

func newBugHuntLoop(t *testing.T, orders ...Order) (*Loop, *mockRuntime, *fakeWorktree) {
	t.Helper()
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	ordersPath := filepath.Join(runtimeDir, "orders.json")
	if err := writeOrdersAtomic(ordersPath, OrdersFile{Orders: orders}); err != nil {
		t.Fatalf("write orders: %v", err)
	}
	// Real skill files so a registry rebuild finds the same task types.
	writeTaskTypeSkill(t, projectDir, "schedule", "When queue is empty")
	writeTaskTypeSkill(t, projectDir, "execute", "When a planned item is ready")
	writeTaskTypeSkill(t, projectDir, "reflect", "After cook completes")
	rt := newMockRuntime()
	wt := &fakeWorktree{}
	cfg := config.DefaultConfig()
	cfg.Mode = "auto"
	cfg.Skills.Paths = []string{filepath.Join(projectDir, ".agents", "skills")}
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
	return l, rt, wt
}

// "skip" removes the order from orders.json but leaves its cook running. The
// cook's completion then cannot find the order and the cycle hard-fails.
func TestBugHuntSkipWhileCookingCrashesCycleOnCompletion(t *testing.T) {
	l, _, wt := newBugHuntLoop(t, testOrder("42", "execute", "execute", "claude", "claude-opus-4-6"))
	if err := l.Cycle(context.Background()); err != nil {
		t.Fatalf("cycle 1: %v", err)
	}
	cook, ok := l.cooks.activeCooksByOrder["42"]
	if !ok {
		t.Fatal("precondition: order 42 not dispatched")
	}

	if err := l.controlSkip("42"); err != nil {
		t.Fatalf("skip: %v", err)
	}
	cook.session.(*mockSession).complete("completed")

	if err := l.Cycle(context.Background()); err != nil {
		t.Fatalf("cycle after skipped cook completed returned hard error (Loop.Run would exit): %v\nmerged worktrees: %v", err, wt.merged)
	}
}

// "stop" on a non-steerable session (codex) kills the cook and forgets it, but
// leaves the stage running in canonical state. Nothing ever moves it again.
func TestBugHuntStopNonSteerableCookLeavesOrderStuckRunning(t *testing.T) {
	l, rt, _ := newBugHuntLoop(t, testOrder("42", "execute", "execute", "codex", "gpt-5"))
	if err := l.Cycle(context.Background()); err != nil {
		t.Fatalf("cycle 1: %v", err)
	}
	cook, ok := l.cooks.activeCooksByOrder["42"]
	if !ok {
		t.Fatal("precondition: order 42 not dispatched")
	}

	if err := l.controlStop(cook.session.ID()); err != nil {
		t.Fatalf("stop: %v", err)
	}
	for i := 0; i < 5; i++ {
		if err := l.Cycle(context.Background()); err != nil {
			t.Fatalf("cycle %d: %v", i+2, err)
		}
	}

	_, stillCooking := l.cooks.activeCooksByOrder["42"]
	stage := l.canonical.Orders["42"].Stages[0]
	order := l.canonical.Orders["42"]
	if !stillCooking && stage.Status == state.StageRunning && order.Status == state.OrderActive {
		t.Fatalf("order 42 stuck: no cook, canonical stage=%q order=%q, dispatch calls=%d (no redispatch, no failure)",
			stage.Status, order.Status, len(rt.calls))
	}
}

// add-stage on an order whose first stage is running inserts the new stage at
// index 0, in front of the running stage. The running cook still carries
// stageIndex 0, so its completion is recorded against the new, never-run
// stage, and the stage that actually ran is left "running" with no cook.
func TestBugHuntAddStageBeforeRunningStageMisattributesCompletion(t *testing.T) {
	l, rt, _ := newBugHuntLoop(t, testOrder("42", "execute", "execute", "claude", "claude-opus-4-6"))
	if err := l.Cycle(context.Background()); err != nil {
		t.Fatalf("cycle 1: %v", err)
	}
	cook, ok := l.cooks.activeCooksByOrder["42"]
	if !ok {
		t.Fatal("precondition: order 42 not dispatched")
	}

	if err := l.controlAddStage(ControlCommand{OrderID: "42", TaskKey: "reflect"}); err != nil {
		t.Fatalf("add-stage: %v", err)
	}
	cook.session.(*mockSession).complete("completed")
	for i := 0; i < 3; i++ {
		if err := l.Cycle(context.Background()); err != nil {
			t.Fatalf("cycle %d: %v", i+2, err)
		}
	}

	order := l.canonical.Orders["42"]
	var reflectDispatched bool
	for _, call := range rt.calls {
		if call.TaskKey == "reflect" {
			reflectDispatched = true
		}
	}
	t.Logf("stages after completion: [0]%s=%s [1]%s=%s; reflect dispatched=%v; active cook=%v",
		order.Stages[0].TaskKey, order.Stages[0].Status,
		order.Stages[1].TaskKey, order.Stages[1].Status,
		reflectDispatched, l.cooks.activeCooksByOrder["42"] != nil)
	if order.Stages[0].TaskKey == "reflect" && order.Stages[0].Status == state.StageCompleted && !reflectDispatched {
		t.Fatalf("reflect stage marked completed without ever running; execute stage left %q", order.Stages[1].Status)
	}
}

// "enqueue" with an order_id already in orders.json appends a duplicate.
// Normalization then rejects the file ("appears more than once") and
// recoverFromOrdersValidationError replaces the whole queue with a lone
// schedule order, discarding every unrelated order.
func TestBugHuntDuplicateEnqueueWipesWholeQueue(t *testing.T) {
	other := testOrder("7", "execute", "execute", "claude", "claude-opus-4-6")
	other.Status = OrderStatusFailed // parked failed order the user may still requeue
	other.Stages[0].Status = StageStatusFailed
	l, _, _ := newBugHuntLoop(t, testOrder("42", "execute", "execute", "claude", "claude-opus-4-6"), other)
	if err := l.Cycle(context.Background()); err != nil {
		t.Fatalf("cycle 1: %v", err)
	}

	if err := l.controlEnqueue(ControlCommand{OrderID: "42", Prompt: "retry 42"}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	if err := l.Cycle(context.Background()); err != nil {
		t.Fatalf("cycle 2: %v", err)
	}
	orders, err := l.currentOrders()
	if err != nil {
		t.Fatalf("orders: %v", err)
	}
	ids := make([]string, 0, len(orders.Orders))
	has7 := false
	for _, o := range orders.Orders {
		ids = append(ids, o.ID)
		if o.ID == "7" {
			has7 = true
		}
	}
	if !has7 {
		t.Fatalf("duplicate enqueue of 42 wiped unrelated order 7; orders now %v, active cooks=%d", ids, len(l.cooks.activeCooksByOrder))
	}
}
