package httpapi

import (
	"net/http"
	"strings"

	"agentflow/internal/domain"
	"agentflow/internal/repo"

	"github.com/gin-gonic/gin"
)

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

func publicRepositoryViewsWithOwners(store *repo.Store, items []domain.Repository, ownerID func(string) int64) []domain.RepositoryView {
	credentials := make(map[int64]domain.RepositoryIdentityOptions)
	return domain.PublicRepositoryViews(items, func(r domain.Repository) domain.RepositoryIdentityOptions {
		owner := ownerID(strings.TrimSpace(r.ProjectID))
		if owner <= 0 {
			return domain.RepositoryIdentityOptions{}
		}
		if options, ok := credentials[owner]; ok {
			return options
		}
		options := domain.RepositoryIdentityOptions{}
		if items, err := store.GitHTTPCredentials(owner); err == nil {
			for _, credential := range items {
				if credential.Host == "github.com" {
					options.GitHubAPI = domain.RepositoryAPIAccessConfigured
					break
				}
			}
		}
		credentials[owner] = options
		return options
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
