package runtime

import (
	"context"
	"strconv"
	"strings"

	"agentflow/internal/domain"
)

// PinnedFact is the fixed runtime fact for a run. It is injected by the caller
// (PR11 will own persistence); this evaluator only interprets the values.
// A nil PinnedFact means the runtime was never pinned, so every runtime-bound
// check stays unverified.
type PinnedFact struct {
	Version           string
	ExpectedVersion   string
	BinarySHA256      string
	ExpectedSHA256    string
	PluginLoaded      bool
	SkillsRegistered  bool
	AgentsRegistered  bool
	RouteHookInjected bool
	ModelsMapped      bool
}

// Input is the complete, strongly typed fact set for preflight evaluation.
// Every source is injected so the evaluator stays a pure function with no
// repository or network access. Missing facts keep their item unverified.
type Input struct {
	RunnerRuntimes     []domain.RunnerRuntime
	RepositoryIdentity domain.RepositoryIdentity
	HostRequirements   []domain.CapabilityHostRequirement

	// Spec binding facts come from PR09. This branch has no PR09 types, so the
	// caller passes plain values; both false with an empty hash means unknown.
	SpecBindingConfirmed   bool
	SpecBindingInvalidated bool
	SpecBindingHash        string

	PinnedRuntime *PinnedFact

	ReviewerDistinct      bool
	CredentialsConfigured bool
	BudgetAvailable       bool
}

// Evaluate runs all ten preflight checks in the canonical order. It never
// defaults to supported: each item must have positive evidence for that
// status. A blocked item always carries a concrete Chinese reason.
func Evaluate(ctx context.Context, in Input) []domain.PreflightItem {
	_ = ctx // pure evaluation; the context is part of the stable signature
	items := make([]domain.PreflightItem, 0, len(domain.PreflightKeys))

	items = append(items, evaluatePinnedBinary(in.PinnedRuntime))
	items = append(items, evaluateCapabilityItem(domain.PreflightKeyPlugin, in.PinnedRuntime, requirementFor(in.HostRequirements, "plugin"), in.PinnedRuntime != nil && in.PinnedRuntime.PluginLoaded, "插件"))
	items = append(items, evaluateCapabilityItem(domain.PreflightKeySkills, in.PinnedRuntime, requirementFor(in.HostRequirements, "skill", "skills"), in.PinnedRuntime != nil && in.PinnedRuntime.SkillsRegistered, "技能"))
	items = append(items, evaluateCapabilityItem(domain.PreflightKeyAgents, in.PinnedRuntime, requirementFor(in.HostRequirements, "agent", "agents"), in.PinnedRuntime != nil && in.PinnedRuntime.AgentsRegistered, "代理"))
	items = append(items, evaluateCapabilityItem(domain.PreflightKeyRouteHook, in.PinnedRuntime, requirementFor(in.HostRequirements, "hook", "route-hook"), in.PinnedRuntime != nil && in.PinnedRuntime.RouteHookInjected, "路由钩子"))
	items = append(items, evaluateCapabilityItem(domain.PreflightKeyModels, in.PinnedRuntime, requirementFor(in.HostRequirements, "model", "models"), in.PinnedRuntime != nil && in.PinnedRuntime.ModelsMapped, "模型映射"))
	items = append(items, evaluateOpenSpec(in.SpecBindingConfirmed, in.SpecBindingInvalidated, in.SpecBindingHash))
	items = append(items, evaluateCredentials(in.CredentialsConfigured, in.RepositoryIdentity))
	items = append(items, evaluateBudget(in.BudgetAvailable, in.RunnerRuntimes))
	items = append(items, evaluateReviewer(in.ReviewerDistinct, in.CredentialsConfigured, in.RunnerRuntimes))

	return items
}

func evaluatePinnedBinary(pinned *PinnedFact) domain.PreflightItem {
	item := domain.PreflightItem{Key: domain.PreflightKeyPinnedBinary}
	if pinned == nil {
		item.Status = domain.CapabilityStatusUnverified
		item.Reason = "未固定运行时，二进制版本与哈希无法校验"
		return item
	}
	item.Evidence = map[string]string{
		"version":         pinned.Version,
		"expectedVersion": pinned.ExpectedVersion,
		"binarySha256":    pinned.BinarySHA256,
		"expectedSha256":  pinned.ExpectedSHA256,
	}
	if pinned.ExpectedVersion != "" && pinned.Version != "" && pinned.Version != pinned.ExpectedVersion {
		item.Status = domain.CapabilityStatusBlocked
		item.Reason = "固定二进制版本与期望版本不一致，拒绝放行"
		return item
	}
	if pinned.ExpectedSHA256 != "" && pinned.BinarySHA256 != "" && !strings.EqualFold(pinned.BinarySHA256, pinned.ExpectedSHA256) {
		item.Status = domain.CapabilityStatusBlocked
		item.Reason = "固定二进制哈希与期望哈希不一致，拒绝放行"
		return item
	}
	if pinned.ExpectedVersion == "" || pinned.ExpectedSHA256 == "" || pinned.Version == "" || pinned.BinarySHA256 == "" {
		item.Status = domain.CapabilityStatusNeedsApproval
		item.Reason = "二进制固定证据不完整，需人工批准后才能作为基线"
		return item
	}
	item.Status = domain.CapabilityStatusSupported
	item.Reason = "二进制版本与哈希已校验一致"
	return item
}

// evaluateCapabilityItem covers plugin/skills/agents/route-hook/models with
// one decision table:
//   - no pinned runtime            → unverified
//   - ready                        → supported
//   - not ready and required       → blocked
//   - not ready and not required   → needs_approval
func evaluateCapabilityItem(key string, pinned *PinnedFact, req domain.CapabilityHostRequirement, ready bool, label string) domain.PreflightItem {
	item := domain.PreflightItem{Key: key}
	if pinned == nil {
		item.Status = domain.CapabilityStatusUnverified
		item.Reason = "未固定运行时，" + label + "状态未知"
		return item
	}
	required := req.Required
	item.Evidence = map[string]string{
		"ready":    boolText(ready),
		"required": boolText(required),
	}
	if ready {
		item.Status = domain.CapabilityStatusSupported
		item.Reason = label + "已就绪"
		return item
	}
	if required {
		item.Status = domain.CapabilityStatusBlocked
		item.Reason = "能力包要求" + label + "，但运行时未就绪"
		return item
	}
	item.Status = domain.CapabilityStatusNeedsApproval
	item.Reason = label + "未就绪且非必需，需人工确认是否继续"
	return item
}

func evaluateOpenSpec(confirmed, invalidated bool, hash string) domain.PreflightItem {
	item := domain.PreflightItem{
		Key: domain.PreflightKeyOpenSpec,
		Evidence: map[string]string{
			"confirmed":   boolText(confirmed),
			"invalidated": boolText(invalidated),
			"hash":        hash,
		},
	}
	if !confirmed && !invalidated && hash == "" {
		item.Status = domain.CapabilityStatusUnverified
		item.Reason = "规格绑定未提供，无法校验"
		return item
	}
	if invalidated {
		item.Status = domain.CapabilityStatusBlocked
		item.Reason = "规格绑定已失效，需要重新绑定后才能继续"
		return item
	}
	if !confirmed || hash == "" {
		item.Status = domain.CapabilityStatusNeedsApproval
		item.Reason = "规格绑定证据不完整，需人工确认"
		return item
	}
	item.Status = domain.CapabilityStatusSupported
	item.Reason = "规格绑定已确认且哈希已记录"
	return item
}

func evaluateCredentials(configured bool, identity domain.RepositoryIdentity) domain.PreflightItem {
	item := domain.PreflightItem{
		Key: domain.PreflightKeyCredentials,
		Evidence: map[string]string{
			"configured":     boolText(configured),
			"provider":       string(identity.Provider),
			"issueSyncState": string(identity.IssueSync.State),
		},
	}
	if identity.Provider == "" {
		item.Status = domain.CapabilityStatusUnverified
		item.Reason = "仓库身份未知，无法判断凭据是否充分"
		return item
	}
	if !configured {
		item.Status = domain.CapabilityStatusBlocked
		item.Reason = "执行所需凭据未配置"
		return item
	}
	if identity.IssueSync.State != domain.CapabilityAvailable {
		item.Status = domain.CapabilityStatusNeedsApproval
		item.Reason = "凭据已配置但仓库权限未验证，需人工确认"
		return item
	}
	item.Status = domain.CapabilityStatusSupported
	item.Reason = "凭据已配置且仓库权限已验证"
	return item
}

func evaluateBudget(available bool, runtimes []domain.RunnerRuntime) domain.PreflightItem {
	item := domain.PreflightItem{
		Key: domain.PreflightKeyBudget,
		Evidence: map[string]string{
			"available":    boolText(available),
			"runtimeCount": strconv.Itoa(len(runtimes)),
		},
	}
	if len(runtimes) == 0 {
		item.Status = domain.CapabilityStatusUnverified
		item.Reason = "未提供执行机器运行时清单，预算状态未知"
		return item
	}
	if !available {
		item.Status = domain.CapabilityStatusBlocked
		item.Reason = "预算不足，无法启动执行"
		return item
	}
	online := 0
	for _, rt := range runtimes {
		if rt.Status == domain.RuntimeStatusOnline {
			online++
		}
	}
	item.Evidence["onlineCount"] = strconv.Itoa(online)
	if online == 0 {
		item.Status = domain.CapabilityStatusNeedsApproval
		item.Reason = "预算可用但无在线执行运行时，需人工确认"
		return item
	}
	item.Status = domain.CapabilityStatusSupported
	item.Reason = "预算充足且运行时在线"
	return item
}

func evaluateReviewer(distinct, credentialConfigured bool, runtimes []domain.RunnerRuntime) domain.PreflightItem {
	item := domain.PreflightItem{
		Key: domain.PreflightKeyReviewer,
		Evidence: map[string]string{
			"distinct":             boolText(distinct),
			"credentialConfigured": boolText(credentialConfigured),
			"runtimeCount":         strconv.Itoa(len(runtimes)),
		},
	}
	if len(runtimes) == 0 {
		item.Status = domain.CapabilityStatusUnverified
		item.Reason = "未提供执行机器运行时清单，无法确认评审角色"
		return item
	}
	if !distinct {
		item.Status = domain.CapabilityStatusBlocked
		item.Reason = "评审角色与实现角色相同，需要独立评审"
		return item
	}
	if !credentialConfigured {
		item.Status = domain.CapabilityStatusNeedsApproval
		item.Reason = "评审角色不同但未配置凭据，需人工确认"
		return item
	}
	item.Status = domain.CapabilityStatusSupported
	item.Reason = "评审角色与实现角色不同"
	return item
}

func requirementFor(requirements []domain.CapabilityHostRequirement, kinds ...string) domain.CapabilityHostRequirement {
	for _, req := range requirements {
		for _, kind := range kinds {
			if strings.EqualFold(strings.TrimSpace(req.Kind), kind) {
				return req
			}
		}
	}
	return domain.CapabilityHostRequirement{}
}

func boolText(v bool) string {
	if v {
		return "true"
	}
	return "false"
}
