package runtime

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"agentflow/internal/domain"
	"agentflow/internal/observability"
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

func TestToolBudgetDeduplicatesProtocolAndHookStarts(t *testing.T) {
	for _, hookFirst := range []bool{false, true} {
		t.Run(map[bool]string{false: "protocol_first", true: "hook_first"}[hookFirst], func(t *testing.T) {
			var canceled int
			guard := NewToolBudgetGuard(1, func() { canceled++ }, nil)
			observer := NewProtocolObserver(domain.ExecutorDefinition{Kind: "codebuddy", Protocol: "stream-json"}, guard.Handle)
			protocol := func() {
				observer.Handle(domain.TelemetryEvent{Name: "process.stdout", Message: `{"type":"assistant","session_id":"session","message":{"content":[{"type":"tool_use","id":"one","name":"Read","input":{}}]}}`})
			}
			hook, ok := observability.HookEvent([]byte(`{"hook_event_name":"PreToolUse","session_id":"session","tool_use_id":"one","tool_name":"Read"}`))
			if !ok {
				t.Fatal("hook not parsed")
			}
			if hookFirst {
				guard.Handle(hook)
				protocol()
			} else {
				protocol()
				guard.Handle(hook)
			}
			if guard.Err() != nil || canceled != 0 {
				t.Fatalf("same call from protocol and hook tripped budget: %v", guard.Err())
			}
			hook.ToolCallID = "two"
			guard.Handle(hook)
			if !errors.Is(guard.Err(), ErrToolBudget) || canceled != 1 {
				t.Fatalf("second unique call: err=%v canceled=%d", guard.Err(), canceled)
			}
		})
	}
}

func TestToolBudgetCallIdentity(t *testing.T) {
	for _, session := range []string{"", "session"} {
		guard := NewToolBudgetGuard(1, func() {}, nil)
		start := domain.TelemetryEvent{Category: "tool", Name: "tool.call", Phase: "start", SessionID: session, ToolCallID: "one"}
		guard.Handle(start)
		fallback := start
		fallback.Tool = &domain.ToolObservation{CallID: "conflicting-fallback"}
		guard.Handle(fallback)
		fallback.ToolCallID = ""
		fallback.Tool = &domain.ToolObservation{CallID: "one"}
		guard.Handle(fallback)
		for _, phase := range []string{"finish", "progress"} {
			event := start
			event.ToolCallID, event.Phase = "ignored", phase
			guard.Handle(event)
		}
		if guard.Err() != nil {
			t.Fatalf("duplicate/fallback/non-start tripped budget: %v", guard.Err())
		}
		start.SessionID = "other"
		guard.Handle(start)
		if !errors.Is(guard.Err(), ErrToolBudget) {
			t.Fatal("same ID in a distinct session did not count")
		}
	}
	guard := NewToolBudgetGuard(1, func() {}, nil)
	for i := 0; i < 2; i++ {
		guard.Handle(domain.TelemetryEvent{Category: "tool", Name: "tool.call", Phase: "start"})
	}
	if !errors.Is(guard.Err(), ErrToolBudget) {
		t.Fatal("anonymous starts did not count individually")
	}
	for i := 0; i < 2; i++ {
		invocation := NewToolBudgetGuard(1, func() {}, nil)
		for _, id := range []string{"one", "two"} {
			invocation.Handle(domain.TelemetryEvent{Category: "tool", Name: "tool.call", Phase: "start", SessionID: "session", ToolCallID: id})
		}
		if !errors.Is(invocation.Err(), ErrToolBudget) {
			t.Fatal("call identities leaked between invocations")
		}
	}
}

func TestToolBudgetConcurrentDuplicateStarts(t *testing.T) {
	var canceled, diagnostics atomic.Int32
	guard := NewToolBudgetGuard(1, func() { canceled.Add(1) }, func(event domain.TelemetryEvent) {
		if event.Name == "executor.tool_budget_exceeded" {
			diagnostics.Add(1)
		}
	})
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			guard.Handle(domain.TelemetryEvent{Category: "tool", Name: "tool.call", Phase: "start", ToolCallID: "one"})
			_ = guard.Err()
		}()
	}
	wg.Wait()
	if guard.Err() != nil || canceled.Load() != 0 {
		t.Fatal("concurrent duplicates consumed budget")
	}
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			guard.Handle(domain.TelemetryEvent{Category: "tool", Name: "tool.call", Phase: "start", ToolCallID: "two"})
		}()
	}
	wg.Wait()
	if !errors.Is(guard.Err(), ErrToolBudget) || canceled.Load() != 1 || diagnostics.Load() != 1 {
		t.Fatalf("err=%v canceled=%d diagnostics=%d", guard.Err(), canceled.Load(), diagnostics.Load())
	}
}
