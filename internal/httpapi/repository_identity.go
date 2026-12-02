package httpapi

import (
	"context"
	"io"
	"net/http"
	"strings"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/repo"

	"github.com/gin-gonic/gin"
)

// gitHubAccessProbeTimeout bounds the single permission request made when a
// repository is saved. Reads never probe.
var gitHubAccessProbeTimeout = 2 * time.Second

// probeGitHubRepositoryAccess asks GitHub whether one token can read one
// repository. It is one GET with no retry: 401/403/404 mean the credential is
// insufficient, and a network failure, timeout, or unexpected status leaves
// the result unverified.
func probeGitHubRepositoryAccess(ctx context.Context, client *http.Client, path, token string) domain.RepositoryAPIAccess {
	if client == nil || strings.TrimSpace(path) == "" || strings.TrimSpace(token) == "" {
		return domain.RepositoryAPIAccessUnverified
	}
	ctx, cancel := context.WithTimeout(ctx, gitHubAccessProbeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/"+path, nil)
	if err != nil {
		return domain.RepositoryAPIAccessUnverified
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	res, err := client.Do(req)
	if err != nil {
		return domain.RepositoryAPIAccessUnverified
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4<<10))
	switch {
	case res.StatusCode >= 200 && res.StatusCode < 300:
		return domain.RepositoryAPIAccessConfigured
	case res.StatusCode == http.StatusUnauthorized, res.StatusCode == http.StatusForbidden, res.StatusCode == http.StatusNotFound:
		return domain.RepositoryAPIAccessInsufficient
	default:
		return domain.RepositoryAPIAccessUnverified
	}
}

// probeRepositoryGitHubAccess loads the project owner's github.com credential
// and records whether it can read the repository. It runs only on save.
func (h *catalogHandlers) probeRepositoryGitHubAccess(ctx context.Context, project domain.Project, identity domain.RepositoryIdentity) domain.RepositoryAPIAccess {
	if identity.Provider != domain.HostingProviderGitHub || identity.Path == "" || project.OwnerID <= 0 {
		return domain.RepositoryAPIAccessMissing
	}
	credential, ok := h.repo.GitHTTPCredentialForHost(ctx, project.OwnerID, "github.com")
	if !ok || strings.TrimSpace(credential.Token) == "" {
		return domain.RepositoryAPIAccessMissing
	}
	return probeGitHubRepositoryAccess(ctx, gitHTTPVerifyClient(h.repo.PlatformGitHTTPSAddresses), identity.Path, credential.Token)
}

// repositoryIdentityOptions reads the project owner's GitHub API credential
// metadata. It is a local store read: the resolver never probes GitHub on a
// page render.
func repositoryIdentityOptions(store *repo.Store, projectID string) domain.RepositoryIdentityOptions {
	if store == nil {
		return domain.RepositoryIdentityOptions{}
	}
	project, ok := store.Project(strings.TrimSpace(projectID))
	if !ok || project.OwnerID <= 0 {
		return domain.RepositoryIdentityOptions{}
	}
	credentials, err := store.GitHTTPCredentials(project.OwnerID)
	if err != nil {
		return domain.RepositoryIdentityOptions{}
	}
	for _, credential := range credentials {
		if credential.Host == "github.com" {
			return domain.RepositoryIdentityOptions{GitHubAPI: domain.RepositoryAPIAccessConfigured}
		}
	}
	return domain.RepositoryIdentityOptions{}
}

func publicRepositoryView(store *repo.Store, r domain.Repository) domain.RepositoryView {
	return domain.PublicRepositoryView(r, repositoryIdentityOptions(store, r.ProjectID))
}

func queryFlag(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes":
		return true
	}
	return false
}

// publicRepositorySummaries attaches only the compact tracker state. The
// owner credential presence comes from one query for all users, and the full
// identity stays on the single-repository read.
func publicRepositorySummaries(items []domain.Repository, owners map[string]int64, githubOwners map[int64]bool) []domain.RepositorySummaryView {
	return domain.PublicRepositorySummaries(items, func(r domain.Repository) domain.RepositoryIdentityOptions {
		if githubOwners[owners[strings.TrimSpace(r.ProjectID)]] {
			return domain.RepositoryIdentityOptions{GitHubAPI: domain.RepositoryAPIAccessConfigured}
		}
		return domain.RepositoryIdentityOptions{}
	})
}

// repositoryIdentity previews the hosting identity for a pasted reference
// without saving it. The UI renders this response instead of inspecting the
// URL itself.
func (h *catalogHandlers) repositoryIdentity(c *gin.Context) {
	var body struct {
		ProjectID         string `json:"projectId"`
		RepoURL           string `json:"repoUrl"`
		URL               string `json:"url"`
		Provider          string `json:"provider"`
		CloneURL          string `json:"cloneUrl"`
		WebURL            string `json:"webUrl"`
		GongfengProjectID string `json:"gongfengProjectId"`
	}
	if !decode(c, &body) {
		return
	}
	projectID := strings.TrimSpace(body.ProjectID)
	if projectID != "" && !h.requireProjectReader(c, projectID) {
		return
	}
	reference := strings.TrimSpace(body.RepoURL)
	if reference == "" {
		reference = strings.TrimSpace(body.URL)
	}
	repository := domain.Repository{
		ProjectID:         projectID,
		Provider:          strings.TrimSpace(body.Provider),
		CloneURL:          strings.TrimSpace(body.CloneURL),
		WebURL:            strings.TrimSpace(body.WebURL),
		GongfengProjectID: strings.TrimSpace(body.GongfengProjectID),
	}
	if repository.CloneURL == "" {
		repository.CloneURL = reference
	}
	identity := domain.ResolveRepositoryIdentity(repository, repositoryIdentityOptions(h.repo, projectID))
	c.JSON(http.StatusOK, identity)
}
