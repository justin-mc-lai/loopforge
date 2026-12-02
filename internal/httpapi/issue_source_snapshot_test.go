package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/engine"
	"agentflow/internal/repo"
	"agentflow/internal/runtime"
	"agentflow/internal/tracker"
)

func httpSourceTime(hour int) *time.Time {
	t := time.Date(2026, 12, 2, hour, 0, 0, 0, time.UTC)
	return &t
}

func httpSourceInt(v int) *int { return &v }

func httpSourceSnapshot() domain.IssueSourceSnapshot {
	const provider = "github"
	return domain.IssueSourceSnapshot{
		SchemaVersion: domain.IssueSourceSnapshotSchemaVersion,
		Provider:      provider,
		Organization:  "anon-org",
		Space:         "anon-repo",
		WorkItemType:  "issue",
		ExternalID:    "ext-1001",
		SerialNumber:  "anon-org/anon-repo#42",
		URL:           "https://tracker.example/anon-org/anon-repo/issues/42",
		Title:         "An anonymous source item",
		Status:        domain.SourceStatus{ID: "open", Name: "Open", Category: "in_progress"},
		Priority:      domain.SourcePriority{Raw: "2", Display: "High", Normalized: "high"},
		People: domain.SourcePeople{
			Assignee: &domain.ExternalPerson{Provider: provider, Organization: "anon-org", Space: "anon-repo", ExternalID: "ext-user-42", DisplayName: "Source Owner", AvatarURL: "https://tracker.example/avatars/42.png"},
			Creator:  &domain.ExternalPerson{Provider: provider, Organization: "anon-org", Space: "anon-repo", ExternalID: "ext-user-7", DisplayName: "Source Creator"},
		},
		CreatedAt:       httpSourceTime(1),
		ModifiedAt:      httpSourceTime(2),
		StatusChangedAt: httpSourceTime(3),
		Description:     domain.SourceDescription{Format: "markdown", ContentHash: "sha256:http-fixture"},
		Fields: []domain.SourceFieldCoverage{
			{Field: domain.SourceFieldOrganization, State: domain.SourceCoveragePresent},
			{Field: domain.SourceFieldSpace, State: domain.SourceCoveragePresent},
			{Field: domain.SourceFieldSerialNumber, State: domain.SourceCoveragePresent},
			{Field: domain.SourceFieldURL, State: domain.SourceCoveragePresent},
			{Field: domain.SourceFieldTitle, State: domain.SourceCoveragePresent},
			{Field: domain.SourceFieldStatus, State: domain.SourceCoveragePresent},
			{Field: domain.SourceFieldPriority, State: domain.SourceCoveragePresent},
			{Field: domain.SourceFieldAssignee, State: domain.SourceCoveragePresent},
			{Field: domain.SourceFieldCreator, State: domain.SourceCoveragePresent},
			{Field: domain.SourceFieldModifier, State: domain.SourceCoverageUnavailable, Detail: "permission denied"},
			{Field: domain.SourceFieldVerifier, State: domain.SourceCoverageAbsent},
			{Field: domain.SourceFieldParticipants, State: domain.SourceCoverageEmpty},
			{Field: domain.SourceFieldCreatedAt, State: domain.SourceCoveragePresent},
			{Field: domain.SourceFieldModifiedAt, State: domain.SourceCoveragePresent},
			{Field: domain.SourceFieldStatusChangedAt, State: domain.SourceCoveragePresent},
			{Field: domain.SourceFieldDescription, State: domain.SourceCoveragePresent},
			{Field: domain.SourceFieldCommentCount, State: domain.SourceCoveragePresent},
			{Field: domain.SourceFieldAttachmentCount, State: domain.SourceCoverageEmpty},
		},
		CommentCount: httpSourceInt(5),
		IntakeAt:     *httpSourceTime(4),
		SyncedAt:     *httpSourceTime(5),
	}
}

func newIssueSourceServer(t *testing.T) (*repo.Store, *httptest.Server) {
	t.Helper()
	store, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	handler := New(store, engine.New(store, runtime.NewManager(filepath.Join(root, "workspaces"))), tracker.NewService(), "", "")
	server := httptest.NewServer(handler)
	t.Cleanup(func() {
		server.Close()
		store.Close()
	})
	return store, server
}

func getJSON(t *testing.T, client *http.Client, url string, out any) int {
	t.Helper()
	resp, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("decode %s: %v\nbody: %s", url, err, raw)
		}
	}
	return resp.StatusCode
}

func TestIssueDetailReturnsSourceSnapshotAndExecutionOwner(t *testing.T) {
	store, server := newIssueSourceServer(t)
	client := server.Client()
	snapshot := httpSourceSnapshot()
	issue := domain.Issue{
		ID: "iss-source-read", ProjectID: "platform", Number: 42, Title: "An anonymous source item",
		Description: "local working copy", Status: "in_progress", Priority: "high",
		AssigneeType: "member", AssigneeUserID: 7, Source: "github", SourceSnapshot: &snapshot,
	}
	if err := store.PutSyncedIssue(issue); err != nil {
		t.Fatal(err)
	}

	var detail struct {
		Issue      domain.Issue            `json:"issue"`
		SourceLink *domain.IssueSourceLink `json:"sourceLink"`
	}
	if code := getJSON(t, client, server.URL+"/api/issues/"+issue.ID, &detail); code != http.StatusOK {
		t.Fatalf("detail status = %d", code)
	}
	if detail.Issue.AssigneeUserID != 7 {
		t.Fatalf("platform execution owner = %d, want 7", detail.Issue.AssigneeUserID)
	}
	got := detail.Issue.SourceSnapshot
	if got == nil {
		t.Fatal("detail response has no sourceSnapshot")
	}
	if detail.Issue.AssigneeUserID == 7 && got.People.Assignee != nil && got.People.Assignee.ExternalID == "ext-user-42" {
		// The two owners are distinct values in the same read.
	} else {
		t.Fatalf("source and platform owners are not side by side: %+v / %+v", detail.Issue.AssigneeUserID, got.People.Assignee)
	}
	if got.SchemaVersion != domain.IssueSourceSnapshotSchemaVersion ||
		got.Provider != "github" || got.Organization != "anon-org" || got.Space != "anon-repo" ||
		got.WorkItemType != "issue" || got.ExternalID != "ext-1001" || got.SerialNumber != "anon-org/anon-repo#42" ||
		got.URL != "https://tracker.example/anon-org/anon-repo/issues/42" || got.Title != "An anonymous source item" {
		t.Fatalf("detail snapshot identity = %+v", got)
	}
	if got.Status != snapshot.Status || got.Priority != snapshot.Priority {
		t.Fatalf("detail status/priority = %+v / %+v", got.Status, got.Priority)
	}
	if got.People.Assignee == nil || got.People.Assignee.ExternalID != "ext-user-42" || got.People.Assignee.DisplayName != "Source Owner" ||
		got.People.Assignee.AvatarURL != "https://tracker.example/avatars/42.png" {
		t.Fatalf("detail source assignee = %+v", got.People.Assignee)
	}
	if got.People.Creator == nil || got.People.Creator.ExternalID != "ext-user-7" {
		t.Fatalf("detail source creator = %+v", got.People.Creator)
	}
	if got.CreatedAt == nil || !got.CreatedAt.Equal(*snapshot.CreatedAt) ||
		got.ModifiedAt == nil || !got.ModifiedAt.Equal(*snapshot.ModifiedAt) ||
		got.StatusChangedAt == nil || !got.StatusChangedAt.Equal(*snapshot.StatusChangedAt) {
		t.Fatalf("detail source timestamps = %v / %v / %v", got.CreatedAt, got.ModifiedAt, got.StatusChangedAt)
	}
	if got.Description != snapshot.Description {
		t.Fatalf("detail description = %+v", got.Description)
	}
	if !got.IntakeAt.Equal(snapshot.IntakeAt) || !got.SyncedAt.Equal(snapshot.SyncedAt) {
		t.Fatalf("detail intake/synced times = %s / %s", got.IntakeAt, got.SyncedAt)
	}
	if got.CommentCount == nil || *got.CommentCount != 5 || got.AttachmentCount != nil {
		t.Fatalf("detail counts = %v / %v", got.CommentCount, got.AttachmentCount)
	}
	if len(got.Fields) != len(snapshot.Fields) {
		t.Fatalf("detail coverage rows = %d, want %d", len(got.Fields), len(snapshot.Fields))
	}
	if state, ok := got.Coverage(domain.SourceFieldModifier); !ok || state != domain.SourceCoverageUnavailable {
		t.Fatalf("detail coverage modifier = %q/%v", state, ok)
	}
	for _, field := range got.Fields {
		if field.Field == domain.SourceFieldModifier && field.Detail != "permission denied" {
			t.Fatalf("detail coverage detail = %q", field.Detail)
		}
	}
	if detail.SourceLink == nil {
		t.Fatal("detail response has no sourceLink")
	}
	if detail.SourceLink.IssueID != issue.ID || detail.SourceLink.Provider != "github" ||
		detail.SourceLink.Organization != "anon-org" || detail.SourceLink.Space != "anon-repo" ||
		detail.SourceLink.WorkItemType != "issue" || detail.SourceLink.ExternalID != "ext-1001" {
		t.Fatalf("detail sourceLink = %+v", detail.SourceLink)
	}
	if detail.SourceLink.CreatedAt.IsZero() || detail.SourceLink.UpdatedAt.IsZero() {
		t.Fatalf("detail sourceLink timestamps = %+v", detail.SourceLink)
	}

	// The list is lean by default and keeps the platform owner.
	var list struct {
		Items []domain.Issue `json:"items"`
		Total int            `json:"total"`
	}
	if code := getJSON(t, client, server.URL+"/api/issues?projectId=platform&limit=50", &list); code != http.StatusOK {
		t.Fatalf("list status = %d", code)
	}
	if list.Total != 1 || len(list.Items) != 1 {
		t.Fatalf("list total/items = %d/%d", list.Total, len(list.Items))
	}
	if list.Items[0].SourceSnapshot != nil {
		t.Fatalf("default list leaked the full source snapshot: %+v", list.Items[0].SourceSnapshot)
	}
	if list.Items[0].AssigneeUserID != 7 {
		t.Fatalf("list lost the platform execution owner: %d", list.Items[0].AssigneeUserID)
	}

	var optedIn struct {
		Items []domain.Issue `json:"items"`
	}
	if code := getJSON(t, client, server.URL+"/api/issues?projectId=platform&limit=50&includeSourceSnapshot=1", &optedIn); code != http.StatusOK {
		t.Fatalf("opt-in list status = %d", code)
	}
	if len(optedIn.Items) != 1 || optedIn.Items[0].SourceSnapshot == nil || optedIn.Items[0].SourceSnapshot.People.Assignee == nil {
		t.Fatalf("opt-in list did not include the snapshot: %+v", optedIn.Items)
	}
	if optedIn.Items[0].SourceSnapshot.People.Assignee.ExternalID != "ext-user-42" || optedIn.Items[0].AssigneeUserID != 7 {
		t.Fatalf("opt-in list mixed owners: %+v", optedIn.Items[0])
	}
}

func TestLegacyIssueReadShapeIsUnchanged(t *testing.T) {
	store, server := newIssueSourceServer(t)
	client := server.Client()
	issue := domain.Issue{ID: "iss-legacy-read", ProjectID: "platform", Title: "Local only", Description: "no source", Status: "todo", AssigneeUserID: 7}
	if err := store.PutIssue(issue); err != nil {
		t.Fatal(err)
	}

	var detail map[string]any
	if code := getJSON(t, client, server.URL+"/api/issues/"+issue.ID, &detail); code != http.StatusOK {
		t.Fatalf("detail status = %d", code)
	}
	if _, ok := detail["sourceLink"]; ok {
		t.Fatal("legacy detail grew a sourceLink field")
	}
	issueBody, ok := detail["issue"].(map[string]any)
	if !ok {
		t.Fatalf("detail issue shape = %T", detail["issue"])
	}
	if _, ok := issueBody["sourceSnapshot"]; ok {
		t.Fatal("legacy detail grew a sourceSnapshot field")
	}
	if issueBody["assigneeUserId"] != float64(7) {
		t.Fatalf("legacy detail lost the execution owner: %v", issueBody["assigneeUserId"])
	}

	var list struct {
		Items []map[string]any `json:"items"`
	}
	if code := getJSON(t, client, server.URL+"/api/issues?projectId=platform&limit=50", &list); code != http.StatusOK {
		t.Fatalf("list status = %d", code)
	}
	if len(list.Items) != 1 {
		t.Fatalf("list items = %d", len(list.Items))
	}
	if _, ok := list.Items[0]["sourceSnapshot"]; ok {
		t.Fatal("legacy list grew a sourceSnapshot field")
	}
}
