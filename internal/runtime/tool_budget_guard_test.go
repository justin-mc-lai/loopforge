package runtime

import (
	"errors"
	"testing"

	"agentflow/internal/domain"
)

func TestToolBudgetNormalizedFilteringAndSingleDiagnostic(t *testing.T) {
	for _, limit := range []int{0, 1} {
		var canceled, diagnostics int
		guard := NewToolBudgetGuard(limit, func() { canceled++ }, func(e domain.TelemetryEvent) {
			if e.Name == "executor.tool_budget_exceeded" {
				diagnostics++
			}
		})
		observer := NewProtocolObserver(domain.ExecutorDefinition{Kind: "claude-code", Protocol: "stream-json"}, guard.Handle)
		for _, line := range []string{
			`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"one","name":"Read","input":{}}]}}`,
			`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"one","name":"Read","input":{}}]}}`,
			`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"one","content":"ok"}]}}`,
			`{"type":"assistant","message":{"content":[{"type":"text","text":"working"}]}}`,
		} {
			observer.Handle(domain.TelemetryEvent{Name: "process.stdout", Message: line})
		}
		guard.Handle(domain.TelemetryEvent{Category: "tool", Name: "tool.call", Phase: "finish"})
		guard.Handle(domain.TelemetryEvent{Category: "model", Name: "tool.call", Phase: "start"})
		if guard.Err() != nil || canceled != 0 {
			t.Fatal("duplicate/result/non-tool consumed budget")
		}
		for i := 0; i < 3; i++ {
			guard.Handle(domain.TelemetryEvent{Category: "tool", Name: "tool.call", Phase: "start"})
		}
		if limit == 0 {
			if guard.Err() != nil || canceled != 0 || diagnostics != 0 {
				t.Fatal("disabled budget tripped")
			}
		} else if !errors.Is(guard.Err(), ErrToolBudget) || canceled != 1 || diagnostics != 1 {
			t.Fatalf("err=%v canceled=%d diagnostics=%d", guard.Err(), canceled, diagnostics)
		}
	}
}
