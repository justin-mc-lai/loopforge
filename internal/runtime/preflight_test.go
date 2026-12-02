package runtime

import (
	"context"
	"testing"

	"agentflow/internal/domain"
)

func preflightItemByKey(items []domain.PreflightItem, key string) (domain.PreflightItem, bool) {
	for _, item := range items {
		if item.Key == key {
			return item, true
		}
	}
	return domain.PreflightItem{}, false
}

func requirePreflightStatus(t *testing.T, items []domain.PreflightItem, key, want string) domain.PreflightItem {
	t.Helper()
	item, ok := preflightItemByKey(items, key)
	if !ok {
		t.Fatalf("missing preflight item %q in %+v", key, items)
	}
	if item.Status != want {
		t.Fatalf("%s status = %q, want %q (reason=%q)", key, item.Status, want, item.Reason)
	}
	if want == domain.CapabilityStatusBlocked && item.Reason == "" {
		t.Fatalf("%s blocked without a concrete reason", key)
	}
	return item
}

// TestEvaluatePreflightCanonicalShape checks that Evaluate always returns the
// ten stable keys in the canonical order, even with a zero input.
func TestEvaluatePreflightCanonicalShape(t *testing.T) {
	items := Evaluate(context.Background(), Input{})
	if len(items) != len(domain.PreflightKeys) {
		t.Fatalf("item count = %d, want %d", len(items), len(domain.PreflightKeys))
	}
	for i, key := range domain.PreflightKeys {
		if items[i].Key != key {
			t.Fatalf("items[%d].Key = %q, want %q", i, items[i].Key, key)
		}
		if items[i].Status == "" {
			t.Fatalf("%s has no status", key)
		}
	}
}

// TestPreflightPinnedBinaryDecisionTable covers all four statuses.
func TestPreflightPinnedBinaryDecisionTable(t *testing.T) {
	tests := []struct {
		name   string
		pinned *PinnedFact
		want   string
	}{
		{
			name:   "unverified without pinned runtime",
			pinned: nil,
			want:   domain.CapabilityStatusUnverified,
		},
		{
			name: "blocked on version mismatch",
			pinned: &PinnedFact{
				Version: "1.2.3", ExpectedVersion: "2.0.0",
				BinarySHA256: "abc", ExpectedSHA256: "abc",
			},
			want: domain.CapabilityStatusBlocked,
		},
		{
			name: "blocked on hash mismatch",
			pinned: &PinnedFact{
				Version: "1.2.3", ExpectedVersion: "1.2.3",
				BinarySHA256: "deadbeef", ExpectedSHA256: "cafebabe",
			},
			want: domain.CapabilityStatusBlocked,
		},
		{
			name: "needs approval when expected hash missing",
			pinned: &PinnedFact{
				Version: "1.2.3", ExpectedVersion: "1.2.3",
				BinarySHA256: "abc", ExpectedSHA256: "",
			},
			want: domain.CapabilityStatusNeedsApproval,
		},
		{
			name: "supported on exact match",
			pinned: &PinnedFact{
				Version: "1.2.3", ExpectedVersion: "1.2.3",
				BinarySHA256: "ABC", ExpectedSHA256: "abc",
			},
			want: domain.CapabilityStatusSupported,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			items := Evaluate(context.Background(), Input{PinnedRuntime: tc.pinned})
			requirePreflightStatus(t, items, domain.PreflightKeyPinnedBinary, tc.want)
		})
	}
}

// TestPreflightCapabilityItemsDecisionTable covers plugin/skills/agents/
// route-hook/models. Each one must reach all four statuses through the same
// shared decision table.
func TestPreflightCapabilityItemsDecisionTable(t *testing.T) {
	cases := []struct {
		key      string
		kinds    []string
		setReady func(*PinnedFact)
	}{
		{domain.PreflightKeyPlugin, []string{"plugin"}, func(p *PinnedFact) { p.PluginLoaded = true }},
		{domain.PreflightKeySkills, []string{"skill"}, func(p *PinnedFact) { p.SkillsRegistered = true }},
		{domain.PreflightKeyAgents, []string{"agent"}, func(p *PinnedFact) { p.AgentsRegistered = true }},
		{domain.PreflightKeyRouteHook, []string{"hook"}, func(p *PinnedFact) { p.RouteHookInjected = true }},
		{domain.PreflightKeyModels, []string{"model"}, func(p *PinnedFact) { p.ModelsMapped = true }},
	}
	for _, tc := range cases {
		t.Run(tc.key, func(t *testing.T) {
			// unverified: no pinned runtime at all.
			items := Evaluate(context.Background(), Input{})
			item := requirePreflightStatus(t, items, tc.key, domain.CapabilityStatusUnverified)
			if item.Reason == "" {
				t.Fatalf("unverified %s has no reason", tc.key)
			}

			// supported: pinned runtime reports the capability ready.
			pinned := &PinnedFact{}
			tc.setReady(pinned)
			items = Evaluate(context.Background(), Input{PinnedRuntime: pinned})
			requirePreflightStatus(t, items, tc.key, domain.CapabilityStatusSupported)

			// blocked: not ready and the capability package requires it.
			reqs := []domain.CapabilityHostRequirement{{Kind: tc.kinds[0], Name: tc.key, Required: true}}
			items = Evaluate(context.Background(), Input{PinnedRuntime: &PinnedFact{}, HostRequirements: reqs})
			blocked := requirePreflightStatus(t, items, tc.key, domain.CapabilityStatusBlocked)
			if blocked.Evidence["required"] != "true" {
				t.Fatalf("%s blocked evidence = %v", tc.key, blocked.Evidence)
			}

			// needs_approval: not ready and only optional.
			optional := []domain.CapabilityHostRequirement{{Kind: tc.kinds[0], Name: tc.key, Required: false}}
			items = Evaluate(context.Background(), Input{PinnedRuntime: &PinnedFact{}, HostRequirements: optional})
			approval := requirePreflightStatus(t, items, tc.key, domain.CapabilityStatusNeedsApproval)
			if approval.Evidence["required"] != "false" {
				t.Fatalf("%s needs_approval evidence = %v", tc.key, approval.Evidence)
			}
		})
	}
}

// TestPreflightOpenSpecDecisionTable covers all four statuses of openspec.
func TestPreflightOpenSpecDecisionTable(t *testing.T) {
	tests := []struct {
		name        string
		confirmed   bool
		invalidated bool
		hash        string
		want        string
	}{
		{name: "unverified without any binding fact", want: domain.CapabilityStatusUnverified},
		{name: "blocked when invalidated", invalidated: true, want: domain.CapabilityStatusBlocked},
		{name: "needs approval when confirmed without hash", confirmed: true, want: domain.CapabilityStatusNeedsApproval},
		{name: "supported when confirmed with hash", confirmed: true, hash: "sha256:abc", want: domain.CapabilityStatusSupported},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			items := Evaluate(context.Background(), Input{
				SpecBindingConfirmed:   tc.confirmed,
				SpecBindingInvalidated: tc.invalidated,
				SpecBindingHash:        tc.hash,
			})
			requirePreflightStatus(t, items, domain.PreflightKeyOpenSpec, tc.want)
		})
	}
}

// TestPreflightCredentialsDecisionTable covers all four statuses.
func TestPreflightCredentialsDecisionTable(t *testing.T) {
	availableIdentity := domain.RepositoryIdentity{
		Provider:  domain.HostingProviderGitHub,
		IssueSync: domain.RepositoryCapability{State: domain.CapabilityAvailable},
	}
	unverifiedIdentity := domain.RepositoryIdentity{
		Provider:  domain.HostingProviderGongfeng,
		IssueSync: domain.RepositoryCapability{State: domain.CapabilityUnverified},
	}
	tests := []struct {
		name       string
		configured bool
		identity   domain.RepositoryIdentity
		want       string
	}{
		{name: "unverified without repository identity", want: domain.CapabilityStatusUnverified},
		{name: "blocked without configured credentials", identity: availableIdentity, want: domain.CapabilityStatusBlocked},
		{name: "needs approval with unverified permission", configured: true, identity: unverifiedIdentity, want: domain.CapabilityStatusNeedsApproval},
		{name: "supported with verified permission", configured: true, identity: availableIdentity, want: domain.CapabilityStatusSupported},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			items := Evaluate(context.Background(), Input{
				CredentialsConfigured: tc.configured,
				RepositoryIdentity:    tc.identity,
			})
			requirePreflightStatus(t, items, domain.PreflightKeyCredentials, tc.want)
		})
	}
}

// TestPreflightBudgetDecisionTable covers all four statuses.
func TestPreflightBudgetDecisionTable(t *testing.T) {
	online := []domain.RunnerRuntime{{Provider: "codex", Status: domain.RuntimeStatusOnline}}
	offline := []domain.RunnerRuntime{{Provider: "codex", Status: domain.RuntimeStatusOffline}}
	tests := []struct {
		name      string
		available bool
		runtimes  []domain.RunnerRuntime
		want      string
	}{
		{name: "unverified without runtime facts", want: domain.CapabilityStatusUnverified},
		{name: "blocked without budget", runtimes: online, want: domain.CapabilityStatusBlocked},
		{name: "needs approval with no online runtime", available: true, runtimes: offline, want: domain.CapabilityStatusNeedsApproval},
		{name: "supported with online runtime", available: true, runtimes: online, want: domain.CapabilityStatusSupported},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			items := Evaluate(context.Background(), Input{
				BudgetAvailable: tc.available,
				RunnerRuntimes:  tc.runtimes,
			})
			requirePreflightStatus(t, items, domain.PreflightKeyBudget, tc.want)
		})
	}
}

// TestPreflightReviewerDecisionTable covers all four statuses.
func TestPreflightReviewerDecisionTable(t *testing.T) {
	runtimes := []domain.RunnerRuntime{{Provider: "codex", Status: domain.RuntimeStatusOnline}}
	tests := []struct {
		name       string
		distinct   bool
		configured bool
		runtimes   []domain.RunnerRuntime
		want       string
	}{
		{name: "unverified without runtime facts", want: domain.CapabilityStatusUnverified},
		{name: "blocked when same reviewer", runtimes: runtimes, want: domain.CapabilityStatusBlocked},
		{name: "needs approval without credentials", distinct: true, runtimes: runtimes, want: domain.CapabilityStatusNeedsApproval},
		{name: "supported with distinct reviewer and credentials", distinct: true, configured: true, runtimes: runtimes, want: domain.CapabilityStatusSupported},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			items := Evaluate(context.Background(), Input{
				ReviewerDistinct:      tc.distinct,
				CredentialsConfigured: tc.configured,
				RunnerRuntimes:        tc.runtimes,
			})
			requirePreflightStatus(t, items, domain.PreflightKeyReviewer, tc.want)
		})
	}
}

// TestPreflightUnknownNeverSupported checks the global rule: a zero input must
// never produce supported for any key.
func TestPreflightUnknownNeverSupported(t *testing.T) {
	items := Evaluate(context.Background(), Input{})
	for _, item := range items {
		if item.Status == domain.CapabilityStatusSupported {
			t.Fatalf("%s defaulted to supported without evidence", item.Key)
		}
	}
}
