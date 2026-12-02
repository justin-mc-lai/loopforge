package domain

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

// SourceCoverage records how one source field was read. A value is only
// trusted when its coverage says it was actually read: present or empty.
// absent, unavailable and unsupported are different facts and never fall back
// to a zero value that looks like real source data.
type SourceCoverage string

const (
	// SourceCoveragePresent means the source returned a non-empty value.
	SourceCoveragePresent SourceCoverage = "present"
	// SourceCoverageEmpty means the source returned the field and its value is
	// legitimately empty (no assignee, empty body, zero comments).
	SourceCoverageEmpty SourceCoverage = "empty"
	// SourceCoverageAbsent means this source has no such field.
	SourceCoverageAbsent SourceCoverage = "absent"
	// SourceCoverageUnavailable means the field exists but this read could not
	// obtain it (permission, partial page, transient failure).
	SourceCoverageUnavailable SourceCoverage = "unavailable"
	// SourceCoverageUnsupported means the provider has the concept but this
	// connector version does not map it yet.
	SourceCoverageUnsupported SourceCoverage = "unsupported"
)

func (c SourceCoverage) Known() bool {
	switch c {
	case SourceCoveragePresent, SourceCoverageEmpty, SourceCoverageAbsent, SourceCoverageUnavailable, SourceCoverageUnsupported:
		return true
	}
	return false
}

// SourceFieldCoverage is one row of the snapshot's field-coverage list.
type SourceFieldCoverage struct {
	Field  string         `json:"field"`
	State  SourceCoverage `json:"state"`
	Detail string         `json:"detail,omitempty"`
}

// Coverage field names are part of the P01 contract consumed by later
// connector PRs. Keep them stable and add new names instead of renaming.
const (
	SourceFieldOrganization    = "organization"
	SourceFieldSpace           = "space"
	SourceFieldSerialNumber    = "serialNumber"
	SourceFieldURL             = "url"
	SourceFieldTitle           = "title"
	SourceFieldStatus          = "status"
	SourceFieldPriority        = "priority"
	SourceFieldAssignee        = "people.assignee"
	SourceFieldCreator         = "people.creator"
	SourceFieldModifier        = "people.modifier"
	SourceFieldVerifier        = "people.verifier"
	SourceFieldParticipants    = "people.participants"
	SourceFieldCreatedAt       = "createdAt"
	SourceFieldModifiedAt      = "modifiedAt"
	SourceFieldStatusChangedAt = "statusChangedAt"
	SourceFieldDescription     = "description"
	SourceFieldCommentCount    = "commentCount"
	SourceFieldAttachmentCount = "attachmentCount"
)

var sourceSnapshotRequiredCoverage = []string{
	SourceFieldOrganization,
	SourceFieldSpace,
	SourceFieldSerialNumber,
	SourceFieldURL,
	SourceFieldTitle,
	SourceFieldStatus,
	SourceFieldPriority,
	SourceFieldAssignee,
	SourceFieldCreator,
	SourceFieldModifier,
	SourceFieldVerifier,
	SourceFieldParticipants,
	SourceFieldCreatedAt,
	SourceFieldModifiedAt,
	SourceFieldStatusChangedAt,
	SourceFieldDescription,
	SourceFieldCommentCount,
	SourceFieldAttachmentCount,
}

// IssueSourceSnapshotSchemaVersion is the wire version of IssueSourceSnapshot.
const IssueSourceSnapshotSchemaVersion = 1

// IssueSourceSnapshot is the read-only snapshot of one external work item.
// It is owned by the source connector: platform fields (status, execution
// owner, clarification, delivery) never come from here. External people stay
// external; a person is identified by provider/scope/external user ID, never
// by a display name.
type IssueSourceSnapshot struct {
	SchemaVersion int    `json:"schemaVersion"`
	Provider      string `json:"provider"`
	Organization  string `json:"organization,omitempty"`
	Space         string `json:"space,omitempty"`
	WorkItemType  string `json:"workItemType"`
	ExternalID    string `json:"externalId"`
	SerialNumber  string `json:"serialNumber,omitempty"`
	URL           string `json:"url,omitempty"`
	Title         string `json:"title,omitempty"`

	Status   SourceStatus   `json:"status"`
	Priority SourcePriority `json:"priority"`
	People   SourcePeople   `json:"people"`

	CreatedAt       *time.Time `json:"createdAt,omitempty"`
	ModifiedAt      *time.Time `json:"modifiedAt,omitempty"`
	StatusChangedAt *time.Time `json:"statusChangedAt,omitempty"`

	Description SourceDescription `json:"description"`

	// Fields is the explicit coverage list for every required source field.
	// Missing coverage is a contract error, not an invitation to default.
	Fields []SourceFieldCoverage `json:"fields"`

	CommentCount    *int `json:"commentCount,omitempty"`
	AttachmentCount *int `json:"attachmentCount,omitempty"`

	// IntakeAt is when the platform first stored this source. SyncedAt is the
	// connector's successful read time. Both are platform-owned.
	IntakeAt time.Time `json:"intakeAt"`
	SyncedAt time.Time `json:"syncedAt"`
}

// SourceStatus keeps the source's own status identity separate from the
// platform status. Category is the source's category, not a platform value.
type SourceStatus struct {
	ID       string `json:"id,omitempty"`
	Name     string `json:"name,omitempty"`
	Category string `json:"category,omitempty"`
}

// SourcePriority keeps the raw source identifier beside its display text and
// the normalized platform value. Normalized stays empty when the mapping is
// unknown; it is never guessed.
type SourcePriority struct {
	Raw        string `json:"raw,omitempty"`
	Display    string `json:"display,omitempty"`
	Normalized string `json:"normalized,omitempty"`
}

// SourceDescription stores how the source body was read and the hash of the
// raw source content. The body itself stays in the platform Description.
type SourceDescription struct {
	Format      string `json:"format,omitempty"` // markdown, html, plain
	ContentHash string `json:"contentHash,omitempty"`
}

// SourcePeople holds the external people referenced by the source item.
// Nil means the field's coverage state is empty, absent, unavailable or
// unsupported; a non-nil person must carry a stable external ID.
type SourcePeople struct {
	Assignee     *ExternalPerson  `json:"assignee,omitempty"`
	Creator      *ExternalPerson  `json:"creator,omitempty"`
	Modifier     *ExternalPerson  `json:"modifier,omitempty"`
	Verifier     *ExternalPerson  `json:"verifier,omitempty"`
	Participants []ExternalPerson `json:"participants,omitempty"`
}

// ExternalPersonKey is the only person identity. DisplayName is never part of
// it: two people with the same display name in the same scope are distinct.
type ExternalPersonKey struct {
	Provider     string
	Organization string
	Space        string
	ExternalID   string
}

// ExternalPerson is one person as the source reports them. DisplayName is a
// snapshot for display only; AvatarURL is a reference, not embedded bytes.
type ExternalPerson struct {
	Provider     string `json:"provider"`
	Organization string `json:"organization,omitempty"`
	Space        string `json:"space,omitempty"`
	ExternalID   string `json:"externalId"`
	DisplayName  string `json:"displayName,omitempty"`
	AvatarURL    string `json:"avatarUrl,omitempty"`
}

func (p ExternalPerson) Key() ExternalPersonKey {
	return ExternalPersonKey{
		Provider:     normalizeSourceScope(p.Provider),
		Organization: normalizeSourceScope(p.Organization),
		Space:        normalizeSourceScope(p.Space),
		ExternalID:   strings.TrimSpace(p.ExternalID),
	}
}

// Validate rejects a person without a stable external ID. A display name
// alone is not an identity. AvatarURL is a reference the renderer may load, so
// it must be an absolute http(s) URL, never javascript: or data:.
func (p ExternalPerson) Validate() error {
	if strings.TrimSpace(p.Provider) == "" {
		return fmt.Errorf("external person %q has no provider", p.DisplayName)
	}
	if strings.TrimSpace(p.ExternalID) == "" {
		return fmt.Errorf("external person %q has no externalId; a display name does not identify a person", p.DisplayName)
	}
	if err := validateSourceWebURL(p.AvatarURL); err != nil {
		return fmt.Errorf("external person %q avatarUrl: %w", p.DisplayName, err)
	}
	return nil
}

// validateSourceWebURL accepts an empty optional URL and absolute http(s) URLs
// only. A connector must not smuggle a script or data URL into a value the
// renderer treats as a link.
func validateSourceWebURL(value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return fmt.Errorf("unsupported URL %q: only absolute http and https URLs are allowed", value)
	}
	return nil
}

// IssueSourceKey is the stable external identity shared by the snapshot and
// the issue_source_links row. It never contains the target repository: the
// same source item may be delivered to any number of local projects.
type IssueSourceKey struct {
	Provider     string `json:"provider"`
	Organization string `json:"organization,omitempty"`
	Space        string `json:"space,omitempty"`
	WorkItemType string `json:"workItemType"`
	ExternalID   string `json:"externalId"`
}

// Normalized lowercases provider scope and work-item type because those names
// are case-insensitive at every supported provider, and trims whitespace.
// ExternalID keeps its case: some providers issue case-sensitive IDs.
func (k IssueSourceKey) Normalized() IssueSourceKey {
	return IssueSourceKey{
		Provider:     normalizeSourceScope(k.Provider),
		Organization: normalizeSourceScope(k.Organization),
		Space:        normalizeSourceScope(k.Space),
		WorkItemType: normalizeSourceScope(k.WorkItemType),
		ExternalID:   strings.TrimSpace(k.ExternalID),
	}
}

func (k IssueSourceKey) Valid() bool {
	n := k.Normalized()
	return n.Provider != "" && n.WorkItemType != "" && n.ExternalID != ""
}

func normalizeSourceScope(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

// Key returns the stable link key for this snapshot.
func (s IssueSourceSnapshot) Key() (IssueSourceKey, bool) {
	k := IssueSourceKey{
		Provider:     s.Provider,
		Organization: s.Organization,
		Space:        s.Space,
		WorkItemType: s.WorkItemType,
		ExternalID:   s.ExternalID,
	}.Normalized()
	return k, k.Valid()
}

// IssueSourceLink is the stable mapping from an external identity to exactly
// one local issue. CreatedAt is the first link time; UpdatedAt follows the
// last idempotent refresh.
type IssueSourceLink struct {
	IssueID string `json:"issueId"`
	IssueSourceKey
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// NewIssueSourceLink builds a link for a complete snapshot identity.
func NewIssueSourceLink(issueID string, snapshot IssueSourceSnapshot, now time.Time) (IssueSourceLink, bool) {
	issueID = strings.TrimSpace(issueID)
	key, ok := snapshot.Key()
	if issueID == "" || !ok {
		return IssueSourceLink{}, false
	}
	now = now.UTC()
	return IssueSourceLink{IssueID: issueID, IssueSourceKey: key, CreatedAt: now, UpdatedAt: now}, true
}

// Coverage returns the recorded state for one field name.
func (s IssueSourceSnapshot) Coverage(field string) (SourceCoverage, bool) {
	for _, f := range s.Fields {
		if strings.TrimSpace(f.Field) == field {
			return f.State, true
		}
	}
	return "", false
}

// Validate enforces the P01 contract before a snapshot is stored. The
// required coverage list makes an omitted field a visible error instead of a
// silent zero value.
func (s IssueSourceSnapshot) Validate() error {
	if s.SchemaVersion != IssueSourceSnapshotSchemaVersion {
		return fmt.Errorf("source snapshot schemaVersion=%d, want %d", s.SchemaVersion, IssueSourceSnapshotSchemaVersion)
	}
	if _, ok := s.Key(); !ok {
		return fmt.Errorf("source snapshot identity is incomplete: provider, workItemType and externalId are required")
	}
	if s.IntakeAt.IsZero() {
		return fmt.Errorf("source snapshot intakeAt is required")
	}
	if s.SyncedAt.IsZero() {
		return fmt.Errorf("source snapshot syncedAt is required")
	}
	coverage := make(map[string]SourceCoverage, len(s.Fields))
	for _, f := range s.Fields {
		field := strings.TrimSpace(f.Field)
		if field == "" {
			return fmt.Errorf("source snapshot has an empty coverage field name")
		}
		if _, duplicate := coverage[field]; duplicate {
			return fmt.Errorf("source snapshot coverage for %q is duplicated", field)
		}
		if !f.State.Known() {
			return fmt.Errorf("source snapshot coverage for %q has unknown state %q", field, f.State)
		}
		coverage[field] = f.State
	}
	for _, field := range sourceSnapshotRequiredCoverage {
		if _, ok := coverage[field]; !ok {
			return fmt.Errorf("source snapshot is missing coverage for %q", field)
		}
	}
	for _, scalar := range []struct {
		field string
		value string
	}{
		{SourceFieldOrganization, s.Organization},
		{SourceFieldSpace, s.Space},
		{SourceFieldSerialNumber, s.SerialNumber},
		{SourceFieldURL, s.URL},
		{SourceFieldTitle, s.Title},
	} {
		if err := checkScalarCoverage(scalar.field, coverage[scalar.field], scalar.value); err != nil {
			return err
		}
	}
	if coverage[SourceFieldURL] == SourceCoveragePresent {
		if err := validateSourceWebURL(s.URL); err != nil {
			return fmt.Errorf("source snapshot %s: %w", SourceFieldURL, err)
		}
	}
	if err := checkStatusCoverage(coverage[SourceFieldStatus], s.Status); err != nil {
		return err
	}
	if err := checkPriorityCoverage(coverage[SourceFieldPriority], s.Priority); err != nil {
		return err
	}
	if err := checkDescriptionCoverage(coverage[SourceFieldDescription], s.Description); err != nil {
		return err
	}
	for _, person := range []struct {
		field string
		value *ExternalPerson
	}{
		{SourceFieldAssignee, s.People.Assignee},
		{SourceFieldCreator, s.People.Creator},
		{SourceFieldModifier, s.People.Modifier},
		{SourceFieldVerifier, s.People.Verifier},
	} {
		state := coverage[person.field]
		if state == SourceCoveragePresent {
			if person.value == nil {
				return fmt.Errorf("source snapshot %s is present but empty", person.field)
			}
			if err := person.value.Validate(); err != nil {
				return fmt.Errorf("source snapshot %s: %w", person.field, err)
			}
			if !strings.EqualFold(strings.TrimSpace(person.value.Provider), strings.TrimSpace(s.Provider)) {
				return fmt.Errorf("source snapshot %s provider %q does not match snapshot provider %q", person.field, person.value.Provider, s.Provider)
			}
			continue
		}
		if person.value != nil {
			return fmt.Errorf("source snapshot %s is %s but its value is set", person.field, state)
		}
	}
	participants := s.People.Participants
	if state := coverage[SourceFieldParticipants]; state == SourceCoveragePresent {
		if len(participants) == 0 {
			return fmt.Errorf("source snapshot %s is present but empty", SourceFieldParticipants)
		}
		seen := make(map[ExternalPersonKey]bool, len(participants))
		for _, person := range participants {
			if err := person.Validate(); err != nil {
				return fmt.Errorf("source snapshot %s: %w", SourceFieldParticipants, err)
			}
			if !strings.EqualFold(strings.TrimSpace(person.Provider), strings.TrimSpace(s.Provider)) {
				return fmt.Errorf("source snapshot participant provider %q does not match snapshot provider %q", person.Provider, s.Provider)
			}
			key := person.Key()
			if seen[key] {
				return fmt.Errorf("source snapshot participant %q is duplicated", person.ExternalID)
			}
			seen[key] = true
		}
	} else if len(participants) != 0 {
		return fmt.Errorf("source snapshot %s is %s but participants are set", SourceFieldParticipants, coverage[SourceFieldParticipants])
	}
	for _, ts := range []struct {
		field string
		value *time.Time
	}{
		{SourceFieldCreatedAt, s.CreatedAt},
		{SourceFieldModifiedAt, s.ModifiedAt},
		{SourceFieldStatusChangedAt, s.StatusChangedAt},
	} {
		if state := coverage[ts.field]; state == SourceCoveragePresent {
			if ts.value == nil {
				return fmt.Errorf("source snapshot %s is present but missing", ts.field)
			}
			continue
		} else if ts.value != nil {
			return fmt.Errorf("source snapshot %s is %s but its timestamp is set", ts.field, state)
		}
	}
	for _, count := range []struct {
		field string
		value *int
	}{
		{SourceFieldCommentCount, s.CommentCount},
		{SourceFieldAttachmentCount, s.AttachmentCount},
	} {
		state := coverage[count.field]
		switch state {
		case SourceCoveragePresent:
			if count.value == nil {
				return fmt.Errorf("source snapshot %s is present but missing", count.field)
			}
		case SourceCoverageEmpty:
			// empty is the field was read and its value is empty. For a count
			// that is zero (an item with no comments); nil is also empty.
			if count.value != nil && *count.value != 0 {
				return fmt.Errorf("source snapshot %s is empty but its count is %d", count.field, *count.value)
			}
		default:
			if count.value != nil {
				return fmt.Errorf("source snapshot %s is %s but its count is set", count.field, state)
			}
		}
	}
	return nil
}

func checkScalarCoverage(field string, state SourceCoverage, value string) error {
	switch state {
	case SourceCoveragePresent:
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("source snapshot %s is present but empty", field)
		}
	case SourceCoverageEmpty, SourceCoverageAbsent, SourceCoverageUnavailable, SourceCoverageUnsupported:
		if strings.TrimSpace(value) != "" {
			return fmt.Errorf("source snapshot %s is %s but its value is set", field, state)
		}
	}
	return nil
}

func checkStatusCoverage(state SourceCoverage, value SourceStatus) error {
	empty := value == SourceStatus{}
	switch state {
	case SourceCoveragePresent:
		if empty {
			return fmt.Errorf("source snapshot %s is present but empty", SourceFieldStatus)
		}
	case SourceCoverageEmpty, SourceCoverageAbsent, SourceCoverageUnavailable, SourceCoverageUnsupported:
		if !empty {
			return fmt.Errorf("source snapshot %s is %s but its value is set", SourceFieldStatus, state)
		}
	}
	return nil
}

func checkPriorityCoverage(state SourceCoverage, value SourcePriority) error {
	empty := value == SourcePriority{}
	switch state {
	case SourceCoveragePresent:
		if empty {
			return fmt.Errorf("source snapshot %s is present but empty", SourceFieldPriority)
		}
	case SourceCoverageEmpty, SourceCoverageAbsent, SourceCoverageUnavailable, SourceCoverageUnsupported:
		if !empty {
			return fmt.Errorf("source snapshot %s is %s but its value is set", SourceFieldPriority, state)
		}
	}
	return nil
}

func checkDescriptionCoverage(state SourceCoverage, value SourceDescription) error {
	switch state {
	case SourceCoveragePresent, SourceCoverageEmpty:
		if strings.TrimSpace(value.Format) == "" || strings.TrimSpace(value.ContentHash) == "" {
			return fmt.Errorf("source snapshot %s is %s but format/contentHash are incomplete", SourceFieldDescription, state)
		}
	case SourceCoverageAbsent, SourceCoverageUnavailable, SourceCoverageUnsupported:
		if value != (SourceDescription{}) {
			return fmt.Errorf("source snapshot %s is %s but its value is set", SourceFieldDescription, state)
		}
	}
	return nil
}
