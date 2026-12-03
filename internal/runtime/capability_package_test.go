package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
)

func capabilityRuntimeFixture(t *testing.T) (domain.CapabilityPackageVersion, map[string]domain.CapabilityPackageFile) {
	t.Helper()
	in := domain.CapabilityPackageImport{
		Package: domain.CapabilityPackage{
			ID: "pstack-runtime", Name: "pstack runtime",
			Source: domain.CapabilityPackageSource{Provider: "pstack"}, License: "MIT",
		},
		Version: 1,
		Files: map[string]domain.CapabilityPackageUpload{
			"skills/alpha/SKILL.md":      {Content: "# alpha\n\nsee [beta](../beta/SKILL.md)\n"},
			"skills/beta/SKILL.md":       {Content: "# beta\n"},
			"skills/beta/scripts/run.sh": {Content: "#!/bin/sh\necho beta\n", Mode: 0o755},
			"skills/alpha/link":          {SymlinkTarget: "../beta/SKILL.md"},
			"opencode/index.js":          {Content: "export default {}\n"},
		},
	}
	version, files, err := domain.BuildCapabilityPackageVersion(in, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	return version, files
}

func TestMaterializeCapabilityPackageStrictAndComplete(t *testing.T) {
	version, files := capabilityRuntimeFixture(t)
	dir := t.TempDir()
	if err := MaterializeCapabilityPackage(dir, version, files); err != nil {
		t.Fatal(err)
	}
	alpha, err := os.ReadFile(filepath.Join(dir, "skills", "alpha", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	reference := "../beta/SKILL.md"
	if !strings.Contains(string(alpha), reference) {
		t.Fatalf("reference missing from materialized body: %q", alpha)
	}
	neighbor, err := os.ReadFile(filepath.Join(dir, "skills", "alpha", filepath.FromSlash(reference)))
	if err != nil {
		t.Fatal(err)
	}
	if string(neighbor) != "# beta\n" {
		t.Fatalf("neighbor reference resolved to %q", neighbor)
	}
	info, err := os.Stat(filepath.Join(dir, "skills", "beta", "scripts", "run.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Fatalf("executable mode = %#o", info.Mode().Perm())
	}
	link, err := os.Readlink(filepath.Join(dir, "skills", "alpha", "link"))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.ToSlash(link) != reference {
		t.Fatalf("symlink target = %q", link)
	}
	through, err := os.ReadFile(filepath.Join(dir, "skills", "alpha", "link"))
	if err != nil || string(through) != "# beta\n" {
		t.Fatalf("symlink read = %q err=%v", through, err)
	}
}

func TestMaterializeCapabilityPackageFailsOnMissingOrMismatchedPayload(t *testing.T) {
	version, files := capabilityRuntimeFixture(t)
	dir := filepath.Join(t.TempDir(), "package")

	missing := map[string]domain.CapabilityPackageFile{}
	for name, file := range files {
		if name == "skills/beta/SKILL.md" {
			continue
		}
		missing[name] = file
	}
	if err := MaterializeCapabilityPackage(dir, version, missing); err == nil || !strings.Contains(err.Error(), "no payload") {
		t.Fatalf("missing payload err = %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("failed materialization left a tree: %v", err)
	}

	tampered := map[string]domain.CapabilityPackageFile{}
	for name, file := range files {
		tampered[name] = file
	}
	tampered["skills/beta/SKILL.md"] = domain.CapabilityPackageFile{Content: []byte("# changed"), Mode: 0o644}
	if err := MaterializeCapabilityPackage(dir, version, tampered); err == nil {
		t.Fatal("tampered payload accepted")
	}

	extra := map[string]domain.CapabilityPackageFile{}
	for name, file := range files {
		extra[name] = file
	}
	extra["skills/extra/SKILL.md"] = domain.CapabilityPackageFile{Content: []byte("# extra"), Mode: 0o644}
	if err := MaterializeCapabilityPackage(dir, version, extra); err == nil || !strings.Contains(err.Error(), "not listed") {
		t.Fatalf("extra payload err = %v", err)
	}

	// A tampered stored manifest path is rejected before anything is written.
	unsafe := version
	unsafe.Entries = append([]domain.CapabilityPackageEntry(nil), version.Entries...)
	unsafe.Entries[0].Path = "../escape.md"
	if err := MaterializeCapabilityPackage(dir, unsafe, files); err == nil {
		t.Fatal("tampered manifest path materialized")
	}
}

func TestMaterializeCapabilityPackageLinksCannotCaptureLaterWrites(t *testing.T) {
	in := domain.CapabilityPackageImport{
		Package: domain.CapabilityPackage{
			ID: "link-order", Name: "link order",
			Source: domain.CapabilityPackageSource{Provider: "pstack"}, License: "MIT",
		},
		Version: 1,
		Files: map[string]domain.CapabilityPackageUpload{
			"skills/a/link":        {SymlinkTarget: "../beta"},
			"skills/beta/SKILL.md": {Content: "# beta"},
		},
	}
	version, files, err := domain.BuildCapabilityPackageVersion(in, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	// Import rejects a file below a link path. A tampered stored manifest can
	// still list one, so materialization keeps its own refusal.
	child := []byte("# child")
	sum := sha256.Sum256(child)
	files["skills/a/link/child.md"] = domain.CapabilityPackageFile{Content: child, Mode: 0o644}
	version.Entries = append(version.Entries, domain.CapabilityPackageEntry{
		Path: "skills/a/link/child.md", Kind: domain.CapabilityKindReference,
		Size: int64(len(child)), SHA256: hex.EncodeToString(sum[:]), UnixMode: 0o644,
		Effect: domain.CapabilityEffectNone, Status: domain.CapabilityStatusSupported,
	})
	version.ManifestHash = domain.CapabilityManifestHash(version.Entries)
	dir := filepath.Join(t.TempDir(), "package")
	if err := MaterializeCapabilityPackage(dir, version, files); err == nil {
		t.Fatal("file written through a package symlink path")
	}
}

// TestLegacySkillTreeStillSkipsMissingBinary proves the strict package path
// did not change the legacy skill path: a skill whose binary ref has no
// payload still materializes its text, exactly as before this PR.
func TestLegacySkillTreeStillSkipsMissingBinary(t *testing.T) {
	dir := t.TempDir()
	skills := []domain.SkillDefinition{{
		ID: "legacy", Name: "legacy", Description: "legacy skill",
		Content:  "# Legacy\n",
		FileRefs: []domain.SkillFileRef{{Path: "scripts/optional.sh", Mode: 0o755, Size: 4}},
	}}
	names, err := WriteSkillTree(dir, skills, nil)
	if err != nil {
		t.Fatalf("legacy skill tree failed: %v", err)
	}
	if len(names) != 1 {
		t.Fatalf("written skills = %v", names)
	}
	body, err := os.ReadFile(filepath.Join(dir, names[0], "SKILL.md"))
	if err != nil || !strings.Contains(string(body), "Legacy") {
		t.Fatalf("SKILL.md = %q err=%v", body, err)
	}
	if _, err := os.Stat(filepath.Join(dir, names[0], "scripts", "optional.sh")); !os.IsNotExist(err) {
		t.Fatalf("missing binary ref was written or errored unexpectedly: %v", err)
	}
}
