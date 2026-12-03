package repo

import (
	"errors"
	"fmt"
	"strings"

	"agentflow/internal/domain"
)

var (
	// ErrRepositorySOPConflict means another repository already uses this
	// workflow as its default SOP.
	ErrRepositorySOPConflict = errors.New("repository SOP workflow is already bound to another repository")
	// ErrWorkflowBoundToRepository means deleting the workflow would break a
	// repository's default SOP.
	ErrWorkflowBoundToRepository = errors.New("workflow is bound to a repository SOP")
)

// validateRepositorySOP checks the repository-level LOOP binding before the
// row is written. A missing workflow or a cross-project binding fails closed;
// a second repository cannot claim the same workflow.
func (r *CatalogRepo) validateRepositorySOP(repository domain.Repository) error {
	workflowID := strings.TrimSpace(repository.SOPWorkflowID)
	if workflowID == "" {
		return nil
	}
	workflow, ok := r.Workflow(workflowID)
	if !ok {
		return fmt.Errorf("SOP workflow %q not found", workflowID)
	}
	if !workflow.Generic && !workflow.Shared && strings.TrimSpace(workflow.ProjectID) != strings.TrimSpace(repository.ProjectID) {
		return fmt.Errorf("SOP workflow %q does not belong to project %q", workflowID, repository.ProjectID)
	}
	for _, other := range r.Repositories() {
		if other.ID == repository.ID {
			continue
		}
		if strings.TrimSpace(other.SOPWorkflowID) == workflowID {
			return fmt.Errorf("%w: %s is already the SOP of repository %s", ErrRepositorySOPConflict, workflowID, other.ID)
		}
	}
	return nil
}

// RepositoriesUsingSOP lists repositories whose default SOP is workflowID.
func (r *CatalogRepo) RepositoriesUsingSOP(workflowID string) []domain.Repository {
	id := strings.TrimSpace(workflowID)
	if id == "" {
		return nil
	}
	var out []domain.Repository
	for _, repository := range r.Repositories() {
		if strings.TrimSpace(repository.SOPWorkflowID) == id {
			out = append(out, repository)
		}
	}
	return out
}
