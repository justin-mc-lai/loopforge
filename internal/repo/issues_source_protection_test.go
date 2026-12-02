package repo

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
)

// A delivery reconciler reads the lean Issues() projection, which carries no
// snapshot, then writes the issue back. PutIssue must preserve the stored
// snapshot and link in that case; only ClearIssueSource may remove them.
func TestPutIssueFromLeanListReadKeepsSourceSnapshot(t *testing.T) {
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	snapshot := repoSourceSnapshot("github", "org-a", "repo-a", "7101", "List")
	issue := domain.Issue{ID: "iss-list-keep", ProjectID: "platform", Number: 3, Title: "List", Source: "github", SourceSnapshot: &snapshot}
	if err := s.PutSyncedIssue(issue); err != nil {
		t.Fatal(err)
	}
	listed, ok := findIssue(s.Issues(), issue.ID)
	if !ok {
		t.Fatal("issue missing from the lean list")
	}
	if listed.SourceSnapshot != nil {
		t.Fatal("setup: Issues() unexpectedly attached the snapshot")
	}
	listed.Title = "List v2"
	if err := s.PutIssue(listed); err != nil {
		t.Fatal(err)
	}

	stored, ok := s.Issue(issue.ID)
	if !ok {
		t.Fatal("issue disappeared")
	}
	if stored.Title != "List v2" {
		t.Fatalf("ordinary write lost its own change: %q", stored.Title)
	}
	if stored.SourceSnapshot == nil || stored.SourceSnapshot.ExternalID != "7101" {
		t.Fatalf("PutIssue from a lean list read erased the connector snapshot: %+v", stored.SourceSnapshot)
	}
	if _, ok := s.IssueSourceLink(issue.ID); !ok {
		t.Fatal("PutIssue from a lean list read erased the stable source link")
	}
}

// ReconcileDeliveryMRStates is the recurring writer that exposed B1: it reads
// Issues() and writes through PutIssue on every MR sync tick.
func TestDeliveryReconcileKeepsSourceSnapshot(t *testing.T) {
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	snapshot := repoSourceSnapshot("github", "org-a", "repo-a", "7102", "Reconciled")
	issue := domain.Issue{
		ID: "iss-reconcile-keep", ProjectID: "platform", Number: 1, Title: "Reconciled",
		Description: "local body", Status: "done", Source: "github",
		DeliveryState: "merged", DeliveryMRState: "merged", SourceSnapshot: &snapshot,
	}
	if err := s.PutSyncedIssue(issue); err != nil {
		t.Fatal(err)
	}
	if err := s.ReconcileDeliveryMRStates(); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.SourceSnapshot(issue.ID); !ok {
		t.Fatal("ReconcileDeliveryMRStates erased the connector snapshot")
	}
	if _, ok := s.IssueSourceLink(issue.ID); !ok {
		t.Fatal("ReconcileDeliveryMRStates erased the stable source link")
	}
}

// A fresh sync owns the source fields but not the platform's repository
// selection, LOOP/playbook bindings, classification or delivery records.
func TestPutSyncedIssuePreservesLocalBindings(t *testing.T) {
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	deliveredAt := time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC)
	mrURL := "https://git.example.com/org/repo/merge_requests/7"
	snapshot := repoSourceSnapshot("github", "org-a", "repo-a", "7103", "Bindings")
	original := domain.Issue{
		ID: "iss-bindings-keep", ProjectID: "platform", Number: 2, Title: "Bindings",
		Description: "local body", Status: "in_progress", Priority: "high", Source: "github", Kind: "requirement",
		RepositoryID:       "repo-local",
		RepositoryIDs:      []string{"repo-local", "repo-two"},
		RepositoryBranches: map[string]string{"repo-local": "feature/local"},
		BaseBranch:         "feature/local",
		WorkflowID:         "custom-workflow",
		PlaybookID:         "custom-playbook",
		SOPBindings:        []domain.IssueSOPBinding{{WorkflowID: "custom-workflow"}},
		AssigneeUserID:     9,
		Clarification:      domain.ClarificationAssessment{Summary: "local summary", Status: domain.ClarificationReady},
		DeliveryState:      "merged",
		DeliveryMRURL:      mrURL,
		DeliveryMRState:    "merged",
		DeliveryMRs:        []domain.DeliveryMR{{URL: mrURL, State: "merged", Project: "org/repo", IID: 7}},
		DeliveryUpdatedAt:  deliveredAt,
		ExternalRef:        &domain.ExternalRef{Source: "github", ExternalID: "7103", ExternalURL: "https://tracker.example/org-a/repo-a/7103", ExternalState: "open"},
		SourceSnapshot:     &snapshot,
	}
	if err := s.PutSyncedIssue(original); err != nil {
		t.Fatal(err)
	}

	next := repoSourceSnapshot("github", "org-a", "repo-a", "7103", "Bindings v2")
	if err := s.PutSyncedIssue(domain.Issue{
		ID: original.ID, ProjectID: "platform", Title: "Bindings v2", Description: "source body",
		Source: "github", SourceSnapshot: &next,
	}); err != nil {
		t.Fatal(err)
	}

	stored, ok := s.Issue(original.ID)
	if !ok {
		t.Fatal("synced issue disappeared")
	}
	if stored.Title != "Bindings v2" {
		t.Fatalf("source-owned title was not refreshed: %q", stored.Title)
	}
	if stored.Status != "in_progress" || stored.AssigneeUserID != 9 {
		t.Fatalf("sync changed local lifecycle fields: status=%q assignee=%d", stored.Status, stored.AssigneeUserID)
	}
	if stored.Clarification.Summary != "local summary" || stored.Clarification.Status != domain.ClarificationReady {
		t.Fatalf("sync wiped local clarification: %+v", stored.Clarification)
	}
	if stored.RepositoryID != "repo-local" || !reflect.DeepEqual(stored.RepositoryIDs, []string{"repo-local", "repo-two"}) {
		t.Fatalf("sync wiped the local repository selection: id=%q ids=%v", stored.RepositoryID, stored.RepositoryIDs)
	}
	if !reflect.DeepEqual(stored.RepositoryBranches, map[string]string{"repo-local": "feature/local"}) || stored.BaseBranch != "feature/local" {
		t.Fatalf("sync wiped the selected work branches: branches=%v base=%q", stored.RepositoryBranches, stored.BaseBranch)
	}
	if stored.WorkflowID != "custom-workflow" || stored.PlaybookID != "custom-playbook" ||
		len(stored.SOPBindings) != 1 || stored.SOPBindings[0].WorkflowID != "custom-workflow" {
		t.Fatalf("sync wiped local LOOP bindings: workflow=%q playbook=%q bindings=%v", stored.WorkflowID, stored.PlaybookID, stored.SOPBindings)
	}
	if stored.Kind != "requirement" || stored.Priority != "high" {
		t.Fatalf("sync wiped local classification: kind=%q priority=%q", stored.Kind, stored.Priority)
	}
	if stored.ExternalRef == nil || stored.ExternalRef.ExternalID != "7103" {
		t.Fatalf("sync wiped the tracker reference: %+v", stored.ExternalRef)
	}
	if stored.DeliveryState != "merged" || stored.DeliveryMRURL != mrURL ||
		len(stored.DeliveryMRs) != 1 || !stored.DeliveryUpdatedAt.Equal(deliveredAt) {
		t.Fatalf("sync wiped local delivery records: %+v", stored)
	}
}

// Only a successful body read may replace the local working copy. absent,
// unavailable and unsupported mean the body is unknown.
func TestSyncDescriptionFollowsCoverageReadState(t *testing.T) {
	cases := []struct {
		name       string
		state      domain.SourceCoverage
		value      domain.SourceDescription
		sourceBody string
		want       string
	}{
		{
			name: "present same hash keeps local", state: domain.SourceCoveragePresent,
			value:      domain.SourceDescription{Format: "markdown", ContentHash: "sha256:source-body"},
			sourceBody: "stale source body", want: "local body",
		},
		{
			name: "present changed hash accepts source", state: domain.SourceCoveragePresent,
			value:      domain.SourceDescription{Format: "markdown", ContentHash: "sha256:changed"},
			sourceBody: "changed source body", want: "changed source body",
		},
		{
			name: "empty changed hash accepts empty source", state: domain.SourceCoverageEmpty,
			value:      domain.SourceDescription{Format: "markdown", ContentHash: "sha256:empty"},
			sourceBody: "", want: "",
		},
		{
			name: "absent keeps local", state: domain.SourceCoverageAbsent,
			value: domain.SourceDescription{}, sourceBody: "stale source body", want: "local body",
		},
		{
			name: "unavailable keeps local", state: domain.SourceCoverageUnavailable,
			value: domain.SourceDescription{}, sourceBody: "stale source body", want: "local body",
		},
		{
			name: "unsupported keeps local", state: domain.SourceCoverageUnsupported,
			value: domain.SourceDescription{}, sourceBody: "stale source body", want: "local body",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, err := OpenTest()
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()

			snapshot := repoSourceSnapshot("github", "org-a", "repo-a", "7104", "Original")
			issue := domain.Issue{
				ID: "iss-description-state", ProjectID: "platform", Title: "Original",
				Description: "local body", Status: "todo", Source: "github", SourceSnapshot: &snapshot,
			}
			if err := s.PutSyncedIssue(issue); err != nil {
				t.Fatal(err)
			}

			incoming := repoSourceSnapshot("github", "org-a", "repo-a", "7104", "Original")
			incoming.Description = tc.value
			for i := range incoming.Fields {
				if incoming.Fields[i].Field == domain.SourceFieldDescription {
					incoming.Fields[i].State = tc.state
				}
			}
			if err := s.PutSyncedIssue(domain.Issue{
				ID: issue.ID, ProjectID: "platform", Title: "Original", Description: tc.sourceBody,
				Source: "github", SourceSnapshot: &incoming,
			}); err != nil {
				t.Fatal(err)
			}

			stored, ok := s.Issue(issue.ID)
			if !ok {
				t.Fatal("issue disappeared")
			}
			if stored.Description != tc.want {
				t.Fatalf("description=%q, want %q for coverage %s", stored.Description, tc.want, tc.state)
			}
			if stored.SourceSnapshot == nil || stored.SourceSnapshot.Description != tc.value {
				t.Fatalf("snapshot description=%+v, want %+v", stored.SourceSnapshot, tc.value)
			}
		})
	}
}

// A legacy issue has no stored snapshot when the first snapshot-bearing sync
// arrives, so the stored-snapshot hash checks cannot apply. An unread body is
// still an unread body: absent, unavailable and unsupported keep the local
// description on that first snapshot too. A successful read with a new hash
// still replaces it.
func TestFirstSnapshotSyncKeepsLegacyDescription(t *testing.T) {
	cases := []struct {
		name       string
		state      domain.SourceCoverage
		value      domain.SourceDescription
		sourceBody string
		want       string
	}{
		{
			name: "unavailable keeps local", state: domain.SourceCoverageUnavailable,
			value: domain.SourceDescription{}, sourceBody: "", want: "legacy body",
		},
		{
			name: "absent keeps local", state: domain.SourceCoverageAbsent,
			value: domain.SourceDescription{}, sourceBody: "", want: "legacy body",
		},
		{
			name: "unsupported keeps local", state: domain.SourceCoverageUnsupported,
			value: domain.SourceDescription{}, sourceBody: "", want: "legacy body",
		},
		{
			name: "present changed hash accepts source", state: domain.SourceCoveragePresent,
			value:      domain.SourceDescription{Format: "markdown", ContentHash: "sha256:changed"},
			sourceBody: "source body", want: "source body",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, err := OpenTest()
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()

			issue := domain.Issue{
				ID: "iss-legacy-first-snapshot", ProjectID: "platform", Title: "Legacy",
				Description: "legacy body", Status: "in_progress", Source: "tapd",
			}
			if err := s.PutIssue(issue); err != nil {
				t.Fatal(err)
			}

			incoming := repoSourceSnapshot("tapd", "org-a", "space-a", "7201", "Legacy v2")
			incoming.Description = tc.value
			for i := range incoming.Fields {
				if incoming.Fields[i].Field == domain.SourceFieldDescription {
					incoming.Fields[i].State = tc.state
				}
			}
			if err := s.PutSyncedIssue(domain.Issue{
				ID: issue.ID, ProjectID: "platform", Title: "Legacy v2", Description: tc.sourceBody,
				Source: "tapd", SourceSnapshot: &incoming,
			}); err != nil {
				t.Fatal(err)
			}

			stored, ok := s.Issue(issue.ID)
			if !ok {
				t.Fatal("issue disappeared")
			}
			if stored.Description != tc.want {
				t.Fatalf("description=%q, want %q for coverage %s", stored.Description, tc.want, tc.state)
			}
			if stored.SourceSnapshot == nil || stored.SourceSnapshot.ExternalID != "7201" {
				t.Fatalf("first snapshot sync did not store the snapshot: %+v", stored.SourceSnapshot)
			}
			if _, ok := s.IssueSourceLink(issue.ID); !ok {
				t.Fatal("first snapshot sync did not write the stable link")
			}
			if stored.Status != "in_progress" {
				t.Fatalf("first snapshot sync changed the local status: %q", stored.Status)
			}
		})
	}
}

// A corrupt snapshot row is a read failure, not "this issue has no snapshot".
// The contract keeps sourceSnapshot and sourceLink in one lifetime, so the
// ordinary write path must fail instead of deleting the snapshot row and
// leaving the link orphaned.
func TestPatchIssueOnCorruptSnapshotRowKeepsSnapshotAndLink(t *testing.T) {
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	snapshot := repoSourceSnapshot("github", "org-a", "repo-a", "7301", "Corrupt")
	issue := domain.Issue{
		ID: "iss-corrupt-snapshot", ProjectID: "platform", Title: "Corrupt",
		Description: "body", Source: "github", SourceSnapshot: &snapshot,
	}
	if err := s.PutSyncedIssue(issue); err != nil {
		t.Fatal(err)
	}
	if err := s.DB.Model(&issueSourceSnapshotRow{}).Where("issue_id = ?", issue.ID).Update("payload", []byte("{not-json")).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.SourceSnapshotStrict(issue.ID); err == nil {
		t.Fatal("setup: corrupt snapshot row still decoded")
	}

	if _, err := s.PatchIssue(issue.ID, func(i *domain.Issue) error {
		i.Title = "Patched"
		return nil
	}); err == nil {
		t.Fatal("PatchIssue over a corrupt snapshot row succeeded; the pair must fail together, not split")
	}

	var rows int64
	if err := s.DB.Model(&issueSourceSnapshotRow{}).Where("issue_id = ?", issue.ID).Count(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if rows != 1 {
		t.Fatalf("PatchIssue deleted the snapshot row: %d rows left", rows)
	}
	if _, ok := s.IssueSourceLink(issue.ID); !ok {
		t.Fatal("PatchIssue removed the stable link")
	}
}

// external_id keeps its case. The runtime check runs on the sqlite test store
// (binary text comparison); the schema guards document the MySQL column
// collation that makes the same distinction hold in production. MySQL
// execution of migration 050 remains unverified on this machine.
func TestIssueSourceExternalIDKeepsCase(t *testing.T) {
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	upper := repoSourceSnapshot("github", "org-a", "repo-a", "AbC", "Upper")
	lower := repoSourceSnapshot("github", "org-a", "repo-a", "abc", "Lower")
	for _, pair := range []struct {
		snapshot domain.IssueSourceSnapshot
		issueID  string
	}{
		{upper, "iss-case-upper"},
		{lower, "iss-case-lower"},
	} {
		issue := domain.Issue{ID: pair.issueID, ProjectID: "platform", Title: pair.snapshot.Title, Source: "github", SourceSnapshot: &pair.snapshot}
		if err := s.PutSyncedIssue(issue); err != nil {
			t.Fatalf("case-distinct external IDs must not collide: %v", err)
		}
	}
	upperKey := domain.IssueSourceKey{Provider: "github", Organization: "org-a", Space: "repo-a", WorkItemType: "issue", ExternalID: "AbC"}
	lowerKey := domain.IssueSourceKey{Provider: "github", Organization: "org-a", Space: "repo-a", WorkItemType: "issue", ExternalID: "abc"}
	if got, ok := s.IssueBySourceKey(upperKey); !ok || got.ID != "iss-case-upper" {
		t.Fatalf("upper-case key resolved to %+v/%v", got, ok)
	}
	if got, ok := s.IssueBySourceKey(lowerKey); !ok || got.ID != "iss-case-lower" {
		t.Fatalf("lower-case key resolved to %+v/%v", got, ok)
	}

	field, ok := reflect.TypeOf(issueSourceLinkRow{}).FieldByName("ExternalID")
	if !ok {
		t.Fatal("issueSourceLinkRow.ExternalID field is missing")
	}
	if tag := field.Tag.Get("gorm"); !strings.Contains(tag, "collate:utf8mb4_bin") {
		t.Fatalf("external_id model column must carry utf8mb4_bin, got %q", tag)
	}
	raw, err := os.ReadFile(filepath.Join("..", "..", "migrations", "050_issue_source_links.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`external_id\s+VARCHAR\(191\)\s+COLLATE utf8mb4_bin`).Match(raw) {
		t.Fatalf("migration 050 must declare external_id COLLATE utf8mb4_bin:\n%s", raw)
	}
}

// A first import is still a contract boundary. The sync must reject an invalid
// snapshot before writing any row, and normalize an untrimmed identity plus
// zero platform timestamps when it accepts one.
func TestFirstSyncValidatesAndNormalizesSnapshot(t *testing.T) {
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	bad := repoSourceSnapshot("github", "org-a", "repo-a", "9001", "Bad")
	bad.Provider = " GITHUB "
	bad.Organization = " Org-A "
	bad.Space = " Repo-A "
	bad.ExternalID = " 9001 "
	bad.People.Creator = &domain.ExternalPerson{Provider: "github", DisplayName: "No Id"}
	bad.Fields = bad.Fields[:len(bad.Fields)-1]
	bad.IntakeAt = time.Time{}
	bad.SyncedAt = time.Time{}
	badIssue := domain.Issue{ID: "iss-bad-create", ProjectID: "platform", Title: "Bad", Source: "github", SourceSnapshot: &bad}
	if err := s.PutSyncedIssue(badIssue); err == nil {
		t.Fatal("first sync stored a snapshot that fails Validate()")
	}
	if _, ok := s.Issue(badIssue.ID); ok {
		t.Fatal("rejected first sync still wrote the issue row")
	}
	if _, ok := s.SourceSnapshot(badIssue.ID); ok {
		t.Fatal("rejected first sync still wrote the snapshot row")
	}
	if _, ok := s.IssueSourceLink(badIssue.ID); ok {
		t.Fatal("rejected first sync still wrote the link row")
	}

	good := repoSourceSnapshot("github", "org-a", "repo-a", "9001", "Good")
	good.Provider = " GITHUB "
	good.Organization = " Org-A "
	good.Space = " Repo-A "
	good.WorkItemType = " Issue "
	good.ExternalID = " 9001 "
	good.IntakeAt = time.Time{}
	good.SyncedAt = time.Time{}
	goodIssue := domain.Issue{ID: "iss-good-create", ProjectID: "platform", Title: "Good", Source: "github", SourceSnapshot: &good}
	if err := s.PutSyncedIssue(goodIssue); err != nil {
		t.Fatalf("valid first sync: %v", err)
	}
	stored, ok := s.Issue(goodIssue.ID)
	if !ok || stored.SourceSnapshot == nil {
		t.Fatal("valid first sync did not store the snapshot")
	}
	if stored.SourceSnapshot.Provider != "github" || stored.SourceSnapshot.Organization != "org-a" ||
		stored.SourceSnapshot.Space != "repo-a" || stored.SourceSnapshot.WorkItemType != "issue" ||
		stored.SourceSnapshot.ExternalID != "9001" {
		t.Fatalf("first sync did not normalize the identity: %+v", stored.SourceSnapshot)
	}
	if stored.SourceSnapshot.IntakeAt.IsZero() || stored.SourceSnapshot.SyncedAt.IsZero() {
		t.Fatalf("first sync did not default the platform times: intake=%s synced=%s", stored.SourceSnapshot.IntakeAt, stored.SourceSnapshot.SyncedAt)
	}
	link, ok := s.IssueSourceLink(goodIssue.ID)
	if !ok || link.Provider != "github" || link.Organization != "org-a" || link.Space != "repo-a" ||
		link.WorkItemType != "issue" || link.ExternalID != "9001" {
		t.Fatalf("first sync link = %+v/%v", link, ok)
	}
}
