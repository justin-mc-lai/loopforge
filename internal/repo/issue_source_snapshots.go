package repo

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"agentflow/internal/domain"

	"gorm.io/gorm"
)

// SourceSnapshot returns the stored connector-owned snapshot for one issue.
// Snapshots live outside the issue payload so bulk reads stay lean. A missing
// or unreadable row returns false; read paths that must distinguish absence
// from a failure use SourceSnapshotStrict.
func (r *IssuesRepo) SourceSnapshot(issueID string) (*domain.IssueSourceSnapshot, bool) {
	snapshot, err := r.SourceSnapshotStrict(issueID)
	if err != nil || snapshot == nil {
		return nil, false
	}
	return snapshot, true
}

// SourceSnapshotStrict is the detail read path. A missing row returns
// (nil, nil); a database or decode failure returns an error instead of looking
// like "this issue has no snapshot".
func (r *IssuesRepo) SourceSnapshotStrict(issueID string) (*domain.IssueSourceSnapshot, error) {
	issueID = strings.TrimSpace(issueID)
	if issueID == "" {
		return nil, nil
	}
	var row issueSourceSnapshotRow
	if err := r.DB.Where("issue_id = ?", issueID).Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	var snapshot domain.IssueSourceSnapshot
	if err := jsonUnmarshal(row.Payload, &snapshot); err != nil {
		return nil, fmt.Errorf("decode issue source snapshot %s: %w", issueID, err)
	}
	return &snapshot, nil
}

// SourceSnapshotsFor loads snapshots for exactly the given issue IDs. The API
// uses it to attach only the returned page, not every snapshot in the table.
func (r *IssuesRepo) SourceSnapshotsFor(issueIDs []string) (map[string]*domain.IssueSourceSnapshot, error) {
	out := make(map[string]*domain.IssueSourceSnapshot, len(issueIDs))
	ids := make([]string, 0, len(issueIDs))
	seen := make(map[string]bool, len(issueIDs))
	for _, id := range issueIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []issueSourceSnapshotRow
	if err := r.DB.Where("issue_id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		var snapshot domain.IssueSourceSnapshot
		if err := jsonUnmarshal(row.Payload, &snapshot); err != nil {
			return nil, fmt.Errorf("decode issue source snapshot %s: %w", row.IssueID, err)
		}
		out[row.IssueID] = &snapshot
	}
	return out, nil
}

// putIssueSourceSnapshotTx writes or explicitly clears the snapshot row.
// preserve keeps an existing row when snapshot is nil; that is the sync path.
func (r *IssuesRepo) putIssueSourceSnapshotTx(tx *gorm.DB, issueID string, snapshot *domain.IssueSourceSnapshot, preserve bool) error {
	if snapshot == nil {
		if preserve {
			return nil
		}
		return tx.Where("issue_id = ?", issueID).Delete(&issueSourceSnapshotRow{}).Error
	}
	return upsert(tx, "issue_source_snapshots", map[string]any{
		"issue_id": issueID, "payload": mustJSON(*snapshot), "updated_at": timePtr(time.Now().UTC()),
	})
}
