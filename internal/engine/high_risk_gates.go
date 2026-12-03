package engine

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"agentflow/internal/domain"
)

// Specialized high-risk gates reuse the existing VerificationGate execution
// path. Each declared risk signal selects exactly one specialty gate; the
// rollback gate is added once per high-risk workflow and runs before publish.
// No unrelated checks are added just to make the list look thorough.
const (
	highRiskStageAfterExecution = "after_execution"
	highRiskStageBeforePublish  = "before_publish"

	specialtyPassMarker    = "SPECIALTY_PASS=true"
	budgetOKMarker         = "BUDGET_OK=true"
	rollbackFeasibleMarker = "FEASIBLE=true"
	irreversibleMarker     = "irreversible: true"

	rollbackArtifactName    = "rollback.md"
	feasibilityArtifactName = "rollback-feasibility.md"
)

var riskSignalGates = map[domain.RiskSignal]domain.VerificationGate{
	domain.RiskSignalPermission: {
		ID:             "risk-permission",
		Name:           "权限专项验证",
		Mode:           "command",
		Stage:          highRiskStageAfterExecution,
		Required:       true,
		OnFailure:      "fail",
		ExecutionScope: domain.ExecutionScopeRun,
		Commands:       []string{specialtyCommand("permission-verify.md", specialtyPassMarker)},
	},
	domain.RiskSignalMigration: {
		ID:             "risk-migration",
		Name:           "迁移专项验证",
		Mode:           "command",
		Stage:          highRiskStageAfterExecution,
		Required:       true,
		OnFailure:      "fail",
		ExecutionScope: domain.ExecutionScopeRun,
		Commands:       []string{specialtyCommand("migration-verify.md", specialtyPassMarker)},
	},
	domain.RiskSignalConcurrency: {
		ID:             "risk-concurrency",
		Name:           "并发专项验证",
		Mode:           "command",
		Stage:          highRiskStageAfterExecution,
		Required:       true,
		OnFailure:      "fail",
		ExecutionScope: domain.ExecutionScopeRun,
		Commands:       []string{specialtyCommand("concurrency-verify.md", specialtyPassMarker)},
	},
	// Budget exhaustion is not a test failure to retry: the gate stops at a
	// human decision so no automatic iteration can turn it into a pass.
	domain.RiskSignalBudget: {
		ID:             "risk-budget",
		Name:           "预算专项验证",
		Mode:           "command",
		Stage:          highRiskStageAfterExecution,
		Required:       true,
		OnFailure:      "human",
		ExecutionScope: domain.ExecutionScopeRun,
		Commands:       []string{specialtyCommand("budget-verify.md", budgetOKMarker)},
	},
}

func specialtyCommand(report, marker string) string {
	return fmt.Sprintf("test -s %s && grep -q '%s' %s", report, marker, report)
}

// rollbackGates builds the rollback gate for a high-risk workflow. A
// reversible change needs the rollback.md artifact, a passing feasibility
// check and a manual approval. An irreversible change must not produce a
// "可回退" conclusion at all: only a manual confirmation gate is emitted.
func rollbackGates(irreversible bool) []domain.VerificationGate {
	if irreversible {
		return []domain.VerificationGate{{
			ID:        "risk-irreversible-confirm",
			Name:      "不可逆变更人工确认",
			Mode:      "manual",
			Stage:     highRiskStageBeforePublish,
			Required:  true,
			OnFailure: "human",
		}}
	}
	return []domain.VerificationGate{
		{
			ID:             "risk-rollback-artifact",
			Name:           "回退方案产物检查",
			Mode:           "command",
			Stage:          highRiskStageBeforePublish,
			Required:       true,
			OnFailure:      "fail",
			ExecutionScope: domain.ExecutionScopeRun,
			Commands:       []string{`test -s ` + rollbackArtifactName},
		},
		{
			ID:             "risk-rollback-feasibility",
			Name:           "回退可行性检查",
			Mode:           "command",
			Stage:          highRiskStageBeforePublish,
			Required:       true,
			OnFailure:      "fail",
			ExecutionScope: domain.ExecutionScopeRun,
			Commands:       []string{specialtyCommand(feasibilityArtifactName, rollbackFeasibleMarker)},
		},
		{
			ID:        "risk-rollback-approval",
			Name:      "回退方案人工批准",
			Mode:      "manual",
			Stage:     highRiskStageBeforePublish,
			Required:  true,
			OnFailure: "human",
		},
	}
}

// SelectVerificationGates turns declared risk signals into the specialized
// verification gates plus the rollback gate. Signals are validated and
// deduplicated; a signal with no mapping is an error rather than a silently
// skipped check. The returned gates are safe to attach to an agent's
// Verification list and go through domain.ValidateVerificationGates.
func SelectVerificationGates(signals domain.RiskSignals, irreversible bool) ([]domain.VerificationGate, error) {
	if err := signals.Validate(); err != nil {
		return nil, err
	}
	unique := signals.Unique()
	gates := make([]domain.VerificationGate, 0, len(unique)+3)
	for _, signal := range unique {
		gate, ok := riskSignalGates[signal]
		if !ok {
			return nil, fmt.Errorf("no specialized verification gate for risk signal %q", signal)
		}
		gates = append(gates, gate)
	}
	if len(unique) > 0 {
		gates = append(gates, rollbackGates(irreversible)...)
	}
	if err := domain.ValidateVerificationGates(gates); err != nil {
		return nil, err
	}
	return gates, nil
}

// ValidateRollback enforces the rollback gate's three requirements: the
// rollback.md artifact, a passing feasibility check, and manual approval. A
// risk item that declares itself irreversible must not also claim rollback is
// feasible; that combination is rejected instead of being reported as a
// rollbackable change.
func ValidateRollback(signals domain.RiskSignals, artifacts []domain.Artifact, rollbackApproved bool) error {
	if err := signals.Validate(); err != nil {
		return err
	}
	if len(signals) == 0 {
		return errors.New("rollback validation requires at least one risk signal")
	}
	var rollback, feasibility *domain.Artifact
	for i := range artifacts {
		artifact := &artifacts[i]
		name := filepath.Base(strings.TrimSpace(artifact.Path))
		if name == "." || name == "" || name == "/" {
			name = strings.TrimSpace(artifact.Name)
		}
		switch name {
		case rollbackArtifactName:
			rollback = artifact
		case feasibilityArtifactName:
			feasibility = artifact
		}
		if strings.TrimSpace(artifact.Name) == "rollback" && rollback == nil {
			rollback = artifact
		}
		if strings.TrimSpace(artifact.Name) == "rollback-feasibility" && feasibility == nil {
			feasibility = artifact
		}
	}
	if rollback == nil {
		return fmt.Errorf("missing %s artifact", rollbackArtifactName)
	}
	for i := range artifacts {
		artifact := &artifacts[i]
		if hasMarker(artifact.Content, irreversibleMarker) {
			return errors.New("irreversible risk cannot be declared rollbackable")
		}
	}
	// A single rollback.md is enough when it carries the feasibility marker;
	// a separate feasibility report is also accepted.
	feasibleContent := rollback.Content
	if feasibility != nil {
		feasibleContent = feasibility.Content
	}
	if !hasMarker(feasibleContent, rollbackFeasibleMarker) {
		return errors.New("rollback feasibility check did not pass")
	}
	if !rollbackApproved {
		return errors.New("rollback requires manual approval")
	}
	return nil
}

// hasMarker matches a marker in artifact content with tolerant whitespace so
// hand-written reports are not rejected for formatting.
func hasMarker(content, marker string) bool {
	fields := strings.Fields(strings.ToLower(content))
	parts := strings.Fields(strings.ToLower(marker))
	if len(parts) == 0 || len(fields) < len(parts) {
		return false
	}
	for i := range fields {
		match := true
		for j := range parts {
			if fields[i+j] != parts[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}
