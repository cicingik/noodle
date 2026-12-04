package snapshot

import (
	"testing"
	"time"

	"github.com/poteto/noodle/internal/mode"
	"github.com/poteto/noodle/internal/projection"
	"github.com/poteto/noodle/internal/state"
	"github.com/poteto/noodle/loop"
	"github.com/poteto/noodle/mise"
)

// Canonical state stores a live stage as "running" (dispatch_completed and the
// legacy "active" -> canonical mapping both produce it). The snapshot builder
// only links the live cook session to stages whose status is the legacy
// "active", so a running stage never carries its live session ID, and instead
// picks up a previous attempt's session from recent history.
func TestBughuntRunningStageGetsLiveSessionID(t *testing.T) {
	now := time.Date(2026, 2, 26, 12, 0, 0, 0, time.UTC)
	canonical := state.State{
		Orders: map[string]state.OrderNode{
			"order-1": {
				OrderID: "order-1",
				Status:  state.OrderActive,
				Stages: []state.StageNode{{
					StageIndex: 0,
					TaskKey:    "execute",
					Status:     state.StageRunning,
					Attempts: []state.AttemptNode{
						{AttemptID: "a1", SessionID: "cook-old", Status: state.AttemptFailed},
						{AttemptID: "a2", SessionID: "cook-live", Status: state.AttemptRunning},
					},
				}},
			},
		},
	}
	bundle, err := projection.Project(canonical, mode.ModeState{})
	if err != nil {
		t.Fatal(err)
	}
	ls := loop.LoopState{
		Status:     "running",
		Projection: bundle.SnapshotView,
		ActiveCooks: []loop.CookSummary{
			{SessionID: "cook-live", OrderID: "order-1", TaskKey: "execute", Status: "running"},
		},
		RecentHistory: []mise.HistoryItem{
			{SessionID: "cook-old", OrderID: "order-1", TaskKey: "execute", Status: "failed", CompletedAt: now.Add(-time.Minute)},
		},
	}
	snap, err := LoadSnapshot(t.TempDir(), now, ls)
	if err != nil {
		t.Fatal(err)
	}
	got := snap.Orders[0].Stages[0]
	if got.SessionID != "cook-live" {
		t.Fatalf("stage status=%q session_id=%q, want live session cook-live", got.Status, got.SessionID)
	}
}
