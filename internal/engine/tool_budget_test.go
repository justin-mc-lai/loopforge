package engine

import (
	"testing"

	"agentflow/internal/domain"
)

func toolStart() domain.TelemetryEvent {
	return domain.TelemetryEvent{Category: "tool", Name: "tool.call", Phase: "start"}
}

func TestTrackToolCallsCountsToolStartsPerNode(t *testing.T) {
	e := &Engine{}
	t.Setenv("AGENTFLOW_SOP_NODE_TOOL_BUDGET", "3")

	for i := 1; i <= 3; i++ {
		used, limit, exceeded := e.trackToolCalls("run-1", "node-a", toolStart())
		if exceeded {
			t.Fatalf("call %d exceeded a limit of %d", i, limit)
		}
		if used != i {
			t.Fatalf("used = %d, want %d", used, i)
		}
	}
	used, limit, exceeded := e.trackToolCalls("run-1", "node-a", toolStart())
	if !exceeded {
		t.Fatal("call 4 did not exceed the budget")
	}
	if used != 4 || limit != 3 {
		t.Fatalf("used/limit = %d/%d, want 4/3", used, limit)
	}

	if _, _, exceeded := e.trackToolCalls("run-1", "node-b", toolStart()); exceeded {
		t.Fatal("a different node must not inherit the first node's count")
	}
}

func TestTrackToolCallsIgnoresNonStartEvents(t *testing.T) {
	e := &Engine{}
	t.Setenv("AGENTFLOW_SOP_NODE_TOOL_BUDGET", "1")

	ignored := []domain.TelemetryEvent{
		{Category: "tool", Name: "tool.call", Phase: "finish"},
		{Category: "tool", Name: "tool.call", Phase: "progress"},
		{Category: "tool", Name: "tool.result", Phase: "start"},
		{Category: "model", Name: "tool.call", Phase: "start"},
		{Category: "lifecycle", Name: "agent.output", Phase: "start"},
	}
	for _, event := range ignored {
		if used, _, exceeded := e.trackToolCalls("run-1", "node-a", event); exceeded || used != 0 {
			t.Fatalf("event %+v counted (used=%d, exceeded=%v)", event, used, exceeded)
		}
	}
}

func TestTrackToolCallsDisabled(t *testing.T) {
	e := &Engine{}
	t.Setenv("AGENTFLOW_SOP_NODE_TOOL_BUDGET", "0")
	for i := 0; i < 200; i++ {
		if _, _, exceeded := e.trackToolCalls("run-1", "node-a", toolStart()); exceeded {
			t.Fatalf("disabled budget exceeded on call %d", i+1)
		}
	}
	if len(e.toolCalls) != 0 {
		t.Fatalf("disabled budget recorded %d keys", len(e.toolCalls))
	}
}

func TestForgetToolCallsDropsOnlyThatRun(t *testing.T) {
	e := &Engine{}
	t.Setenv("AGENTFLOW_SOP_NODE_TOOL_BUDGET", "100")
	e.trackToolCalls("run-1", "node-a", toolStart())
	e.trackToolCalls("run-1", "node-b", toolStart())
	e.trackToolCalls("run-2", "node-a", toolStart())

	e.forgetToolCalls("run-1")

	if _, ok := e.toolCalls["run-1\x00node-a"]; ok {
		t.Fatal("run-1 counters survived forgetToolCalls")
	}
	if _, ok := e.toolCalls["run-2\x00node-a"]; !ok {
		t.Fatal("forgetToolCalls dropped another run's counters")
	}
}
