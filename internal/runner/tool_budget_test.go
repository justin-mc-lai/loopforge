package runner

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"agentflow/internal/domain"
	flowruntime "agentflow/internal/runtime"
)

type budgetRunnerSandbox struct {
	workspace string
	emitted   int
}

func (s *budgetRunnerSandbox) ID() string                  { return "budget" }
func (s *budgetRunnerSandbox) Workspace() string           { return s.workspace }
func (s *budgetRunnerSandbox) Close(context.Context) error { return nil }
func (s *budgetRunnerSandbox) Exec(ctx context.Context, _ flowruntime.CommandSpec, sink flowruntime.EventSink) (string, error) {
	sink(domain.TelemetryEvent{Name: "process.stdout", Message: `{"type":"assistant","message":{"content":[{"type":"text","text":"working"}]}}`})
	for i := 1; i <= 3; i++ {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		s.emitted++
		sink(domain.TelemetryEvent{Name: "process.stdout", Message: fmt.Sprintf(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"tool-%d","name":"Read","input":{}}]}}`, i)})
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
	}
	return "", nil
}

func TestRunnerToolBudgetFailsNotCanceled(t *testing.T) {
	t.Setenv("AGENTFLOW_SOP_NODE_TOOL_BUDGET", "1")
	d, _, _ := managedTestDaemon(t, "", nil, nil, nil)
	task := domain.RunnerTask{ID: "budget", Invocation: &domain.RunnerInvocation{Executor: domain.ExecutorDefinition{Kind: "claude-code", Protocol: "stream-json"}}}
	parent := context.Background()
	sb := &budgetRunnerSandbox{workspace: t.TempDir()}
	result := d.executeSandboxProcess(parent, task, sb, flowruntime.CommandSpec{Argv: []string{"fake"}})
	if result.status != domain.RunnerTaskFailed || !strings.Contains(result.errMsg, "tool budget") || result.result != "working" || sb.emitted != 2 || parent.Err() != nil {
		t.Fatalf("result=%+v emitted=%d parent=%v", result, sb.emitted, parent.Err())
	}
}

func TestHostRunnerToolBudgetTerminatesAndFails(t *testing.T) {
	t.Setenv("AGENTFLOW_SOP_NODE_TOOL_BUDGET", "1")
	d, _, _ := managedTestDaemon(t, "", nil, nil, nil)
	task := domain.RunnerTask{ID: "host-budget", Invocation: &domain.RunnerInvocation{Executor: domain.ExecutorDefinition{Kind: "claude-code", Protocol: "stream-json"}}}
	parent := context.Background()
	result := d.executeProcess(parent, task, []string{"sh", "-c", `printf '%s\n' '{"type":"assistant","message":{"content":[{"type":"tool_use","id":"one","name":"Read","input":{}}]}}' '{"type":"assistant","message":{"content":[{"type":"tool_use","id":"two","name":"Read","input":{}}]}}'; sleep 60`})
	if result.status != domain.RunnerTaskFailed || !strings.Contains(result.errMsg, "tool budget") || parent.Err() != nil {
		t.Fatalf("result=%+v parent=%v", result, parent.Err())
	}
}
