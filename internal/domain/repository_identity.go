package domain

import (
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// HostingProvider is the forge that hosts a repository. It is independent of
// the Git transport: an SSH clone URL can still be a GitHub repository.
type HostingProvider string

const (
	HostingProviderGitHub   HostingProvider = "github"
	HostingProviderCodeup   HostingProvider = "codeup"
	HostingProviderGongfeng HostingProvider = "gongfeng"
)

// CapabilityState is the server's structured answer for one tracker feature.
type CapabilityState string

const (
	CapabilityAvailable        CapabilityState = "available"
	CapabilityNeedsCredentials CapabilityState = "needs_credentials"
	CapabilityNeedsBinding     CapabilityState = "needs_binding"
	CapabilityUnverified       CapabilityState = "unverified"
	CapabilityUnsupported      CapabilityState = "unsupported"
)

// RepositoryCapability names a tracker feature, its state, and the reason a
// state is not available. Connector is the adapter that owns the feature.
type RepositoryCapability struct {
	State     CapabilityState `json:"state"`
	Connector string          `json:"connector,omitempty"`
	Reason    string          `json:"reason,omitempty"`
}

// RepositoryIdentity is computed from a stored repository; it is never a
// replacement for the Git transport fields. GitHub API credentials are kept
// separate from SSH keys.
type RepositoryIdentity struct {
	Provider     HostingProvider      `json:"provider,omitempty"`
	Host         string               `json:"host,omitempty"`
	Path         string               `json:"path,omitempty"`
	WebURL       string               `json:"webUrl,omitempty"`
	IssueSync    RepositoryCapability `json:"issueSync"`
	PullRequests RepositoryCapability `json:"pullRequests"`
}

// RepositoryAPIAccess is the locally known state of the GitHub API credential.
// The resolver never probes the network: the save path records the result of
// one bounded request on the repository row, and reads stay local.
type RepositoryAPIAccess string

const (
	RepositoryAPIAccessMissing      RepositoryAPIAccess = ""
	RepositoryAPIAccessConfigured   RepositoryAPIAccess = "configured"
	RepositoryAPIAccessInsufficient RepositoryAPIAccess = "insufficient"
	RepositoryAPIAccessUnverified   RepositoryAPIAccess = "unverified"
)

type RepositoryIdentityOptions struct {
	GitHubAPI RepositoryAPIAccess
}

// RepositoryView is the repository API shape: the public repository plus the
// computed hosting identity. Identity is not part of the stored payload.
type RepositoryView struct {
	Repository
	Identity RepositoryIdentity `json:"identity"`
}

// RepositoryCapabilitySummary is the compact per-repository tracker state
// bootstrap returns. Host, path and web URL stay behind
// GET /api/repositories/{id}?includeIdentity=1.
type RepositoryCapabilitySummary struct {
	Provider HostingProvider `json:"provider,omitempty"`
	State    CapabilityState `json:"state"`
	Reason   string          `json:"reason,omitempty"`
	// PullState and PullReason are present only when the pull-request state
	// differs from the issue state (for example Codeup). Keeping them out of
	// the common case keeps the bootstrap payload compact.
	PullState  CapabilityState `json:"pullState,omitempty"`
	PullReason string          `json:"pullReason,omitempty"`
}

// RepositorySummaryView is the bootstrap shape: the public repository plus one
// compact tracker capability, without the full hosting identity.
type RepositorySummaryView struct {
	Repository
	Capability RepositoryCapabilitySummary `json:"capability"`
}

// Summary keeps the tracker state the drawer needs on first paint and drops
// the hosting detail that only the single-repository read pays for.
func (i RepositoryIdentity) Summary() RepositoryCapabilitySummary {
	summary := RepositoryCapabilitySummary{Provider: i.Provider, State: i.IssueSync.State, Reason: i.IssueSync.Reason}
	if i.PullRequests.State != i.IssueSync.State || i.PullRequests.Reason != i.IssueSync.Reason {
		summary.PullState = i.PullRequests.State
		summary.PullReason = i.PullRequests.Reason
	}
	return summary
}

// PublicRepositoryView strips credentials and attaches the hosting identity.
// The stored capability probe runs on the live row, before PublicRepository
// clears the internal field.
func PublicRepositoryView(r Repository, opts RepositoryIdentityOptions) RepositoryView {
	identity := ResolveRepositoryIdentity(r, opts)
	return RepositoryView{Repository: PublicRepository(r), Identity: identity}
}

// PublicRepositorySummaries attaches only the compact capability state.
func PublicRepositorySummaries(items []Repository, opts func(Repository) RepositoryIdentityOptions) []RepositorySummaryView {
	out := make([]RepositorySummaryView, len(items))
	for i, r := range items {
		out[i] = RepositorySummaryView{
			Repository: PublicRepository(r),
			Capability: ResolveRepositoryIdentity(r, opts(r)).Summary(),
		}
	}
	return out
}

var repositoryPathSegment = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

type repositoryReference struct {
	host   string
	path   string
	scheme string
}

func (r repositoryReference) provider() HostingProvider {
	switch r.host {
	case "github.com":
		return HostingProviderGitHub
	case "codeup.aliyun.com":
		return HostingProviderCodeup
	}
	if IsGongfengHost(r.host) {
		return HostingProviderGongfeng
	}
	return ""
}

// ResolveRepositoryIdentity derives hosting identity and tracker capabilities
// from the stored repository fields. It is a pure local function: no network
// probe, no stored rewrite. Old rows are resolved on every read.
//
// The web URL is browse metadata, not identity: a stored row always has a
// clone URL or a legacy project id, and those decide the repository. Only an
// unsaved reference (empty ID) compares web against clone, so a pasted
// conflicting pair still fails loudly.
func ResolveRepositoryIdentity(r Repository, opts RepositoryIdentityOptions) RepositoryIdentity {
	var references []repositoryReference
	declared := strings.ToLower(strings.TrimSpace(r.Provider))
	legacy := strings.TrimSpace(r.GongfengProjectID)
	legacyGitHub := false
	legacyOther := false
	gongfengPath := ""
	if legacy != "" {
		if strings.HasPrefix(strings.ToLower(legacy), "github:") {
			ref, ok := parseRepositoryReference(legacy)
			if !ok {
				return repositoryIdentityFailure("仓库标识无法识别")
			}
			references = append(references, ref)
			legacyGitHub = true
		} else if declared == "github" {
			// Rows saved before the github: prefix stored the bare owner/repo.
			if path, ok := normalizeRepositoryPath(legacy); ok && !strings.Contains(legacy, "://") {
				references = append(references, repositoryReference{host: "github.com", path: path, scheme: "https"})
				legacyGitHub = true
			} else {
				legacyOther = true
			}
		} else if declared == "gongfeng" {
			if path, ok := gongfengIdentityPath(legacy); ok {
				gongfengPath = path
			} else {
				legacyOther = true
			}
		} else {
			legacyOther = true
		}
	}
	if clone := strings.TrimSpace(r.CloneURL); clone != "" {
		ref, ok := parseRepositoryReference(StripURLCredentials(clone))
		if !ok {
			return repositoryIdentityFailure("仓库克隆地址无法识别")
		}
		references = append(references, ref)
	}
	if web := strings.TrimSpace(r.WebURL); web != "" && (r.ID == "" || len(references) == 0) {
		if ref, ok := parseRepositoryReference(StripURLCredentials(web)); ok {
			references = append(references, ref)
		}
	}
	if declared == "gongfeng" && gongfengPath != "" {
		// The legacy project id is what the Gongfeng connector syncs. A
		// clone or web URL on a different managed forge is a real conflict.
		if len(references) > 0 {
			switch references[0].provider() {
			case HostingProviderGitHub, HostingProviderCodeup:
				return repositoryIdentityFailure("仓库标识为工蜂，但仓库地址属于其他托管平台")
			}
		}
		return gongfengIdentity(gongfengPath, opts)
	}
	if len(references) == 0 {
		return repositoryIdentityFailure("缺少可识别的仓库地址")
	}
	primary := references[0]
	for _, ref := range references[1:] {
		if !sameRepositoryReference(primary, ref) {
			return repositoryIdentityFailure("仓库地址与仓库标识不一致，请手动确认托管平台")
		}
	}

	provider := primary.provider()
	switch declared {
	case "github":
		if provider != HostingProviderGitHub {
			return repositoryIdentityFailure("仓库标识为 GitHub，但仓库地址不是 github.com")
		}
	case "gongfeng":
		if provider != HostingProviderGongfeng {
			return repositoryIdentityFailure("仓库标识为工蜂，但仓库地址属于其他托管平台")
		}
	}
	if legacyOther && provider != "" {
		return repositoryIdentityFailure("仓库标识与仓库地址属于不同托管平台")
	}
	if legacyGitHub && provider != HostingProviderGitHub {
		return repositoryIdentityFailure("仓库标识与仓库地址属于不同托管平台")
	}

	parts := strings.Split(primary.path, "/")
	switch provider {
	case HostingProviderGitHub:
		if len(parts) != 2 {
			return repositoryIdentityFailure("GitHub 仓库路径必须是 owner/repo")
		}
	case HostingProviderCodeup:
		if len(parts) < 2 {
			return repositoryIdentityFailure("Codeup 仓库路径至少需要组织与仓库名")
		}
	}

	identity := RepositoryIdentity{Provider: provider, Host: primary.host, Path: primary.path}
	switch provider {
	case HostingProviderGitHub:
		identity.WebURL = "https://github.com/" + primary.path
	case HostingProviderCodeup:
		identity.WebURL = "https://codeup.aliyun.com/" + primary.path
	case HostingProviderGongfeng:
		identity.WebURL = "https://" + primary.host + "/" + primary.path
	default:
		if primary.scheme == "http" || primary.scheme == "https" {
			identity.WebURL = primary.scheme + "://" + primary.host + "/" + primary.path
		}
	}
	identity.IssueSync, identity.PullRequests = repositoryCapabilities(provider, identityAPIOptions(r, opts), repositoryGongfengBound(r))
	return identity
}

// gongfengIdentityPath accepts a legacy Gongfeng project id, which may be a
// group/repository path or an older single-segment id.
func gongfengIdentityPath(raw string) (string, bool) {
	if path := normalizeGongfengProjectPath(raw); path != "" {
		return path, true
	}
	if path := strings.TrimSpace(raw); IsSafeGongfengProjectID(path) && !strings.Contains(path, "..") {
		return path, true
	}
	return "", false
}

func gongfengIdentity(path string, opts RepositoryIdentityOptions) RepositoryIdentity {
	host := GongfengRepositoryHost()
	identity := RepositoryIdentity{
		Provider: HostingProviderGongfeng,
		Host:     host,
		Path:     path,
		WebURL:   "https://" + host + "/" + path,
	}
	identity.IssueSync, identity.PullRequests = repositoryCapabilities(HostingProviderGongfeng, opts, true)
	return identity
}

// sameRepositoryReference compares two URLs for the same repository. GitHub
// owner and repository names are case-insensitive; other forges keep the
// stored spelling.
func sameRepositoryReference(a, b repositoryReference) bool {
	if a.host != b.host {
		return false
	}
	if a.host == "github.com" {
		return strings.EqualFold(a.path, b.path)
	}
	return a.path == b.path
}

// identityAPIOptions combines the project owner's credential presence with the
// permission result recorded when the repository was saved.
func identityAPIOptions(r Repository, opts RepositoryIdentityOptions) RepositoryIdentityOptions {
	if opts.GitHubAPI != RepositoryAPIAccessConfigured {
		return opts
	}
	switch r.GitHubAPIAccess {
	case RepositoryAPIAccessConfigured, RepositoryAPIAccessInsufficient, RepositoryAPIAccessUnverified:
		opts.GitHubAPI = r.GitHubAPIAccess
	default:
		// The owner has a credential, but this row predates the save-time
		// permission probe or was saved before the credential existed.
		// Credential presence is not read permission: report unverified until
		// a probe says otherwise.
		opts.GitHubAPI = RepositoryAPIAccessUnverified
	}
	return opts
}

// RepositoryTrackerProject returns the adapter project key ("github:owner/repo")
// for repositories whose hosting identity is GitHub. Every other host stays
// manual and returns false.
func RepositoryTrackerProject(r Repository) (string, bool) {
	identity := ResolveRepositoryIdentity(r, RepositoryIdentityOptions{})
	if identity.Provider != HostingProviderGitHub || identity.Path == "" {
		return "", false
	}
	return "github:" + identity.Path, true
}

func repositoryIdentityFailure(reason string) RepositoryIdentity {
	capability := RepositoryCapability{State: CapabilityUnsupported, Reason: reason}
	return RepositoryIdentity{IssueSync: capability, PullRequests: capability}
}

// repositoryGongfengBound reports whether the stored row is in the shape the
// Gongfeng connector selects: provider=gongfeng with a project id. Hosting
// identity alone does not make a row syncable.
func repositoryGongfengBound(r Repository) bool {
	return strings.EqualFold(strings.TrimSpace(r.Provider), "gongfeng") && strings.TrimSpace(r.GongfengProjectID) != ""
}

func repositoryCapabilities(provider HostingProvider, opts RepositoryIdentityOptions, gongfengBound bool) (RepositoryCapability, RepositoryCapability) {
	switch provider {
	case HostingProviderGitHub:
		state, reason := githubAPICapability(opts.GitHubAPI)
		return RepositoryCapability{State: state, Connector: "github", Reason: reason},
			RepositoryCapability{State: state, Connector: "github", Reason: reason}
	case HostingProviderGongfeng:
		if !gongfengBound {
			capability := RepositoryCapability{State: CapabilityNeedsBinding, Connector: "gongfeng", Reason: "工蜂连接器只同步 provider=gongfeng 且带工蜂项目标识的仓库；请粘贴工蜂仓库网页地址后保存"}
			return capability, capability
		}
		capability := RepositoryCapability{State: CapabilityUnverified, Connector: "gongfeng", Reason: "工单与 PR 沿用现有工蜂连接器；平台按仓库标识同步，保存时未校验该仓库的同步权限"}
		return capability, capability
	case HostingProviderCodeup:
		return RepositoryCapability{
				State:     CapabilityNeedsBinding,
				Connector: "yunxiao",
				Reason:    "仓库属于阿里云 Codeup；仓库地址不能确定云效组织或空间，请绑定后再同步，平台不会自动同步",
			},
			RepositoryCapability{
				State:  CapabilityUnsupported,
				Reason: "Codeup MR 需要人工创建与合并，平台暂不调用 Codeup MR API",
			}
	default:
		reason := "未识别托管平台；工单与 PR 需沿用现有连接器或手动处理"
		return RepositoryCapability{State: CapabilityUnsupported, Reason: reason},
			RepositoryCapability{State: CapabilityUnsupported, Reason: reason}
	}
}

func githubAPICapability(access RepositoryAPIAccess) (CapabilityState, string) {
	switch access {
	case RepositoryAPIAccessConfigured:
		return CapabilityAvailable, ""
	case RepositoryAPIAccessInsufficient:
		return CapabilityNeedsCredentials, "GitHub 访问令牌没有读取该仓库的权限"
	case RepositoryAPIAccessUnverified:
		return CapabilityUnverified, "凭据已配置，但尚未完成 GitHub 权限校验；保存仓库或同步时会再次校验"
	default:
		return CapabilityNeedsCredentials, "项目 Owner 未配置 GitHub 访问令牌；SSH 密钥不能代替 GitHub API 凭据"
	}
}

func parseRepositoryReference(raw string) (repositoryReference, bool) {
	s := strings.TrimSpace(raw)
	s = strings.Trim(s, "\"'")
	s = strings.TrimPrefix(s, "git clone ")
	s = strings.TrimSpace(s)
	if s == "" {
		return repositoryReference{}, false
	}
	if strings.HasPrefix(strings.ToLower(s), "github:") {
		return parseHTTPRepositoryReference("https://github.com/" + s[len("github:"):])
	}
	lower := strings.ToLower(s)
	switch {
	case strings.Contains(lower, "://"):
		switch {
		case strings.HasPrefix(lower, "http://"), strings.HasPrefix(lower, "https://"):
			return parseHTTPRepositoryReference(s)
		case strings.HasPrefix(lower, "ssh://"), strings.HasPrefix(lower, "git+ssh://"), strings.HasPrefix(lower, "ssh+git://"):
			return parseSSHRepositoryReference(s)
		}
		return repositoryReference{}, false
	case strings.Contains(s, "@"):
		return parseSCPRepositoryReference(s)
	case strings.Contains(s, "/"):
		return parseBareRepositoryReference(s)
	}
	return repositoryReference{}, false
}

func parseHTTPRepositoryReference(raw string) (repositoryReference, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.RawPath != "" {
		return repositoryReference{}, false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return repositoryReference{}, false
	}
	if strings.Contains(u.EscapedPath(), "%") {
		return repositoryReference{}, false
	}
	host, ok := normalizeRepositoryHost(u.Hostname(), u.Port(), scheme)
	if !ok {
		return repositoryReference{}, false
	}
	path, ok := normalizeRepositoryPath(u.Path)
	if !ok {
		return repositoryReference{}, false
	}
	return repositoryReference{host: host, path: path, scheme: scheme}, true
}

func parseSSHRepositoryReference(raw string) (repositoryReference, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.User == nil || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
		return repositoryReference{}, false
	}
	if _, hasPassword := u.User.Password(); hasPassword {
		return repositoryReference{}, false
	}
	scheme := strings.ToLower(u.Scheme)
	host, ok := normalizeRepositoryHost(u.Hostname(), u.Port(), scheme)
	if !ok {
		return repositoryReference{}, false
	}
	path, ok := normalizeRepositoryPath(u.Path)
	if !ok {
		return repositoryReference{}, false
	}
	return repositoryReference{host: host, path: path, scheme: scheme}, true
}

func parseSCPRepositoryReference(raw string) (repositoryReference, bool) {
	at := strings.LastIndex(raw, "@")
	if at <= 0 || at == len(raw)-1 {
		return repositoryReference{}, false
	}
	user, rest := raw[:at], raw[at+1:]
	if user == "" || strings.ContainsAny(user, "/:") {
		return repositoryReference{}, false
	}
	colon := strings.Index(rest, ":")
	if colon <= 0 || colon == len(rest)-1 || strings.Contains(rest[:colon], ":") {
		return repositoryReference{}, false
	}
	host, ok := normalizeRepositoryHost(rest[:colon], "", "ssh")
	if !ok {
		return repositoryReference{}, false
	}
	path, ok := normalizeRepositoryPath(rest[colon+1:])
	if !ok {
		return repositoryReference{}, false
	}
	return repositoryReference{host: host, path: path, scheme: "ssh"}, true
}

func parseBareRepositoryReference(raw string) (repositoryReference, bool) {
	hostPart, pathPart, ok := strings.Cut(raw, "/")
	if !ok || hostPart == "" || pathPart == "" || !strings.Contains(hostPart, ".") {
		return repositoryReference{}, false
	}
	host, ok := normalizeRepositoryHost(hostPart, "", "https")
	if !ok {
		return repositoryReference{}, false
	}
	path, ok := normalizeRepositoryPath(pathPart)
	if !ok {
		return repositoryReference{}, false
	}
	return repositoryReference{host: host, path: path, scheme: "https"}, true
}

func normalizeRepositoryHost(host, port, scheme string) (string, bool) {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if !validHTTPSHostName(host) {
		return "", false
	}
	if port == "" {
		return host, true
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != port {
		return "", false
	}
	if n == defaultRepositoryPort(scheme) {
		return host, true
	}
	return net.JoinHostPort(host, strconv.Itoa(n)), true
}

func defaultRepositoryPort(scheme string) int {
	switch scheme {
	case "http":
		return 80
	case "ssh", "git+ssh", "ssh+git":
		return 22
	default:
		return 443
	}
}

func normalizeRepositoryPath(raw string) (string, bool) {
	p := strings.Trim(strings.TrimSpace(raw), "/")
	if p == "" || strings.ContainsAny(p, "\\?#") {
		return "", false
	}
	if strings.HasSuffix(strings.ToLower(p), ".git") {
		p = p[:len(p)-4]
	}
	if p == "" {
		return "", false
	}
	parts := strings.Split(p, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || !repositoryPathSegment.MatchString(part) {
			return "", false
		}
	}
	return strings.Join(parts, "/"), true
}
