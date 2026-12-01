package runtime

import (
	"testing"

	"agentflow/internal/domain"
)

func toolCallStart() domain.TelemetryEvent {
	return domain.TelemetryEvent{Category: "tool", Name: "tool.call", Phase: "start"}
}

func TestToolBudgetObserveCountsOnlyToolCallStarts(t *testing.T) {
	cases := []struct {
		name  string
		event domain.TelemetryEvent
		want  bool
	}{
		{"tool call start counts", toolCallStart(), true},
		{"tool call finish does not count", domain.TelemetryEvent{Category: "tool", Name: "tool.call", Phase: "finish"}, false},
		{"tool call progress does not count", domain.TelemetryEvent{Category: "tool", Name: "tool.call", Phase: "progress"}, false},
		{"other tool name does not count", domain.TelemetryEvent{Category: "tool", Name: "tool.result", Phase: "start"}, false},
		{"model category does not count", domain.TelemetryEvent{Category: "model", Name: "tool.call", Phase: "start"}, false},
		{"lifecycle category does not count", domain.TelemetryEvent{Category: "lifecycle", Name: "tool.call", Phase: "start"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			budget := &toolBudget{limit: 1}
			if got := budget.observe(tc.event); got != tc.want {
				t.Fatalf("observe(%+v) = %v, want %v", tc.event, got, tc.want)
			}
			if tc.want && budget.used.Load() != 1 {
				t.Fatalf("used = %d, want 1", budget.used.Load())
			}
			if !tc.want && budget.used.Load() != 0 {
				t.Fatalf("used = %d, want 0", budget.used.Load())
			}
		})
	}
}

func TestToolBudgetZeroLimitNeverExceeds(t *testing.T) {
	budget := &toolBudget{limit: 0}
	for i := 0; i < 500; i++ {
		if budget.observe(toolCallStart()) {
			t.Fatalf("limit 0 exceeded on call %d", i+1)
		}
	}
	if budget.used.Load() != 0 {
		t.Fatalf("used = %d, want 0", budget.used.Load())
	}
}

func TestToolBudgetExceedsOnCallAfterLimitAndStaysExceeded(t *testing.T) {
	const limit = 3
	budget := &toolBudget{limit: limit}
	for i := 1; i <= limit; i++ {
		if budget.observe(toolCallStart()) {
			t.Fatalf("exceeded on call %d, want false", i)
		}
	}
	for i := limit + 1; i <= limit+5; i++ {
		if !budget.observe(toolCallStart()) {
			t.Fatalf("call %d did not report exceeded", i)
		}
	}
	if budget.used.Load() != int64(limit+5) {
		t.Fatalf("used = %d, want %d", budget.used.Load(), limit+5)
	}
}
