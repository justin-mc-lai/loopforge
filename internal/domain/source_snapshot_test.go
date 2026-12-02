package domain

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func sourceTime(hour int) *time.Time {
	t := time.Date(2026, 12, 2, hour, 0, 0, 0, time.UTC)
	return &t
}

func sourceInt(v int) *int { return &v }

func withCoverage(snapshot IssueSourceSnapshot, field string, state SourceCoverage) IssueSourceSnapshot {
	for i := range snapshot.Fields {
		if snapshot.Fields[i].Field == field {
			snapshot.Fields[i].State = state
		}
	}
	return snapshot
}

func sourceSnapshotFixture() IssueSourceSnapshot {
	return IssueSourceSnapshot{
		SchemaVersion: IssueSourceSnapshotSchemaVersion,
		Provider:      "github",
		Organization:  "example-org",
		Space:         "example-repo",
		WorkItemType:  "issue",
		ExternalID:    "node-1001",
		SerialNumber:  "example-org/example-repo#12",
		URL:           "https://github.example/example-org/example-repo/issues/12",
		Title:         "Fix the widget",
		Status:        SourceStatus{ID: "open", Name: "Open", Category: "in_progress"},
		Priority:      SourcePriority{Raw: "2", Display: "High", Normalized: "high"},
		People: SourcePeople{
			Assignee: &ExternalPerson{Provider: "github", Organization: "example-org", Space: "example-repo", ExternalID: "user-1", DisplayName: "Alex"},
			Creator:  &ExternalPerson{Provider: "github", Organization: "example-org", Space: "example-repo", ExternalID: "user-2", DisplayName: "Blair"},
			Modifier: &ExternalPerson{Provider: "github", Organization: "example-org", Space: "example-repo", ExternalID: "user-3", DisplayName: "Casey"},
			Verifier: &ExternalPerson{Provider: "github", Organization: "example-org", Space: "example-repo", ExternalID: "user-4", DisplayName: "Drew"},
			Participants: []ExternalPerson{
				{Provider: "github", Organization: "example-org", Space: "example-repo", ExternalID: "user-5", DisplayName: "Evan"},
			},
		},
		CreatedAt:       sourceTime(2),
		ModifiedAt:      sourceTime(3),
		StatusChangedAt: sourceTime(4),
		Description:     SourceDescription{Format: "markdown", ContentHash: "sha256:6f1c"},
		Fields: []SourceFieldCoverage{
			{Field: SourceFieldOrganization, State: SourceCoveragePresent},
			{Field: SourceFieldSpace, State: SourceCoveragePresent},
			{Field: SourceFieldSerialNumber, State: SourceCoveragePresent},
			{Field: SourceFieldURL, State: SourceCoveragePresent},
			{Field: SourceFieldTitle, State: SourceCoveragePresent},
			{Field: SourceFieldStatus, State: SourceCoveragePresent},
			{Field: SourceFieldPriority, State: SourceCoveragePresent},
			{Field: SourceFieldAssignee, State: SourceCoveragePresent},
			{Field: SourceFieldCreator, State: SourceCoveragePresent},
			{Field: SourceFieldModifier, State: SourceCoveragePresent},
			{Field: SourceFieldVerifier, State: SourceCoveragePresent},
			{Field: SourceFieldParticipants, State: SourceCoveragePresent},
			{Field: SourceFieldCreatedAt, State: SourceCoveragePresent},
			{Field: SourceFieldModifiedAt, State: SourceCoveragePresent},
			{Field: SourceFieldStatusChangedAt, State: SourceCoveragePresent},
			{Field: SourceFieldDescription, State: SourceCoveragePresent},
			{Field: SourceFieldCommentCount, State: SourceCoveragePresent},
			{Field: SourceFieldAttachmentCount, State: SourceCoveragePresent},
		},
		CommentCount:    sourceInt(3),
		AttachmentCount: sourceInt(1),
		IntakeAt:        *sourceTime(5),
		SyncedAt:        *sourceTime(6),
	}
}

func TestIssueSourceSnapshotJSONRoundTrip(t *testing.T) {
	snapshot := sourceSnapshotFixture()
	raw, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	var decoded IssueSourceSnapshot
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(snapshot, decoded) {
		t.Fatalf("snapshot round-trip changed:\nwant %+v\ngot  %+v", snapshot, decoded)
	}

	issue := Issue{ID: "iss-1", ProjectID: "platform", Title: "Fix the widget", SourceSnapshot: &snapshot}
	raw, err = json.Marshal(issue)
	if err != nil {
		t.Fatal(err)
	}
	var issueDecoded Issue
	if err := json.Unmarshal(raw, &issueDecoded); err != nil {
		t.Fatal(err)
	}
	if issueDecoded.SourceSnapshot == nil || !reflect.DeepEqual(*issueDecoded.SourceSnapshot, snapshot) {
		t.Fatalf("issue sourceSnapshot round-trip failed: %+v", issueDecoded.SourceSnapshot)
	}

	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if _, ok := fields["sourceSnapshot"]; !ok {
		t.Fatal("issue JSON must carry sourceSnapshot")
	}
}

func TestIssueSourceSnapshotCoverageNeverDefaults(t *testing.T) {
	snapshot := sourceSnapshotFixture()
	if err := snapshot.Validate(); err != nil {
		t.Fatalf("valid fixture rejected: %v", err)
	}

	unreadable := sourceSnapshotFixture()
	unreadable.Status = SourceStatus{}
	unreadable.Priority = SourcePriority{}
	unreadable.People.Assignee = nil
	unreadable.People.Creator = nil
	unreadable.People.Modifier = nil
	unreadable.People.Verifier = nil
	unreadable.People.Participants = nil
	unreadable.CreatedAt = nil
	unreadable.ModifiedAt = nil
	unreadable.StatusChangedAt = nil
	unreadable.Description = SourceDescription{}
	unreadable.CommentCount = nil
	unreadable.AttachmentCount = nil
	for _, field := range []string{
		SourceFieldStatus, SourceFieldPriority, SourceFieldAssignee, SourceFieldCreator,
		SourceFieldModifier, SourceFieldVerifier, SourceFieldParticipants,
		SourceFieldCreatedAt, SourceFieldModifiedAt, SourceFieldStatusChangedAt,
		SourceFieldDescription, SourceFieldCommentCount, SourceFieldAttachmentCount,
	} {
		unreadable = withCoverage(unreadable, field, SourceCoverageUnavailable)
	}
	if err := unreadable.Validate(); err != nil {
		t.Fatalf("explicit unavailable coverage must validate: %v", err)
	}
	if state, ok := unreadable.Coverage(SourceFieldStatus); !ok || state != SourceCoverageUnavailable {
		t.Fatalf("coverage lookup = %q/%v, want unavailable/true", state, ok)
	}

	missing := sourceSnapshotFixture()
	missing.Fields = missing.Fields[:len(missing.Fields)-1]
	if err := missing.Validate(); err == nil || !strings.Contains(err.Error(), "missing coverage") {
		t.Fatalf("missing coverage must fail validation, got %v", err)
	}

	silentDefault := sourceSnapshotFixture()
	silentDefault = withCoverage(silentDefault, SourceFieldPriority, SourceCoverageUnavailable)
	if err := silentDefault.Validate(); err == nil || !strings.Contains(err.Error(), "priority") {
		t.Fatalf("unavailable field with a value must fail validation, got %v", err)
	}

	unknownState := sourceSnapshotFixture()
	unknownState.Fields[0].State = "maybe"
	if err := unknownState.Validate(); err == nil {
		t.Fatal("unknown coverage state must fail validation")
	}

	presentButEmpty := sourceSnapshotFixture()
	presentButEmpty.Title = ""
	if err := presentButEmpty.Validate(); err == nil || !strings.Contains(err.Error(), "title") {
		t.Fatalf("present but empty title must fail validation, got %v", err)
	}

	descriptionMissingHash := sourceSnapshotFixture()
	descriptionMissingHash.Description.ContentHash = ""
	if err := descriptionMissingHash.Validate(); err == nil {
		t.Fatal("description without content hash must fail validation")
	}
}

func TestExternalPersonIdentityIsNotDisplayName(t *testing.T) {
	first := ExternalPerson{Provider: "github", Organization: "example-org", Space: "repo-a", ExternalID: "user-1", DisplayName: "Sam"}
	second := ExternalPerson{Provider: "github", Organization: "example-org", Space: "repo-a", ExternalID: "user-2", DisplayName: "Sam"}
	if first.Key() == second.Key() {
		t.Fatal("same display name must not collapse two external people")
	}
	if first.Key().ExternalID != "user-1" {
		t.Fatalf("person key lost external ID: %+v", first.Key())
	}

	nameOnly := ExternalPerson{Provider: "github", DisplayName: "Sam"}
	if err := nameOnly.Validate(); err == nil {
		t.Fatal("display name alone must not identify a person")
	}

	snapshot := sourceSnapshotFixture()
	snapshot.People.Assignee = &ExternalPerson{Provider: "github", DisplayName: "Sam"}
	if err := snapshot.Validate(); err == nil {
		t.Fatal("snapshot with a name-only assignee must fail validation")
	}

	duplicate := sourceSnapshotFixture()
	duplicate.People.Participants = append(duplicate.People.Participants, duplicate.People.Participants[0])
	if err := duplicate.Validate(); err == nil {
		t.Fatal("duplicate participant identity must fail validation")
	}
}

func TestIssueSourceKeyScope(t *testing.T) {
	left := IssueSourceKey{Provider: "GitHub", Organization: "Org-A", Space: "Repo-A", WorkItemType: "Issue", ExternalID: "Ext-1"}
	right := IssueSourceKey{Provider: "github", Organization: "org-a", Space: "repo-a", WorkItemType: "issue", ExternalID: "Ext-1"}
	if left.Normalized() != (IssueSourceKey{Provider: "github", Organization: "org-a", Space: "repo-a", WorkItemType: "issue", ExternalID: "Ext-1"}) {
		t.Fatalf("unexpected normalization: %+v", left.Normalized())
	}
	if left.Normalized() != right.Normalized() {
		t.Fatal("provider scope and type are case-insensitive; external ID keeps its case")
	}

	otherOrg := left
	otherOrg.Organization = "org-b"
	if left.Normalized() == otherOrg.Normalized() {
		t.Fatal("same external ID in two organizations must be distinct")
	}
	otherSpace := left
	otherSpace.Space = "repo-b"
	if left.Normalized() == otherSpace.Normalized() {
		t.Fatal("same external ID in two spaces must be distinct")
	}

	for _, invalid := range []IssueSourceKey{
		{Organization: "org", Space: "repo", WorkItemType: "issue", ExternalID: "1"},
		{Provider: "github", Space: "repo", ExternalID: "1"},
		{Provider: "github", Space: "repo", WorkItemType: "issue"},
	} {
		if invalid.Valid() {
			t.Fatalf("incomplete key accepted: %+v", invalid)
		}
	}

	link, ok := NewIssueSourceLink("iss-1", sourceSnapshotFixture(), time.Date(2026, 12, 2, 7, 0, 0, 0, time.UTC))
	if !ok {
		t.Fatal("fixture snapshot must produce a link")
	}
	if link.Provider != "github" || link.Organization != "example-org" || link.Space != "example-repo" ||
		link.WorkItemType != "issue" || link.ExternalID != "node-1001" || link.IssueID != "iss-1" {
		t.Fatalf("unexpected link: %+v", link)
	}
}

func TestIssueSourceSnapshotSchemaVersionAndRepositories(t *testing.T) {
	snapshot := sourceSnapshotFixture()
	snapshot.SchemaVersion = 0
	if err := snapshot.Validate(); err == nil {
		t.Fatal("schemaVersion 0 must fail validation")
	}
	snapshot.SchemaVersion = IssueSourceSnapshotSchemaVersion + 1
	if err := snapshot.Validate(); err == nil {
		t.Fatal("unsupported schemaVersion must fail validation")
	}

	// The link key has no repository field. Two local issues in different
	// repositories cannot make the same source key legitimate; the second
	// link write is a conflict, tested in the repo package.
	key, ok := sourceSnapshotFixture().Key()
	if !ok {
		t.Fatal("fixture snapshot key must be valid")
	}
	raw, err := json.Marshal(key)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "repo") && strings.Contains(string(raw), "repository") {
		t.Fatalf("source key must not carry a target repository: %s", raw)
	}
}
