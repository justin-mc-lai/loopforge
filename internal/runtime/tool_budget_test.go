package runtime

import "testing"

func TestSOPNodeToolBudgetDefaultAndDisable(t *testing.T) {
	t.Setenv("AGENTFLOW_SOP_NODE_TOOL_BUDGET", "")
	if got := SOPNodeToolBudget(); got != defaultSOPNodeToolBudget {
		t.Fatalf("default = %d, want %d", got, defaultSOPNodeToolBudget)
	}
	t.Setenv("AGENTFLOW_SOP_NODE_TOOL_BUDGET", "0")
	if got := SOPNodeToolBudget(); got != 0 {
		t.Fatalf("disabled = %d, want 0", got)
	}
	t.Setenv("AGENTFLOW_SOP_NODE_TOOL_BUDGET", "250")
	if got := SOPNodeToolBudget(); got != 250 {
		t.Fatalf("configured = %d, want 250", got)
	}
	t.Setenv("AGENTFLOW_SOP_NODE_TOOL_BUDGET", "not-a-number")
	if got := SOPNodeToolBudget(); got != defaultSOPNodeToolBudget {
		t.Fatalf("invalid = %d, want %d", got, defaultSOPNodeToolBudget)
	}
	t.Setenv("AGENTFLOW_SOP_NODE_TOOL_BUDGET", "-1")
	if got := SOPNodeToolBudget(); got != defaultSOPNodeToolBudget {
		t.Fatalf("negative = %d", got)
	}
}
