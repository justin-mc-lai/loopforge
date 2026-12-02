package domain

import (
	"strings"
	"testing"
)

func TestIssueSourceSnapshotRejectsNonWebURLs(t *testing.T) {
	for _, raw := range []string{
		"javascript:alert(1)",
		"data:text/html,<script>alert(1)</script>",
		"ftp://tracker.example/item/1",
		"//tracker.example/item/1",
		"tracker.example/item/1",
	} {
		snapshot := sourceSnapshotFixture()
		snapshot.URL = raw
		if err := snapshot.Validate(); err == nil || !strings.Contains(err.Error(), "http") {
			t.Fatalf("source URL %q must be rejected, got %v", raw, err)
		}
	}

	avatar := sourceSnapshotFixture()
	avatar.People.Assignee.AvatarURL = "javascript:alert(1)"
	if err := avatar.Validate(); err == nil || !strings.Contains(err.Error(), "avatarUrl") {
		t.Fatalf("avatar URL with a script scheme must be rejected, got %v", err)
	}

	valid := sourceSnapshotFixture()
	valid.URL = "https://tracker.example/item/1"
	valid.People.Assignee.AvatarURL = "http://tracker.example/avatar/1.png"
	if err := valid.Validate(); err != nil {
		t.Fatalf("absolute http(s) URLs must validate: %v", err)
	}
}
