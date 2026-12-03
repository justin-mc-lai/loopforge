package repo

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"agentflow/internal/domain"
)

func presetCatalogTemplates(t *testing.T) map[string]GenericTemplate {
	t.Helper()
	raw, err := os.ReadFile("../../migrations/seed/003_preset_templates.sql")
	if err != nil {
		t.Fatal(err)
	}
	pattern := regexp.MustCompile(`^INSERT IGNORE INTO generic_templates .*VALUES \('([^']*)','[^']*','(.*)',UTC_TIMESTAMP\(\)\);$`)
	templates := map[string]GenericTemplate{}
	for _, line := range strings.Split(string(raw), "\n") {
		match := pattern.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		payload := strings.NewReplacer(`\\`, `\`, `''`, `'`).Replace(match[2])
		var template GenericTemplate
		if err := json.Unmarshal([]byte(payload), &template); err != nil {
			t.Fatal(err)
		}
		templates[match[1]] = template
	}
	if len(templates) != 3 {
		t.Fatalf("expected three preset templates, got %d", len(templates))
	}
	return templates
}

func TestPresetTemplatesDeclareGraphStagesAndArtifacts(t *testing.T) {
	templates := presetCatalogTemplates(t)
	cases := []struct {
		id   string
		tier domain.DeliveryTier
		want []string
	}{
		{"preset-small-change", domain.DeliveryTierSmall, []string{"spec", "implement", "test", "review", "mr", "accept"}},
		{"preset-complex-requirement", domain.DeliveryTierComplex, []string{"explore", "design", "spec", "spec-confirm", "implement", "test", "review", "mr", "accept"}},
		{"preset-high-risk-change", domain.DeliveryTierHighRisk, []string{"explore", "design", "spec", "spec-confirm", "implement", "test", "review", "mr", "risk-verify", "rollback-verify", "accept"}},
	}
	for _, tc := range cases {
		template, ok := templates[tc.id]
		if !ok {
			t.Fatalf("%s missing", tc.id)
		}
		wf := template.Workflow
		if wf.DeliveryTier != tc.tier || wf.PresetRelease != "sops-v1" || wf.PresetVersion != 1 {
			t.Errorf("%s tier/release/version = %q/%q/%d", tc.id, wf.DeliveryTier, wf.PresetRelease, wf.PresetVersion)
		}
		if err := domain.ValidateWorkflowMetricStages(wf); err != nil {
			t.Errorf("%s: %v", tc.id, err)
		}
		next := map[string]string{}
		targeted := map[string]bool{}
		for _, edge := range wf.Edges {
			next[edge.Source] = edge.Target
			targeted[edge.Target] = true
		}
		var start string
		for _, node := range wf.Nodes {
			if !targeted[node.ID] {
				if start != "" {
					t.Fatalf("%s has multiple starts: %s, %s", tc.id, start, node.ID)
				}
				start = node.ID
			}
			if node.MetricStage == "" {
				t.Errorf("%s node %s has no stage", tc.id, node.ID)
			}
			if node.Type == "agent" {
				if node.AgentID == "" || len(node.ArtifactOutputs) == 0 {
					t.Errorf("%s node %s lacks an agent or artifact contract", tc.id, node.ID)
				}
				for _, artifact := range node.ArtifactOutputs {
					if artifact.Name == "" || artifact.Path == "" || !artifact.Required {
						t.Errorf("%s node %s has incomplete artifact %+v", tc.id, node.ID, artifact)
					}
				}
			}
		}
		var chain []string
		for id := start; id != ""; id = next[id] {
			chain = append(chain, id)
		}
		if strings.Join(chain, ",") != strings.Join(tc.want, ",") {
			t.Errorf("%s chain = %v, want %v", tc.id, chain, tc.want)
		}
		byID := map[string]domain.WorkflowNode{}
		for _, node := range wf.Nodes {
			byID[node.ID] = node
		}
		review := byID["review"]
		if review.IndependentOf != "implement" {
			t.Errorf("%s review independentOf = %q, want implement", tc.id, review.IndependentOf)
		}
	}
}

func TestPresetTemplatesShareSixDistinctRoles(t *testing.T) {
	templates := presetCatalogTemplates(t)
	wantIDs := []string{
		"preset-role-spec", "preset-role-design", "preset-role-implement",
		"preset-role-test", "preset-role-review", "preset-role-risk",
	}
	for _, template := range templates {
		if len(template.Agents) != len(wantIDs) {
			t.Fatalf("%s has %d roles, want %d", template.Workflow.ID, len(template.Agents), len(wantIDs))
		}
		byID := map[string]domain.AgentDefinition{}
		for _, agent := range template.Agents {
			byID[agent.ID] = agent
			if !agent.Shared {
				t.Errorf("%s role %s is not shared", template.Workflow.ID, agent.ID)
			}
			if !strings.Contains(agent.Prompt, "{{input}}") {
				t.Errorf("%s role %s drops run input", template.Workflow.ID, agent.ID)
			}
			if agent.ExecutorID != "opencode" {
				t.Errorf("%s role %s executor = %q, want opencode for pstack", template.Workflow.ID, agent.ID, agent.ExecutorID)
			}
			if agent.CapabilityPackage == nil || agent.CapabilityPackage.ID != "pstack" || agent.CapabilityPackage.Version != 1 {
				t.Errorf("%s role %s pstack binding = %+v", template.Workflow.ID, agent.ID, agent.CapabilityPackage)
			}
			if !strings.Contains(agent.Prompt, "pstack") {
				t.Errorf("%s role %s prompt does not reference pstack", template.Workflow.ID, agent.ID)
			}
		}
		for _, id := range wantIDs {
			if _, ok := byID[id]; !ok {
				t.Errorf("%s missing role %s", template.Workflow.ID, id)
			}
		}
		if byID["preset-role-review"].ID == byID["preset-role-implement"].ID {
			t.Errorf("%s review and implement roles are identical", template.Workflow.ID)
		}
	}
}

func TestHighRiskSeedBindsPstackToOpenCode(t *testing.T) {
	raw, err := os.ReadFile("../../migrations/seed/004_high_risk_template.sql")
	if err != nil {
		t.Fatal(err)
	}
	pattern := regexp.MustCompile(`^INSERT IGNORE INTO generic_templates .*VALUES \('([^']*)','[^']*','(.*)',UTC_TIMESTAMP\(\)\);$`)
	found := false
	for _, line := range strings.Split(string(raw), "\n") {
		match := pattern.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		found = true
		payload := strings.NewReplacer(`\\`, `\`, `''`, `'`).Replace(match[2])
		var template GenericTemplate
		if err := json.Unmarshal([]byte(payload), &template); err != nil {
			t.Fatal(err)
		}
		if template.Workflow.ID != "high-risk-gated-delivery" {
			t.Fatalf("template id = %s", template.Workflow.ID)
		}
		if len(template.Agents) != 4 {
			t.Fatalf("agents = %d", len(template.Agents))
		}
		for _, agent := range template.Agents {
			if agent.ExecutorID != "opencode" || agent.CapabilityPackage == nil ||
				agent.CapabilityPackage.ID != "pstack" || agent.CapabilityPackage.Version != 1 {
				t.Fatalf("%s binding = %s %+v", agent.ID, agent.ExecutorID, agent.CapabilityPackage)
			}
		}
	}
	if !found {
		t.Fatal("high-risk seed row not found")
	}
}
