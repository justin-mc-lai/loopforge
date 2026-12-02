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
