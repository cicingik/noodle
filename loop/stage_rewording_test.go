package loop

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/poteto/noodle/config"
	"github.com/poteto/noodle/internal/orderx"
	loopruntime "github.com/poteto/noodle/runtime"
)

// The scheduler rewrites an order's wording on every run, e.g. right after a restart. A
// running stage must survive that: killing it throws away its session and its work.
func TestRewordedRunningStageKeepsRunning(t *testing.T) {
	projectDir := t.TempDir()
	ordersPath := filepath.Join(projectDir, ".noodle", "orders.json")
	if err := writeOrdersAtomic(ordersPath, OrdersFile{}); err != nil {
		t.Fatal(err)
	}
	worktree := &fakeWorktree{}
	l := New(projectDir, "noodle", config.DefaultConfig(), Dependencies{
		Runtimes: map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree: worktree, Adapter: &fakeAdapterRunner{}, Mise: &fakeMise{}, Monitor: fakeMonitor{},
		Registry: testLoopRegistry(), Now: time.Now, OrdersFile: ordersPath,
	})
	session := &mockSession{id: "sess-1", status: "running", done: make(chan struct{})}
	l.cooks.activeCooksByOrder["1"] = &cookHandle{
		cookIdentity: cookIdentity{orderID: "1", stageIndex: 0, stage: Stage{
			TaskKey: "execute", Provider: "claude", Model: "claude-opus-5-5", Status: StageStatusActive,
			ExtraPrompt: "build every step of its ## Plan. The team uses podman.",
		}},
		session: session, worktreeName: "1-0-execute",
		worktreePath: filepath.Join(projectDir, ".worktrees", "1-0-execute"),
	}

	l.cancelSupersededActiveCooks(OrdersFile{Orders: []Order{{ID: "1", Status: OrderStatusActive, Stages: []Stage{
		{TaskKey: "execute", Provider: "claude", Model: "claude-opus-5-5", Status: StageStatusActive,
			ExtraPrompt: "build every step of its plan. Use podman (not docker)."},
		{TaskKey: "qa", Provider: "claude", Model: "claude-opus-5-5", Status: StageStatusPending},
	}}}})

	if got := session.Status(); got != "running" {
		t.Fatalf("session status = %q, want running: rewording must not restart a stage", got)
	}
	if len(worktree.cleaned) != 0 {
		t.Fatalf("worktree cleaned %v, want it kept", worktree.cleaned)
	}
}

func TestRewordedCurrentStageKeepsItsStatusAndTakesTheNewWording(t *testing.T) {
	dir := t.TempDir()
	ordersPath := filepath.Join(dir, "orders.json")
	nextPath := filepath.Join(dir, "orders-next.json")
	if err := orderx.WriteOrdersAtomic(ordersPath, orderx.OrdersFile{Orders: []orderx.Order{{
		ID: "1", Status: orderx.OrderStatusActive, Stages: []orderx.Stage{
			{TaskKey: "execute", Skill: "execute", Prompt: "old wording", Provider: "codex", Model: "gpt-5.4", Status: orderx.StageStatusActive},
			{TaskKey: "quality", Skill: "quality", Provider: "claude", Model: "claude-opus-4-6", Status: orderx.StageStatusPending},
		}}}}); err != nil {
		t.Fatal(err)
	}
	writeCompactOrders(t, nextPath, orderx.CompactOrdersFile{Orders: []orderx.CompactOrder{{
		ID: "1", Stages: []orderx.CompactStage{
			{Do: "execute", With: "codex", Model: "gpt-5.4", Prompt: "new wording"},
			{Do: "quality", With: "claude", Model: "claude-opus-4-6"},
		}}}})

	consumeOrdersNextAndPersist(t, nextPath, ordersPath)
	got, err := orderx.ReadOrders(ordersPath)
	if err != nil {
		t.Fatal(err)
	}
	s := got.Orders[0].Stages[0]
	if s.Status != orderx.StageStatusActive || s.Prompt != "new wording" {
		t.Fatalf("stage[0] = %+v, want still active with the new wording for a later attempt", s)
	}
}
