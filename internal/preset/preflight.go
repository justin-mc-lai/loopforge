package preset

import (
	"fmt"
	"sort"
	"strings"

	"agentflow/internal/domain"
)

// PreflightFact is one caller-supplied capability observation. Missing facts
// are unverified; an unknown status is never promoted to supported.
type PreflightFact struct {
	Key      string            `json:"key"`
	Status   string            `json:"status"`
	Reason   string            `json:"reason,omitempty"`
	Evidence map[string]string `json:"evidence,omitempty"`
}

// PreflightInput carries the combo and the observed facts. Approvals is the
// explicit human approval marker for needs_approval items; it is never
// inferred from a caller being logged in.
type PreflightInput struct {
	ComboID   string            `json:"comboId"`
	Facts     []PreflightFact   `json:"items,omitempty"`
	Approvals []string          `json:"approvals,omitempty"`
	Config    map[string]string `json:"config,omitempty"`
}

// PreflightReport is the single output shared by REST and MCP.
type PreflightReport struct {
	ComboID  string                 `json:"comboId"`
	Items    []domain.PreflightItem `json:"items"`
	Blockers []string               `json:"blockers,omitempty"`
	Ready    bool                   `json:"ready"`
}

var preflightKeyAliases = map[string]string{
	"v2-binary":  domain.PreflightKeyPinnedBinary,
	"permission": domain.PreflightKeyCredentials,
}

// EvaluatePreflight checks every canonical key in order. A missing or unknown
// fact is unverified, an unverified or blocked item blocks the start, and a
// needs_approval item blocks until its key appears in Approvals.
func EvaluatePreflight(input PreflightInput) (PreflightReport, error) {
	comboID := strings.TrimSpace(input.ComboID)
	if comboID == "" {
		return PreflightReport{}, fmt.Errorf("comboId is required")
	}
	if _, ok := Get(comboID); !ok {
		return PreflightReport{}, fmt.Errorf("preset combo %q not found", comboID)
	}
	approved := make(map[string]bool, len(input.Approvals))
	for _, key := range input.Approvals {
		approved[strings.TrimSpace(key)] = true
	}
	facts := make(map[string]PreflightFact, len(input.Facts))
	for _, fact := range input.Facts {
		key := canonicalPreflightKey(fact.Key)
		if key == "" {
			continue
		}
		facts[key] = fact
	}
	report := PreflightReport{ComboID: comboID, Items: make([]domain.PreflightItem, 0, len(domain.PreflightKeys))}
	for _, key := range domain.PreflightKeys {
		item := domain.PreflightItem{
			Key:    key,
			Status: domain.CapabilityStatusUnverified,
			Reason: "未提供证据",
		}
		if fact, ok := facts[key]; ok {
			status, valid := normalizePreflightStatus(fact.Status)
			if !valid {
				status = domain.CapabilityStatusUnverified
			}
			if status == domain.CapabilityStatusUnverified && strings.TrimSpace(fact.Reason) == "" {
				item.Reason = "状态未知或缺少证据"
			} else if strings.TrimSpace(fact.Reason) != "" {
				item.Reason = strings.TrimSpace(fact.Reason)
			}
			item.Status = status
			item.Evidence = fact.Evidence
		}
		if item.Status == domain.CapabilityStatusBlocked {
			report.Blockers = append(report.Blockers, key+":blocked")
		}
		if item.Status == domain.CapabilityStatusUnverified {
			report.Blockers = append(report.Blockers, key+":unverified")
		}
		if item.Status == domain.CapabilityStatusNeedsApproval && !approved[key] {
			report.Blockers = append(report.Blockers, key+":needs_approval")
		}
		report.Items = append(report.Items, item)
	}
	sort.Strings(report.Blockers)
	report.Ready = len(report.Blockers) == 0
	return report, nil
}

func canonicalPreflightKey(raw string) string {
	key := strings.ToLower(strings.TrimSpace(raw))
	if alias, ok := preflightKeyAliases[key]; ok {
		return alias
	}
	for _, known := range domain.PreflightKeys {
		if key == known {
			return key
		}
	}
	return ""
}

func normalizePreflightStatus(raw string) (string, bool) {
	status := strings.ToLower(strings.TrimSpace(raw))
	if status == "unsupported" {
		return domain.CapabilityStatusBlocked, true
	}
	return domain.NormalizeCapabilityStatus(status)
}
