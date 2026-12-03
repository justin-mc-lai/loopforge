package engine

import "agentflow/internal/domain"

// riskGateSignal maps a specialized gate id back to its declared signal. The
// map is the runtime side of engine.SelectVerificationGates.
var riskGateSignal = map[string]domain.RiskSignal{
	"risk-permission":  domain.RiskSignalPermission,
	"risk-migration":   domain.RiskSignalMigration,
	"risk-concurrency": domain.RiskSignalConcurrency,
	"risk-budget":      domain.RiskSignalBudget,
}

// applyRiskSignalGates keeps only the specialized gates whose signal is
// declared on the workflow and adds a missing declared gate. It never removes
// rollback or ordinary verification gates, and a workflow with no signals is
// left untouched.
func applyRiskSignalGates(wf domain.WorkflowDefinition, agent domain.AgentDefinition) domain.AgentDefinition {
	if len(wf.RiskSignals) == 0 {
		return agent
	}
	declared := make(map[domain.RiskSignal]bool, len(wf.RiskSignals))
	for _, signal := range domain.RiskSignals(wf.RiskSignals).Unique() {
		declared[signal] = true
	}
	selected, err := SelectVerificationGates(domain.RiskSignals(wf.RiskSignals), false)
	if err != nil {
		// Unknown signals are rejected when the run starts; keep the role
		// unchanged here rather than dropping a gate silently.
		return agent
	}
	kept := make([]domain.VerificationGate, 0, len(agent.Verification)+len(selected))
	present := make(map[string]bool, len(agent.Verification))
	for _, gate := range agent.Verification {
		if signal, ok := riskGateSignal[gate.ID]; ok {
			if !declared[signal] {
				continue
			}
			present[gate.ID] = true
		}
		kept = append(kept, gate)
	}
	for _, gate := range selected {
		if _, ok := riskGateSignal[gate.ID]; !ok {
			continue
		}
		if !present[gate.ID] {
			kept = append(kept, gate)
			present[gate.ID] = true
		}
	}
	agent.Verification = kept
	return agent
}
