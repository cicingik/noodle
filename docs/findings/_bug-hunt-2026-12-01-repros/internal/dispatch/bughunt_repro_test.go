package dispatch

import (
	"testing"

	"github.com/poteto/noodle/internal/state"
)

// The orders schema handed to the scheduler (internal/schemadoc/specs.go)
// promises "stages in the same group run concurrently". PlanDispatches ignores
// StageNode.Group: it returns only the first pending stage per order and
// blocks the whole order as "busy" while any stage runs.
func TestBughuntSameGroupStagesDispatchConcurrently(t *testing.T) {
	s := state.State{Orders: map[string]state.OrderNode{
		"o1": {
			OrderID: "o1",
			Status:  state.OrderActive,
			Stages: []state.StageNode{
				{StageIndex: 0, TaskKey: "execute", Group: 0, Status: state.StagePending},
				{StageIndex: 1, TaskKey: "execute", Group: 0, Status: state.StagePending},
			},
		},
	}}
	plan := PlanDispatches(s, 4, nil)
	if len(plan.Candidates) != 2 {
		t.Fatalf("candidates=%+v blocked=%+v; want both group-0 stages dispatched", plan.Candidates, plan.Blocked)
	}
}

// loop/canonical_checkpoint.go stores a legacy order under its raw ID as map
// key but sets OrderID to the trimmed ID. PlanDispatches iterates OrderID and
// looks the map up by it, gets a zero OrderNode, and silently skips the order.
func TestBughuntPaddedOrderKeyIsNeverDispatched(t *testing.T) {
	s := state.State{Orders: map[string]state.OrderNode{
		"42 ": {
			OrderID: "42",
			Status:  state.OrderActive,
			Stages:  []state.StageNode{{StageIndex: 0, Prompt: "do it", Status: state.StagePending}},
		},
	}}
	plan := PlanDispatches(s, 4, nil)
	if len(plan.Candidates) == 0 && len(plan.Blocked) == 0 {
		t.Fatalf("order silently dropped: candidates=%+v blocked=%+v", plan.Candidates, plan.Blocked)
	}
}

func TestBughuntSameGroupSiblingNotBlockedByRunningStage(t *testing.T) {
	s := state.State{Orders: map[string]state.OrderNode{
		"o1": {
			OrderID: "o1",
			Status:  state.OrderActive,
			Stages: []state.StageNode{
				{StageIndex: 0, TaskKey: "execute", Group: 0, Status: state.StageRunning,
					Attempts: []state.AttemptNode{{AttemptID: "a", Status: state.AttemptRunning}}},
				{StageIndex: 1, TaskKey: "execute", Group: 0, Status: state.StagePending},
			},
		},
	}}
	plan := PlanDispatches(s, 4, nil)
	if len(plan.Candidates) != 1 {
		t.Fatalf("candidates=%+v blocked=%+v; want group-0 sibling dispatched", plan.Candidates, plan.Blocked)
	}
}
