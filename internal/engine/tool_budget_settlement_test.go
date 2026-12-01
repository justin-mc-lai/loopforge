package engine

import (
	"fmt"
	"strings"
	"testing"

	"agentflow/internal/domain"
	"agentflow/internal/runtime"
)

func TestToolBudgetRunSettlesFailedWithoutRetry(t *testing.T) {
	for _, transported := range []bool{false, true} {
		t.Run(fmt.Sprint(transported), func(t *testing.T) {
			e, store := cvEEngine(t)
			node := domain.WorkflowNode{ID: "work", Type: "agent", MaxAttempts: 3}
			run := domain.Run{ID: "budget-settlement", Status: "running", Generation: 1,
				WorkflowSnapshot: domain.WorkflowDefinition{ID: "budget", SandboxProfileID: "test-native", Nodes: []domain.WorkflowNode{node}},
				Nodes:            map[string]*domain.NodeRun{"work": {NodeID: "work", Status: "running", Attempt: 1}}}
			if err := store.PutRun(run); err != nil {
				t.Fatal(err)
			}
			err := fmt.Errorf("%w of 1 tool calls", runtime.ErrToolBudget)
			if transported {
				err = fmt.Errorf("runner task failed: %s", err)
			}
			e.nodeFailedAt(run.ID, node, 1, 1, err, false)
			e.ResumeInterruptedRuns()
			current, _ := store.RunState(run.ID)
			got := current.Nodes["work"]
			if current.Status != "failed" || got.Status != "failed" || got.Attempt != 1 || !strings.Contains(got.Error, "tool budget") {
				t.Fatalf("run=%s node=%+v", current.Status, got)
			}
			for _, event := range current.Events {
				if event.Type == "node.retry" || event.Type == "gate.waiting" {
					t.Fatalf("unexpected restart/park: %+v", event)
				}
			}
			e.ResumeInterruptedRuns()
			current, _ = store.RunState(run.ID)
			if current.Status != "failed" || current.Nodes["work"].Attempt != 1 {
				t.Fatal("recovery restarted budget failure")
			}
		})
	}
}
