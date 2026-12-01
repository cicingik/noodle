package loop

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/poteto/noodle/adapter"
	"github.com/poteto/noodle/config"
	"github.com/poteto/noodle/mise"
	"github.com/poteto/noodle/monitor"
	loopruntime "github.com/poteto/noodle/runtime"
)

// An adopted session that dies mid-work (it emitted actions but never a
// result/complete event) gets meta.status="exited" from the monitor. The loop
// maps "exited" to StageResultCompleted, so the half-done worktree is merged
// and the backlog item is marked done. A live session with the same history
// resolves to StatusFailed ("no turn completed") in dispatcher/session_base.go.
func TestBugHuntAdoptedSessionCrashMidWorkIsMergedAsSuccess(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	sessionID := "sess-42"
	sessionDir := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("mkdir session: %v", err)
	}

	now := time.Now()
	meta := monitor.DeriveSessionMeta(sessionID,
		monitor.Observation{SessionID: sessionID, Alive: false},
		monitor.SessionClaims{SessionID: sessionID, HasEvents: true, Completed: false, FirstEventAt: now.Add(-time.Minute), LastEventAt: now},
		monitor.SessionMeta{}, now)
	data, _ := json.Marshal(meta)
	if err := os.WriteFile(filepath.Join(sessionDir, "meta.json"), data, 0o644); err != nil {
		t.Fatalf("write meta: %v", err)
	}
	t.Logf("monitor status for crashed session: %q", meta.Status)

	ordersPath := filepath.Join(runtimeDir, "orders.json")
	if err := writeOrdersAtomic(ordersPath, OrdersFile{Orders: []Order{{
		ID:     "42",
		Title:  "test",
		Status: OrderStatusActive,
		Stages: []Stage{{TaskKey: "execute", Skill: "execute", Provider: "claude", Model: "opus", Runtime: "process", Status: StageStatusActive}},
	}}}); err != nil {
		t.Fatalf("write orders: %v", err)
	}

	wt := &fakeWorktree{}
	ar := &fakeAdapterRunner{}
	cfg := config.DefaultConfig()
	cfg.Mode = "auto"
	l := New(projectDir, "noodle", cfg, Dependencies{
		Runtimes:   map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree:   wt,
		Adapter:    ar,
		Mise:       &fakeMise{brief: mise.Brief{Backlog: []adapter.BacklogItem{{ID: "42", Title: "test", Status: "open"}}}},
		Monitor:    fakeMonitor{},
		Registry:   testLoopRegistry(),
		Now:        time.Now,
		OrdersFile: ordersPath,
	})
	l.cooks.adoptedTargets = map[string]string{"42": sessionID}
	l.cooks.adoptedSessions = []string{sessionID}

	if err := l.Cycle(context.Background()); err != nil {
		t.Fatalf("cycle: %v", err)
	}
	if len(wt.merged) > 0 || len(ar.doneCalls) > 0 {
		t.Fatalf("crashed adopted session treated as success: merged=%v backlog done=%v", wt.merged, ar.doneCalls)
	}
}
