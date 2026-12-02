package domain

import "testing"

func TestRepositoryIdentityAddressMatrix(t *testing.T) {
	cases := []struct {
		name       string
		repository Repository
		provider   HostingProvider
		host       string
		path       string
		web        string
	}{
		{
			name:       "github ssh scp",
			repository: Repository{Provider: "ssh", CloneURL: "git@github.com:Owner/Repo.git"},
			provider:   HostingProviderGitHub, host: "github.com", path: "Owner/Repo", web: "https://github.com/Owner/Repo",
		},
		{
			name:       "github ssh mixed case host",
			repository: Repository{Provider: "ssh", CloneURL: "git@GitHub.COM:Owner/Repo.git"},
			provider:   HostingProviderGitHub, host: "github.com", path: "Owner/Repo", web: "https://github.com/Owner/Repo",
		},
		{
			name:       "github ssh explicit default port",
			repository: Repository{Provider: "ssh", CloneURL: "ssh://git@github.com:22/Owner/Repo.git"},
			provider:   HostingProviderGitHub, host: "github.com", path: "Owner/Repo", web: "https://github.com/Owner/Repo",
		},
		{
			name:       "github https mixed case trailing slash",
			repository: Repository{Provider: "https", CloneURL: "HTTPS://GITHUB.COM:443/Owner/Repo/"},
			provider:   HostingProviderGitHub, host: "github.com", path: "Owner/Repo", web: "https://github.com/Owner/Repo",
		},
		{
			name:       "github http",
			repository: Repository{Provider: "http", CloneURL: "http://github.com/Owner/Repo.git"},
			provider:   HostingProviderGitHub, host: "github.com", path: "Owner/Repo", web: "https://github.com/Owner/Repo",
		},
		{
			name:       "codeup ssh nested group",
			repository: Repository{Provider: "ssh", CloneURL: "git@codeup.aliyun.com:group/sub/repo.git"},
			provider:   HostingProviderCodeup, host: "codeup.aliyun.com", path: "group/sub/repo", web: "https://codeup.aliyun.com/group/sub/repo",
		},
		{
			name:       "codeup https",
			repository: Repository{Provider: "https", CloneURL: "https://codeup.aliyun.com/group/repo.git"},
			provider:   HostingProviderCodeup, host: "codeup.aliyun.com", path: "group/repo", web: "https://codeup.aliyun.com/group/repo",
		},
		{
			name:       "codeup ssh explicit default port",
			repository: Repository{Provider: "ssh", CloneURL: "ssh://git@codeup.aliyun.com:22/group/repo.git"},
			provider:   HostingProviderCodeup, host: "codeup.aliyun.com", path: "group/repo", web: "https://codeup.aliyun.com/group/repo",
		},
		{
			name:       "unknown aliyun subdomain",
			repository: Repository{Provider: "ssh", CloneURL: "git@evil.codeup.aliyun.com:group/repo.git"},
			provider:   "", host: "evil.codeup.aliyun.com", path: "group/repo",
		},
		{
			name:       "unknown ssh host",
			repository: Repository{Provider: "ssh", CloneURL: "git@gitlab.com:group/repo.git"},
			provider:   "", host: "gitlab.com", path: "group/repo",
		},
		{
			name:       "github lookalike suffix",
			repository: Repository{Provider: "ssh", CloneURL: "git@github.com.attacker.invalid:owner/repo.git"},
			provider:   "", host: "github.com.attacker.invalid", path: "owner/repo",
		},
		{
			name:       "github explicit non-default port is manual",
			repository: Repository{Provider: "ssh", CloneURL: "ssh://git@github.com:2222/owner/repo.git"},
			provider:   "", host: "github.com:2222", path: "owner/repo",
		},
		{
			name:       "github invalid one-segment path",
			repository: Repository{Provider: "https", CloneURL: "https://github.com/owner"},
			provider:   "",
		},
		{
			name:       "github path traversal",
			repository: Repository{Provider: "https", CloneURL: "https://github.com/owner/../repo"},
			provider:   "",
		},
		{
			name: "conflicting clone and web",
			repository: Repository{
				Provider: "ssh",
				CloneURL: "git@github.com:owner/repo.git",
				WebURL:   "https://github.com/owner/other",
			},
			provider: "",
		},
		{
			name: "conflicting legacy github and clone",
			repository: Repository{
				Provider:          "github",
				GongfengProjectID: "github:owner/repo",
				CloneURL:          "git@github.com:owner/other.git",
			},
			provider: "",
		},
		{
			name: "legacy ssh row keeps ssh clone and resolves github",
			repository: Repository{
				Provider: "ssh",
				CloneURL: "git@github.com:owner/repo.git",
				WebURL:   "https://github.com/owner/repo",
			},
			provider: HostingProviderGitHub, host: "github.com", path: "owner/repo", web: "https://github.com/owner/repo",
		},
		{
			name:       "legacy github project id without clone",
			repository: Repository{Provider: "github", GongfengProjectID: "github:owner/repo"},
			provider:   HostingProviderGitHub, host: "github.com", path: "owner/repo", web: "https://github.com/owner/repo",
		},
		{
			name:       "legacy github bare project id matches clone",
			repository: Repository{Provider: "github", GongfengProjectID: "owner/repo", CloneURL: "https://github.com/owner/repo.git"},
			provider:   HostingProviderGitHub, host: "github.com", path: "owner/repo", web: "https://github.com/owner/repo",
		},
		{
			name:       "legacy row with embedded credentials still resolves",
			repository: Repository{Provider: "github", GongfengProjectID: "owner/repo", CloneURL: "https://user:secret@github.com/owner/repo.git"},
			provider:   HostingProviderGitHub, host: "github.com", path: "owner/repo", web: "https://github.com/owner/repo",
		},
		{
			name:       "unknown generic host stays manual",
			repository: Repository{Provider: "https", CloneURL: "https://git.example.org/team/repo.git"},
			provider:   "", host: "git.example.org", path: "team/repo", web: "https://git.example.org/team/repo",
		},
		{
			name:       "empty repository",
			repository: Repository{},
			provider:   "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before := c.repository.CloneURL
			identity := ResolveRepositoryIdentity(c.repository, RepositoryIdentityOptions{})
			if identity.Provider != c.provider || identity.Host != c.host || identity.Path != c.path || identity.WebURL != c.web {
				t.Fatalf("identity = %+v, want provider=%q host=%q path=%q web=%q", identity, c.provider, c.host, c.path, c.web)
			}
			if c.repository.CloneURL != before {
				t.Fatalf("resolver changed the clone URL: %q -> %q", before, c.repository.CloneURL)
			}
		})
	}
}

// TestStoredLegacyGitHubRowsIgnoreBrowseWebURL covers rows written before the
// resolver existed: the clone URL or legacy project id is the identity, and a
// /tree/main web URL or a case-only difference must not drop them to manual.
func TestStoredLegacyGitHubRowsIgnoreBrowseWebURL(t *testing.T) {
	cases := []struct {
		name       string
		repository Repository
		path       string
	}{
		{
			name: "web tree URL does not conflict with legacy project id",
			repository: Repository{
				ID: "repo-legacy-tree", Provider: "github",
				GongfengProjectID: "github:example/repo",
				CloneURL:          "https://github.com/example/repo",
				WebURL:            "https://github.com/example/repo/tree/main",
			},
			path: "example/repo",
		},
		{
			name: "case-only legacy and clone difference resolves",
			repository: Repository{
				ID: "repo-legacy-case", Provider: "github",
				GongfengProjectID: "github:Example/Repo",
				CloneURL:          "git@github.com:example/repo.git",
				WebURL:            "https://github.com/example/repo/tree/main",
			},
			path: "Example/Repo",
		},
		{
			name: "conflicting stored web URL is ignored for identity",
			repository: Repository{
				ID: "repo-legacy-conflict", Provider: "github",
				GongfengProjectID: "github:example/repo",
				CloneURL:          "https://github.com/example/repo.git",
				WebURL:            "https://github.com/other/repo",
			},
			path: "example/repo",
		},
		{
			name: "case-only clone and web difference without legacy id",
			repository: Repository{
				ID: "repo-clone-case", Provider: "ssh",
				CloneURL: "git@github.com:Example/Repo.git",
				WebURL:   "https://github.com/example/repo/tree/main",
			},
			path: "Example/Repo",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			identity := ResolveRepositoryIdentity(c.repository, RepositoryIdentityOptions{})
			if identity.Provider != HostingProviderGitHub || identity.Path != c.path {
				t.Fatalf("identity = %+v, want github %q", identity, c.path)
			}
			if _, ok := RepositoryTrackerProject(c.repository); !ok {
				t.Fatalf("%+v must keep syncing as GitHub", c.repository)
			}
		})
	}
}

func TestGongfengRowsResolveManagedCapability(t *testing.T) {
	repository := Repository{
		ID: "repo-gongfeng", Provider: "gongfeng", GongfengProjectID: "group/repo",
		CloneURL: "https://git.example.com/group/repo.git",
		WebURL:   "https://git.example.com/group/repo",
	}
	identity := ResolveRepositoryIdentity(repository, RepositoryIdentityOptions{})
	if identity.Provider != HostingProviderGongfeng || identity.Path != "group/repo" {
		t.Fatalf("gongfeng identity = %+v", identity)
	}
	if identity.IssueSync.State != CapabilityAvailable || identity.IssueSync.Connector != "gongfeng" {
		t.Fatalf("gongfeng issues = %+v", identity.IssueSync)
	}
	if identity.PullRequests.State != CapabilityAvailable || identity.PullRequests.Connector != "gongfeng" {
		t.Fatalf("gongfeng pulls = %+v", identity.PullRequests)
	}

	conflict := Repository{
		ID: "repo-gongfeng-conflict", Provider: "gongfeng", GongfengProjectID: "group/repo",
		CloneURL: "git@codeup.aliyun.com:group/repo.git",
	}
	if identity := ResolveRepositoryIdentity(conflict, RepositoryIdentityOptions{}); identity.Provider != "" {
		t.Fatalf("gongfeng row with a Codeup clone auto-matched: %+v", identity)
	}
}

func TestRepositoryIdentityCapabilities(t *testing.T) {
	github := Repository{Provider: "ssh", CloneURL: "git@github.com:owner/repo.git"}
	for _, c := range []struct {
		name  string
		opts  RepositoryIdentityOptions
		state CapabilityState
	}{
		{"missing github api credential", RepositoryIdentityOptions{}, CapabilityNeedsCredentials},
		{"configured github api credential", RepositoryIdentityOptions{GitHubAPI: RepositoryAPIAccessConfigured}, CapabilityAvailable},
		{"insufficient github api credential", RepositoryIdentityOptions{GitHubAPI: RepositoryAPIAccessInsufficient}, CapabilityNeedsCredentials},
	} {
		t.Run(c.name, func(t *testing.T) {
			identity := ResolveRepositoryIdentity(github, c.opts)
			if identity.IssueSync.State != c.state || identity.IssueSync.Connector != "github" {
				t.Fatalf("issues = %+v, want state %q", identity.IssueSync, c.state)
			}
			if identity.PullRequests.State != c.state || identity.PullRequests.Connector != "github" {
				t.Fatalf("pulls = %+v, want state %q", identity.PullRequests, c.state)
			}
			if c.state != CapabilityAvailable && identity.IssueSync.Reason == "" {
				t.Fatal("an unavailable capability must carry a reason")
			}
		})
	}

	codeup := ResolveRepositoryIdentity(Repository{Provider: "ssh", CloneURL: "git@codeup.aliyun.com:group/repo.git"}, RepositoryIdentityOptions{GitHubAPI: RepositoryAPIAccessConfigured})
	if codeup.IssueSync.State != CapabilityNeedsBinding || codeup.IssueSync.Connector != "yunxiao" {
		t.Fatalf("codeup issues = %+v", codeup.IssueSync)
	}
	if codeup.PullRequests.State != CapabilityUnsupported {
		t.Fatalf("codeup pulls = %+v", codeup.PullRequests)
	}

	unknown := ResolveRepositoryIdentity(Repository{Provider: "ssh", CloneURL: "git@gitlab.com:group/repo.git"}, RepositoryIdentityOptions{})
	if unknown.IssueSync.State != CapabilityUnsupported || unknown.PullRequests.State != CapabilityUnsupported {
		t.Fatalf("unknown host = %+v", unknown)
	}
}

func TestRepositoryTrackerProjectUsesHostingIdentity(t *testing.T) {
	if project, ok := RepositoryTrackerProject(Repository{Provider: "ssh", CloneURL: "git@github.com:owner/repo.git"}); !ok || project != "github:owner/repo" {
		t.Fatalf("github ssh project = %q %v", project, ok)
	}
	if project, ok := RepositoryTrackerProject(Repository{Provider: "github", GongfengProjectID: "github:owner/repo"}); !ok || project != "github:owner/repo" {
		t.Fatalf("legacy github project = %q %v", project, ok)
	}
	if project, ok := RepositoryTrackerProject(Repository{Provider: "github", GongfengProjectID: "owner/repo", CloneURL: "https://user:secret@github.com/owner/repo.git"}); !ok || project != "github:owner/repo" {
		t.Fatalf("credential-bearing legacy project = %q %v", project, ok)
	}
	for _, repository := range []Repository{
		{Provider: "ssh", CloneURL: "git@codeup.aliyun.com:group/repo.git"},
		{Provider: "ssh", CloneURL: "git@gitlab.com:group/repo.git"},
		{Provider: "gongfeng", GongfengProjectID: "group/repo"},
	} {
		if project, ok := RepositoryTrackerProject(repository); ok || project != "" {
			t.Fatalf("%+v resolved to adapter project %q, want manual", repository, project)
		}
	}
}

func TestRepositoryIdentityRejectsUnknownProviderMismatch(t *testing.T) {
	for _, repository := range []Repository{
		{Provider: "github", CloneURL: "git@gitlab.com:owner/repo.git"},
		{Provider: "gongfeng", CloneURL: "git@github.com:owner/repo.git"},
		{Provider: "gongfeng", GongfengProjectID: "group/repo", CloneURL: "git@codeup.aliyun.com:group/repo.git"},
		{Provider: "ssh", GongfengProjectID: "group/repo", CloneURL: "git@github.com:owner/repo.git"},
	} {
		identity := ResolveRepositoryIdentity(repository, RepositoryIdentityOptions{})
		if identity.Provider != "" || identity.IssueSync.State != CapabilityUnsupported {
			t.Fatalf("%+v resolved to %+v, want manual conflict", repository, identity)
		}
	}
}
