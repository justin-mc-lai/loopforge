package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/runtime"
)

// fakeOpenSpecCLI keeps HTTP tests independent of the host's openspec binary.
// The script returns a fixed show payload and a configurable validate result.
const fakeOpenSpecCLI = `#!/bin/sh
if [ "$1" = "show" ]; then
  printf '%s\n' '{"id":"probe-change","title":"Probe","deltaCount":0,"deltas":[]}'
  exit 0
fi
if [ "$1" = "validate" ]; then
  if [ "${FAKE_VALIDATE_FAIL:-0}" = "1" ]; then
    printf '%s\n' "Change '$2' has issues" "✗ [ERROR] change: broken spec"
    exit 1
  fi
  printf '%s\n' "Change '$2' is valid"
  exit 0
fi
exit 2
`

func newSpecBindingFixture(t *testing.T) (cvBHTTPFixture, domain.Issue, string) {
	t.Helper()
	f := cvBNewHTTPFixture(t)
	root := t.TempDir()
	changeDir := runtime.ChangeDir(root, "probe-change")
	if err := os.MkdirAll(changeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(changeDir, "proposal.md"), []byte("# Probe\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	scriptDir := t.TempDir()
	script := filepath.Join(scriptDir, "openspec-fake")
	if err := os.WriteFile(script, []byte(fakeOpenSpecCLI), 0o700); err != nil {
		t.Fatal(err)
	}
	previous := runtime.OpenSpecBinary
	runtime.OpenSpecBinary = script
	t.Cleanup(func() { runtime.OpenSpecBinary = previous })
	issue := domain.Issue{ID: "spec-issue", ProjectID: "platform", Title: "Spec issue", Status: "todo",
		AssigneeUserID: f.user.ID, RepositoryID: "spec-repo"}
	if err := f.s.PutRepository(domain.Repository{ID: "spec-repo", ProjectID: "platform", Name: "spec",
		LocalPath: root, DefaultBranch: "main"}); err != nil {
		t.Fatal(err)
	}
	if err := f.s.PutIssue(issue); err != nil {
		t.Fatal(err)
	}
	return f, issue, changeDir
}

type specBindingTestResponse struct {
	Binding    *domain.SpecBinding       `json:"binding"`
	Inspection *runtime.BindingSnapshot  `json:"inspection"`
	Blocked    bool                      `json:"blocked"`
	Findings   []runtime.ValidateFinding `json:"findings"`
}

func decodeSpecBindingResponse(t *testing.T, rec *httptest.ResponseRecorder) specBindingTestResponse {
	t.Helper()
	var response specBindingTestResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode %s: %v", rec.Body.String(), err)
	}
	return response
}

func TestSpecBindingHTTPLifecycle(t *testing.T) {
	f, _, changeDir := newSpecBindingFixture(t)
	path := "/api/issues/spec-issue/spec-binding"
	if rec := cvBRequest(t, f, http.MethodGet, path, nil, true); rec.Code != http.StatusOK {
		t.Fatalf("empty GET = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := cvBRequest(t, f, http.MethodPost, path, map[string]any{
		"changeName": "probe-change", "repositoryId": "spec-repo",
	}, true); rec.Code != http.StatusOK {
		t.Fatalf("bind = %d: %s", rec.Code, rec.Body.String())
	}
	stored, ok := f.s.Issue("spec-issue")
	if !ok || stored.SpecBinding == nil {
		t.Fatal("binding was not stored in issue payload")
	}
	if stored.SpecBinding.Confirmed() || stored.SpecBinding.ChangeHash == "" {
		t.Fatalf("fresh binding should be inspected but unconfirmed: %+v", stored.SpecBinding)
	}
	if rec := cvBRequest(t, f, http.MethodPost, path+"/confirm", map[string]any{}, true); rec.Code != http.StatusOK {
		t.Fatalf("confirm = %d: %s", rec.Code, rec.Body.String())
	}
	stored, _ = f.s.Issue("spec-issue")
	if !stored.SpecBinding.Confirmed() || stored.SpecBinding.ConfirmedBy != f.user.ID {
		t.Fatalf("confirmed binding = %+v", stored.SpecBinding)
	}
	if err := os.WriteFile(filepath.Join(changeDir, "proposal.md"), []byte("# Changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := cvBRequest(t, f, http.MethodGet, path, nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("inspect after change = %d: %s", rec.Code, rec.Body.String())
	}
	response := decodeSpecBindingResponse(t, rec)
	if response.Binding == nil || !response.Binding.Invalidated() || response.Binding.InvalidReason != domain.InvalidReasonSpecChanged {
		t.Fatalf("expected auto invalidation, got %+v", response.Binding)
	}
	if response.Inspection == nil || response.Inspection.ChangeHash == "" {
		t.Fatalf("inspection missing from GET: %+v", response)
	}
	if rec := cvBRequest(t, f, http.MethodDelete, path, nil, true); rec.Code != http.StatusOK {
		t.Fatalf("unbind = %d: %s", rec.Code, rec.Body.String())
	}
	if stored, _ = f.s.Issue("spec-issue"); stored.SpecBinding != nil {
		t.Fatalf("binding survived unbind: %+v", stored.SpecBinding)
	}
}

func TestSpecBindingValidateFailureDoesNotBind(t *testing.T) {
	f, _, _ := newSpecBindingFixture(t)
	t.Setenv("FAKE_VALIDATE_FAIL", "1")
	rec := cvBRequest(t, f, http.MethodPost, "/api/issues/spec-issue/spec-binding", map[string]any{
		"changeName": "probe-change", "repositoryId": "spec-repo",
	}, true)
	if rec.Code != http.StatusConflict {
		t.Fatalf("validate failure = %d: %s", rec.Code, rec.Body.String())
	}
	response := decodeSpecBindingResponse(t, rec)
	if !response.Blocked || len(response.Findings) == 0 {
		t.Fatalf("missing blocked/findings: %s", rec.Body.String())
	}
	if stored, _ := f.s.Issue("spec-issue"); stored.SpecBinding != nil {
		t.Fatalf("failed validation wrote a binding: %+v", stored.SpecBinding)
	}
}

func TestDispatchSpecBindingGuard(t *testing.T) {
	f := cvBNewHTTPFixture(t)
	d := &deps{repo: f.s, engine: f.e}
	base := domain.Issue{ID: "guard-issue", ProjectID: "platform", Title: "Guard", Status: "todo",
		AssigneeUserID: f.user.ID, WorkflowID: "default", RepositoryIDs: []string{"missing"}}
	if err := f.s.PutIssue(base); err != nil {
		t.Fatal(err)
	}
	// A legacy requirement without a binding reaches normal validation (400).
	if _, err := dispatchIssue(d, dispatchRequest{IssueID: base.ID}); cvBHTTPStatusRound2(err) != http.StatusBadRequest {
		t.Fatalf("unbound issue error = %v, want repository validation error", err)
	}
	now := time.Now().UTC()
	base.SpecBinding = &domain.SpecBinding{ChangeHash: "confirmed", InvalidatedAt: &now, InvalidReason: domain.InvalidReasonSpecChanged}
	if err := f.s.PutIssue(base); err != nil {
		t.Fatal(err)
	}
	if _, err := dispatchIssue(d, dispatchRequest{IssueID: base.ID}); cvBHTTPStatusRound2(err) != http.StatusConflict || !strings.Contains(err.Error(), "失效") {
		t.Fatalf("invalidated binding error = %v", err)
	}
	root := t.TempDir()
	changeDir := runtime.ChangeDir(root, "probe-change")
	if err := os.MkdirAll(changeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(changeDir, "proposal.md")
	if err := os.WriteFile(file, []byte("# Probe\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	hash, err := runtime.ChangeHash(changeDir)
	if err != nil {
		t.Fatal(err)
	}
	base.SpecBinding = &domain.SpecBinding{ChangeName: "probe-change", ChangePath: changeDir, ChangeHash: hash}
	if err := f.s.PutIssue(base); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("# Changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := dispatchIssue(d, dispatchRequest{IssueID: base.ID}); cvBHTTPStatusRound2(err) != http.StatusConflict || !strings.Contains(err.Error(), "已变更") {
		t.Fatalf("stale binding error = %v", err)
	}
	if err := os.WriteFile(file, []byte("# Probe\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := dispatchIssue(d, dispatchRequest{IssueID: base.ID}); cvBHTTPStatusRound2(err) != http.StatusBadRequest {
		t.Fatalf("matching binding error = %v, want repository validation error", err)
	}
}
