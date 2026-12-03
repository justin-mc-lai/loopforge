package repo

import (
	"errors"
	"fmt"
	"strings"

	"agentflow/internal/domain"
)

var (
	// ErrAgentWorkflowConflict means another AI employee already claims the
	// same delivery LOOP.
	ErrAgentWorkflowConflict = errors.New("agent workflow is already bound to another agent")
	// ErrWorkflowBoundToAgent means deleting the workflow would break an AI
	// employee's one-workflow binding.
	ErrWorkflowBoundToAgent = errors.New("workflow is bound to an AI employee")
)

// validateAgentWorkflow checks the one-employee/one-workflow binding before the
// role is written. A workflow must exist, stay inside the role's project (or
// be shared), and no second role may claim it. Skills referenced by a bound
// employee must already exist; an unbound legacy role keeps its old behavior.
func (r *CatalogRepo) validateAgentWorkflow(agent domain.AgentDefinition) error {
	workflowID := strings.TrimSpace(agent.WorkflowID)
	if workflowID == "" {
		return nil
	}
	workflow, ok := r.Workflow(workflowID)
	if !ok {
		return fmt.Errorf("workflow %q not found", workflowID)
	}
	if !workflow.Generic && !workflow.Shared && strings.TrimSpace(workflow.ProjectID) != strings.TrimSpace(agent.ProjectID) {
		return fmt.Errorf("workflow %q does not belong to project %q", workflowID, agent.ProjectID)
	}
	for _, other := range r.Agents() {
		if other.ID == agent.ID {
			continue
		}
		if strings.TrimSpace(other.WorkflowID) == workflowID {
			return fmt.Errorf("%w: %s is already bound to agent %s", ErrAgentWorkflowConflict, workflowID, other.ID)
		}
	}
	for _, skillID := range agent.Skills {
		if _, ok := r.Skill(skillID); !ok {
			return fmt.Errorf("agent %q embeds missing skill %q", agent.ID, skillID)
		}
	}
	return nil
}

// AgentsUsingWorkflow lists AI employees whose one workflow is workflowID.
func (r *CatalogRepo) AgentsUsingWorkflow(workflowID string) []domain.AgentDefinition {
	id := strings.TrimSpace(workflowID)
	if id == "" {
		return nil
	}
	var out []domain.AgentDefinition
	for _, agent := range r.Agents() {
		if strings.TrimSpace(agent.WorkflowID) == id {
			out = append(out, agent)
		}
	}
	return out
}
