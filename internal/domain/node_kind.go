package domain

import "strings"

// NodeKind is the canonical node vocabulary shared by preset flows and the
// stored workflow payload. It replaces ad-hoc node type strings at the
// boundary; legacy values are normalized instead of rejected.
type NodeKind string

const (
	NodeKindAgent      NodeKind = "agent"
	NodeKindScript     NodeKind = "script"
	NodeKindApproval   NodeKind = "approval"
	NodeKindSOP        NodeKind = "sop"
	NodeKindGovernance NodeKind = "governance"
	NodeKindLoop       NodeKind = "loop"
)

// NodeKinds lists every supported kind in a stable order.
var NodeKinds = []NodeKind{
	NodeKindAgent,
	NodeKindScript,
	NodeKindApproval,
	NodeKindSOP,
	NodeKindGovernance,
	NodeKindLoop,
}

// NormalizeNodeKind maps the stored node type and the preset vocabulary to one
// value. "command" is the legacy name for a script node; an empty or unknown
// value is reported as unsupported so callers can fail closed.
func NormalizeNodeKind(raw string) (NodeKind, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case string(NodeKindAgent):
		return NodeKindAgent, true
	case string(NodeKindScript), "command":
		return NodeKindScript, true
	case string(NodeKindApproval):
		return NodeKindApproval, true
	case string(NodeKindSOP):
		return NodeKindSOP, true
	case string(NodeKindGovernance):
		return NodeKindGovernance, true
	case string(NodeKindLoop):
		return NodeKindLoop, true
	default:
		return "", false
	}
}

// WorkflowNodeKind returns the canonical kind of a stored node.
func WorkflowNodeKind(node WorkflowNode) (NodeKind, bool) {
	return NormalizeNodeKind(node.Type)
}
