package preset

import (
	"strings"
	"testing"
)

func passingVerifyFacts() VerifyFacts {
	return VerifyFacts{
		Cells: []VerifyCell{
			{Key: "unit", Status: VerifyPass, Evidence: "go test ./internal/preset"},
			{Key: "review", Status: VerifyPass, Evidence: "review.md"},
		},
		CodeHead:            "abc123",
		ReviewedCodeHead:    "abc123",
		SpecHash:            "spec-1",
		ReviewedSpecHash:    "spec-1",
		IndependentReviewer: true,
		HumanApproval:       true,
	}
}

func TestVerifyScorecardBuildsSummaryAndPasses(t *testing.T) {
	scorecard := EvaluateVerify(passingVerifyFacts())
	if scorecard.BlockMerge || len(scorecard.Blockers) != 0 {
		t.Fatalf("scorecard blocked: %+v", scorecard)
	}
	if scorecard.Summary.Passed != 2 || scorecard.Summary.Failed != 0 || scorecard.Summary.Unverified != 0 {
		t.Fatalf("summary = %+v", scorecard.Summary)
	}
	if err := GovernanceGate(scorecard); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyScorecardBlocksOnFailedOrUnverifiedCell(t *testing.T) {
	facts := passingVerifyFacts()
	facts.Cells[0].Status = VerifyFail
	facts.Cells[1].Status = "ok"
	scorecard := EvaluateVerify(facts)
	if !scorecard.BlockMerge {
		t.Fatal("failed/unknown cells must block")
	}
	if !containsString(scorecard.Blockers, "unit:fail") || !containsString(scorecard.Blockers, "review:unverified") {
		t.Fatalf("blockers = %v", scorecard.Blockers)
	}
	if scorecard.Summary.Failed != 1 || scorecard.Summary.Unverified != 1 {
		t.Fatalf("summary = %+v", scorecard.Summary)
	}
	if err := GovernanceGate(scorecard); err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Fatalf("governance error = %v", err)
	}
}

func TestVerifyScorecardBlocksOnStaleHeadAndSpec(t *testing.T) {
	facts := passingVerifyFacts()
	facts.ReviewedCodeHead = "old"
	facts.ReviewedSpecHash = "old-spec"
	scorecard := EvaluateVerify(facts)
	if !containsString(scorecard.Blockers, "code_head_changed") || !containsString(scorecard.Blockers, "spec_changed") {
		t.Fatalf("blockers = %v", scorecard.Blockers)
	}
}

func TestVerifyScorecardRequiresReviewerAndHumanApproval(t *testing.T) {
	facts := passingVerifyFacts()
	facts.IndependentReviewer = false
	facts.HumanApproval = false
	scorecard := EvaluateVerify(facts)
	if !containsString(scorecard.Blockers, "independent_review_missing") || !containsString(scorecard.Blockers, "human_approval_missing") {
		t.Fatalf("blockers = %v", scorecard.Blockers)
	}
}

func TestVerifyScorecardEmptyMatrixBlocks(t *testing.T) {
	facts := passingVerifyFacts()
	facts.Cells = nil
	scorecard := EvaluateVerify(facts)
	if !scorecard.BlockMerge || !containsString(scorecard.Blockers, "no_verification_cells") {
		t.Fatalf("empty scorecard = %+v", scorecard)
	}
}

func TestGovernanceGateRejectsAForcedPass(t *testing.T) {
	forged := VerifyScorecard{BlockMerge: false}
	if err := GovernanceGate(forged); err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Fatalf("zero scorecard bypass = %v", err)
	}
}

func containsString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}
