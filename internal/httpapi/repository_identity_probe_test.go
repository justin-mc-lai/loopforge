package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/gitegress"
)

// gitHubAPIStub answers the single save-time permission request. The delay
// mode waits for the probe's context deadline so the timeout path is real.
type gitHubAPIStub struct {
	mu       sync.Mutex
	status   int
	delay    bool
	requests []string
	auth     []string
}

func (s *gitHubAPIStub) RoundTrip(req *http.Request) (*http.Response, error) {
	s.mu.Lock()
	s.requests = append(s.requests, req.URL.Path)
	s.auth = append(s.auth, req.Header.Get("Authorization"))
	s.mu.Unlock()
	if s.delay {
		<-req.Context().Done()
		return nil, req.Context().Err()
	}
	body := `{"full_name":"example/private"}`
	return &http.Response{
		StatusCode: s.status,
		Status:     http.StatusText(s.status),
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}, nil
}

func (s *gitHubAPIStub) snapshot() ([]string, []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.requests...), append([]string(nil), s.auth...)
}

func stubGitHubHTTP(t *testing.T, status int, delay bool) *gitHubAPIStub {
	t.Helper()
	stub := &gitHubAPIStub{status: status, delay: delay}
	previous := gitHTTPVerifyClient
	gitHTTPVerifyClient = func(gitegress.HTTPSHostLookup) *http.Client {
		return &http.Client{Transport: stub}
	}
	t.Cleanup(func() { gitHTTPVerifyClient = previous })
	return stub
}

// TestRepositorySaveProbesGitHubPermission covers the permission states the
// drawer must tell apart: readable, unauthorized, forbidden, missing, and a
// probe that cannot complete.
func TestRepositorySaveProbesGitHubPermission(t *testing.T) {
	cases := []struct {
		name       string
		status     int
		delay      bool
		wantState  domain.CapabilityState
		wantAccess domain.RepositoryAPIAccess
	}{
		{"ok", http.StatusOK, false, domain.CapabilityAvailable, domain.RepositoryAPIAccessConfigured},
		{"unauthorized", http.StatusUnauthorized, false, domain.CapabilityNeedsCredentials, domain.RepositoryAPIAccessInsufficient},
		{"forbidden", http.StatusForbidden, false, domain.CapabilityNeedsCredentials, domain.RepositoryAPIAccessInsufficient},
		{"not found", http.StatusNotFound, false, domain.CapabilityNeedsCredentials, domain.RepositoryAPIAccessInsufficient},
		{"server error", http.StatusInternalServerError, false, domain.CapabilityUnverified, domain.RepositoryAPIAccessUnverified},
		{"timeout", http.StatusOK, true, domain.CapabilityUnverified, domain.RepositoryAPIAccessUnverified},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := cvBNewHTTPFixture(t)
			if err := f.s.SaveGitHTTPCredential(f.user.ID, "", domain.GitHTTPCredentialSecret{
				GitHTTPCredential: domain.GitHTTPCredential{Name: "GitHub", Host: "github.com", Platform: domain.GitPlatformGitHub},
				Token:             "ghp_probe_only",
			}); err != nil {
				t.Fatal(err)
			}
			previous := gitHubAccessProbeTimeout
			gitHubAccessProbeTimeout = 50 * time.Millisecond
			t.Cleanup(func() { gitHubAccessProbeTimeout = previous })
			stub := stubGitHubHTTP(t, tc.status, tc.delay)

			view := saveRepositoryView(t, f, map[string]any{
				"projectId": "platform",
				"repoUrl":   "git@github.com:example/private.git",
			})
			if view.Identity.IssueSync.State != tc.wantState || view.Identity.PullRequests.State != tc.wantState {
				t.Fatalf("capability = %+v, want state %q", view.Identity, tc.wantState)
			}
			if tc.wantState != domain.CapabilityAvailable && view.Identity.IssueSync.Reason == "" {
				t.Fatal("an unconfirmed capability must explain why")
			}
			requests, auth := stub.snapshot()
			if len(requests) != 1 || requests[0] != "/repos/example/private" {
				t.Fatalf("probe requests = %v, want one read of the repository", requests)
			}
			if len(auth) != 1 || auth[0] != "Bearer ghp_probe_only" {
				t.Fatalf("probe auth = %v", auth)
			}
			stored, ok := f.s.Repository(view.ID)
			if !ok || stored.GitHubAPIAccess != tc.wantAccess {
				t.Fatalf("stored access = %q, want %q", stored.GitHubAPIAccess, tc.wantAccess)
			}
		})
	}
}

// TestRepositoryReadDoesNotProbeGitHub pins the no-render-probe rule.
func TestRepositoryReadDoesNotProbeGitHub(t *testing.T) {
	f := cvBNewHTTPFixture(t)
	if err := f.s.SaveGitHTTPCredential(f.user.ID, "", domain.GitHTTPCredentialSecret{
		GitHTTPCredential: domain.GitHTTPCredential{Name: "GitHub", Host: "github.com", Platform: domain.GitPlatformGitHub},
		Token:             "ghp_read_only",
	}); err != nil {
		t.Fatal(err)
	}
	stub := stubGitHubHTTP(t, http.StatusOK, false)
	view := saveRepositoryView(t, f, map[string]any{
		"projectId": "platform",
		"repoUrl":   "git@github.com:example/read.git",
	})
	before, _ := stub.snapshot()
	rec := cvBRequest(t, f, http.MethodGet, "/api/repositories/"+view.ID+"?includeIdentity=1", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("read = %d: %s", rec.Code, rec.Body.String())
	}
	cvBRequest(t, f, http.MethodGet, "/api/bootstrap", nil, true)
	after, _ := stub.snapshot()
	if len(after) != len(before) {
		t.Fatalf("reads probed GitHub: %d -> %d requests", len(before), len(after))
	}
}

// TestStoredGitHubRowWithoutProbeNeverReportsAvailable reproduces the
// pre-existing row case: a credential is present, but the row was written
// before save-time permission probing, so nothing ever checked the token.
func TestStoredGitHubRowWithoutProbeNeverReportsAvailable(t *testing.T) {
	f := cvBNewHTTPFixture(t)
	if err := f.s.SaveGitHTTPCredential(f.user.ID, "", domain.GitHTTPCredentialSecret{
		GitHTTPCredential: domain.GitHTTPCredential{Name: "GitHub", Host: "github.com", Platform: domain.GitPlatformGitHub},
		Token:             "ghp_pre_existing",
	}); err != nil {
		t.Fatal(err)
	}
	stored := domain.Repository{
		ID: "legacy-no-probe", ProjectID: "platform", Name: "legacy",
		Provider: domain.RepositoryProviderSSH, CloneURL: "git@github.com:example/legacy.git", DefaultBranch: "main",
	}
	if err := f.s.PutRepository(stored); err != nil {
		t.Fatal(err)
	}
	read := cvBRequest(t, f, http.MethodGet, "/api/repositories/"+stored.ID+"?includeIdentity=1", nil, true)
	if read.Code != http.StatusOK {
		t.Fatalf("read = %d: %s", read.Code, read.Body.String())
	}
	var view domain.RepositoryView
	if err := json.Unmarshal(read.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.Identity.IssueSync.State != domain.CapabilityUnverified || view.Identity.PullRequests.State != domain.CapabilityUnverified {
		t.Fatalf("pre-existing row with no probe = %+v, want unverified", view.Identity)
	}
	if !strings.Contains(view.Identity.IssueSync.Reason, "尚未") {
		t.Fatalf("unverified reason must say the permission was not checked yet: %q", view.Identity.IssueSync.Reason)
	}
}

// TestReplacingGitHubCredentialMarksProbeUnverified keeps a newly saved token
// from being judged by the previous token's probe result. It must read
// unverified, never available: no probe has run for the new token.
func TestReplacingGitHubCredentialMarksProbeUnverified(t *testing.T) {
	f := cvBNewHTTPFixture(t)
	endpoint := "/api/users/" + strconv.FormatInt(f.user.ID, 10) + "/git-http-credentials"
	rec := cvBRequest(t, f, http.MethodPut, endpoint, map[string]any{
		"host": "github.com", "name": "GitHub", "token": "ghp_first",
	}, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("create credential = %d: %s", rec.Code, rec.Body.String())
	}
	var credentials []domain.GitHTTPCredential
	if err := json.Unmarshal(rec.Body.Bytes(), &credentials); err != nil || len(credentials) != 1 {
		t.Fatalf("credentials = %s", rec.Body.String())
	}
	stubGitHubHTTP(t, http.StatusForbidden, false)
	view := saveRepositoryView(t, f, map[string]any{
		"projectId": "platform",
		"repoUrl":   "git@github.com:example/replaced.git",
	})
	if view.Identity.IssueSync.State != domain.CapabilityNeedsCredentials {
		t.Fatalf("forbidden token capability = %+v", view.Identity)
	}

	// Replacing the token resets the stored probe to unverified; reads must not
	// inherit the old token's failure, and must not claim the new one works.
	rec = cvBRequest(t, f, http.MethodPut, endpoint, map[string]any{
		"id": credentials[0].ID, "host": "github.com", "name": "GitHub", "token": "ghp_second",
	}, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("replace credential = %d: %s", rec.Code, rec.Body.String())
	}
	stored, ok := f.s.Repository(view.ID)
	if !ok || stored.GitHubAPIAccess != domain.RepositoryAPIAccessUnverified {
		t.Fatalf("stored access after replace = %q, want unverified", stored.GitHubAPIAccess)
	}
	read := cvBRequest(t, f, http.MethodGet, "/api/repositories/"+view.ID+"?includeIdentity=1", nil, true)
	if read.Code != http.StatusOK {
		t.Fatalf("read = %d: %s", read.Code, read.Body.String())
	}
	var reread domain.RepositoryView
	if err := json.Unmarshal(read.Body.Bytes(), &reread); err != nil {
		t.Fatal(err)
	}
	if reread.Identity.IssueSync.State != domain.CapabilityUnverified {
		t.Fatalf("a replaced token must read unverified until re-probed: %+v", reread.Identity)
	}
}

// TestRepositorySaveWithoutCredentialDoesNotProbe keeps a missing credential
// local and immediate.
func TestRepositorySaveWithoutCredentialDoesNotProbe(t *testing.T) {
	f := cvBNewHTTPFixture(t)
	stub := stubGitHubHTTP(t, http.StatusOK, false)
	view := saveRepositoryView(t, f, map[string]any{
		"projectId": "platform",
		"repoUrl":   "git@github.com:example/no-token.git",
	})
	if view.Identity.IssueSync.State != domain.CapabilityNeedsCredentials {
		t.Fatalf("capability = %+v", view.Identity)
	}
	if requests, _ := stub.snapshot(); len(requests) != 0 {
		t.Fatalf("probe ran without a credential: %v", requests)
	}
}
