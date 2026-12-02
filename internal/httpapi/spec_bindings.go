package httpapi

import (
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/repo"
	"agentflow/internal/runtime"

	"github.com/gin-gonic/gin"
)

// issue spec-binding sub-resource. The issue payload owns the binding state;
// this handler only inspects the OpenSpec CLI boundary and patches the issue.

func (h issuesHandlers) specBinding(c *gin.Context, issue domain.Issue) {
	switch c.Request.Method {
	case http.MethodGet:
		h.getSpecBinding(c, issue)
	case http.MethodPost:
		h.bindSpecBinding(c, issue)
	case http.MethodDelete:
		h.unbindSpecBinding(c, issue)
	default:
		http.NotFound(c.Writer, c.Request)
	}
}

func (h issuesHandlers) getSpecBinding(c *gin.Context, issue domain.Issue) {
	if issue.SpecBinding == nil {
		c.JSON(http.StatusOK, map[string]any{"binding": nil, "inspection": nil})
		return
	}
	repository, err := h.specBindingRepository(issue, issue.SpecBinding.RepositoryID)
	if err != nil {
		respond(c, err)
		return
	}
	snapshot, err := h.inspectSpecBinding(c, repository, issue.SpecBinding.ChangeName)
	// Invalidation follows inspection, even when validation produced findings:
	// a changed file set must not keep a stale confirmation.
	updatedBinding := issue.SpecBinding
	if snapshot.ChangeHash != "" {
		updatedBinding = h.persistSpecInvalidation(issue, snapshot.ChangeHash)
	}
	if err != nil {
		writeSpecBindingError(c, err)
		return
	}
	c.JSON(http.StatusOK, map[string]any{"binding": updatedBinding, "inspection": snapshot})
}

func (h issuesHandlers) bindSpecBinding(c *gin.Context, issue domain.Issue) {
	var request struct {
		ChangeName   string `json:"changeName"`
		RepositoryID string `json:"repositoryId"`
	}
	if !decode(c, &request) {
		return
	}
	repository, err := h.specBindingRepository(issue, request.RepositoryID)
	if err != nil {
		respond(c, err)
		return
	}
	snapshot, err := h.inspectSpecBinding(c, repository, request.ChangeName)
	if err != nil {
		writeSpecBindingError(c, err)
		return
	}
	binding := &domain.SpecBinding{
		Provider:     "openspec",
		RepositoryID: repository.ID,
		ChangeName:   snapshot.ChangeName,
		ChangePath:   snapshot.ChangePath,
		BaseCommit:   snapshot.BaseCommit,
		FileHashes:   snapshot.FileHashes,
		ChangeHash:   snapshot.ChangeHash,
	}
	updated, err := h.repo.PatchIssue(issue.ID, func(current *domain.Issue) error {
		current.SpecBinding = binding
		return nil
	})
	if err != nil {
		respond(c, err)
		return
	}
	c.JSON(http.StatusOK, map[string]any{"binding": updated.SpecBinding, "inspection": snapshot})
}

func (h issuesHandlers) confirmSpecBinding(c *gin.Context, issue domain.Issue) {
	if issue.SpecBinding == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "尚未绑定 OpenSpec change"})
		return
	}
	user, ok := h.requestUser(c.Request, true)
	if !ok || user == nil || user.ID == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "需要登录用户才能确认绑定"})
		return
	}
	repository, err := h.specBindingRepository(issue, issue.SpecBinding.RepositoryID)
	if err != nil {
		respond(c, err)
		return
	}
	snapshot, err := h.inspectSpecBinding(c, repository, issue.SpecBinding.ChangeName)
	if err != nil {
		writeSpecBindingError(c, err)
		return
	}
	confirmedAt := time.Now().UTC()
	updated, err := h.repo.PatchIssue(issue.ID, func(current *domain.Issue) error {
		if current.SpecBinding == nil {
			current.SpecBinding = &domain.SpecBinding{Provider: "openspec", RepositoryID: repository.ID, ChangeName: snapshot.ChangeName}
		}
		binding := current.SpecBinding
		binding.ChangeName = snapshot.ChangeName
		binding.ChangePath = snapshot.ChangePath
		binding.BaseCommit = snapshot.BaseCommit
		binding.FileHashes = snapshot.FileHashes
		binding.ChangeHash = snapshot.ChangeHash
		binding.ConfirmedBy = user.ID
		binding.ConfirmedAt = &confirmedAt
		binding.InvalidatedAt = nil
		binding.InvalidReason = ""
		return nil
	})
	if err != nil {
		respond(c, err)
		return
	}
	c.JSON(http.StatusOK, map[string]any{"binding": updated.SpecBinding, "inspection": snapshot})
}

func (h issuesHandlers) unbindSpecBinding(c *gin.Context, issue domain.Issue) {
	updated, err := h.repo.PatchIssue(issue.ID, func(current *domain.Issue) error {
		current.SpecBinding = nil
		return nil
	})
	if err != nil {
		respond(c, err)
		return
	}
	c.JSON(http.StatusOK, map[string]any{"binding": updated.SpecBinding, "inspection": nil})
}

// specBindingRepository resolves a repository that belongs to the issue and
// has a local checkout for the CLI to inspect.
func (h issuesHandlers) specBindingRepository(issue domain.Issue, repositoryID string) (domain.Repository, error) {
	id := strings.TrimSpace(repositoryID)
	if id == "" && issue.SpecBinding != nil {
		id = strings.TrimSpace(issue.SpecBinding.RepositoryID)
	}
	if id == "" {
		if ids := issue.EffectiveRepositoryIDs(); len(ids) > 0 {
			id = ids[0]
		}
	}
	if id == "" {
		if project, ok := h.repo.Project(issue.ProjectID); ok {
			id = strings.TrimSpace(project.DefaultRepositoryID)
		}
	}
	if id == "" {
		return domain.Repository{}, HTTPError{Status: http.StatusBadRequest, Message: "请先为需求绑定代码仓库"}
	}
	repository, ok := h.repo.Repository(id)
	if !ok || repository.ProjectID != issue.ProjectID {
		return domain.Repository{}, HTTPError{Status: http.StatusBadRequest, Message: "代码仓库不属于该需求所在项目"}
	}
	localPath := strings.TrimSpace(repository.LocalPath)
	if localPath == "" {
		return domain.Repository{}, HTTPError{Status: http.StatusBadRequest, Message: "仓库没有本地路径，无法检查 OpenSpec change"}
	}
	if info, err := os.Stat(localPath); err != nil || !info.IsDir() {
		return domain.Repository{}, HTTPError{Status: http.StatusBadRequest, Message: "仓库本地路径不可访问，无法检查 OpenSpec change"}
	}
	return repository, nil
}

func (h issuesHandlers) inspectSpecBinding(c *gin.Context, repository domain.Repository, changeName string) (runtime.BindingSnapshot, error) {
	return runtime.InspectChange(c.Request.Context(), repository.LocalPath, changeName)
}

// persistSpecInvalidation marks a confirmed binding stale once its files
// differ from the confirmation hash. Recalling this on every inspection makes
// the payload the single owner of invalidation state.
func (h issuesHandlers) persistSpecInvalidation(issue domain.Issue, currentHash string) *domain.SpecBinding {
	updated, err := h.repo.PatchIssue(issue.ID, func(current *domain.Issue) error {
		binding := current.SpecBinding
		if binding == nil || binding.Invalidated() || binding.ChangeHash == "" || binding.ChangeHash == currentHash {
			return nil
		}
		now := time.Now().UTC()
		binding.InvalidatedAt = &now
		binding.InvalidReason = domain.InvalidReasonSpecChanged
		return nil
	})
	if err != nil || updated.SpecBinding == nil {
		return issue.SpecBinding
	}
	return updated.SpecBinding
}

func writeSpecBindingError(c *gin.Context, err error) {
	var validateErr *runtime.ValidateError
	if errors.As(err, &validateErr) {
		c.JSON(http.StatusConflict, gin.H{
			"error":    err.Error(),
			"blocked":  true,
			"findings": validateErr.Findings,
		})
		return
	}
	switch {
	case errors.Is(err, runtime.ErrInvalidChangeName):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, runtime.ErrChangeNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, repo.ErrIssueNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	}
}
