package domain

// PreflightItem is one host-capability preflight check result. Status reuses
// the capability status vocabulary: supported/blocked/needs_approval/unverified.
// Evidence is a flat map of the facts that produced the status; an unknown
// fact is never promoted to supported.
type PreflightItem struct {
	Key      string            `json:"key"`
	Status   string            `json:"status"`
	Reason   string            `json:"reason,omitempty"`
	Evidence map[string]string `json:"evidence,omitempty"`
}

// Preflight item keys. These are the stable identifiers returned by both the
// REST endpoint and the MCP tool; callers must not infer support from absence.
const (
	PreflightKeyPinnedBinary = "pinned-binary"
	PreflightKeyPlugin       = "plugin"
	PreflightKeySkills       = "skills"
	PreflightKeyAgents       = "agents"
	PreflightKeyRouteHook    = "route-hook"
	PreflightKeyModels       = "models"
	PreflightKeyOpenSpec     = "openspec"
	PreflightKeyCredentials  = "credentials"
	PreflightKeyBudget       = "budget"
	PreflightKeyReviewer     = "reviewer"
)

// PreflightKeys lists every preflight key in the order the evaluator returns
// them. The order is part of the API shape and must stay stable.
var PreflightKeys = []string{
	PreflightKeyPinnedBinary,
	PreflightKeyPlugin,
	PreflightKeySkills,
	PreflightKeyAgents,
	PreflightKeyRouteHook,
	PreflightKeyModels,
	PreflightKeyOpenSpec,
	PreflightKeyCredentials,
	PreflightKeyBudget,
	PreflightKeyReviewer,
}
