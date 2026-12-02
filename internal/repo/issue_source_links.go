package repo

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"agentflow/internal/domain"

	"gorm.io/gorm"
)

// ErrIssueSourceKeyConflict means one external identity is already linked to a
// different local issue. Callers must reconcile explicitly; the repo never
// steals a link.
var ErrIssueSourceKeyConflict = errors.New("issue source key is already linked to another issue")

// IssueSourceLink returns the stable external link stored for one local issue.
func (r *IssuesRepo) IssueSourceLink(issueID string) (domain.IssueSourceLink, bool) {
	issueID = strings.TrimSpace(issueID)
	if issueID == "" {
		return domain.IssueSourceLink{}, false
	}
	var row issueSourceLinkRow
	if err := r.DB.Where("issue_id = ?", issueID).Take(&row).Error; err != nil {
		return domain.IssueSourceLink{}, false
	}
	return issueSourceLinkFromRow(row), true
}

// IssueBySourceKey resolves the local issue for a stable external identity.
func (r *IssuesRepo) IssueBySourceKey(key domain.IssueSourceKey) (domain.Issue, bool) {
	key = key.Normalized()
	if !key.Valid() {
		return domain.Issue{}, false
	}
	var row issueSourceLinkRow
	if err := r.DB.Where(
		"provider = ? AND organization = ? AND space = ? AND work_item_type = ? AND external_id = ?",
		key.Provider, key.Organization, key.Space, key.WorkItemType, key.ExternalID,
	).Take(&row).Error; err != nil {
		return domain.Issue{}, false
	}
	return r.Issue(row.IssueID)
}

// PutIssueSourceLink idempotently writes the link for an issue. Repeating the
// same link refreshes UpdatedAt and keeps CreatedAt. A key owned by another
// issue returns ErrIssueSourceKeyConflict.
func (r *IssuesRepo) PutIssueSourceLink(link domain.IssueSourceLink) error {
	link.IssueID = strings.TrimSpace(link.IssueID)
	link.IssueSourceKey = link.IssueSourceKey.Normalized()
	if link.IssueID == "" {
		return errors.New("issue source link: issueId is required")
	}
	if !link.IssueSourceKey.Valid() {
		return errors.New("issue source link: provider, workItemType and externalId are required")
	}
	now := time.Now().UTC()
	if link.CreatedAt.IsZero() {
		link.CreatedAt = now
	}
	link.UpdatedAt = now
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.DB.Transaction(func(tx *gorm.DB) error {
		return r.putIssueSourceLinkTx(tx, link)
	})
}

// ClearIssueSource removes the connector-owned snapshot and the stable source
// link for one issue in one transaction. It is the only clear path: PutIssue
// and PutSyncedIssue preserve a stored snapshot when the incoming issue
// carries none, so a reconciler reading the lean Issues() projection cannot
// erase connector data. The issue row itself stays.
func (r *IssuesRepo) ClearIssueSource(issueID string) error {
	issueID = strings.TrimSpace(issueID)
	if issueID == "" {
		return errors.New("issue id is required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.DB.Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&issueRow{}).Where("id = ?", issueID).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return ErrIssueNotFound
		}
		if err := tx.Where("issue_id = ?", issueID).Delete(&issueSourceSnapshotRow{}).Error; err != nil {
			return err
		}
		return tx.Where("issue_id = ?", issueID).Delete(&issueSourceLinkRow{}).Error
	})
}

func (r *IssuesRepo) putIssueSourceLinkTx(tx *gorm.DB, link domain.IssueSourceLink) error {
	link.IssueSourceKey = link.IssueSourceKey.Normalized()
	var issueCount int64
	if err := tx.Model(&issueRow{}).Where("id = ?", link.IssueID).Count(&issueCount).Error; err != nil {
		return err
	}
	if issueCount == 0 {
		return ErrIssueNotFound
	}
	var owner issueSourceLinkRow
	err := tx.Where(
		"provider = ? AND organization = ? AND space = ? AND work_item_type = ? AND external_id = ?",
		link.Provider, link.Organization, link.Space, link.WorkItemType, link.ExternalID,
	).Take(&owner).Error
	switch {
	case err == nil && owner.IssueID != link.IssueID:
		return fmt.Errorf("%w: %s is linked to issue %s", ErrIssueSourceKeyConflict, sourceKeyLabel(link.IssueSourceKey), owner.IssueID)
	case err != nil && !errors.Is(err, gorm.ErrRecordNotFound):
		return err
	}

	var existing issueSourceLinkRow
	err = tx.Where("issue_id = ?", link.IssueID).Take(&existing).Error
	switch {
	case err == nil:
		created := link.CreatedAt
		if existing.Created != nil {
			created = *existing.Created
		}
		updateErr := tx.Model(&issueSourceLinkRow{}).Where("issue_id = ?", link.IssueID).Updates(map[string]any{
			"provider":       link.Provider,
			"organization":   link.Organization,
			"space":          link.Space,
			"work_item_type": link.WorkItemType,
			"external_id":    link.ExternalID,
			"created_at":     timePtr(created),
			"updated_at":     timePtr(link.UpdatedAt),
		}).Error
		if errors.Is(updateErr, gorm.ErrDuplicatedKey) {
			return fmt.Errorf("%w: %s", ErrIssueSourceKeyConflict, sourceKeyLabel(link.IssueSourceKey))
		}
		return updateErr
	case !errors.Is(err, gorm.ErrRecordNotFound):
		return err
	}

	row := issueSourceLinkRow{
		IssueID:      link.IssueID,
		Provider:     link.Provider,
		Organization: link.Organization,
		Space:        link.Space,
		WorkItemType: link.WorkItemType,
		ExternalID:   link.ExternalID,
		Created:      timePtr(link.CreatedAt),
		Updated:      timePtr(link.UpdatedAt),
	}
	if err := tx.Create(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return fmt.Errorf("%w: %s", ErrIssueSourceKeyConflict, sourceKeyLabel(link.IssueSourceKey))
		}
		return err
	}
	return nil
}

func issueSourceLinkFromRow(row issueSourceLinkRow) domain.IssueSourceLink {
	link := domain.IssueSourceLink{
		IssueID: row.IssueID,
		IssueSourceKey: domain.IssueSourceKey{
			Provider:     row.Provider,
			Organization: row.Organization,
			Space:        row.Space,
			WorkItemType: row.WorkItemType,
			ExternalID:   row.ExternalID,
		},
	}
	if row.Created != nil {
		link.CreatedAt = *row.Created
	}
	if row.Updated != nil {
		link.UpdatedAt = *row.Updated
	}
	return link
}

func sourceKeyLabel(key domain.IssueSourceKey) string {
	return fmt.Sprintf("%s/%s/%s/%s/%s", key.Provider, key.Organization, key.Space, key.WorkItemType, key.ExternalID)
}
