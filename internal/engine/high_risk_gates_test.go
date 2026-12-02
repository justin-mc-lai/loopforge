package engine

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"agentflow/internal/domain"
	"agentflow/internal/repo"
)

func gateIDs(gates []domain.VerificationGate) []string {
	ids := make([]string, 0, len(gates))
	for _, gate := range gates {
		ids = append(ids, gate.ID)
	}
	return ids
}

func assertGateIDs(t *testing.T, gates []domain.VerificationGate, want ...string) {
	t.Helper()
	got := gateIDs(gates)
	if len(got) != len(want) {
		t.Fatalf("gate ids = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("gate ids = %v, want %v", got, want)
		}
	}
}

// Each signal must select only its own specialty gate plus the shared rollback
// gate. The gates are stored through the real repo path to prove they are
// usable by the existing gate engine.
func TestSelectVerificationGatesMapsEachSignal(t *testing.T) {
	t.Parallel()
	cases := []struct {
		signal domain.RiskSignal
		gateID string
	}{
		{domain.RiskSignalPermission, "risk-permission"},
		{domain.RiskSignalMigration, "risk-migration"},
		{domain.RiskSignalConcurrency, "risk-concurrency"},
		{domain.RiskSignalBudget, "risk-budget"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(string(tc.signal), func(t *testing.T) {
			t.Parallel()
			s, err := repo.OpenTest()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(s.Close)
			gates, err := SelectVerificationGates(domain.RiskSignals{tc.signal}, false)
			if err != nil {
				t.Fatal(err)
			}
			assertGateIDs(t, gates, tc.gateID, "risk-rollback-artifact", "risk-rollback-feasibility", "risk-rollback-approval")
			putGateTestAgent(t, s, "hr-"+string(tc.signal), gates)
			stored, ok := s.Agent("hr-" + string(tc.signal))
			if !ok {
				t.Fatal("agent not stored")
			}
			assertGateIDs(t, stored.Verification, tc.gateID, "risk-rollback-artifact", "risk-rollback-feasibility", "risk-rollback-approval")
		})
	}
}

func TestSelectVerificationGatesCombinationsDedupe(t *testing.T) {
	t.Parallel()
	gates, err := SelectVerificationGates(domain.RiskSignals{
		domain.RiskSignalPermission,
		domain.RiskSignalMigration,
		domain.RiskSignalPermission,
		domain.RiskSignalConcurrency,
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	assertGateIDs(t, gates,
		"risk-permission", "risk-migration", "risk-concurrency",
		"risk-rollback-artifact", "risk-rollback-feasibility", "risk-rollback-approval")
	seen := map[string]bool{}
	for _, gate := range gates {
		if seen[gate.ID] {
			t.Fatalf("duplicate gate %q", gate.ID)
		}
		seen[gate.ID] = true
	}
}

func TestSelectVerificationGatesRejectsUnknownSignal(t *testing.T) {
	t.Parallel()
	if _, err := SelectVerificationGates(domain.RiskSignals{"unknown"}, false); err == nil {
		t.Fatal("unknown risk signal must be rejected")
	}
}

// An irreversible change must not emit any gate that can conclude "可回退".
func TestSelectVerificationGatesIrreversibleHasNoRollbackClaim(t *testing.T) {
	t.Parallel()
	gates, err := SelectVerificationGates(domain.RiskSignals{domain.RiskSignalMigration}, true)
	if err != nil {
		t.Fatal(err)
	}
	assertGateIDs(t, gates, "risk-migration", "risk-irreversible-confirm")
	for _, gate := range gates {
		if strings.Contains(gate.ID+gate.Name, "回退") && gate.Mode == "command" {
			t.Fatalf("irreversible gates must not claim rollback feasibility: %+v", gate)
		}
	}
	if gates[1].Mode != "manual" || gates[1].OnFailure != "human" {
		t.Fatalf("irreversible confirmation must be manual/human: %+v", gates[1])
	}
}

func rollbackArtifacts(irreversible bool) []domain.Artifact {
	rollback := "# 回退方案\n步骤见下文。\n"
	if irreversible {
		rollback += "risk: irreversible: true\n"
	}
	return []domain.Artifact{
		{ID: "a-rollback", Name: "rollback", Path: "rollback.md", Content: rollback},
		{ID: "a-feasibility", Name: "rollback-feasibility", Path: "rollback-feasibility.md", Content: "FEASIBLE=true\n执行过一次演练。\n"},
	}
}

func TestValidateRollbackRequiresRollbackArtifact(t *testing.T) {
	t.Parallel()
	artifacts := rollbackArtifacts(false)
	err := ValidateRollback(domain.RiskSignals{domain.RiskSignalMigration}, artifacts[1:], true)
	if err == nil || !strings.Contains(err.Error(), "rollback.md") {
		t.Fatalf("missing rollback.md must be rejected: %v", err)
	}
}

func TestValidateRollbackRejectsIrreversibleRollbackClaim(t *testing.T) {
	t.Parallel()
	// The feasibility check passed and a human approved, but the risk item
	// declared itself irreversible: no "可回退" conclusion is allowed.
	err := ValidateRollback(domain.RiskSignals{domain.RiskSignalMigration}, rollbackArtifacts(true), true)
	if err == nil || !strings.Contains(err.Error(), "irreversible") {
		t.Fatalf("irreversible rollback claim must be rejected: %v", err)
	}
}

func TestValidateRollbackAcceptsFeasibilityInsideRollback(t *testing.T) {
	t.Parallel()
	artifacts := []domain.Artifact{{
		Name: "rollback", Path: "rollback.md",
		Content: "回退步骤：切回上个版本。\nFEASIBLE=true\n",
	}}
	if err := ValidateRollback(domain.RiskSignals{domain.RiskSignalMigration}, artifacts, true); err != nil {
		t.Fatalf("single artifact with feasibility marker must pass: %v", err)
	}
}

func TestValidateRollbackRequiresFeasibilityAndApproval(t *testing.T) {
	t.Parallel()
	signals := domain.RiskSignals{domain.RiskSignalMigration}
	artifacts := rollbackArtifacts(false)
	if err := ValidateRollback(signals, artifacts[:1], true); err == nil {
		t.Fatal("missing feasibility artifact must be rejected")
	}
	if err := ValidateRollback(signals, artifacts, false); err == nil {
		t.Fatal("missing manual approval must be rejected")
	}
	if err := ValidateRollback(signals, artifacts, true); err != nil {
		t.Fatalf("complete rollback evidence must pass: %v", err)
	}
}

// A failing specialty test must not pass: the command exits non-zero and the
// gate's onFailure is "fail", not a retry-to-success policy.
func TestSpecialtyGateFailureDoesNotPass(t *testing.T) {
	t.Parallel()
	gates, err := SelectVerificationGates(domain.RiskSignals{domain.RiskSignalPermission}, false)
	if err != nil {
		t.Fatal(err)
	}
	gate := gates[0]
	if gate.OnFailure != "fail" {
		t.Fatalf("specialty gate failure policy = %q, want fail", gate.OnFailure)
	}
	root := t.TempDir()
	if output, err := exec.Command("sh", "-c", gate.Commands[0]).CombinedOutput(); err == nil {
		t.Fatalf("missing specialty report must fail: %s", output)
	}
	if err := os.WriteFile(filepath.Join(root, "permission-verify.md"), []byte("SPECIALTY_PASS=true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", gate.Commands[0])
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("passing specialty report must satisfy the gate: %v: %s", err, output)
	}
}

// Budget exhaustion hands off to a person: the gate never retries into a
// pass, and the submitted decision is "human", not "pass".
func TestBudgetExhaustedGoesHumanNotPass(t *testing.T) {
	t.Parallel()
	gates, err := SelectVerificationGates(domain.RiskSignals{domain.RiskSignalBudget}, false)
	if err != nil {
		t.Fatal(err)
	}
	gate := gates[0]
	if gate.OnFailure != "human" {
		t.Fatalf("budget gate failure policy = %q, want human", gate.OnFailure)
	}
	root := t.TempDir()
	cmd := exec.Command("sh", "-c", gate.Commands[0])
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("exhausted budget must fail the command: %s", output)
	}
	errAction, action, retried := applyGateResult(&domain.GateResult{
		Decision: "human", Reason: "预算耗尽", ActionRequired: "请人工确认是否追加预算",
	}, "")
	if errAction == nil || action != "human" || retried {
		t.Fatalf("human decision must hand off without retry: err=%v action=%q retried=%v", errAction, action, retried)
	}
}
