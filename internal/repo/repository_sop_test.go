package repo

import (
	"errors"
	"strings"
	"testing"

	"agentflow/internal/domain"
)

func TestRepositorySOPBindingIsUniqueAndProtectsTheWorkflow(t *testing.T) {
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.PutProject(domain.Project{ID: "proj-sop", Key: "SOP", Name: "SOP project"}); err != nil {
		t.Fatal(err)
	}
	workflow := domain.WorkflowDefinition{ID: "wf-repo-sop", Name: "Repo SOP", ProjectID: "proj-sop", SandboxProfileID: TestNativeSandboxID}
	if err := s.PutWorkflow(workflow); err != nil {
		t.Fatal(err)
	}

	first := domain.Repository{ID: "repo-one", ProjectID: "proj-sop", Name: "one", Provider: "github", DefaultBranch: "main", SOPWorkflowID: "wf-repo-sop"}
	if err := s.PutRepository(first); err != nil {
		t.Fatal(err)
	}
	second := domain.Repository{ID: "repo-two", ProjectID: "proj-sop", Name: "two", Provider: "github", DefaultBranch: "main", SOPWorkflowID: "wf-repo-sop"}
	if err := s.PutRepository(second); !errors.Is(err, ErrRepositorySOPConflict) {
		t.Fatalf("second binding error = %v, want ErrRepositorySOPConflict", err)
	}
	if err := s.DeleteWorkflow("wf-repo-sop"); !errors.Is(err, ErrWorkflowBoundToRepository) {
		t.Fatalf("delete bound workflow error = %v, want ErrWorkflowBoundToRepository", err)
	}
	first.SOPWorkflowID = ""
	if err := s.PutRepository(first); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteWorkflow("wf-repo-sop"); err != nil {
		t.Fatalf("delete after unbinding: %v", err)
	}
}

func TestRepositorySOPRejectsMissingAndCrossProjectWorkflows(t *testing.T) {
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
	if err := s.PutWorkflow(domain.WorkflowDefinition{ID: "wf-b", Name: "B workflow", ProjectID: "proj-b", SandboxProfileID: TestNativeSandboxID}); err != nil {
		t.Fatal(err)
	}
	missing := domain.Repository{ID: "repo-missing", ProjectID: "proj-a", Name: "missing", Provider: "github", DefaultBranch: "main", SOPWorkflowID: "wf-nope"}
	if err := s.PutRepository(missing); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("missing workflow error = %v", err)
	}
	foreign := domain.Repository{ID: "repo-foreign", ProjectID: "proj-a", Name: "foreign", Provider: "github", DefaultBranch: "main", SOPWorkflowID: "wf-b"}
	if err := s.PutRepository(foreign); err == nil || !strings.Contains(err.Error(), "does not belong") {
		t.Fatalf("cross-project workflow error = %v", err)
	}
}
