package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const showSuccessFixture = `{
  "id": "probe-change",
  "title": "Probe",
  "deltaCount": 1,
  "deltas": [{"spec":"probe","operation":"ADDED","description":"Add requirement: X"}],
  "root": {"path":"/tmp/repo","source":"nearest"}
}`

const showStatusFixture = `{
  "status": [{"severity":"error","code":"show_error","message":"Change not found"}]
}`

const validateFailureFixture = `Change 'probe-change' has issues
✗ [ERROR] file: Change must have at least one delta
✗ [WARNING] proposal: missing Why section
Next steps:
  - Add a delta
`

func TestParseShowFixture(t *testing.T) {
	show, err := ParseShow([]byte(showSuccessFixture))
	if err != nil {
		t.Fatal(err)
	}
	if show.ID != "probe-change" || show.Title != "Probe" || show.DeltaCount != 1 {
		t.Fatalf("show = %+v", show)
	}
	if len(show.Deltas) != 1 || show.Deltas[0].Spec != "probe" || show.Deltas[0].Operation != "ADDED" {
		t.Fatalf("deltas = %+v", show.Deltas)
	}
	if show.Root.Source != "nearest" {
		t.Fatalf("root = %+v", show.Root)
	}
	if _, err := ParseShow([]byte(showStatusFixture)); !errors.Is(err, ErrChangeNotFound) {
		t.Fatalf("status fixture error = %v, want ErrChangeNotFound", err)
	}
}

func TestParseValidateFixture(t *testing.T) {
	result, err := ParseValidate([]byte("Change 'probe-change' is valid\n"), 0)
	if err != nil || !result.Valid {
		t.Fatalf("valid result = %+v, err = %v", result, err)
	}
	result, err = ParseValidate([]byte(validateFailureFixture), 1)
	if !errors.Is(err, ErrValidateFailed) {
		t.Fatalf("error = %v, want ErrValidateFailed", err)
	}
	var validateErr *ValidateError
	if !errors.As(err, &validateErr) || len(validateErr.Findings) != 2 {
		t.Fatalf("validate error = %+v", validateErr)
	}
	if result.Valid {
		t.Fatal("failed validation reported valid")
	}
	if result.Findings[0].Severity != "error" || !strings.Contains(result.Findings[0].Message, "at least one delta") {
		t.Fatalf("findings = %+v", result.Findings)
	}
	if result.Findings[1].Severity != "warning" {
		t.Fatalf("warning finding = %+v", result.Findings[1])
	}
}

func TestHashChangeFilesIncludesHiddenFiles(t *testing.T) {
	root := t.TempDir()
	changeDir := ChangeDir(root, "probe-change")
	if err := os.MkdirAll(filepath.Join(changeDir, "specs", "probe"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		".openspec.yaml":      "schema: spec-driven\n",
		"proposal.md":         "# Probe\n",
		"specs/probe/spec.md": "## ADDED Requirements\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(changeDir, filepath.FromSlash(name)), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	hashes, err := HashChangeFiles(changeDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(hashes) != len(files) {
		t.Fatalf("hashes = %+v, want %d files", hashes, len(files))
	}
	for name := range files {
		if hashes[name] == "" {
			t.Fatalf("missing hash for %s", name)
		}
	}
	hash, err := ChangeHash(changeDir)
	if err != nil || hash == "" {
		t.Fatalf("change hash = %q, err = %v", hash, err)
	}
	if _, err := ChangeHash(filepath.Join(root, "missing")); err == nil {
		t.Fatal("missing change directory did not fail")
	}
}
