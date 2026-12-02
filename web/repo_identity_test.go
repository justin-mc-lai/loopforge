package web

import (
	"os/exec"
	"testing"
)

func TestRepositoryIdentityRendering(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	if out, err := exec.Command(node, "repo_identity_test.js", "app/repo_drawer.js").CombinedOutput(); err != nil {
		t.Fatalf("repository identity rendering: %v\n%s", err, out)
	}
}
