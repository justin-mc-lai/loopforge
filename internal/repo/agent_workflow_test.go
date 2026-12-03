package repo

import (
	"errors"
	"strings"
	"testing"

	"agentflow/internal/domain"
)

func TestAgentWorkflowBindingIsUniqueAndProtectsTheWorkflow(t *testing.T) {
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.PutProject(domain.Project{ID: "proj-agent", Key: "AG", Name: "Agent project"}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutSkill(domain.SkillDefinition{ID: "agent-skill", Name: "agent skill", ProjectID: "proj-agent"}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutWorkflow(domain.WorkflowDefinition{ID: "wf-agent", Name: "Employee LOOP", ProjectID: "proj-agent", SandboxProfileID: TestNativeSandboxID}); err != nil {
		t.Fatal(err)
	}

	first := domain.AgentDefinition{ID: "employee-one", Name: "one", ProjectID: "proj-agent", WorkflowID: "wf-agent", Skills: []string{"agent-skill"}}
	if err := s.PutAgent(first); err != nil {
		t.Fatal(err)
	}
	second := domain.AgentDefinition{ID: "employee-two", Name: "two", ProjectID: "proj-agent", WorkflowID: "wf-agent"}
	if err := s.PutAgent(second); !errors.Is(err, ErrAgentWorkflowConflict) {
		t.Fatalf("second binding error = %v, want ErrAgentWorkflowConflict", err)
	}
	if err := s.DeleteWorkflow("wf-agent"); !errors.Is(err, ErrWorkflowBoundToAgent) {
		t.Fatalf("delete bound workflow error = %v, want ErrWorkflowBoundToAgent", err)
	}
	first.WorkflowID = ""
	if err := s.PutAgent(first); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteWorkflow("wf-agent"); err != nil {
		t.Fatalf("delete after unbinding: %v", err)
	}
}

func TestAgentWorkflowBindingRejectsBadScopeAndMissingSkills(t *testing.T) {
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.PutProject(domain.Project{ID: "proj-a", Key: "A", Name: "A"}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutProject(domain.Project{ID: "proj-b", Key: "B", Name: "B"}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutWorkflow(domain.WorkflowDefinition{ID: "wf-b", Name: "B LOOP", ProjectID: "proj-b", SandboxProfileID: TestNativeSandboxID}); err != nil {
		t.Fatal(err)
	}

	foreign := domain.AgentDefinition{ID: "foreign", Name: "foreign", ProjectID: "proj-a", WorkflowID: "wf-b"}
	if err := s.PutAgent(foreign); err == nil || !strings.Contains(err.Error(), "does not belong") {
		t.Fatalf("cross-project workflow error = %v", err)
	}
	missingSkill := domain.AgentDefinition{ID: "missing-skill", Name: "missing", ProjectID: "proj-a", WorkflowID: "wf-a", Skills: []string{"nope"}}
	// The workflow itself is also missing; the missing-workflow branch wins.
	if err := s.PutAgent(missingSkill); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("missing workflow error = %v", err)
	}
	if err := s.PutWorkflow(domain.WorkflowDefinition{ID: "wf-a", Name: "A LOOP", ProjectID: "proj-a", SandboxProfileID: TestNativeSandboxID}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutAgent(missingSkill); err == nil || !strings.Contains(err.Error(), "missing skill") {
		t.Fatalf("missing skill error = %v", err)
	}
}
