package engine

import (
	"fmt"

	"agentflow/internal/domain"
)

// validateCapabilityPackageBindings fails run start when a role is pinned to a
// capability package version that does not resolve. A version row is
// immutable and has no delete path, so a missing row means the store was
// changed outside the platform; running without the package the role asked
// for would silently drop its skills.
func (e *Engine) validateCapabilityPackageBindings(wf domain.WorkflowDefinition) error {
	if e == nil || e.repo == nil || e.repo.CapabilityPackagesRepo == nil {
		return nil
	}
	seen := map[string]bool{}
	for _, node := range wf.Nodes {
		if node.AgentID == "" || node.Type == "script" || node.Type == "command" || node.Type == "approval" || node.Type == "sop" {
			continue
		}
		agent, ok := workflowAgent(e.repo, wf, node.AgentID)
		if !ok || agent.CapabilityPackage == nil {
			continue
		}
		ref := agent.CapabilityPackage
		label := domain.CapabilityPackageVersionLabel(ref.ID, ref.Version)
		if seen[label] {
			continue
		}
		seen[label] = true
		if _, ok := e.repo.CapabilityPackageVersion(ref.ID, ref.Version); !ok {
			return fmt.Errorf("角色 %s 绑定的能力包版本 %s 不存在", agent.ID, label)
		}
	}
	return nil
}

// capabilityPackagePins freezes every package version the run's roles bind to.
func (e *Engine) capabilityPackagePins(run domain.Run, agents []domain.AgentDefinition) []domain.RunAssetPin {
	if e == nil || e.repo == nil || e.repo.CapabilityPackagesRepo == nil {
		return nil
	}
	seen := map[string]bool{}
	pins := make([]domain.RunAssetPin, 0, len(agents))
	for _, agent := range agents {
		ref := agent.CapabilityPackage
		if ref == nil {
			continue
		}
		key := domain.CapabilityPackageVersionLabel(ref.ID, ref.Version)
		if seen[key] {
			continue
		}
		seen[key] = true
		pin, ok := e.repo.CapabilityPackagePin(ref.ID, ref.Version)
		if !ok {
			continue
		}
		pin.RunID = run.ID
		pins = append(pins, pin)
	}
	return pins
}
