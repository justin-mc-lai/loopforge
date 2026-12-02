package engine

import (
	"fmt"
	"strings"

	"agentflow/internal/apperr"
	"agentflow/internal/domain"
	"agentflow/internal/repo"
)

// validateReviewIndependence checks every agent node that declares
// independentOf. Sharing a role, executor and model with the reviewed node
// makes the review self-referential, so the run is blocked before it exists.
// The returned results are attached to NodeRun when the run is created.
func validateReviewIndependence(st *repo.Store, wf domain.WorkflowDefinition) (map[string]*domain.ReviewIndependenceResult, error) {
	nodes := make(map[string]domain.WorkflowNode, len(wf.Nodes))
	for _, node := range wf.Nodes {
		nodes[node.ID] = node
	}
	results := make(map[string]*domain.ReviewIndependenceResult)
	for _, reviewer := range wf.Nodes {
		reviewedID := strings.TrimSpace(reviewer.IndependentOf)
		if reviewedID == "" {
			continue
		}
		reviewed, ok := nodes[reviewedID]
		if !ok || reviewed.Type != "agent" || reviewer.Type != "agent" || reviewer.AgentID == "" || reviewed.AgentID == "" {
			return nil, reviewIndependenceBlocked(reviewer.ID, reviewedID, "评审节点与被评审节点必须是已声明角色的 agent 节点")
		}
		reviewRole, ok := workflowAgent(st, wf, reviewer.AgentID)
		if !ok {
			return nil, reviewIndependenceBlocked(reviewer.ID, reviewedID, fmt.Sprintf("评审角色 %q 不存在", reviewer.AgentID))
		}
		reviewedRole, ok := workflowAgent(st, wf, reviewed.AgentID)
		if !ok {
			return nil, reviewIndependenceBlocked(reviewer.ID, reviewedID, fmt.Sprintf("被评审角色 %q 不存在", reviewed.AgentID))
		}
		reviewExecutor, err := workflowNodeExecutor(st, wf, reviewer, reviewRole)
		if err != nil {
			return nil, reviewIndependenceBlocked(reviewer.ID, reviewedID, err.Error())
		}
		reviewedExecutor, err := workflowNodeExecutor(st, wf, reviewed, reviewedRole)
		if err != nil {
			return nil, reviewIndependenceBlocked(reviewer.ID, reviewedID, err.Error())
		}
		result := &domain.ReviewIndependenceResult{
			IndependentOf:  reviewedID,
			ReviewedNodeID: reviewedID,
			AgentID:        reviewer.AgentID,
			ExecutorID:     reviewExecutor.ID,
			Model:          reviewExecutor.Model,
			Distinct:       true,
			Reason:         "评审角色与被评审角色已区分",
		}
		switch {
		case reviewer.AgentID == reviewed.AgentID:
			result.Distinct = false
			result.Reason = reviewIndependenceReason("角色", reviewer.AgentID)
			return nil, apperr.New(apperr.Invalid, result.Reason)
		case reviewExecutor.ID == reviewedExecutor.ID:
			result.Distinct = false
			result.Reason = reviewIndependenceReason("执行器", reviewExecutor.ID)
			return nil, apperr.New(apperr.Invalid, result.Reason)
		case reviewExecutor.Model == reviewedExecutor.Model:
			result.Distinct = false
			result.Reason = reviewIndependenceReason("模型", reviewExecutor.Model)
			return nil, apperr.New(apperr.Invalid, result.Reason)
		}
		results[reviewer.ID] = result
	}
	return results, nil
}

func reviewIndependenceBlocked(reviewerID, reviewedID, detail string) error {
	return apperr.Newf(apperr.Invalid, "blocked: 节点 %q 对 %q 的评审独立性校验失败：%s", reviewerID, reviewedID, detail)
}

func reviewIndependenceReason(kind, value string) string {
	return fmt.Sprintf("blocked: 评审与被评审节点使用相同%s %q，无法独立评审", kind, value)
}

// ValidateTierDowngrade is the engine-level gate for changing a requirement's
// risk tier. It is independent of run start because the previous decision
// belongs to the requirement, not to a workflow snapshot.
func ValidateTierDowngrade(previous, requested *domain.TierDecision) error {
	return domain.ValidateTierDowngrade(previous, requested)
}
