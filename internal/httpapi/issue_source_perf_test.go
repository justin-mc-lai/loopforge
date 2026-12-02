package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/engine"
	"agentflow/internal/repo"
	"agentflow/internal/runtime"
	"agentflow/internal/tracker"
)

// TestIssueAPIPerfP95 is the P01 p95 harness. It is skipped in normal runs and
// uses only fields that exist on the pre-P01 baseline, so the same file can be
// copied into a baseline worktree and run there. The synthetic snapshot is
// passed as JSON: the baseline ignores it, the candidate stores it.
func TestIssueAPIPerfP95(t *testing.T) {
	if os.Getenv("LOOPFORGE_PERF") == "" {
		t.Skip("set LOOPFORGE_PERF=1 to run the 100-request p95 harness")
	}
	const issueCount = 2000
	store, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for i := 0; i < issueCount; i++ {
		if err := store.PutSyncedIssue(perfIssue(i)); err != nil {
			t.Fatalf("seed issue %d: %v", i, err)
		}
	}
	root := t.TempDir()
	handler := New(store, engine.New(store, runtime.NewManager(filepath.Join(root, "workspaces"))), tracker.NewService(), "", "")
	server := httptest.NewServer(handler)
	defer server.Close()
	client := server.Client()

	for _, endpoint := range []struct {
		name string
		path string
	}{
		{"detail", "/api/issues/perf-0"},
		{"list-default", "/api/issues?projectId=platform&limit=50&offset=0"},
		{"list-with-snapshot", "/api/issues?projectId=platform&limit=50&offset=0&includeSourceSnapshot=1"},
	} {
		measureP95(t, client, server.URL+endpoint.path, endpoint.name)
	}
}

func measureP95(t *testing.T, client *http.Client, url, name string) {
	t.Helper()
	const warmup = 10
	const samples = 100
	for i := 0; i < warmup; i++ {
		perfGet(t, client, url)
	}
	durations := make([]time.Duration, 0, samples)
	bytes := 0
	for i := 0; i < samples; i++ {
		start := time.Now()
		n := perfGet(t, client, url)
		durations = append(durations, time.Since(start))
		bytes = n
	}
	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	p50 := durations[len(durations)*50/100]
	p95 := durations[len(durations)*95/100]
	p99 := durations[len(durations)*99/100]
	t.Logf("PERF endpoint=%s samples=%d dataset=%d p50=%s p95=%s p99=%s bytes=%d",
		name, samples, 2000, p50, p95, p99, bytes)
}

func perfGet(t *testing.T, client *http.Client, url string) int {
	t.Helper()
	resp, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	n, err := io.Copy(io.Discard, resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s -> %d", url, resp.StatusCode)
	}
	return int(n)
}

func perfIssue(index int) domain.Issue {
	payload := map[string]any{
		"id":             fmt.Sprintf("perf-%d", index),
		"projectId":      "platform",
		"title":          fmt.Sprintf("Perf issue %d", index),
		"description":    strings.Repeat("local description ", 20),
		"status":         "todo",
		"priority":       "medium",
		"assigneeUserId": 1,
		"source":         "github",
		"sourceSnapshot": perfSnapshot(index),
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		panic(err)
	}
	var issue domain.Issue
	if err := json.Unmarshal(raw, &issue); err != nil {
		panic(err)
	}
	return issue
}

func perfSnapshot(index int) map[string]any {
	const timestamp = "2026-12-02T02:00:00Z"
	person := func(id int) map[string]any {
		return map[string]any{
			"provider": "github", "organization": "perf-org", "space": "perf-repo",
			"externalId": fmt.Sprintf("user-%d", id), "displayName": fmt.Sprintf("Perf User %d", id),
			"avatarUrl": "https://tracker.example/avatar.png",
		}
	}
	scalarFields := []string{"organization", "space", "serialNumber", "url", "title"}
	fields := make([]map[string]any, 0, 18)
	for _, field := range scalarFields {
		fields = append(fields, map[string]any{"field": field, "state": "present"})
	}
	for _, field := range []string{"status", "priority", "people.assignee", "people.creator"} {
		fields = append(fields, map[string]any{"field": field, "state": "present"})
	}
	for _, field := range []string{"people.modifier", "people.verifier"} {
		fields = append(fields, map[string]any{"field": field, "state": "unavailable", "detail": "permission denied"})
	}
	fields = append(fields,
		map[string]any{"field": "people.participants", "state": "present"},
		map[string]any{"field": "createdAt", "state": "present"},
		map[string]any{"field": "modifiedAt", "state": "present"},
		map[string]any{"field": "statusChangedAt", "state": "present"},
		map[string]any{"field": "description", "state": "present"},
		map[string]any{"field": "commentCount", "state": "present"},
		map[string]any{"field": "attachmentCount", "state": "present"},
	)
	return map[string]any{
		"schemaVersion": 1,
		"provider":      "github",
		"organization":  "perf-org",
		"space":         "perf-repo",
		"workItemType":  "issue",
		"externalId":    fmt.Sprintf("perf-ext-%d", index),
		"serialNumber":  fmt.Sprintf("perf-org/perf-repo#%d", index),
		"url":           fmt.Sprintf("https://tracker.example/perf-org/perf-repo/issues/%d", index),
		"title":         fmt.Sprintf("Perf issue %d", index),
		"status":        map[string]any{"id": "open", "name": "Open", "category": "in_progress"},
		"priority":      map[string]any{"raw": "2", "display": "High", "normalized": "medium"},
		"people": map[string]any{
			"assignee":     person(index % 50),
			"creator":      person(1000 + index%50),
			"participants": []map[string]any{person(2000 + index%50)},
		},
		"createdAt":       timestamp,
		"modifiedAt":      timestamp,
		"statusChangedAt": timestamp,
		"description":     map[string]any{"format": "markdown", "contentHash": fmt.Sprintf("sha256:%064d", index)},
		"fields":          fields,
		"commentCount":    3,
		"attachmentCount": 1,
		"intakeAt":        timestamp,
		"syncedAt":        timestamp,
	}
}
