package engine

import (
	"testing"

	"agentflow/internal/domain"
)

func TestApplyRiskSignalGatesFiltersUndeclaredSpecialties(t *testing.T) {
	agent := domain.AgentDefinition{
		ID: "risk-role",
		Verification: []domain.VerificationGate{
			{ID: "risk-permission", Mode: "command", Required: true},
			{ID: "risk-migration", Mode: "command", Required: true},
			{ID: "risk-budget", Mode: "command", Required: true},
			{ID: "unit-test", Mode: "command", Required: true},
		},
	}
	wf := domain.WorkflowDefinition{RiskSignals: domain.RiskSignals{domain.RiskSignalPermission}}
	got := applyRiskSignalGates(wf, agent)
	ids := gateIDSet(got.Verification)
	if !ids["risk-permission"] || ids["risk-migration"] || ids["risk-budget"] {
		t.Fatalf("filtered gates = %v", ids)
	}
	if !ids["unit-test"] {
		t.Fatalf("ordinary gate was dropped: %v", ids)
	}
}

func TestApplyRiskSignalGatesAddsDeclaredSpecialty(t *testing.T) {
	agent := domain.AgentDefinition{ID: "risk-role"}
	wf := domain.WorkflowDefinition{RiskSignals: domain.RiskSignals{domain.RiskSignalMigration}}
	got := applyRiskSignalGates(wf, agent)
	ids := gateIDSet(got.Verification)
	if !ids["risk-migration"] {
		t.Fatalf("declared gate missing: %v", ids)
	}
	if ids["risk-permission"] {
		t.Fatalf("undeclared gate added: %v", ids)
	}
}

func TestApplyRiskSignalGatesLeavesNoSignalWorkflowAlone(t *testing.T) {
	agent := domain.AgentDefinition{ID: "plain", Verification: []domain.VerificationGate{{ID: "risk-permission"}}}
	got := applyRiskSignalGates(domain.WorkflowDefinition{}, agent)
	if len(got.Verification) != 1 || got.Verification[0].ID != "risk-permission" {
		t.Fatalf("plain workflow changed: %+v", got.Verification)
	}
}

func TestApplyRiskSignalGatesKeepsRollbackGates(t *testing.T) {
	agent := domain.AgentDefinition{ID: "rollback", Verification: []domain.VerificationGate{
		{ID: "risk-rollback-artifact"}, {ID: "risk-rollback-feasibility"}, {ID: "risk-rollback-approval"},
	}}
	wf := domain.WorkflowDefinition{RiskSignals: domain.RiskSignals{domain.RiskSignalPermission}}
	got := applyRiskSignalGates(wf, agent)
	ids := gateIDSet(got.Verification)
	for _, id := range []string{"risk-rollback-artifact", "risk-rollback-feasibility", "risk-rollback-approval"} {
		if !ids[id] {
			t.Fatalf("rollback gate %s dropped: %v", id, ids)
		}
	}
}

func gateIDSet(gates []domain.VerificationGate) map[string]bool {
	out := make(map[string]bool, len(gates))
	for _, gate := range gates {
		out[gate.ID] = true
	}
	return out
}
