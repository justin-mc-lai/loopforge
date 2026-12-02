package repo

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"agentflow/internal/domain"
)

func repoSourceTime(hour int) *time.Time {
	t := time.Date(2026, 12, 2, hour, 0, 0, 0, time.UTC)
	return &t
}

func repoSourceInt(v int) *int { return &v }

// repoSourceSnapshot is an anonymous, valid snapshot used by the storage
// tests. The identity is explicit so cross-organization cases can change one
// scope field at a time.
func repoSourceSnapshot(provider, organization, space, externalID, title string) domain.IssueSourceSnapshot {
	return domain.IssueSourceSnapshot{
		SchemaVersion: domain.IssueSourceSnapshotSchemaVersion,
		Provider:      provider,
		Organization:  organization,
		Space:         space,
		WorkItemType:  "issue",
		ExternalID:    externalID,
		SerialNumber:  organization + "/" + space + "#" + externalID,
		URL:           "https://tracker.example/" + organization + "/" + space + "/" + externalID,
		Title:         title,
		Status:        domain.SourceStatus{ID: "open", Name: "Open", Category: "in_progress"},
		Priority:      domain.SourcePriority{Raw: "2", Display: "High", Normalized: "high"},
		People: domain.SourcePeople{
			Assignee: &domain.ExternalPerson{Provider: provider, Organization: organization, Space: space, ExternalID: "user-1", DisplayName: "Alex"},
			Creator:  &domain.ExternalPerson{Provider: provider, Organization: organization, Space: space, ExternalID: "user-2", DisplayName: "Blair"},
		},
		CreatedAt:       repoSourceTime(1),
		ModifiedAt:      repoSourceTime(2),
		StatusChangedAt: repoSourceTime(3),
		Description:     domain.SourceDescription{Format: "markdown", ContentHash: "sha256:source-body"},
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
			{Field: domain.SourceFieldModifier, State: domain.SourceCoverageEmpty},
			{Field: domain.SourceFieldVerifier, State: domain.SourceCoverageEmpty},
			{Field: domain.SourceFieldParticipants, State: domain.SourceCoverageEmpty},
			{Field: domain.SourceFieldCreatedAt, State: domain.SourceCoveragePresent},
			{Field: domain.SourceFieldModifiedAt, State: domain.SourceCoveragePresent},
			{Field: domain.SourceFieldStatusChangedAt, State: domain.SourceCoveragePresent},
			{Field: domain.SourceFieldDescription, State: domain.SourceCoveragePresent},
			{Field: domain.SourceFieldCommentCount, State: domain.SourceCoveragePresent},
			{Field: domain.SourceFieldAttachmentCount, State: domain.SourceCoverageEmpty},
		},
		CommentCount: repoSourceInt(3),
		IntakeAt:     *repoSourceTime(4),
		SyncedAt:     *repoSourceTime(5),
	}
}

func sourceLinkCount(t *testing.T, s *Store) int64 {
	t.Helper()
	var count int64
	if err := s.DB.Model(&issueSourceLinkRow{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	return count
}

func TestPutSyncedIssuePreservesLocalEditsAndSnapshot(t *testing.T) {
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	snapshot := repoSourceSnapshot("github", "org-a", "repo-a", "1001", "Source title")
	issue := domain.Issue{
		ID: "iss-source", ProjectID: "platform", Title: "Source title", Description: "source body",
		Status: "todo", AssigneeUserID: 7, Source: "github", SourceSnapshot: &snapshot,
	}
	if err := s.PutSyncedIssue(issue); err != nil {
		t.Fatal(err)
	}
	first, ok := s.Issue(issue.ID)
	if !ok || first.SourceSnapshot == nil {
		t.Fatalf("first sync did not store the snapshot: %+v", first)
	}

	// A local user clarifies and edits after the tracker snapshot was taken.
	first.Description = "locally clarified body"
	first.Status = "in_progress"
	first.AssigneeUserID = 9
	first.Clarification = domain.ClarificationAssessment{Summary: "local summary", Status: domain.ClarificationReady}
	if err := s.PutIssue(first); err != nil {
		t.Fatal(err)
	}

	stale := repoSourceSnapshot("github", "org-a", "repo-a", "1001", "Source title v2")
	stale.IntakeAt = time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	stale.SyncedAt = time.Date(2026, 12, 2, 6, 0, 0, 0, time.UTC)
	incoming := domain.Issue{
		ID: issue.ID, ProjectID: "platform", Title: "Source title v2", Description: "stale source body",
		Status: "todo", Source: "github", SourceSnapshot: &stale,
	}
	if err := s.PutSyncedIssue(incoming); err != nil {
		t.Fatal(err)
	}

	got, ok := s.Issue(issue.ID)
	if !ok {
		t.Fatal("synced issue disappeared")
	}
	if got.Title != "Source title v2" {
		t.Fatalf("source-owned title was not refreshed: %q", got.Title)
	}
	if got.Description != "locally clarified body" {
		t.Fatalf("sync wiped the local description: %q", got.Description)
	}
	if got.Status != "in_progress" {
		t.Fatalf("sync changed the local status: %q", got.Status)
	}
	if got.AssigneeUserID != 9 {
		t.Fatalf("sync changed the platform execution owner: %d", got.AssigneeUserID)
	}
	if got.Clarification.Summary != "local summary" || got.Clarification.Status != domain.ClarificationReady {
		t.Fatalf("sync wiped clarification: %+v", got.Clarification)
	}
	if got.SourceSnapshot == nil || got.SourceSnapshot.Title != "Source title v2" {
		t.Fatalf("sync did not refresh the source snapshot: %+v", got.SourceSnapshot)
	}
	if !got.SourceSnapshot.IntakeAt.Equal(*repoSourceTime(4)) {
		t.Fatalf("sync changed the platform-owned intake time: %s", got.SourceSnapshot.IntakeAt)
	}
	if got.SourceSnapshot.SyncedAt != stale.SyncedAt {
		t.Fatalf("sync changed the connector-owned syncedAt: %s", got.SourceSnapshot.SyncedAt)
	}
	if _, ok := s.IssueSourceLink(issue.ID); !ok {
		t.Fatal("sync removed the stable source link")
	}
}

func TestPutSyncedIssueNilSnapshotKeepsStoredSnapshot(t *testing.T) {
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	snapshot := repoSourceSnapshot("github", "org-a", "repo-a", "2001", "Original")
	issue := domain.Issue{ID: "iss-nil-snapshot", ProjectID: "platform", Title: "Original", Description: "local working copy", Source: "github", SourceSnapshot: &snapshot}
	if err := s.PutSyncedIssue(issue); err != nil {
		t.Fatal(err)
	}
	before, _ := s.Issue(issue.ID)

	if err := s.PutSyncedIssue(domain.Issue{ID: issue.ID, ProjectID: "platform", Title: "Updated title", Description: "", Source: "github"}); err != nil {
		t.Fatal(err)
	}
	after, _ := s.Issue(issue.ID)
	if after.SourceSnapshot == nil || !reflect.DeepEqual(before.SourceSnapshot, after.SourceSnapshot) {
		t.Fatalf("nil incoming snapshot erased the stored snapshot:\nbefore %+v\nafter  %+v", before.SourceSnapshot, after.SourceSnapshot)
	}
	if after.Description != "local working copy" {
		t.Fatalf("nil snapshot sync wiped the local description: %q", after.Description)
	}
	if after.Title != "Updated title" {
		t.Fatalf("legacy metadata refresh was lost: %q", after.Title)
	}
	if _, ok := s.IssueSourceLink(issue.ID); !ok {
		t.Fatal("nil snapshot sync removed the stored link")
	}

	replacement := repoSourceSnapshot("github", "org-a", "repo-a", "2001", "Replaced")
	if err := s.PutSyncedIssue(domain.Issue{ID: issue.ID, ProjectID: "platform", Title: "Replaced", Source: "github", SourceSnapshot: &replacement}); err != nil {
		t.Fatal(err)
	}
	replaced, _ := s.Issue(issue.ID)
	if replaced.SourceSnapshot == nil || replaced.SourceSnapshot.Title != "Replaced" {
		t.Fatalf("explicit replacement did not update the snapshot: %+v", replaced.SourceSnapshot)
	}

	// An ordinary PutIssue with no snapshot preserves the connector data; a
	// reconciler reading the lean Issues() projection cannot erase it.
	replaced.SourceSnapshot = nil
	if err := s.PutIssue(replaced); err != nil {
		t.Fatal(err)
	}
	kept, _ := s.Issue(issue.ID)
	if kept.SourceSnapshot == nil {
		t.Fatal("PutIssue without a snapshot erased the stored snapshot")
	}
	if _, ok := s.IssueSourceLink(issue.ID); !ok {
		t.Fatal("PutIssue without a snapshot removed the stored link")
	}

	// Clearing is explicit and removes the snapshot and the link together.
	if err := s.ClearIssueSource(issue.ID); err != nil {
		t.Fatal(err)
	}
	cleared, _ := s.Issue(issue.ID)
	if cleared.SourceSnapshot != nil {
		t.Fatalf("ClearIssueSource left the snapshot: %+v", cleared.SourceSnapshot)
	}
	if _, ok := s.IssueSourceLink(issue.ID); ok {
		t.Fatal("ClearIssueSource left the stable source link")
	}
	if err := s.ClearIssueSource("iss-missing"); !errors.Is(err, ErrIssueNotFound) {
		t.Fatalf("ClearIssueSource on a missing issue = %v, want ErrIssueNotFound", err)
	}
}

func TestIssueSourceLinkIsIdempotentAndScoped(t *testing.T) {
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	snapshot := repoSourceSnapshot("GITHUB", "Org-A", "Repo-A", "3001", "Scoped")
	issue := domain.Issue{ID: "iss-link-a", ProjectID: "platform", Title: "Scoped", Source: "github", SourceSnapshot: &snapshot}
	if err := s.PutSyncedIssue(issue); err != nil {
		t.Fatal(err)
	}
	before, _ := s.IssueSourceLink(issue.ID)

	// Re-import must converge on one row and keep the first link time.
	if err := s.PutSyncedIssue(issue); err != nil {
		t.Fatal(err)
	}
	if count := sourceLinkCount(t, s); count != 1 {
		t.Fatalf("idempotent re-import created %d link rows, want 1", count)
	}
	after, ok := s.IssueSourceLink(issue.ID)
	if !ok {
		t.Fatal("link missing after re-import")
	}
	if !after.CreatedAt.Equal(before.CreatedAt) {
		t.Fatalf("re-import changed createdAt: %s -> %s", before.CreatedAt, after.CreatedAt)
	}
	if after.Provider != "github" || after.Organization != "org-a" || after.Space != "repo-a" ||
		after.WorkItemType != "issue" || after.ExternalID != "3001" {
		t.Fatalf("link was not normalized: %+v", after)
	}
	key := domain.IssueSourceKey{Provider: "github", Organization: "org-a", Space: "repo-a", WorkItemType: "issue", ExternalID: "3001"}
	byKey, ok := s.IssueBySourceKey(key)
	if !ok || byKey.ID != issue.ID {
		t.Fatalf("IssueBySourceKey = %+v/%v, want %s", byKey, ok, issue.ID)
	}

	// Same serial in another organization and another space stays distinct.
	otherOrg := repoSourceSnapshot("github", "org-b", "repo-a", "3001", "Other org")
	otherOrgIssue := domain.Issue{ID: "iss-link-org-b", ProjectID: "platform", Title: "Other org", Source: "github", SourceSnapshot: &otherOrg}
	if err := s.PutSyncedIssue(otherOrgIssue); err != nil {
		t.Fatal(err)
	}
	otherSpace := repoSourceSnapshot("github", "org-a", "repo-b", "3001", "Other space")
	otherSpaceIssue := domain.Issue{ID: "iss-link-space-b", ProjectID: "platform", Title: "Other space", Source: "github", SourceSnapshot: &otherSpace}
	if err := s.PutSyncedIssue(otherSpaceIssue); err != nil {
		t.Fatal(err)
	}
	if count := sourceLinkCount(t, s); count != 3 {
		t.Fatalf("scoped links = %d rows, want 3", count)
	}
	if byKey, _ := s.IssueBySourceKey(key); byKey.ID != issue.ID {
		t.Fatalf("org/space variants stole the original key: %+v", byKey)
	}

	// A second issue claiming the same identity is a conflict, and the failed
	// sync must not leave a half-written issue behind.
	conflict := repoSourceSnapshot("github", "org-a", "repo-a", "3001", "Duplicate")
	conflictIssue := domain.Issue{ID: "iss-link-conflict", ProjectID: "platform", Title: "Duplicate", Source: "github", SourceSnapshot: &conflict}
	err = s.PutSyncedIssue(conflictIssue)
	if !errors.Is(err, ErrIssueSourceKeyConflict) {
		t.Fatalf("duplicate source key error = %v, want ErrIssueSourceKeyConflict", err)
	}
	if _, ok := s.Issue(conflictIssue.ID); ok {
		t.Fatal("conflicting sync wrote the issue despite the link failure")
	}
	if count := sourceLinkCount(t, s); count != 3 {
		t.Fatalf("conflict changed link rows: %d", count)
	}

	// Re-linking the original issue to a new key updates its one row.
	moved := repoSourceSnapshot("github", "org-a", "repo-a", "3002", "Moved")
	if err := s.PutSyncedIssue(domain.Issue{ID: issue.ID, ProjectID: "platform", Title: "Moved", Source: "github", SourceSnapshot: &moved}); err != nil {
		t.Fatal(err)
	}
	movedKey := domain.IssueSourceKey{Provider: "github", Organization: "org-a", Space: "repo-a", WorkItemType: "issue", ExternalID: "3002"}
	if got, ok := s.IssueBySourceKey(movedKey); !ok || got.ID != issue.ID {
		t.Fatalf("relinked key did not resolve: %+v/%v", got, ok)
	}
	if _, ok := s.IssueBySourceKey(key); ok {
		t.Fatal("old key still resolves after an explicit re-link")
	}
	if count := sourceLinkCount(t, s); count != 3 {
		t.Fatalf("re-link changed link row count: %d", count)
	}
}

func TestLegacyIssueSyncBehaviorIsUnchanged(t *testing.T) {
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	issue := domain.Issue{ID: "iss-legacy", ProjectID: "platform", Title: "Legacy", Description: "legacy body", Status: "in_progress", Source: "tapd"}
	if err := s.PutIssue(issue); err != nil {
		t.Fatal(err)
	}
	sync := domain.Issue{ID: issue.ID, ProjectID: "platform", Title: "Legacy v2", Description: "tracker body", Status: "todo", Source: "tapd"}
	if err := s.PutSyncedIssue(sync); err != nil {
		t.Fatal(err)
	}
	got, ok := s.Issue(issue.ID)
	if !ok {
		t.Fatal("legacy issue disappeared")
	}
	if got.Title != "Legacy v2" || got.Description != "tracker body" {
		t.Fatalf("legacy tracker refresh changed: title=%q description=%q", got.Title, got.Description)
	}
	if got.Status != "in_progress" {
		t.Fatalf("legacy sync changed local status: %q", got.Status)
	}
	if got.SourceSnapshot != nil {
		t.Fatalf("legacy issue grew a snapshot: %+v", got.SourceSnapshot)
	}
	if _, ok := s.IssueSourceLink(issue.ID); ok {
		t.Fatal("legacy issue grew a source link")
	}
}

func TestDeleteIssueRemovesSourceLink(t *testing.T) {
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	snapshot := repoSourceSnapshot("github", "org-a", "repo-a", "4001", "Delete me")
	issue := domain.Issue{ID: "iss-delete-link", ProjectID: "platform", Title: "Delete me", Source: "github", SourceSnapshot: &snapshot}
	if err := s.PutSyncedIssue(issue); err != nil {
		t.Fatal(err)
	}
	key, _ := snapshot.Key()
	if err := s.DeleteIssue(issue.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.IssueSourceLink(issue.ID); ok {
		t.Fatal("deleted issue left its source link behind")
	}
	if _, ok := s.IssueBySourceKey(key); ok {
		t.Fatal("deleted issue still resolves through its old key")
	}
	// The freed key can be imported again without a conflict.
	if err := s.PutSyncedIssue(issue); err != nil {
		t.Fatalf("re-import after delete: %v", err)
	}
}

func TestIssueSnapshotIsStoredOutsideTheListPayload(t *testing.T) {
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	snapshot := repoSourceSnapshot("github", "org-a", "repo-a", "5001", "List title")
	issue := domain.Issue{
		ID: "iss-list-lite", ProjectID: "platform", Number: 9, Title: "List title", Description: "list body",
		Status: "todo", AssigneeUserID: 7, Source: "github",
		ExternalRef:    &domain.ExternalRef{Source: "github", ExternalID: "5001", ExternalState: "open"},
		SourceSnapshot: &snapshot,
	}
	if err := s.PutSyncedIssue(issue); err != nil {
		t.Fatal(err)
	}

	detail, ok := s.Issue(issue.ID)
	if !ok || detail.SourceSnapshot == nil {
		t.Fatal("Issue() must attach the stored snapshot")
	}
	lite, ok := findIssue(s.Issues(), issue.ID)
	if !ok {
		t.Fatal("Issues() lost the issue")
	}
	if lite.SourceSnapshot != nil {
		t.Fatalf("Issues() decoded the snapshot: %+v", lite.SourceSnapshot)
	}
	if lite.Title != "List title" || lite.Description != "list body" || lite.AssigneeUserID != 7 ||
		lite.Number != 9 || lite.ExternalRef == nil || lite.ExternalRef.ExternalID != "5001" ||
		lite.UpdatedAt.IsZero() {
		t.Fatalf("Issues() lost fields: %+v", lite)
	}
	all, err := s.IssuesWithSourceSnapshotsStrict()
	if err != nil {
		t.Fatal(err)
	}
	full, ok := findIssue(all, issue.ID)
	if !ok || full.SourceSnapshot == nil || full.SourceSnapshot.Title != "List title" {
		t.Fatalf("IssuesWithSourceSnapshotsStrict() did not attach the snapshot: %+v", full.SourceSnapshot)
	}
}

func findIssue(issues []domain.Issue, id string) (domain.Issue, bool) {
	for _, issue := range issues {
		if issue.ID == id {
			return issue, true
		}
	}
	return domain.Issue{}, false
}

func TestPutIssueSourceLinkRejectsInvalidAndPreservesCreatedAt(t *testing.T) {
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	if err := s.PutIssueSourceLink(domain.IssueSourceLink{IssueID: "iss-x"}); err == nil {
		t.Fatal("link without a source key must be rejected")
	}
	if err := s.PutIssue(domain.Issue{ID: "iss-x", ProjectID: "platform", Title: "Link target"}); err != nil {
		t.Fatal(err)
	}
	link := domain.IssueSourceLink{
		IssueID: "iss-x",
		IssueSourceKey: domain.IssueSourceKey{
			Provider: "github", Organization: "org-a", Space: "repo-a", WorkItemType: "issue", ExternalID: "42",
		},
	}
	if err := s.PutIssueSourceLink(link); err != nil {
		t.Fatal(err)
	}
	first, _ := s.IssueSourceLink("iss-x")
	time.Sleep(2 * time.Millisecond)
	if err := s.PutIssueSourceLink(link); err != nil {
		t.Fatal(err)
	}
	second, _ := s.IssueSourceLink("iss-x")
	if !second.CreatedAt.Equal(first.CreatedAt) {
		t.Fatalf("explicit upsert changed createdAt: %s -> %s", first.CreatedAt, second.CreatedAt)
	}
	if second.UpdatedAt.Before(first.UpdatedAt) {
		t.Fatalf("explicit upsert moved updatedAt backwards: %s -> %s", first.UpdatedAt, second.UpdatedAt)
	}
	if count := sourceLinkCount(t, s); count != 1 {
		t.Fatalf("explicit upsert rows = %d, want 1", count)
	}
}
