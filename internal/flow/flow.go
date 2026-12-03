// Package flow is the canonical preset-delivery graph model. It keeps node
// kinds, topology and stage rules in one place so a preset release, the
// preflight checker and the stored workflow payload cannot drift apart.
package flow

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"agentflow/internal/domain"
)

// Edge is one directed transition. When is "success" when omitted.
type Edge struct {
	From string `json:"from"`
	To   string `json:"to"`
	When string `json:"when,omitempty"`
}

// Node is one delivery step. Kind decides which fields are required; the
// remaining fields are carried into the stored workflow node on conversion.
type Node struct {
	ID             string                    `json:"id"`
	Name           string                    `json:"name,omitempty"`
	Kind           domain.NodeKind           `json:"kind"`
	Role           string                    `json:"role,omitempty"`
	AgentID        string                    `json:"agentId,omitempty"`
	ExecutorID     string                    `json:"executorId,omitempty"`
	Model          string                    `json:"model,omitempty"`
	Prompt         string                    `json:"prompt,omitempty"`
	Script         string                    `json:"script,omitempty"`
	ScriptLanguage string                    `json:"scriptLanguage,omitempty"`
	Stage          string                    `json:"metricStage,omitempty"`
	IndependentOf  string                    `json:"independentOf,omitempty"`
	ContextSource  string                    `json:"contextSource,omitempty"`
	SOPWorkflowID  string                    `json:"sopWorkflowId,omitempty"`
	Artifacts      []domain.ArtifactContract `json:"artifactOutputs,omitempty"`
	Position       domain.Position           `json:"position,omitempty"`
	Body           *Flow                     `json:"body,omitempty"`
}

// Flow is a named delivery graph. Entry is optional; an omitted entry selects
// the first root in declaration order.
type Flow struct {
	ID            string              `json:"id"`
	Name          string              `json:"name"`
	Description   string              `json:"description,omitempty"`
	Tier          domain.DeliveryTier `json:"deliveryTier,omitempty"`
	RiskSignals   domain.RiskSignals  `json:"riskSignals,omitempty"`
	PresetRelease string              `json:"presetRelease,omitempty"`
	PresetVersion int                 `json:"presetVersion,omitempty"`
	Entry         string              `json:"entry,omitempty"`
	Nodes         []Node              `json:"nodes"`
	Edges         []Edge              `json:"edges"`
}

// Normalize trims ids, fills the kind from the node payload when it is empty,
// and makes edge order deterministic. It does not validate.
func Normalize(f Flow) Flow {
	f.ID = strings.TrimSpace(f.ID)
	f.Name = strings.TrimSpace(f.Name)
	f.Entry = strings.TrimSpace(f.Entry)
	f.PresetRelease = strings.TrimSpace(f.PresetRelease)
	signals := make(domain.RiskSignals, 0, len(f.RiskSignals))
	for _, signal := range f.RiskSignals {
		trimmed := domain.RiskSignal(strings.TrimSpace(string(signal)))
		if trimmed != "" {
			signals = append(signals, trimmed)
		}
	}
	f.RiskSignals = signals.Unique()
	f.Nodes = append([]Node(nil), f.Nodes...)
	for i := range f.Nodes {
		node := &f.Nodes[i]
		node.ID = strings.TrimSpace(node.ID)
		node.Name = strings.TrimSpace(node.Name)
		node.Role = strings.TrimSpace(node.Role)
		node.AgentID = strings.TrimSpace(node.AgentID)
		node.ExecutorID = strings.TrimSpace(node.ExecutorID)
		node.Model = strings.TrimSpace(node.Model)
		node.ScriptLanguage = strings.ToLower(strings.TrimSpace(node.ScriptLanguage))
		node.Stage = strings.ToLower(strings.TrimSpace(node.Stage))
		node.IndependentOf = strings.TrimSpace(node.IndependentOf)
		node.ContextSource = strings.ToLower(strings.TrimSpace(node.ContextSource))
		node.SOPWorkflowID = strings.TrimSpace(node.SOPWorkflowID)
		if node.Name == "" {
			node.Name = node.ID
		}
		if kind, ok := domain.NormalizeNodeKind(string(node.Kind)); ok {
			node.Kind = kind
		} else if inferred, ok := inferKind(*node); ok {
			node.Kind = inferred
		}
		if node.Body != nil {
			body := Normalize(*node.Body)
			node.Body = &body
		}
		for j := range node.Artifacts {
			node.Artifacts[j].Name = strings.TrimSpace(node.Artifacts[j].Name)
			node.Artifacts[j].Path = strings.TrimSpace(node.Artifacts[j].Path)
		}
	}
	seen := make(map[string]bool, len(f.Edges))
	edges := make([]Edge, 0, len(f.Edges))
	for _, edge := range f.Edges {
		edge.From = strings.TrimSpace(edge.From)
		edge.To = strings.TrimSpace(edge.To)
		edge.When = strings.ToLower(strings.TrimSpace(edge.When))
		if edge.When == "" {
			edge.When = "success"
		}
		key := edge.From + "\x00" + edge.To + "\x00" + edge.When
		if seen[key] {
			continue
		}
		seen[key] = true
		edges = append(edges, edge)
	}
	sort.SliceStable(edges, func(i, j int) bool {
		if edges[i].From != edges[j].From {
			return edges[i].From < edges[j].From
		}
		if edges[i].To != edges[j].To {
			return edges[i].To < edges[j].To
		}
		return edges[i].When < edges[j].When
	})
	f.Edges = edges
	return f
}

func inferKind(node Node) (domain.NodeKind, bool) {
	switch {
	case node.Body != nil:
		return domain.NodeKindLoop, true
	case node.SOPWorkflowID != "":
		return domain.NodeKindSOP, true
	case strings.TrimSpace(node.Script) != "":
		return domain.NodeKindScript, true
	case node.Role != "" || node.AgentID != "":
		return domain.NodeKindAgent, true
	case strings.TrimSpace(node.Prompt) != "":
		return domain.NodeKindApproval, true
	default:
		return "", false
	}
}

// Topo returns nodes in execution order. Unknown edge endpoints, duplicate
// ids, cycles and nodes unreachable from Entry are rejected.
func Topo(f Flow) ([]string, error) {
	f = Normalize(f)
	nodes := make(map[string]Node, len(f.Nodes))
	orderHint := make([]string, 0, len(f.Nodes))
	for _, node := range f.Nodes {
		if node.ID == "" {
			return nil, errors.New("flow node id is required")
		}
		if _, exists := nodes[node.ID]; exists {
			return nil, fmt.Errorf("duplicate flow node %q", node.ID)
		}
		nodes[node.ID] = node
		orderHint = append(orderHint, node.ID)
	}
	adj := make(map[string][]string, len(nodes))
	indegree := make(map[string]int, len(nodes))
	for id := range nodes {
		indegree[id] = 0
	}
	for _, edge := range f.Edges {
		if _, ok := nodes[edge.From]; !ok {
			return nil, fmt.Errorf("edge %q references missing node %q", edge.From+"->"+edge.To, edge.From)
		}
		if _, ok := nodes[edge.To]; !ok {
			return nil, fmt.Errorf("edge %q references missing node %q", edge.From+"->"+edge.To, edge.To)
		}
		adj[edge.From] = append(adj[edge.From], edge.To)
		indegree[edge.To]++
	}
	roots := make([]string, 0, len(nodes))
	for _, id := range orderHint {
		if indegree[id] == 0 {
			roots = append(roots, id)
		}
	}
	entry := f.Entry
	if entry == "" {
		if len(roots) > 0 {
			entry = roots[0]
		}
	} else if _, ok := nodes[entry]; !ok {
		return nil, fmt.Errorf("flow entry %q is not a node", entry)
	} else if indegree[entry] != 0 {
		return nil, fmt.Errorf("flow entry %q has an incoming edge", entry)
	}
	queue := append([]string(nil), roots...)
	sort.SliceStable(queue, func(i, j int) bool { return indexOf(orderHint, queue[i]) < indexOf(orderHint, queue[j]) })
	order := make([]string, 0, len(nodes))
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		order = append(order, id)
		next := append([]string(nil), adj[id]...)
		sort.SliceStable(next, func(i, j int) bool { return indexOf(orderHint, next[i]) < indexOf(orderHint, next[j]) })
		for _, target := range next {
			indegree[target]--
			if indegree[target] == 0 {
				queue = append(queue, target)
			}
		}
		sort.SliceStable(queue, func(i, j int) bool { return indexOf(orderHint, queue[i]) < indexOf(orderHint, queue[j]) })
	}
	if len(order) != len(nodes) {
		return nil, errors.New("flow must be a DAG")
	}
	if entry != "" {
		reached := map[string]bool{entry: true}
		stack := []string{entry}
		for len(stack) > 0 {
			id := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			for _, target := range adj[id] {
				if !reached[target] {
					reached[target] = true
					stack = append(stack, target)
				}
			}
		}
		for _, id := range orderHint {
			if !reached[id] {
				return nil, fmt.Errorf("flow node %q is unreachable from entry %q", id, entry)
			}
		}
	}
	return order, nil
}

func indexOf(items []string, value string) int {
	for i, item := range items {
		if item == value {
			return i
		}
	}
	return len(items)
}

var stageRank = map[string]int{
	"clarification": 0,
	"development":   1,
	"testing":       2,
	"none":          3,
}

// Validate checks the whole flow. It is deliberately strict: an unknown kind,
// a missing required field, a backwards MetricStage, a non-independent review
// or an invalid loop body all fail closed.
func Validate(f Flow) error {
	f = Normalize(f)
	order, err := Topo(f)
	if err != nil {
		return err
	}
	nodes := make(map[string]Node, len(f.Nodes))
	for _, node := range f.Nodes {
		nodes[node.ID] = node
	}
	for _, id := range order {
		node := nodes[id]
		if err := validateNode(node, nodes); err != nil {
			return err
		}
	}
	for _, edge := range f.Edges {
		before, after := nodes[edge.From], nodes[edge.To]
		beforeRank, beforeSet := stageRank[before.Stage]
		afterRank, afterSet := stageRank[after.Stage]
		if !beforeSet || !afterSet {
			continue
		}
		if afterRank < beforeRank {
			return fmt.Errorf("node %q (%s) -> %q (%s) moves MetricStage backwards", before.ID, before.Stage, after.ID, after.Stage)
		}
	}
	return nil
}

func validateNode(node Node, nodes map[string]Node) error {
	switch node.Kind {
	case domain.NodeKindAgent:
		if node.Role == "" && node.AgentID == "" {
			return fmt.Errorf("agent node %q needs role or agentId", node.ID)
		}
		if node.IndependentOf != "" {
			reviewed, ok := nodes[node.IndependentOf]
			if !ok || reviewed.Kind != domain.NodeKindAgent {
				return fmt.Errorf("node %q independentOf %q must reference an agent node", node.ID, node.IndependentOf)
			}
			if node.ContextSource != "spec" {
				return fmt.Errorf("node %q must read contextSource %q, got %q", node.ID, "spec", node.ContextSource)
			}
			if node.Role == reviewed.Role && node.AgentID == reviewed.AgentID &&
				node.ExecutorID == reviewed.ExecutorID && node.Model == reviewed.Model {
				return fmt.Errorf("node %q is not independent of %q: role, agent, executor and model are identical", node.ID, reviewed.ID)
			}
		}
		if node.ContextSource != "" && node.ContextSource != "spec" && node.ContextSource != "implementation" {
			return fmt.Errorf("node %q has unsupported contextSource %q", node.ID, node.ContextSource)
		}
	case domain.NodeKindScript:
		if strings.TrimSpace(node.Script) == "" {
			return fmt.Errorf("script node %q needs a script", node.ID)
		}
		language := node.ScriptLanguage
		if language == "" {
			language = "shell"
		}
		if language != "shell" && language != "python" {
			return fmt.Errorf("script node %q has unsupported scriptLanguage %q", node.ID, language)
		}
	case domain.NodeKindApproval, domain.NodeKindGovernance:
		if strings.TrimSpace(node.Prompt) == "" {
			return fmt.Errorf("%s node %q needs a prompt", node.Kind, node.ID)
		}
	case domain.NodeKindSOP:
		if node.SOPWorkflowID == "" {
			return fmt.Errorf("sop node %q needs sopWorkflowId", node.ID)
		}
	case domain.NodeKindLoop:
		if node.Body == nil {
			return fmt.Errorf("loop node %q needs a body", node.ID)
		}
		if err := ValidateLoopBodyAllowsGovernance(*node.Body); err != nil {
			return fmt.Errorf("loop node %q body: %w", node.ID, err)
		}
	default:
		return fmt.Errorf("node %q has unsupported kind %q", node.ID, node.Kind)
	}
	if node.Stage != "" {
		if _, ok := stageRank[node.Stage]; !ok {
			return fmt.Errorf("node %q has unsupported metricStage %q", node.ID, node.Stage)
		}
	}
	for _, artifact := range node.Artifacts {
		if artifact.Name == "" || artifact.Path == "" || strings.HasPrefix(artifact.Path, "/") || strings.Contains(artifact.Path, "..") {
			return fmt.Errorf("node %q has invalid artifact %q", node.ID, artifact.Name)
		}
	}
	return nil
}

// ValidateLoopBodyAllowsGovernance validates a loop body. Governance and
// approval nodes are legitimate inside a body: they stop the body for a human
// decision without ending the parent flow.
func ValidateLoopBodyAllowsGovernance(body Flow) error {
	body = Normalize(body)
	if len(body.Nodes) == 0 {
		return errors.New("loop body has no nodes")
	}
	return Validate(body)
}

// ToWorkflow converts a preset flow to the stored workflow shape. Loop nodes
// must be expanded by the caller; returning an error is safer than silently
// dropping a body.
func ToWorkflow(f Flow, sandboxProfileID string) (domain.WorkflowDefinition, error) {
	f = Normalize(f)
	if err := Validate(f); err != nil {
		return domain.WorkflowDefinition{}, err
	}
	wf := domain.WorkflowDefinition{
		ID:               f.ID,
		Name:             f.Name,
		Description:      f.Description,
		SandboxProfileID: sandboxProfileID,
		DeliveryTier:     f.Tier,
		RiskSignals:      append(domain.RiskSignals(nil), f.RiskSignals...),
		PresetRelease:    f.PresetRelease,
		PresetVersion:    f.PresetVersion,
		Nodes:            make([]domain.WorkflowNode, 0, len(f.Nodes)),
		Edges:            make([]domain.WorkflowEdge, 0, len(f.Edges)),
	}
	for _, node := range f.Nodes {
		if node.Kind == domain.NodeKindLoop {
			return domain.WorkflowDefinition{}, fmt.Errorf("node %q is a loop; expand its body before conversion", node.ID)
		}
		stored := domain.WorkflowNode{
			ID:              node.ID,
			Name:            node.Name,
			Type:            string(node.Kind),
			MetricStage:     node.Stage,
			IndependentOf:   node.IndependentOf,
			AgentID:         node.AgentID,
			ExecutorID:      node.ExecutorID,
			SOPWorkflowID:   node.SOPWorkflowID,
			ScriptLanguage:  node.ScriptLanguage,
			Script:          node.Script,
			ArtifactOutputs: append([]domain.ArtifactContract(nil), node.Artifacts...),
			Position:        node.Position,
		}
		switch node.Kind {
		case domain.NodeKindApproval, domain.NodeKindGovernance:
			stored.Type = "approval"
			stored.TaskPrompt = node.Prompt
		case domain.NodeKindAgent:
			if stored.AgentID == "" {
				stored.AgentID = node.Role
			}
			stored.NodePrompt = node.Prompt
		}
		if stored.Type == "script" && stored.ScriptLanguage == "" {
			stored.ScriptLanguage = "shell"
		}
		wf.Nodes = append(wf.Nodes, stored)
	}
	for _, edge := range f.Edges {
		wf.Edges = append(wf.Edges, domain.WorkflowEdge{
			ID:     edge.From + "->" + edge.To,
			Source: edge.From,
			Target: edge.To,
			When:   edge.When,
		})
	}
	return wf, nil
}
