package domain

import (
	"strings"
	"testing"
)

// empty means the source returned the field and its value is empty. For a
// count that is zero (an item with no comments or attachments), which the
// contract spells out as "0 条评论".
func TestEmptyCoverageAcceptsZeroCounts(t *testing.T) {
	snapshot := sourceSnapshotFixture()
	zero := 0
	snapshot.CommentCount = &zero
	snapshot.AttachmentCount = &zero
	snapshot = withCoverage(snapshot, SourceFieldCommentCount, SourceCoverageEmpty)
	snapshot = withCoverage(snapshot, SourceFieldAttachmentCount, SourceCoverageEmpty)
	if err := snapshot.Validate(); err != nil {
		t.Fatalf("coverage=empty with zero counts must validate: %v", err)
	}

	// A nil pointer is also an empty count; older imports may omit it.
	nilCounts := sourceSnapshotFixture()
	nilCounts.CommentCount = nil
	nilCounts.AttachmentCount = nil
	nilCounts = withCoverage(nilCounts, SourceFieldCommentCount, SourceCoverageEmpty)
	nilCounts = withCoverage(nilCounts, SourceFieldAttachmentCount, SourceCoverageEmpty)
	if err := nilCounts.Validate(); err != nil {
		t.Fatalf("coverage=empty with nil counts must validate: %v", err)
	}

	// empty with a non-zero count is a coverage lie and must still fail.
	nonzero := sourceSnapshotFixture()
	nonzero.CommentCount = sourceInt(3)
	nonzero = withCoverage(nonzero, SourceFieldCommentCount, SourceCoverageEmpty)
	if err := nonzero.Validate(); err == nil || !strings.Contains(err.Error(), "commentCount") {
		t.Fatalf("coverage=empty with a non-zero comment count must fail, got %v", err)
	}
}
