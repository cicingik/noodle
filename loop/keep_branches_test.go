package loop

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/poteto/noodle/adapter"
	"github.com/poteto/noodle/config"
	"github.com/poteto/noodle/mise"
	loopruntime "github.com/poteto/noodle/runtime"
)

// With review.keep_branches, a two-stage order runs its second stage on the first stage's
// branch, is held for review only after its last stage, and approving it merges and
// removes nothing but still finishes the order.
func TestKeepBranchesReviewsLastStageAndNeverMerges(t *testing.T) {
	l, wt, ar := runKeptOrderToReview(t)
	if err := l.controlMerge("42"); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if len(wt.merged) != 0 || len(wt.cleaned) != 0 {
		t.Fatalf("merged %v, cleaned %v; want neither", wt.merged, wt.cleaned)
	}
	if len(ar.doneCalls) != 1 || ar.doneCalls[0] != "42" {
		t.Fatalf("done calls = %v, want [42]", ar.doneCalls)
	}
}

// Rejecting a kept order drops every stage's branch, since each holds the rejected work.
func TestKeepBranchesRejectDropsEveryStageBranch(t *testing.T) {
	l, wt, ar := runKeptOrderToReview(t)
	if err := l.controlReject("42"); err != nil {
		t.Fatalf("reject: %v", err)
	}
	if got := strings.Join(wt.cleaned, ","); got != "42-1-reflect,42-0-execute" {
		t.Fatalf("cleaned %q, want both stage worktrees", got)
	}
	if len(wt.merged) != 0 || len(ar.doneCalls) != 0 {
		t.Fatalf("merged %v, done %v; want neither", wt.merged, ar.doneCalls)
	}
}

func runKeptOrderToReview(t *testing.T) (*Loop, *fakeWorktree, *fakeAdapterRunner) {
	t.Helper()
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	order := testOrder("42", "execute", "execute", "claude", "claude-opus-4-6")
	qa := order.Stages[0]
	qa.TaskKey, qa.Skill = "reflect", "reflect"
	order.Stages = append(order.Stages, qa)
	ordersPath := filepath.Join(runtimeDir, "orders.json")
	if err := writeOrdersAtomic(ordersPath, OrdersFile{Orders: []Order{order}}); err != nil {
		t.Fatalf("write orders: %v", err)
	}

	cfg := config.DefaultConfig()
	cfg.Mode = "supervised"
	cfg.Review.KeepBranches = true

	rt := newMockRuntime()
	wt := &fakeWorktree{}
	ar := &fakeAdapterRunner{}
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
	cycle := func(what string) {
		t.Helper()
		if err := l.Cycle(context.Background()); err != nil {
			t.Fatalf("%s cycle: %v", what, err)
		}
	}

	cycle("spawn execute")
	rt.sessions[0].complete("completed")
	cycle("finish execute")
	if _, held := l.cooks.pendingReview["42"]; held {
		t.Fatalf("execute stage was held for review (%q); only the last stage should be", l.cooks.pendingReview["42"].reason)
	}

	cycle("spawn qa")
	if len(rt.sessions) != 2 {
		t.Fatalf("sessions = %d, want 2 (second stage spawned)", len(rt.sessions))
	}
	if from := wt.createdFrom["42-1-reflect"]; from != "42-0-execute" {
		t.Fatalf("second stage worktree cut from %q, want 42-0-execute", from)
	}
	rt.sessions[1].complete("completed")
	cycle("finish qa")
	if _, held := l.cooks.pendingReview["42"]; !held {
		t.Fatal("last stage not held for review")
	}
	return l, wt, ar
}
