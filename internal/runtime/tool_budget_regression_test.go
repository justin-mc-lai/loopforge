package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"agentflow/internal/domain"
)

type budgetStreamSandbox struct {
	capturingSandbox
	emitted int
}

type budgetTerminalSandbox struct{ budgetStreamSandbox }

func (s *budgetTerminalSandbox) Exec(ctx context.Context, command CommandSpec, sink EventSink) (string, error) {
	_, _ = s.budgetStreamSandbox.Exec(ctx, command, sink)
	sink(domain.TelemetryEvent{Name: "process.stdout", Message: `{"type":"result","subtype":"success","result":"claimed success","is_error":false}`})
	return "claimed success", nil
}

func TestExecutorToolBudgetOverridesTerminalSuccess(t *testing.T) {
	t.Setenv("AGENTFLOW_SOP_NODE_TOOL_BUDGET", "1")
	sb := &budgetTerminalSandbox{budgetStreamSandbox: budgetStreamSandbox{capturingSandbox: capturingSandbox{workspace: t.TempDir(), driver: "runner"}}}
	out, err := NewExecutorRunner().Run(context.Background(), sb, "budget-terminal", domain.ExecutorDefinition{Kind: "claude-code", Binary: "claude", Protocol: "stream-json"}, domain.AgentDefinition{ID: "agent"}, domain.AgentAssetBundle{}, "work", InvocationOptions{DisableBrowser: true}, nil)
	if !errors.Is(err, ErrToolBudget) || out != "claimed success" || sb.emitted != 2 {
		t.Fatalf("output=%q err=%v emitted=%d", out, err, sb.emitted)
	}
}

func (s *budgetStreamSandbox) Exec(ctx context.Context, _ CommandSpec, sink EventSink) (string, error) {
	sink(domain.TelemetryEvent{Name: "process.stdout", Message: `{"type":"assistant","message":{"content":[{"type":"text","text":"working"}]}}`})
	for i := 1; i <= 3; i++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		s.emitted++
		sink(domain.TelemetryEvent{Name: "process.stdout", Message: fmt.Sprintf(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"tool-%d","name":"Read","input":{"file_path":"README.md"}}]}}`, i)})
		if err := ctx.Err(); err != nil {
			return "", err
		}
	}
	return "", nil
}

func TestExecutorToolBudgetStopsRawStreamAndFailsWithVisibleOutput(t *testing.T) {
	t.Setenv("AGENTFLOW_SOP_NODE_TOOL_BUDGET", "1")
	sb := &budgetStreamSandbox{capturingSandbox: capturingSandbox{workspace: t.TempDir(), driver: "runner"}}
	parent := context.Background()
	var starts, diagnostics int
	out, err := NewExecutorRunner().Run(parent, sb, "budget", domain.ExecutorDefinition{Kind: "claude-code", Binary: "claude", Protocol: "stream-json"}, domain.AgentDefinition{ID: "agent"}, domain.AgentAssetBundle{}, "work", InvocationOptions{DisableBrowser: true}, func(event domain.TelemetryEvent) {
		if event.Name == "tool.call" && event.Phase == "start" {
			starts++
		}
		if strings.Contains(event.Message, "tool budget") {
			diagnostics++
		}
	})
	if err == nil || !strings.Contains(err.Error(), "tool budget") {
		t.Errorf("error = %v, want explicit tool budget failure (output=%q)", err, out)
	}
	if out != "working" {
		t.Errorf("output = %q, want working", out)
	}
	if sb.emitted != 2 || starts != 2 {
		t.Errorf("emitted=%d starts=%d, want 2/2 (no third emission)", sb.emitted, starts)
	}
	if diagnostics != 1 {
		t.Errorf("diagnostics=%d, want 1", diagnostics)
	}
	if parent.Err() != nil {
		t.Fatalf("parent canceled: %v", parent.Err())
	}
}
