package domain

import "fmt"

// RiskSignal is a declared high-risk characteristic of a change. It is
// independent of delivery tiers: a workflow lists the signals that apply and
// the engine selects only the matching specialized verification gates.
type RiskSignal string

const (
	RiskSignalPermission  RiskSignal = "permission"
	RiskSignalMigration   RiskSignal = "migration"
	RiskSignalConcurrency RiskSignal = "concurrency"
	RiskSignalBudget      RiskSignal = "budget"
)

// RiskSignals is the declared set of high-risk characteristics on a workflow.
// Repeated values do not add extra gates; the set is deduplicated at selection.
type RiskSignals []RiskSignal

// Validate rejects unknown risk signals so a typo cannot silently drop a gate.
func (signals RiskSignals) Validate() error {
	for _, signal := range signals {
		switch signal {
		case RiskSignalPermission, RiskSignalMigration, RiskSignalConcurrency, RiskSignalBudget:
		default:
			return fmt.Errorf("unsupported risk signal %q", signal)
		}
	}
	return nil
}

// Has reports whether signal is declared, ignoring order and duplicates.
func (signals RiskSignals) Has(signal RiskSignal) bool {
	for _, declared := range signals {
		if declared == signal {
			return true
		}
	}
	return false
}

// Unique returns the declared signals in their original order with duplicates
// removed. The order matters only for stable gate output, not for semantics.
func (signals RiskSignals) Unique() RiskSignals {
	seen := make(map[RiskSignal]bool, len(signals))
	out := make(RiskSignals, 0, len(signals))
	for _, signal := range signals {
		if seen[signal] {
			continue
		}
		seen[signal] = true
		out = append(out, signal)
	}
	return out
}
