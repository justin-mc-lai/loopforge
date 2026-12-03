package preset

import (
	"strings"
	"testing"

	"agentflow/internal/domain"
)

func supportedFacts() []PreflightFact {
	facts := make([]PreflightFact, 0, len(domain.PreflightKeys))
	for _, key := range domain.PreflightKeys {
		facts = append(facts, PreflightFact{Key: key, Status: domain.CapabilityStatusSupported, Reason: "ok", Evidence: map[string]string{"source": "test"}})
	}
	return facts
}

func TestPreflightHasTenItemsInStableOrder(t *testing.T) {
	report, err := EvaluatePreflight(PreflightInput{ComboID: "preset-small-change", Facts: supportedFacts()})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Items) != 10 {
		t.Fatalf("items = %d, want 10", len(report.Items))
	}
	for i, key := range domain.PreflightKeys {
		if report.Items[i].Key != key {
			t.Fatalf("item %d = %s, want %s", i, report.Items[i].Key, key)
		}
	}
	if !report.Ready || len(report.Blockers) != 0 {
		t.Fatalf("all supported report = %+v", report)
	}
}

func TestPreflightMissingFactIsUnverifiedAndBlocks(t *testing.T) {
	facts := supportedFacts()[:9]
	report, err := EvaluatePreflight(PreflightInput{ComboID: "preset-small-change", Facts: facts})
	if err != nil {
		t.Fatal(err)
	}
	last := report.Items[len(report.Items)-1]
	if last.Status != domain.CapabilityStatusUnverified {
		t.Fatalf("missing fact status = %s", last.Status)
	}
	if report.Ready || !contains(report.Blockers, last.Key+":unverified") {
		t.Fatalf("missing fact did not block: %+v", report)
	}
}

func TestPreflightUnknownStatusNeverCountsAsSupported(t *testing.T) {
	facts := supportedFacts()
	facts[0].Status = "ok"
	report, err := EvaluatePreflight(PreflightInput{ComboID: "preset-small-change", Facts: facts})
	if err != nil {
		t.Fatal(err)
	}
	if report.Items[0].Status != domain.CapabilityStatusUnverified || report.Ready {
		t.Fatalf("unknown status report = %+v", report)
	}
}

func TestPreflightNeedsApprovalRequiresExplicitMarker(t *testing.T) {
	facts := supportedFacts()
	facts[5].Status = domain.CapabilityStatusNeedsApproval
	report, err := EvaluatePreflight(PreflightInput{ComboID: "preset-small-change", Facts: facts})
	if err != nil {
		t.Fatal(err)
	}
	if report.Ready || !contains(report.Blockers, facts[5].Key+":needs_approval") {
		t.Fatalf("missing approval did not block: %+v", report)
	}
	approved, err := EvaluatePreflight(PreflightInput{ComboID: "preset-small-change", Facts: facts, Approvals: []string{facts[5].Key}})
	if err != nil {
		t.Fatal(err)
	}
	if !approved.Ready {
		t.Fatalf("explicit approval did not unblock: %+v", approved)
	}
}

func TestPreflightAliasesLegacyKeys(t *testing.T) {
	facts := []PreflightFact{
		{Key: "v2-binary", Status: "supported"},
		{Key: "permission", Status: "supported"},
	}
	report, err := EvaluatePreflight(PreflightInput{ComboID: "preset-small-change", Facts: facts})
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string]domain.PreflightItem{}
	for _, item := range report.Items {
		byKey[item.Key] = item
	}
	if byKey[domain.PreflightKeyPinnedBinary].Status != domain.CapabilityStatusSupported {
		t.Fatalf("v2-binary alias: %+v", byKey[domain.PreflightKeyPinnedBinary])
	}
	if byKey[domain.PreflightKeyCredentials].Status != domain.CapabilityStatusSupported {
		t.Fatalf("permission alias: %+v", byKey[domain.PreflightKeyCredentials])
	}
}

func TestPreflightRejectsUnknownCombo(t *testing.T) {
	_, err := EvaluatePreflight(PreflightInput{ComboID: "nope", Facts: supportedFacts()})
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("unknown combo error = %v", err)
	}
}

func contains(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}
