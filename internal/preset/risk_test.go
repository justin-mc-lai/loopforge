package preset

import (
	"strings"
	"testing"

	"agentflow/internal/domain"
)

func TestRiskCatalogHasFourDistinctSpecializedGates(t *testing.T) {
	if len(RiskCatalog) != 4 {
		t.Fatalf("catalog = %d, want 4", len(RiskCatalog))
	}
	seen := map[string]bool{}
	for _, info := range RiskCatalog {
		if seen[info.GateID] {
			t.Fatalf("duplicate gate %s", info.GateID)
		}
		seen[info.GateID] = true
	}
}

func TestRiskPlanMapsEachSignalToItsGate(t *testing.T) {
	for _, info := range RiskCatalog {
		plan, err := EvaluateRisk([]string{info.Signal}, false)
		if err != nil {
			t.Fatal(err)
		}
		if !hasGate(plan.Gates, info.GateID) {
			t.Fatalf("%s missing gate %s in %+v", info.Signal, info.GateID, plan.Gates)
		}
		if !hasGate(plan.Gates, "risk-rollback-artifact") {
			t.Fatalf("%s missing rollback gate in %+v", info.Signal, plan.Gates)
		}
	}
}

func TestRiskPlanRejectsUnknownAndDuplicates(t *testing.T) {
	if _, err := EvaluateRisk([]string{"mystery"}, false); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("unknown signal error = %v", err)
	}
	plan, err := EvaluateRisk([]string{"permission", "permission", " migration "}, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(plan.Signals, ",") != "permission,migration" {
		t.Fatalf("signals = %v", plan.Signals)
	}
	if !hasGate(plan.Gates, "risk-permission") || !hasGate(plan.Gates, "risk-migration") {
		t.Fatalf("deduplicated gates = %+v", plan.Gates)
	}
	specialized := 0
	for _, gate := range plan.Gates {
		if gate.ID == "risk-permission" || gate.ID == "risk-migration" {
			specialized++
		}
	}
	if specialized != 2 {
		t.Fatalf("specialized gates = %d in %+v", specialized, plan.Gates)
	}
}

func TestRiskPlanBudgetStopsForHuman(t *testing.T) {
	plan, err := EvaluateRisk([]string{"budget"}, false)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, gate := range plan.Gates {
		if gate.ID == "risk-budget" {
			found = true
			if gate.OnFailure != "human" {
				t.Fatalf("budget gate = %+v", gate)
			}
		}
	}
	if !found {
		t.Fatalf("budget gate missing in %+v", plan.Gates)
	}
}

func TestRiskPlanIrreversibleOnlyAddsManualConfirmation(t *testing.T) {
	plan, err := EvaluateRisk([]string{"permission"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.Irreversible {
		t.Fatal("plan lost the irreversible flag")
	}
	for _, gate := range plan.Gates {
		if gate.ID == "risk-irreversible-confirm" {
			if gate.Mode != "manual" || gate.OnFailure != "human" {
				t.Fatalf("irreversible gate = %+v", gate)
			}
			return
		}
	}
	t.Fatalf("missing irreversible confirmation in %+v", plan.Gates)
}

func hasGate(gates []domain.VerificationGate, id string) bool {
	for _, gate := range gates {
		if gate.ID == id {
			return true
		}
	}
	return false
}

func TestRiskPlanNoSignalsMeansNoGates(t *testing.T) {
	plan, err := EvaluateRisk(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Signals) != 0 || len(plan.Gates) != 0 {
		t.Fatalf("empty plan = %+v", plan)
	}
}
