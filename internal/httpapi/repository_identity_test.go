package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"agentflow/internal/domain"
)

func saveRepositoryView(t *testing.T, f cvBHTTPFixture, input map[string]any) domain.RepositoryView {
	t.Helper()
	rec := cvBRequest(t, f, http.MethodPost, "/api/repositories", input, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("save repository = %d: %s", rec.Code, rec.Body.String())
	}
	var view domain.RepositoryView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatalf("decode repository: %v: %s", err, rec.Body.String())
	}
	return view
}

func TestRepositorySaveKeepsSSHCloneAndReportsHostingCapabilities(t *testing.T) {
	f := cvBNewHTTPFixture(t)

	githubSSH := saveRepositoryView(t, f, map[string]any{
		"projectId": "platform",
		"repoUrl":   "git@github.com:Example/Repo.git",
	})
	if githubSSH.Provider != domain.RepositoryProviderSSH || githubSSH.CloneURL != "git@github.com:Example/Repo.git" || githubSSH.GongfengProjectID != "" {
		t.Fatalf("GitHub SSH row = provider %q clone %q project %q", githubSSH.Provider, githubSSH.CloneURL, githubSSH.GongfengProjectID)
	}
	if githubSSH.Identity.Provider != domain.HostingProviderGitHub || githubSSH.Identity.Host != "github.com" || githubSSH.Identity.Path != "Example/Repo" {
		t.Fatalf("GitHub SSH identity = %+v", githubSSH.Identity)
	}
	if githubSSH.Identity.IssueSync.State != domain.CapabilityNeedsCredentials || githubSSH.Identity.PullRequests.State != domain.CapabilityNeedsCredentials {
		t.Fatalf("SSH key must not stand in for the GitHub API token: %+v", githubSSH.Identity)
	}

	// The credential is the project owner's GitHub API credential, independent
	// of the SSH key used for clone and push.
	stubGitHubHTTP(t, http.StatusOK, false)
	if err := f.s.SaveGitHTTPCredential(f.user.ID, "", domain.GitHTTPCredentialSecret{
		GitHTTPCredential: domain.GitHTTPCredential{Name: "GitHub", Host: "github.com", Platform: domain.GitPlatformGitHub},
		Token:             "ghp_test_only",
	}); err != nil {
		t.Fatal(err)
	}
	rec := cvBRequest(t, f, http.MethodGet, "/api/repositories/"+githubSSH.ID+"?includeIdentity=1", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("read repository = %d: %s", rec.Code, rec.Body.String())
	}
	var reread domain.RepositoryView
	if err := json.Unmarshal(rec.Body.Bytes(), &reread); err != nil {
		t.Fatal(err)
	}
	if reread.CloneURL != "git@github.com:Example/Repo.git" || reread.Provider != domain.RepositoryProviderSSH {
		t.Fatalf("the clone URL or transport changed on read: %+v", reread.Repository)
	}
	if reread.Identity.IssueSync.State != domain.CapabilityUnverified || reread.Identity.PullRequests.State != domain.CapabilityUnverified {
		t.Fatalf("a credential added after the row was saved must not look probed: %+v", reread.Identity)
	}
	if reread.Identity.IssueSync.Reason == "" {
		t.Fatal("an unverified credential must explain why")
	}

	githubHTTPS := saveRepositoryView(t, f, map[string]any{
		"projectId": "platform",
		"repoUrl":   "https://github.com/Example/Repo",
	})
	if githubHTTPS.Provider != "github" || githubHTTPS.CloneURL != "https://github.com/Example/Repo.git" {
		t.Fatalf("GitHub HTTPS row = provider %q clone %q", githubHTTPS.Provider, githubHTTPS.CloneURL)
	}
	if githubHTTPS.Identity.Provider != domain.HostingProviderGitHub || githubHTTPS.Identity.IssueSync.State != domain.CapabilityAvailable {
		t.Fatalf("GitHub HTTPS identity = %+v", githubHTTPS.Identity)
	}

	codeup := saveRepositoryView(t, f, map[string]any{
		"projectId": "platform",
		"repoUrl":   "git@codeup.aliyun.com:group/repo.git",
	})
	if codeup.Provider != domain.RepositoryProviderSSH || codeup.CloneURL != "git@codeup.aliyun.com:group/repo.git" || codeup.GongfengProjectID != "" {
		t.Fatalf("Codeup SSH row = provider %q clone %q project %q", codeup.Provider, codeup.CloneURL, codeup.GongfengProjectID)
	}
	if codeup.Identity.Provider != domain.HostingProviderCodeup || codeup.Identity.IssueSync.State != domain.CapabilityNeedsBinding || codeup.Identity.IssueSync.Connector != "yunxiao" {
		t.Fatalf("Codeup capability = %+v", codeup.Identity)
	}
	if codeup.Identity.PullRequests.State != domain.CapabilityUnsupported {
		t.Fatalf("Codeup PR capability must stay manual: %+v", codeup.Identity.PullRequests)
	}

	unknown := saveRepositoryView(t, f, map[string]any{
		"projectId": "platform",
		"repoUrl":   "git@gitlab.com:group/repo.git",
	})
	if unknown.Provider != domain.RepositoryProviderSSH || unknown.CloneURL != "git@gitlab.com:group/repo.git" {
		t.Fatalf("unknown SSH row = provider %q clone %q", unknown.Provider, unknown.CloneURL)
	}
	if unknown.Identity.Provider != "" || unknown.Identity.Host != "gitlab.com" || unknown.Identity.IssueSync.State != domain.CapabilityUnsupported {
		t.Fatalf("unknown SSH identity = %+v", unknown.Identity)
	}
}

// TestLegacyGitHubRowSaveKeepsSyncCapability writes a row in the old shape:
// provider=github, github:owner/repo, a root clone URL and a /tree/main web
// URL. It must stay GitHub-capable instead of dropping to manual.
func TestLegacyGitHubRowSaveKeepsSyncCapability(t *testing.T) {
	f := cvBNewHTTPFixture(t)
	view := saveRepositoryView(t, f, map[string]any{
		"projectId":         "platform",
		"provider":          "github",
		"gongfengProjectId": "github:Example/Repo",
		"cloneUrl":          "https://github.com/example/repo",
		"webUrl":            "https://github.com/example/repo/tree/main",
		"defaultBranch":     "main",
	})
	if view.Identity.Provider != domain.HostingProviderGitHub || view.Identity.Path != "Example/Repo" {
		t.Fatalf("legacy row identity = %+v", view.Identity)
	}
	if view.Identity.IssueSync.State != domain.CapabilityNeedsCredentials {
		t.Fatalf("legacy row capability = %+v; want a GitHub credential state, not manual", view.Identity)
	}
	stored, ok := f.s.Repository(view.ID)
	if !ok {
		t.Fatal("legacy row was not stored")
	}
	if project, ok := domain.RepositoryTrackerProject(stored); !ok || project != "github:Example/Repo" {
		t.Fatalf("tracker project = %q, %v", project, ok)
	}
}

// TestBootstrapKeepsRepositoryIdentityOffTheRenderPath pins the compact
// bootstrap shape: one tracker state and reason per repository, no host, path
// or web URL, and no internal probe field.
func TestBootstrapKeepsRepositoryIdentityOffTheRenderPath(t *testing.T) {
	f := cvBNewHTTPFixture(t)
	stubGitHubHTTP(t, http.StatusOK, false)
	if err := f.s.SaveGitHTTPCredential(f.user.ID, "", domain.GitHTTPCredentialSecret{
		GitHTTPCredential: domain.GitHTTPCredential{Name: "GitHub", Host: "github.com", Platform: domain.GitPlatformGitHub},
		Token:             "ghp_bootstrap_only",
	}); err != nil {
		t.Fatal(err)
	}
	saved := saveRepositoryView(t, f, map[string]any{
		"projectId": "platform",
		"repoUrl":   "git@github.com:example/bootstrap.git",
	})
	codeup := saveRepositoryView(t, f, map[string]any{
		"projectId": "platform",
		"repoUrl":   "git@codeup.aliyun.com:group/bootstrap.git",
	})

	rec := cvBRequest(t, f, http.MethodGet, "/api/bootstrap", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("bootstrap = %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Repositories []map[string]any `json:"repositories"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	found := false
	foundCodeup := false
	for _, repository := range body.Repositories {
		if repository["id"] == codeup.ID {
			foundCodeup = true
			capability, ok := repository["capability"].(map[string]any)
			if !ok {
				t.Fatalf("Codeup bootstrap capability = %v", repository["capability"])
			}
			if capability["state"] != "needs_binding" || capability["pullState"] != "unsupported" {
				t.Fatalf("Codeup compact capability = %v", capability)
			}
			continue
		}
		if repository["id"] != saved.ID {
			continue
		}
		found = true
		if _, ok := repository["identity"]; ok {
			t.Fatalf("bootstrap leaked the full identity: %v", repository)
		}
		if _, ok := repository["githubApiAccess"]; ok {
			t.Fatalf("bootstrap leaked the internal probe field: %v", repository)
		}
		capability, ok := repository["capability"].(map[string]any)
		if !ok {
			t.Fatalf("bootstrap repository capability = %v", repository["capability"])
		}
		if capability["state"] != "available" || capability["provider"] != "github" {
			t.Fatalf("compact capability = %v", capability)
		}
		for _, key := range []string{"host", "path", "webUrl", "issueSync", "pullRequests"} {
			if _, ok := capability[key]; ok {
				t.Fatalf("compact capability carries %q: %v", key, capability)
			}
		}
	}
	if !found {
		t.Fatalf("saved repository missing from bootstrap: %s", rec.Body.String())
	}
	if !foundCodeup {
		t.Fatalf("saved Codeup repository missing from bootstrap: %s", rec.Body.String())
	}

	list := cvBRequest(t, f, http.MethodGet, "/api/repositories", nil, true)
	if strings.Contains(list.Body.String(), "identity") || strings.Contains(list.Body.String(), "capability") {
		t.Fatalf("repository list must stay lean: %s", list.Body.String())
	}
}

// TestGongfengSSHHostingSaveReportsNeedsBinding reproduces the real save shape:
// an SSH clone on the Gongfeng host is stored as provider=ssh with no project
// id, which the connector never selects. The card must ask for a binding, not
// claim available.
func TestGongfengSSHHostingSaveReportsNeedsBinding(t *testing.T) {
	f := cvBNewHTTPFixture(t)
	view := saveRepositoryView(t, f, map[string]any{
		"projectId": "platform",
		"repoUrl":   "git@git.example.com:group/repo.git",
	})
	if view.Provider != domain.RepositoryProviderSSH || view.GongfengProjectID != "" {
		t.Fatalf("stored Gongfeng SSH row = provider %q project %q", view.Provider, view.GongfengProjectID)
	}
	if view.Identity.Provider != domain.HostingProviderGongfeng {
		t.Fatalf("hosting identity = %+v", view.Identity)
	}
	if view.Identity.IssueSync.State != domain.CapabilityNeedsBinding || view.Identity.PullRequests.State != domain.CapabilityNeedsBinding {
		t.Fatalf("Gongfeng SSH capability = %+v, want needs_binding", view.Identity)
	}
	if view.Identity.IssueSync.Reason == "" {
		t.Fatal("the unbound Gongfeng card must explain how to bind it")
	}

	// The web URL saves the provider/project-id shape the connector selects.
	bound := saveRepositoryView(t, f, map[string]any{
		"projectId": "platform",
		"repoUrl":   "https://git.example.com/group/managed.git",
	})
	if bound.Provider != "gongfeng" || bound.GongfengProjectID != "group/managed" {
		t.Fatalf("stored Gongfeng web row = provider %q project %q", bound.Provider, bound.GongfengProjectID)
	}
	if bound.Identity.IssueSync.State == domain.CapabilityNeedsBinding {
		t.Fatalf("a connector-selectable Gongfeng row must not ask for binding: %+v", bound.Identity)
	}
}

// TestGongfengProjectRowStaysBound covers the shape the connector does sync:
// provider=gongfeng with a project id. It reads unverified, never available.
func TestGongfengProjectRowStaysBound(t *testing.T) {
	f := cvBNewHTTPFixture(t)
	view := saveRepositoryView(t, f, map[string]any{
		"projectId": "platform",
		"repoUrl":   "https://git.example.com/group/ui-gongfeng-web",
	})
	if view.Provider != "gongfeng" || view.GongfengProjectID != "group/ui-gongfeng-web" {
		t.Fatalf("Gongfeng web row shape = provider %q project %q", view.Provider, view.GongfengProjectID)
	}
	if view.Identity.Provider != domain.HostingProviderGongfeng || view.Identity.IssueSync.State != domain.CapabilityUnverified {
		t.Fatalf("Gongfeng web capability = %+v, want unverified", view.Identity)
	}
}

func TestRepositorySaveRejectsConflictingRepoURLsWithoutStoring(t *testing.T) {
	f := cvBNewHTTPFixture(t)
	before := len(f.s.Repositories())
	rec := cvBRequest(t, f, http.MethodPost, "/api/repositories", map[string]any{
		"projectId": "platform",
		"repoUrl":   "git@github.com:owner/repo.git",
		"url":       "git@github.com:owner/other.git",
	}, true)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "repoUrl 与 url") {
		t.Fatalf("conflicting URLs = %d: %s", rec.Code, rec.Body.String())
	}
	if got := len(f.s.Repositories()); got != before {
		t.Fatalf("conflicting save stored a repository: %d -> %d", before, got)
	}
}

func TestRepositoryRunContextDerivesGitHubProjectWithoutChangingTransport(t *testing.T) {
	github := repositoryRunContext(domain.Repository{
		ID: "ssh-repo", Provider: domain.RepositoryProviderSSH,
		CloneURL: "git@github.com:owner/repo.git", DefaultBranch: "main",
	})
	if github.Provider != domain.RepositoryProviderSSH || github.CloneURL != "git@github.com:owner/repo.git" {
		t.Fatalf("transport changed: %+v", github)
	}
	if github.GongfengProjectID != "github:owner/repo" {
		t.Fatalf("GitHub SSH run key = %q", github.GongfengProjectID)
	}
	for _, repository := range []domain.Repository{
		{Provider: domain.RepositoryProviderSSH, CloneURL: "git@codeup.aliyun.com:group/repo.git"},
		{Provider: domain.RepositoryProviderSSH, CloneURL: "git@gitlab.com:group/repo.git"},
	} {
		if got := repositoryRunContext(repository); got.GongfengProjectID != "" {
			t.Fatalf("%+v got a tracker key %q, want manual", repository, got.GongfengProjectID)
		}
	}
}

func TestRepositoryIdentityPreviewReadsServerCapabilityState(t *testing.T) {
	f := cvBNewHTTPFixture(t)
	preview := func(input map[string]any) domain.RepositoryIdentity {
		t.Helper()
		rec := cvBRequest(t, f, http.MethodPost, "/api/repositories/identity", input, true)
		if rec.Code != http.StatusOK {
			t.Fatalf("preview = %d: %s", rec.Code, rec.Body.String())
		}
		var identity domain.RepositoryIdentity
		if err := json.Unmarshal(rec.Body.Bytes(), &identity); err != nil {
			t.Fatalf("decode identity: %v", err)
		}
		return identity
	}

	github := preview(map[string]any{"projectId": "platform", "repoUrl": "git@github.com:owner/repo.git"})
	if github.Provider != domain.HostingProviderGitHub || github.IssueSync.State != domain.CapabilityNeedsCredentials {
		t.Fatalf("GitHub preview = %+v", github)
	}
	uppercase := preview(map[string]any{"projectId": "platform", "repoUrl": "ssh://git@GITHUB.COM:22/Owner/Repo.git"})
	if uppercase.Provider != domain.HostingProviderGitHub || uppercase.Host != "github.com" || uppercase.Path != "Owner/Repo" {
		t.Fatalf("uppercase/port preview = %+v", uppercase)
	}
	nonDefaultPort := preview(map[string]any{"projectId": "platform", "repoUrl": "ssh://git@github.com:2222/owner/repo.git"})
	if nonDefaultPort.Provider != "" || nonDefaultPort.IssueSync.State != domain.CapabilityUnsupported {
		t.Fatalf("non-default port must stay manual: %+v", nonDefaultPort)
	}
	codeup := preview(map[string]any{"projectId": "platform", "repoUrl": "https://codeup.aliyun.com/group/repo.git"})
	if codeup.Provider != domain.HostingProviderCodeup || codeup.IssueSync.State != domain.CapabilityNeedsBinding {
		t.Fatalf("Codeup preview = %+v", codeup)
	}
	lookalike := preview(map[string]any{"projectId": "platform", "repoUrl": "git@github.com.attacker.invalid:owner/repo.git"})
	if lookalike.Provider != "" {
		t.Fatalf("lookalike host auto-matched: %+v", lookalike)
	}
	conflict := preview(map[string]any{
		"projectId": "platform",
		"repoUrl":   "git@github.com:owner/repo.git",
		"cloneUrl":  "git@github.com:owner/repo.git",
		"webUrl":    "https://github.com/owner/other",
	})
	if conflict.Provider != "" || conflict.IssueSync.State != domain.CapabilityUnsupported {
		t.Fatalf("conflicting sources = %+v", conflict)
	}
}
