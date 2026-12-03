package preset

import (
	"strings"
	"testing"

	"agentflow/internal/domain"
	"agentflow/internal/flow"
)

func TestPresetRegistryHasEightReadOnlyCombos(t *testing.T) {
	combos := All()
	if len(combos) != 8 {
		t.Fatalf("combos = %d, want 8", len(combos))
	}
	if err := ValidateRegistry(); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, combo := range combos {
		if !combo.ReadOnly {
			t.Fatalf("%s is editable", combo.ID)
		}
		if seen[combo.ID] {
			t.Fatalf("duplicate %s", combo.ID)
		}
		seen[combo.ID] = true
	}
}

func TestPresetRegistryChainsMatchTierNodeCounts(t *testing.T) {
	want := map[string]int{
		"preset-small-change":        6,
		"preset-complex-requirement": 9,
		"preset-high-risk-change":    11,
	}
	for id, count := range want {
		combo, ok := Get(id)
		if !ok {
			t.Fatalf("%s missing", id)
		}
		if combo.NodeCount() != count {
			t.Fatalf("%s nodes = %d, want %d", id, combo.NodeCount(), count)
		}
		order, err := flow.Topo(combo.Flow)
		if err != nil {
			t.Fatal(err)
		}
		if order[0] != combo.Flow.Entry || order[len(order)-1] != "accept" {
			t.Fatalf("%s order = %v", id, order)
		}
		review := nodeByID(t, combo.Flow, "review")
		if review.IndependentOf != "implement" || review.ContextSource != "spec" && review.ContextSource != "" {
			t.Fatalf("%s review = %+v", id, review)
		}
	}
}

func TestPresetRegistryReturnsCopies(t *testing.T) {
	combos := All()
	combos[0].Name = "mutated"
	again, _ := Get(combos[0].ID)
	if again.Name == "mutated" {
		t.Fatal("registry was mutated through All()")
	}
}

func TestPresetRegistryRejectsBrokenFlow(t *testing.T) {
	combo, ok := Get("preset-small-change")
	if !ok {
		t.Fatal("missing combo")
	}
	combo.Flow.Nodes[2].Stage = "develop"
	if err := Validate(combo); err == nil || !strings.Contains(err.Error(), "metricStage") {
		t.Fatalf("broken stage error = %v", err)
	}
	if _, ok := Get("nope"); ok {
		t.Fatal("unknown combo was found")
	}
}

func TestPresetRegistryTiersAreClosedSet(t *testing.T) {
	for _, combo := range All() {
		if !combo.Tier.Valid() {
			t.Fatalf("%s tier %q", combo.ID, combo.Tier)
		}
	}
	if !domain.DeliveryTierHighRisk.Valid() {
		t.Fatal("high risk tier must be valid")
	}
}

func nodeByID(t *testing.T, f flow.Flow, id string) flow.Node {
	t.Helper()
	for _, node := range f.Nodes {
		if node.ID == id {
			return node
		}
	}
	t.Fatalf("node %s missing", id)
	return flow.Node{}
}

func TestPresetRegistryConvertsToStoredWorkflow(t *testing.T) {
	for _, combo := range All() {
		wf, err := flow.ToWorkflow(combo.Flow, "generic-docker")
		if err != nil {
			t.Fatalf("%s: %v", combo.ID, err)
		}
		if wf.ID != combo.ID || wf.DeliveryTier != combo.Tier {
			t.Fatalf("%s converted to %+v", combo.ID, wf)
		}
		if err := domain.ValidateWorkflowMetricStages(wf); err != nil {
			t.Fatalf("%s: %v", combo.ID, err)
		}
	}
}
