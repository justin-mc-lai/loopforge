package preset

import (
	"fmt"
	"sort"
	"strings"
)

// Verify cell states. Unknown values are unverified, never pass.
const (
	VerifyPass       = "pass"
	VerifyFail       = "fail"
	VerifyUnverified = "unverified"
)

// VerifyCell is one checked row in the scorecard.
type VerifyCell struct {
	Key      string `json:"key"`
	Label    string `json:"label,omitempty"`
	Status   string `json:"status"`
	Evidence string `json:"evidence,omitempty"`
}

// RunSummary is the count view used by the run page.
type RunSummary struct {
	Passed     int  `json:"passed"`
	Failed     int  `json:"failed"`
	Unverified int  `json:"unverified"`
	Blocked    bool `json:"blocked"`
}

// VerifyFacts is everything the scorecard needs. The reviewed head and spec
// hash must match the current values; an independent reviewer and a human
// approval are separate facts, not inferred from a cell.
type VerifyFacts struct {
	Cells               []VerifyCell `json:"cells"`
	CodeHead            string       `json:"codeHead,omitempty"`
	ReviewedCodeHead    string       `json:"reviewedCodeHead,omitempty"`
	SpecHash            string       `json:"specHash,omitempty"`
	ReviewedSpecHash    string       `json:"reviewedSpecHash,omitempty"`
	IndependentReviewer bool         `json:"independentReviewer"`
	HumanApproval       bool         `json:"humanApproval"`
}

// VerifyScorecard is the single merge decision. Blockers name every reason;
// BlockMerge is true whenever the list is non-empty.
type VerifyScorecard struct {
	Rows                []VerifyCell `json:"rows"`
	CodeHead            string       `json:"codeHead,omitempty"`
	ReviewedCodeHead    string       `json:"reviewedCodeHead,omitempty"`
	SpecHash            string       `json:"specHash,omitempty"`
	ReviewedSpecHash    string       `json:"reviewedSpecHash,omitempty"`
	IndependentReviewer bool         `json:"independentReviewer"`
	HumanApproval       bool         `json:"humanApproval"`
	Summary             RunSummary   `json:"summary"`
	Blockers            []string     `json:"blockers,omitempty"`
	BlockMerge          bool         `json:"blockMerge"`
}

// EvaluateVerify builds the scorecard. A failed or unverified cell, a stale
// code head, a stale spec hash, a missing independent reviewer or a missing
// human approval all block merge.
func EvaluateVerify(facts VerifyFacts) VerifyScorecard {
	scorecard := VerifyScorecard{
		Rows:                append([]VerifyCell(nil), facts.Cells...),
		CodeHead:            strings.TrimSpace(facts.CodeHead),
		ReviewedCodeHead:    strings.TrimSpace(facts.ReviewedCodeHead),
		SpecHash:            strings.TrimSpace(facts.SpecHash),
		ReviewedSpecHash:    strings.TrimSpace(facts.ReviewedSpecHash),
		IndependentReviewer: facts.IndependentReviewer,
		HumanApproval:       facts.HumanApproval,
	}
	for i := range scorecard.Rows {
		row := &scorecard.Rows[i]
		row.Key = strings.TrimSpace(row.Key)
		row.Label = strings.TrimSpace(row.Label)
		switch strings.ToLower(strings.TrimSpace(row.Status)) {
		case VerifyPass:
			row.Status = VerifyPass
			scorecard.Summary.Passed++
		case VerifyFail:
			row.Status = VerifyFail
			scorecard.Summary.Failed++
			scorecard.Blockers = append(scorecard.Blockers, row.Key+":fail")
		default:
			row.Status = VerifyUnverified
			scorecard.Summary.Unverified++
			scorecard.Blockers = append(scorecard.Blockers, row.Key+":unverified")
		}
	}
	if len(facts.Cells) == 0 {
		scorecard.Blockers = append(scorecard.Blockers, "no_verification_cells")
	}
	if !sameFact(facts.CodeHead, facts.ReviewedCodeHead) {
		scorecard.Blockers = append(scorecard.Blockers, "code_head_changed")
	}
	if !sameFact(facts.SpecHash, facts.ReviewedSpecHash) {
		scorecard.Blockers = append(scorecard.Blockers, "spec_changed")
	}
	if !facts.IndependentReviewer {
		scorecard.Blockers = append(scorecard.Blockers, "independent_review_missing")
	}
	if !facts.HumanApproval {
		scorecard.Blockers = append(scorecard.Blockers, "human_approval_missing")
	}
	sort.Strings(scorecard.Blockers)
	scorecard.BlockMerge = len(scorecard.Blockers) > 0
	scorecard.Summary.Blocked = scorecard.BlockMerge
	return scorecard
}

func sameFact(a, b string) bool {
	return strings.TrimSpace(a) != "" && strings.TrimSpace(a) == strings.TrimSpace(b)
}

// GovernanceGate turns the scorecard into the merge gate error. It rebuilds
// the decision from the stored facts instead of trusting BlockMerge, so a
// caller cannot zero the verdict and pass.
func GovernanceGate(scorecard VerifyScorecard) error {
	rebuilt := EvaluateVerify(VerifyFacts{
		Cells:               scorecard.Rows,
		CodeHead:            scorecard.CodeHead,
		ReviewedCodeHead:    scorecard.ReviewedCodeHead,
		SpecHash:            scorecard.SpecHash,
		ReviewedSpecHash:    scorecard.ReviewedSpecHash,
		IndependentReviewer: scorecard.IndependentReviewer,
		HumanApproval:       scorecard.HumanApproval,
	})
	if rebuilt.BlockMerge {
		return fmt.Errorf("blocked: 合并门禁未通过（%s）", strings.Join(rebuilt.Blockers, ", "))
	}
	return nil
}
