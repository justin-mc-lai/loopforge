package repo

import (
	"strings"
	"time"

	"agentflow/internal/domain"

	"gorm.io/gorm"
)

// SourceSnapshot returns the stored connector-owned snapshot for one issue.
// Snapshots live outside the issue payload so bulk reads stay lean.
func (r *IssuesRepo) SourceSnapshot(issueID string) (*domain.IssueSourceSnapshot, bool) {
	issueID = strings.TrimSpace(issueID)
	if issueID == "" {
		return nil, false
	}
	var row issueSourceSnapshotRow
	if err := r.DB.Where("issue_id = ?", issueID).Take(&row).Error; err != nil {
		return nil, false
	}
	var snapshot domain.IssueSourceSnapshot
	if err := jsonUnmarshal(row.Payload, &snapshot); err != nil {
		return nil, false
	}
	return &snapshot, true
}

func (r *IssuesRepo) sourceSnapshots() map[string]*domain.IssueSourceSnapshot {
	var rows []issueSourceSnapshotRow
	if err := r.DB.Find(&rows).Error; err != nil {
		return nil
	}
	out := make(map[string]*domain.IssueSourceSnapshot, len(rows))
	for _, row := range rows {
		var snapshot domain.IssueSourceSnapshot
		if jsonUnmarshal(row.Payload, &snapshot) != nil {
			continue
		}
		out[row.IssueID] = &snapshot
	}
	return out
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
