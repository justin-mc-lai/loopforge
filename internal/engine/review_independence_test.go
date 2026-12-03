package engine

import (
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/repo"
)

func independenceTestWorkflow(implementAgent, reviewAgent string) domain.WorkflowDefinition {
	return domain.WorkflowDefinition{
		ID: "review-independence-wf", Name: "独立评审校验", Version: 1, Revision: 1,
		Status: "published", SandboxProfileID: "test-native",
		Nodes: []domain.WorkflowNode{
			{ID: "implement", Name: "实现", Type: "agent", AgentID: implementAgent, MetricStage: "development", MaxAttempts: 1},
			{ID: "review", Name: "独立评审", Type: "agent", AgentID: reviewAgent, MetricStage: "development", IndependentOf: "implement", MaxAttempts: 1},
		},
		Edges: []domain.WorkflowEdge{{ID: "e1", Source: "implement", Target: "review", When: "success"}},
	}
}

func putIndependenceAgent(t *testing.T, st *repo.Store, id, executor, model string) {
	t.Helper()
	if err := st.PutAgent(domain.AgentDefinition{
		ID: id, Name: id, Version: 1, Shared: true, ExecutorID: executor, Model: model,
		Prompt: "任务输入：{{input}}",
	}); err != nil {
		t.Fatal(err)
	}
}

func TestValidateReviewIndependenceRejectsOnlyAllSharedDimensions(t *testing.T) {
	st, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	putIndependenceAgent(t, st, "same-role", "codebuddy", "m1")
	if _, err := validateReviewIndependence(st, independenceTestWorkflow("same-role", "same-role")); err == nil ||
		!strings.Contains(err.Error(), "blocked") || !strings.Contains(err.Error(), "相同角色") {
		t.Fatalf("all-same reviewer error = %v", err)
	}
}

func TestValidateReviewIndependenceAllowsDistinctRoleWithSharedExecutorAndModel(t *testing.T) {
	st, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	putIndependenceAgent(t, st, "impl-role", "opencode", "m1")
	putIndependenceAgent(t, st, "review-role", "opencode", "m1")
	results, err := validateReviewIndependence(st, independenceTestWorkflow("impl-role", "review-role"))
	if err != nil {
		t.Fatalf("distinct role rejected: %v", err)
	}
	if result := results["review"]; result == nil || !result.Distinct {
		t.Fatalf("review result = %+v", result)
	}
}

func TestStartRecordsReviewIndependence(t *testing.T) {
	st, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	putIndependenceAgent(t, st, "start-implement", "codebuddy", "implement-model")
	putIndependenceAgent(t, st, "start-review", "codex", "review-model")
	wf := independenceTestWorkflow("start-implement", "start-review")
	if err := st.PutWorkflow(wf); err != nil {
		t.Fatal(err)
	}
	e := New(st, nil)
	e.ConfigureExecution("review-gate", "review-host", time.Second, false)
	run, err := e.StartWithContext(wf.ID, "独立评审运行", domain.RepositoryContext{})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	got, ok := st.RunState(run.ID)
	if !ok {
		t.Fatal("run not persisted")
	}
	result := got.Nodes["review"].ReviewIndependence
	if result == nil || !result.Distinct || result.IndependentOf != "implement" || result.ReviewedNodeID != "implement" {
		t.Fatalf("review independence = %+v", result)
	}
	if result.AgentID != "start-review" || result.ExecutorID != "codex" || result.Model != "review-model" {
		t.Fatalf("review independence does not freeze reviewer config: %+v", result)
	}
	if got.Nodes["implement"].ReviewIndependence != nil {
		t.Fatal("unrelated node gained an independence record")
	}
}

func TestValidateTierDowngradeGate(t *testing.T) {
	previous := &domain.TierDecision{Tier: domain.DeliveryTierHighRisk, DecidedBy: 7}
	if err := ValidateTierDowngrade(previous, &domain.TierDecision{Tier: domain.DeliveryTierSmall}); err == nil {
		t.Fatal("downgrade without override accepted")
	}
	requested := &domain.TierDecision{Tier: domain.DeliveryTierComplex, DecidedBy: 7, OverrideNote: "风险已消除"}
	if err := ValidateTierDowngrade(previous, requested); err != nil {
		t.Fatalf("accountable downgrade rejected: %v", err)
	}
}
