package flow

import (
	"strings"
	"testing"

	"agentflow/internal/domain"
)

func liteFlow() Flow {
	return Flow{
		ID:   "preset-lite",
		Name: "Lite delivery",
		Tier: domain.DeliveryTierSmall,
		Nodes: []Node{
			{ID: "clarify", Kind: domain.NodeKindAgent, Role: "requirement", Stage: "clarification"},
			{ID: "implement", Kind: domain.NodeKindAgent, Role: "developer", Stage: "development"},
			{ID: "review", Kind: domain.NodeKindAgent, Role: "reviewer", Stage: "testing", IndependentOf: "implement", ContextSource: "spec"},
			{ID: "accept", Kind: domain.NodeKindApproval, Prompt: "确认验收", Stage: "none"},
		},
		Edges: []Edge{
			{From: "clarify", To: "implement"},
			{From: "implement", To: "review"},
			{From: "review", To: "accept"},
		},
		Entry: "clarify",
	}
}

func TestFlowNormalize(t *testing.T) {
	f := Flow{
		ID:          "  preset-lite  ",
		RiskSignals: []domain.RiskSignal{" permission ", "permission", "migration"},
		Nodes: []Node{
			{ID: " clarify ", Script: "echo clarify"},
			{ID: "accept", Prompt: "确认"},
		},
		Edges: []Edge{
			{From: "clarify", To: "accept", When: "SUCCESS"},
			{From: "clarify", To: "accept"},
		},
	}
	got := Normalize(f)
	if got.ID != "preset-lite" {
		t.Fatalf("id = %q", got.ID)
	}
	if got.Nodes[0].Kind != domain.NodeKindScript || got.Nodes[1].Kind != domain.NodeKindApproval {
		t.Fatalf("kinds = %q %q", got.Nodes[0].Kind, got.Nodes[1].Kind)
	}
	if got.Nodes[0].Name != "clarify" {
		t.Fatalf("default name = %q", got.Nodes[0].Name)
	}
	if len(got.Edges) != 1 || got.Edges[0].When != "success" {
		t.Fatalf("edges = %+v", got.Edges)
	}
	if len(got.RiskSignals) != 2 || got.RiskSignals[0] != domain.RiskSignalPermission {
		t.Fatalf("risk signals = %+v", got.RiskSignals)
	}
}

func TestFlowTopo(t *testing.T) {
	order, err := Topo(liteFlow())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"clarify", "implement", "review", "accept"}
	if strings.Join(order, ",") != strings.Join(want, ",") {
		t.Fatalf("order = %v want %v", order, want)
	}

	cycle := liteFlow()
	cycle.Edges = append(cycle.Edges, Edge{From: "accept", To: "implement"})
	if _, err := Topo(cycle); err == nil || !strings.Contains(err.Error(), "DAG") {
		t.Fatalf("cycle error = %v", err)
	}

	missing := liteFlow()
	missing.Edges = append(missing.Edges, Edge{From: "implement", To: "nowhere"})
	if _, err := Topo(missing); err == nil || !strings.Contains(err.Error(), "missing node") {
		t.Fatalf("missing edge error = %v", err)
	}
}

func TestFlowValidate(t *testing.T) {
	if err := Validate(liteFlow()); err != nil {
		t.Fatal(err)
	}

	selfReview := liteFlow()
	selfReview.Nodes[2].Role = "developer"
	selfReview.Nodes[2].AgentID = ""
	selfReview.Nodes[2].ExecutorID = ""
	selfReview.Nodes[2].Model = ""
	if err := Validate(selfReview); err == nil || !strings.Contains(err.Error(), "not independent") {
		t.Fatalf("self review error = %v", err)
	}

	backwards := liteFlow()
	backwards.Nodes[3].Stage = "development"
	if err := Validate(backwards); err == nil || !strings.Contains(err.Error(), "backwards") {
		t.Fatalf("backwards stage error = %v", err)
	}

	typo := liteFlow()
	typo.Nodes[1].Stage = "develop"
	if err := Validate(typo); err == nil || !strings.Contains(err.Error(), "metricStage") {
		t.Fatalf("typo stage error = %v", err)
	}

	wrongContext := liteFlow()
	wrongContext.Nodes[2].ContextSource = "implementation"
	if err := Validate(wrongContext); err == nil || !strings.Contains(err.Error(), "contextSource") {
		t.Fatalf("wrong review context error = %v", err)
	}
}

func TestFlowValidateLoopBodyAllowsGovernance(t *testing.T) {
	body := Flow{
		ID: "review-loop-body",
		Nodes: []Node{
			{ID: "attempt", Kind: domain.NodeKindAgent, Role: "implementer"},
			{ID: "gate", Kind: domain.NodeKindGovernance, Prompt: "人工确认重试"},
			{ID: "retry", Kind: domain.NodeKindApproval, Prompt: "确认重试"},
		},
		Edges: []Edge{
			{From: "attempt", To: "gate"},
			{From: "gate", To: "retry"},
		},
		Entry: "attempt",
	}
	if err := ValidateLoopBodyAllowsGovernance(body); err != nil {
		t.Fatal(err)
	}

	parent := Flow{
		ID: "loop-parent",
		Nodes: []Node{
			{ID: "start", Kind: domain.NodeKindAgent, Role: "planner"},
			{ID: "body", Kind: domain.NodeKindLoop, Body: &body},
		},
		Edges: []Edge{{From: "start", To: "body"}},
		Entry: "start",
	}
	if err := Validate(parent); err != nil {
		t.Fatal(err)
	}

	empty := Flow{ID: "empty-body"}
	if err := ValidateLoopBodyAllowsGovernance(empty); err == nil {
		t.Fatal("empty loop body must be rejected")
	}
}

func TestFlowToWorkflow(t *testing.T) {
	wf, err := ToWorkflow(liteFlow(), "sandbox-default")
	if err != nil {
		t.Fatal(err)
	}
	if wf.ID != "preset-lite" || wf.SandboxProfileID != "sandbox-default" {
		t.Fatalf("workflow = %+v", wf)
	}
	if len(wf.Nodes) != 4 || wf.Nodes[3].Type != "approval" || wf.Nodes[3].TaskPrompt != "确认验收" {
		t.Fatalf("nodes = %+v", wf.Nodes)
	}
	if wf.Nodes[0].AgentID != "requirement" || wf.Nodes[1].AgentID != "developer" {
		t.Fatalf("role must map to agent id: %+v", wf.Nodes[:2])
	}
	if len(wf.Edges) != 3 || wf.Edges[0].When != "success" {
		t.Fatalf("edges = %+v", wf.Edges)
	}
}

func TestNormalizeWorkflowDef(t *testing.T) {
	f := liteFlow()
	wf, err := ToWorkflow(f, "sandbox-default")
	if err != nil {
		t.Fatal(err)
	}
	if err := domain.ValidateWorkflowMetricStages(wf); err != nil {
		t.Fatalf("converted workflow fails the stored stage validator: %v", err)
	}
	for _, node := range wf.Nodes {
		if _, ok := domain.NormalizeNodeKind(node.Type); !ok {
			t.Fatalf("converted node type %q is not a canonical kind", node.Type)
		}
	}
}
