package preset

import (
	"fmt"
	"strings"

	"agentflow/internal/domain"
	"agentflow/internal/engine"
)

// RiskSignalInfo documents one high-risk signal and the specialized gate it
// selects. The gate ids are the contract shared with the frontend.
type RiskSignalInfo struct {
	Signal       string `json:"signal"`
	GateID       string `json:"gateId"`
	Label        string `json:"label"`
	Irreversible bool   `json:"irreversible"`
}

// RiskCatalog is the read-only four-signal catalog. Unknown signals are never
// added at runtime; they fail closed in EvaluateRisk.
var RiskCatalog = []RiskSignalInfo{
	{Signal: string(domain.RiskSignalPermission), GateID: "risk-permission", Label: "权限", Irreversible: false},
	{Signal: string(domain.RiskSignalMigration), GateID: "risk-migration", Label: "迁移", Irreversible: false},
	{Signal: string(domain.RiskSignalConcurrency), GateID: "risk-concurrency", Label: "并发", Irreversible: false},
	{Signal: string(domain.RiskSignalBudget), GateID: "risk-budget", Label: "预算", Irreversible: true},
}

// RiskPlan is the selected gate set for one change.
type RiskPlan struct {
	Signals      []string                  `json:"signals"`
	Gates        []domain.VerificationGate `json:"gates"`
	Irreversible bool                      `json:"irreversible"`
}

// EvaluateRisk maps declared signals to specialized gates. Unknown signals and
// a mismatch between the catalog and the engine fail closed instead of
// silently passing with fewer checks.
func EvaluateRisk(rawSignals []string, irreversible bool) (RiskPlan, error) {
	signals := make(domain.RiskSignals, 0, len(rawSignals))
	seen := make(map[string]bool, len(rawSignals))
	for _, raw := range rawSignals {
		signal := domain.RiskSignal(strings.ToLower(strings.TrimSpace(raw)))
		if signal == "" || seen[string(signal)] {
			continue
		}
		seen[string(signal)] = true
		signals = append(signals, signal)
	}
	if err := signals.Validate(); err != nil {
		return RiskPlan{}, err
	}
	for _, signal := range signals {
		if _, ok := riskInfo(signal); !ok {
			return RiskPlan{}, fmt.Errorf("unsupported risk signal %q", signal)
		}
	}
	gates, err := engine.SelectVerificationGates(signals, irreversible)
	if err != nil {
		return RiskPlan{}, err
	}
	plan := RiskPlan{Signals: make([]string, 0, len(signals)), Gates: gates, Irreversible: irreversible}
	for _, signal := range signals {
		plan.Signals = append(plan.Signals, string(signal))
	}
	return plan, nil
}

// RiskInfo returns the catalog entry for a signal.
func RiskInfo(raw string) (RiskSignalInfo, bool) {
	return riskInfo(domain.RiskSignal(strings.ToLower(strings.TrimSpace(raw))))
}

func riskInfo(signal domain.RiskSignal) (RiskSignalInfo, bool) {
	for _, info := range RiskCatalog {
		if info.Signal == string(signal) {
			return info, true
		}
	}
	return RiskSignalInfo{}, false
}
