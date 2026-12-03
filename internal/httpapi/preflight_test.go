package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"agentflow/internal/domain"
	"agentflow/internal/engine"
	"agentflow/internal/repo"
	"agentflow/internal/runtime"

	"github.com/gin-gonic/gin"
)

type preflightHTTPEnv struct {
	store  *repo.Store
	router *gin.Engine
}

func newPreflightHTTPEnv(t *testing.T) *preflightHTTPEnv {
	t.Helper()
	s, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	d := &deps{repo: s, engine: engine.New(s, nil)}
	g := gin.New()
	registerPreflightRoutes(g, &preflightHandlers{deps: d})
	return &preflightHTTPEnv{store: s, router: g}
}

type preflightHTTPResponse struct {
	IssueID      string                 `json:"issueId"`
	RepositoryID string                 `json:"repositoryId"`
	Items        []domain.PreflightItem `json:"items"`
}

func preflightItem(t *testing.T, items []domain.PreflightItem, key string) domain.PreflightItem {
	t.Helper()
	for _, item := range items {
		if item.Key == key {
			return item
		}
	}
	t.Fatalf("missing preflight item %q in %+v", key, items)
	return domain.PreflightItem{}
}

func TestPreflightHTTPMatchesEvaluator(t *testing.T) {
	env := newPreflightHTTPEnv(t)

	if err := env.store.PutProject(domain.Project{ID: "preflight-project", Name: "Preflight Project"}); err != nil {
		t.Fatal(err)
	}
	repoRow := domain.Repository{
		ID:        "preflight-repo",
		ProjectID: "preflight-project",
		Name:      "preflight app",
		Provider:  "github",
		CloneURL:  "https://github.com/example/preflight.git",
	}
	if err := env.store.PutRepository(repoRow); err != nil {
		t.Fatal(err)
	}
	if err := env.store.PutIssue(domain.Issue{
		ID:            "preflight-issue",
		ProjectID:     "preflight-project",
		Title:         "preflight check",
		Status:        "todo",
		RepositoryIDs: []string{repoRow.ID},
	}); err != nil {
		t.Fatal(err)
	}
	if err := env.store.PutRunner(domain.Runner{
		ID:            "preflight-runner",
		Status:        domain.RunnerStatusOnline,
		RunnerVersion: domain.RunnerVersionConversationWorkspace,
		Runtimes: []domain.RunnerRuntime{
			{Provider: "codex", Status: domain.RuntimeStatusOnline},
		},
	}); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/preflight?issueId=preflight-issue", nil)
	rec := httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("preflight status = %d body = %s", rec.Code, rec.Body.String())
	}
	var got preflightHTTPResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.IssueID != "preflight-issue" || got.RepositoryID != repoRow.ID {
		t.Fatalf("preflight identifiers = %+v", got)
	}
	if len(got.Items) != len(domain.PreflightKeys) {
		t.Fatalf("item count = %d, want %d", len(got.Items), len(domain.PreflightKeys))
	}

	// The handler has no PR09/PR11 facts on this branch and no capability
	// package selector, so the evaluator input is fully determined by the
	// repository identity, runner runtimes and the remaining zero values.
	want := runtime.Evaluate(req.Context(), runtime.Input{
		RunnerRuntimes:     []domain.RunnerRuntime{{Provider: "codex", Status: domain.RuntimeStatusOnline}},
		RepositoryIdentity: domain.ResolveRepositoryIdentity(repoRow, domain.RepositoryIdentityOptions{}),
	})
	if len(want) != len(got.Items) {
		t.Fatalf("evaluator item count = %d, HTTP item count = %d", len(want), len(got.Items))
	}
	for i := range want {
		if want[i].Key != got.Items[i].Key || want[i].Status != got.Items[i].Status || want[i].Reason != got.Items[i].Reason {
			t.Fatalf("item[%d] mismatch: HTTP=%+v evaluator=%+v", i, got.Items[i], want[i])
		}
	}

	// With no pinned runtime and no spec binding, these must stay unverified.
	for _, key := range []string{
		domain.PreflightKeyPinnedBinary, domain.PreflightKeyPlugin, domain.PreflightKeySkills,
		domain.PreflightKeyAgents, domain.PreflightKeyRouteHook, domain.PreflightKeyModels,
		domain.PreflightKeyOpenSpec,
	} {
		item := preflightItem(t, got.Items, key)
		if item.Status != domain.CapabilityStatusUnverified {
			t.Fatalf("%s status = %q, want unverified", key, item.Status)
		}
	}
}

func TestPreflightHTTPValidation(t *testing.T) {
	env := newPreflightHTTPEnv(t)

	tests := []struct {
		name   string
		target string
		want   int
	}{
		{name: "no identifiers", target: "/api/preflight", want: http.StatusBadRequest},
		{name: "missing issue", target: "/api/preflight?issueId=does-not-exist", want: http.StatusNotFound},
		{name: "missing repository", target: "/api/preflight?repositoryId=does-not-exist", want: http.StatusNotFound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			env.router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.target, nil))
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d body = %s", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}
