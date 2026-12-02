package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"

	"agentflow/internal/domain"
)

func postIssueJSON(t *testing.T, client *http.Client, url string, body any) (int, []byte) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Post(url, "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out := new(bytes.Buffer)
	if _, err := out.ReadFrom(resp.Body); err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, out.Bytes()
}

// A client-created issue cannot inject a source snapshot.
func TestClientCannotForgeSnapshotOnCreate(t *testing.T) {
	store, server := newIssueSourceServer(t)
	forged := httpSourceSnapshot()
	code, body := postIssueJSON(t, server.Client(), server.URL+"/api/issues", map[string]any{
		"projectId":      "platform",
		"title":          "Forged source",
		"sourceSnapshot": forged,
	})
	if code != http.StatusOK {
		t.Fatalf("create status = %d body=%s", code, body)
	}
	var created domain.Issue
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatalf("decode create: %v body=%s", err, body)
	}
	if created.SourceSnapshot != nil {
		t.Fatalf("client-created issue kept a forged snapshot: %+v", created.SourceSnapshot)
	}
	if _, ok := store.SourceSnapshot(created.ID); ok {
		t.Fatal("client-created issue stored a forged snapshot row")
	}
	if _, ok := store.IssueSourceLink(created.ID); ok {
		t.Fatal("client-created issue stored a forged source link")
	}
}

// A client edit cannot replace or clear the connector-owned snapshot.
func TestClientCannotForgeSnapshotOnEdit(t *testing.T) {
	store, server := newIssueSourceServer(t)
	snapshot := httpSourceSnapshot()
	synced := domain.Issue{
		ID: "iss-forge-edit", ProjectID: "platform", Number: 1, Title: "Real source",
		Description: "local body", Status: "todo", Source: "github", SourceSnapshot: &snapshot,
	}
	if err := store.PutSyncedIssue(synced); err != nil {
		t.Fatal(err)
	}
	forged := httpSourceSnapshot()
	forged.Provider = "evil"
	forged.ExternalID = "forged-id"
	forged.Title = "Forged title"
	code, body := postIssueJSON(t, server.Client(), server.URL+"/api/issues", map[string]any{
		"id":             synced.ID,
		"projectId":      "platform",
		"title":          "Edited title",
		"description":    "edited body",
		"sourceSnapshot": forged,
	})
	if code != http.StatusOK {
		t.Fatalf("edit status = %d body=%s", code, body)
	}
	stored, ok := store.Issue(synced.ID)
	if !ok {
		t.Fatal("issue disappeared")
	}
	if stored.SourceSnapshot == nil {
		t.Fatal("client edit erased the stored snapshot")
	}
	if stored.SourceSnapshot.Provider != "github" || stored.SourceSnapshot.ExternalID != "ext-1001" || stored.SourceSnapshot.Title != "An anonymous source item" {
		t.Fatalf("client edit replaced the stored snapshot: %+v", stored.SourceSnapshot)
	}
	link, ok := store.IssueSourceLink(synced.ID)
	if !ok || link.ExternalID != "ext-1001" || link.Provider != "github" {
		t.Fatalf("client edit changed the source link: %+v/%v", link, ok)
	}
}

// A snapshot row that cannot be decoded must surface as an error on the reads
// that promise the full snapshot. The lean default list never reads the table.
func TestCorruptSourceSnapshotSurfacesOnDetailAndOptInList(t *testing.T) {
	store, server := newIssueSourceServer(t)
	snapshot := httpSourceSnapshot()
	issue := domain.Issue{
		ID: "iss-corrupt-snapshot", ProjectID: "platform", Number: 1, Title: "Corrupt",
		Status: "todo", Source: "github", SourceSnapshot: &snapshot,
	}
	if err := store.PutSyncedIssue(issue); err != nil {
		t.Fatal(err)
	}
	if err := store.DB.Exec("UPDATE issue_source_snapshots SET payload = ? WHERE issue_id = ?", "{not-json", issue.ID).Error; err != nil {
		t.Fatal(err)
	}

	code, body := getJSONBody(t, server.Client(), server.URL+"/api/issues/"+issue.ID)
	if code != http.StatusInternalServerError {
		t.Fatalf("detail status = %d body=%s, want 500", code, body)
	}

	code, body = getJSONBody(t, server.Client(), server.URL+"/api/issues?projectId=platform&limit=50&includeSourceSnapshot=1")
	if code != http.StatusInternalServerError {
		t.Fatalf("opt-in list status = %d body=%s, want 500", code, body)
	}

	code, body = getJSONBody(t, server.Client(), server.URL+"/api/issues?projectId=platform&limit=50")
	if code != http.StatusOK {
		t.Fatalf("default list status = %d body=%s, want 200", code, body)
	}
}

func getJSONBody(t *testing.T, client *http.Client, url string) (int, []byte) {
	t.Helper()
	resp, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out := new(bytes.Buffer)
	if _, err := out.ReadFrom(resp.Body); err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, out.Bytes()
}
