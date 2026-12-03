// Package preset owns the read-only preset combo registry and the preflight,
// risk-gate and verification contracts shared by the REST API and MCP.
package preset

import (
	"fmt"
	"strings"

	"agentflow/internal/domain"
	"agentflow/internal/flow"
)

const (
	// Release is the preset release every shipped combo pins.
	Release = "sops-v1"
	// Version is the preset release version every shipped combo pins.
	Version = 1
)

// Combo is one read-only delivery combination. The registry never edits a
// stored catalog row; adopting a combo clones its flow into the project.
type Combo struct {
	ID          string              `json:"id"`
	Name        string              `json:"name"`
	Description string              `json:"description"`
	Tier        domain.DeliveryTier `json:"deliveryTier"`
	Lane        string              `json:"lane"`
	ReadOnly    bool                `json:"readonlyTemplate"`
	Flow        flow.Flow           `json:"flow"`
}

// NodeCount is the number of steps a combo exposes.
func (c Combo) NodeCount() int { return len(c.Flow.Nodes) }

// all is the shipped registry. The three canonical tiers come first; the five
// lane starters reuse the same graph shape with a different name and lane.
var all = []Combo{
	newCombo("preset-small-change", "小改动交付", "规格、实现、测试、独立评审、MR 与验收。", domain.DeliveryTierSmall, "product"),
	newCombo("preset-complex-requirement", "复杂需求交付", "探索、设计、规格确认、实现、测试、独立评审、MR 与验收。", domain.DeliveryTierComplex, "product"),
	newCombo("preset-high-risk-change", "高风险变更交付", "复杂链加专项验证与回退验证。", domain.DeliveryTierHighRisk, "product"),
	newCombo("preset-frontend-change", "前端改动交付", "面向前端改动的轻量链，沿用同一组共享角色。", domain.DeliveryTierSmall, "frontend"),
	newCombo("preset-backend-change", "后端改动交付", "面向后端改动的轻量链，沿用同一组共享角色。", domain.DeliveryTierSmall, "backend"),
	newCombo("preset-design-exploration", "设计探索交付", "先探索与设计，再进入规格确认和实现。", domain.DeliveryTierComplex, "design"),
	newCombo("preset-repair-fix", "缺陷修复交付", "缺陷定位、最小修复、测试与独立评审。", domain.DeliveryTierSmall, "repair"),
	newCombo("preset-migration-release", "迁移发布交付", "迁移类高风险链路，覆盖专项验证与回退验证。", domain.DeliveryTierHighRisk, "other"),
}

func newCombo(id, name, description string, tier domain.DeliveryTier, lane string) Combo {
	return Combo{
		ID:          id,
		Name:        name,
		Description: description,
		Tier:        tier,
		Lane:        lane,
		ReadOnly:    true,
		Flow:        buildFlow(id, name, description, tier),
	}
}

func buildFlow(id, name, description string, tier domain.DeliveryTier) flow.Flow {
	f := flow.Flow{
		ID:            id,
		Name:          name,
		Description:   description,
		Tier:          tier,
		PresetRelease: Release,
		PresetVersion: Version,
	}
	agent := func(nodeID, nodeName, role, stage, independentOf string) flow.Node {
		node := flow.Node{ID: nodeID, Name: nodeName, Kind: domain.NodeKindAgent, Role: role, Stage: stage, IndependentOf: independentOf}
		if independentOf != "" {
			node.ContextSource = "spec"
		}
		return node
	}
	switch tier {
	case domain.DeliveryTierSmall:
		f.Nodes = []flow.Node{
			agent("spec", "规格确认输入", "preset-role-spec", "clarification", ""),
			agent("implement", "实现", "preset-role-implement", "development", ""),
			agent("test", "测试验证", "preset-role-test", "testing", ""),
			agent("review", "独立评审", "preset-role-review", "testing", "implement"),
			agent("mr", "发起 MR", "preset-role-implement", "testing", ""),
			{ID: "accept", Name: "人工验收", Kind: domain.NodeKindApproval, Prompt: "确认验收", Stage: "none"},
		}
		f.Edges = chain("spec", "implement", "test", "review", "mr", "accept")
	case domain.DeliveryTierComplex:
		f.Nodes = []flow.Node{
			agent("explore", "现状探索", "preset-role-design", "clarification", ""),
			agent("design", "方案设计", "preset-role-design", "clarification", ""),
			agent("spec", "规格定型", "preset-role-spec", "clarification", ""),
			{ID: "spec-confirm", Name: "规格确认", Kind: domain.NodeKindApproval, Prompt: "确认规格后进入实现", Stage: "clarification"},
			agent("implement", "实现", "preset-role-implement", "development", ""),
			agent("test", "测试验证", "preset-role-test", "testing", ""),
			agent("review", "独立评审", "preset-role-review", "testing", "implement"),
			agent("mr", "发起 MR", "preset-role-implement", "testing", ""),
			{ID: "accept", Name: "人工验收", Kind: domain.NodeKindApproval, Prompt: "确认验收", Stage: "none"},
		}
		f.Edges = chain("explore", "design", "spec", "spec-confirm", "implement", "test", "review", "mr", "accept")
	case domain.DeliveryTierHighRisk:
		f.Nodes = []flow.Node{
			agent("explore", "现状探索", "preset-role-design", "clarification", ""),
			agent("design", "方案设计", "preset-role-design", "clarification", ""),
			agent("spec", "规格定型", "preset-role-spec", "clarification", ""),
			{ID: "spec-confirm", Name: "规格确认", Kind: domain.NodeKindApproval, Prompt: "确认规格后进入实现", Stage: "clarification"},
			agent("implement", "实现", "preset-role-implement", "development", ""),
			agent("test", "测试验证", "preset-role-test", "testing", ""),
			agent("review", "独立评审", "preset-role-review", "testing", "implement"),
			agent("mr", "发起 MR", "preset-role-implement", "testing", ""),
			agent("risk-verify", "专项验证", "preset-role-risk", "testing", ""),
			agent("rollback-verify", "回退验证", "preset-role-risk", "testing", ""),
			{ID: "accept", Name: "人工验收", Kind: domain.NodeKindApproval, Prompt: "确认验收", Stage: "none"},
		}
		f.Edges = chain("explore", "design", "spec", "spec-confirm", "implement", "test", "review", "mr", "risk-verify", "rollback-verify", "accept")
	default:
		f.Nodes = []flow.Node{{ID: "clarify", Name: "澄清", Kind: domain.NodeKindAgent, Role: "preset-role-spec", Stage: "clarification"}}
	}
	f.Entry = f.Nodes[0].ID
	return f
}

func chain(ids ...string) []flow.Edge {
	edges := make([]flow.Edge, 0, len(ids)-1)
	for i := 1; i < len(ids); i++ {
		edges = append(edges, flow.Edge{From: ids[i-1], To: ids[i]})
	}
	return edges
}

// All returns a copy of the shipped registry so callers cannot mutate the
// process-wide catalog.
func All() []Combo {
	out := make([]Combo, len(all))
	for i := range all {
		out[i] = cloneCombo(all[i])
	}
	return out
}

// Get returns one combo by id.
func Get(id string) (Combo, bool) {
	id = strings.TrimSpace(id)
	for _, combo := range all {
		if combo.ID == id {
			return cloneCombo(combo), true
		}
	}
	return Combo{}, false
}

// Validate checks one combo's graph, tier and pinned release.
func Validate(combo Combo) error {
	if strings.TrimSpace(combo.ID) == "" || strings.TrimSpace(combo.Name) == "" {
		return fmt.Errorf("combo id and name are required")
	}
	if !combo.ReadOnly {
		return fmt.Errorf("combo %q must be read-only", combo.ID)
	}
	if !combo.Tier.Valid() {
		return fmt.Errorf("combo %q has unsupported tier %q", combo.ID, combo.Tier)
	}
	if combo.Flow.PresetRelease != Release || combo.Flow.PresetVersion != Version {
		return fmt.Errorf("combo %q must pin %s@%d", combo.ID, Release, Version)
	}
	return flow.Validate(combo.Flow)
}

// ValidateRegistry checks every shipped combo. It is called by tests and by
// the HTTP handler before serving the catalog; a broken registry fails closed.
func ValidateRegistry() error {
	seen := make(map[string]bool, len(all))
	for _, combo := range all {
		if seen[combo.ID] {
			return fmt.Errorf("duplicate preset combo %q", combo.ID)
		}
		seen[combo.ID] = true
		if err := Validate(combo); err != nil {
			return err
		}
	}
	return nil
}

func cloneCombo(combo Combo) Combo {
	combo.Flow = cloneFlow(combo.Flow)
	return combo
}

func cloneFlow(f flow.Flow) flow.Flow {
	f.RiskSignals = append(domain.RiskSignals(nil), f.RiskSignals...)
	f.Nodes = append([]flow.Node(nil), f.Nodes...)
	for i := range f.Nodes {
		f.Nodes[i].Artifacts = append([]domain.ArtifactContract(nil), f.Nodes[i].Artifacts...)
		if f.Nodes[i].Body != nil {
			body := cloneFlow(*f.Nodes[i].Body)
			f.Nodes[i].Body = &body
		}
	}
	f.Edges = append([]flow.Edge(nil), f.Edges...)
	return f
}
