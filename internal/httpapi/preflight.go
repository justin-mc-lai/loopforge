package httpapi

import (
	"net/http"
	"strings"

	"agentflow/internal/domain"
	"agentflow/internal/runtime"

	"github.com/gin-gonic/gin"
)

// preflightHandlers owns the host-capability preflight endpoint. It reads
// issue/repository/runner facts from the store, fills the evaluator input and
// returns the same ten items the MCP tool returns. It never executes a run.
type preflightHandlers struct {
	*deps
}

func registerPreflightRoutes(g *gin.Engine, h *preflightHandlers) {
	g.GET("/api/preflight", h.check)
}

// check evaluates the ten host-capability checks for an issue and repository.
// Spec binding (PR09) and pinned runtime facts (PR11) are not available on
// this branch; their inputs stay at the unknown default so the evaluator
// reports unverified instead of guessing.
func (h *preflightHandlers) check(c *gin.Context) {
	issueID := strings.TrimSpace(c.Query("issueId"))
	repositoryID := strings.TrimSpace(c.Query("repositoryId"))
	if issueID == "" && repositoryID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "issueId or repositoryId is required"})
		return
	}

	var issue domain.Issue
	if issueID != "" {
		found, ok := h.repo.Issue(issueID)
		if !ok {
			c.JSON(http.StatusNotFound, gin.H{"error": "issue not found"})
			return
		}
		issue = found
	}

	if repositoryID == "" {
		if ids := issue.EffectiveRepositoryIDs(); len(ids) > 0 {
			repositoryID = ids[0]
		}
	}
	if repositoryID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "repositoryId is required when the issue has no repository"})
		return
	}

	repository, ok := h.repo.Repository(repositoryID)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "repository not found"})
		return
	}

	projectID := strings.TrimSpace(issue.ProjectID)
	if projectID == "" {
		projectID = strings.TrimSpace(repository.ProjectID)
	}
	if projectID != "" && !h.requireProjectReader(c, projectID) {
		return
	}

	identity := domain.ResolveRepositoryIdentity(repository, domain.RepositoryIdentityOptions{})
	var runtimes []domain.RunnerRuntime
	for _, runner := range h.repo.Runners() {
		runtimes = append(runtimes, runner.Runtimes...)
	}

	input := runtime.Input{
		RunnerRuntimes:     runtimes,
		RepositoryIdentity: identity,
		// HostRequirements come from a capability package. This endpoint has
		// no package selector yet, so requirements stay unknown (empty).
		HostRequirements: nil,
		// PR09/PR11 facts are not on this branch; leave them at their zero
		// values so openspec and every pinned-runtime check stay unverified.
		SpecBindingConfirmed:   false,
		SpecBindingInvalidated: false,
		SpecBindingHash:        "",
		PinnedRuntime:          nil,
		// These facts need dedicated sources not wired yet; false means the
		// evaluator reports the honest blocked/unverified state.
		ReviewerDistinct:      false,
		CredentialsConfigured: false,
		BudgetAvailable:       false,
	}

	items := runtime.Evaluate(c.Request.Context(), input)
	c.JSON(http.StatusOK, gin.H{
		"issueId":      issueID,
		"repositoryId": repositoryID,
		"items":        items,
	})
}
