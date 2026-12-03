package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/repo"
)

type presetTestPackage struct {
	ID      string
	Version int
	Name    string
	Files   map[string]string
}

// writePresetFixture creates a release directory with real files, a manifest
// and a valid sha256 sidecar. Keeping the hash computation in Go exercises the
// same domain function the CLI uses on the shipped release.
func writePresetFixture(t *testing.T, release string, version int, description string, packages []presetTestPackage) string {
	t.Helper()
	dir := t.TempDir()
	manifest := domain.PresetReleaseManifest{
		Release:     release,
		Version:     version,
		Upstream:    domain.CapabilityPackageSource{Provider: "local", Repo: "test"},
		Packages:    make([]domain.PresetPackageManifest, 0, len(packages)),
		TemplateIDs: []string{},
		RoleIDs:     []string{},
	}
	for _, pkg := range packages {
		pm := domain.PresetPackageManifest{
			PackageID: pkg.ID,
			Version:   pkg.Version,
			Package: domain.PresetPackageMetadata{
				Name:        pkg.Name,
				Description: description,
				License:     "MIT",
			},
		}
		paths := make([]string, 0, len(pkg.Files))
		for p := range pkg.Files {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		entries := make([]domain.CapabilityPackageEntry, 0, len(paths))
		for _, p := range paths {
			content := pkg.Files[p]
			full := filepath.Join(dir, filepath.FromSlash(p))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256([]byte(content))
			hash := hex.EncodeToString(sum[:])
			pm.Files = append(pm.Files, domain.PresetPackageFileRef{Path: p, SHA256: hash, Size: int64(len(content)), Mode: 0o644})
			entries = append(entries, domain.CapabilityPackageEntry{Path: p, SHA256: hash, Size: int64(len(content)), UnixMode: 0o644})
		}
		pm.ManifestHash = domain.CapabilityManifestHash(entries)
		manifest.Packages = append(manifest.Packages, pm)
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(dir, "manifest.json")
	if err := os.WriteFile(manifestPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	sidecar := domain.PresetManifestHash(data)
	if err := os.WriteFile(strings.TrimSuffix(manifestPath, ".json")+".sha256", []byte(sidecar+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return manifestPath
}

func testPresetPackages() []presetTestPackage {
	return []presetTestPackage{{
		ID: "preset-core", Version: 1, Name: "Preset Core",
		Files: map[string]string{
			"packages/preset-core/README.md":                         "# Preset Core\n",
			"packages/preset-core/skills/preset-navigation/SKILL.md": "# Navigation\n",
		},
	}}
}

func TestRunPresetActionImportIsIdempotentAndStatusChecksIntegrity(t *testing.T) {
	s, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	path := writePresetFixture(t, "v1", 1, "first", testPresetPackages())

	var out bytes.Buffer
	if err := runPresetAction(s, "import", path, &out); err != nil {
		t.Fatalf("import: %v", err)
	}
	if !strings.Contains(out.String(), "imported preset v1 v1") {
		t.Fatalf("unexpected import output: %s", out.String())
	}
	releases, err := s.PresetReleases()
	if err != nil {
		t.Fatal(err)
	}
	if len(releases) != 1 || len(releases[0].Packages) != 1 {
		t.Fatalf("unexpected releases: %+v", releases)
	}
	report, err := s.CapabilityPackageIntegrity("preset-core", 1)
	if err != nil || !report.OK {
		t.Fatalf("integrity: ok=%t err=%v", report.OK, err)
	}

	out.Reset()
	if err := runPresetAction(s, "import", path, &out); err != nil {
		t.Fatalf("second import: %v", err)
	}
	if !strings.Contains(out.String(), "already imported") {
		t.Fatalf("second import was not a no-op: %s", out.String())
	}
	releases, err = s.PresetReleases()
	if err != nil || len(releases) != 1 {
		t.Fatalf("duplicate release row: %+v err=%v", releases, err)
	}

	out.Reset()
	if err := runPresetAction(s, "status", "", &out); err != nil {
		t.Fatalf("status: %v", err)
	}
	for _, want := range []string{"RELEASE", "preset-core", "OK"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("status output missing %q: %s", want, out.String())
		}
	}
}

func TestRunPresetActionImportRejectsSameVersionDifferentManifest(t *testing.T) {
	s, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	first := writePresetFixture(t, "v1", 1, "first", testPresetPackages())
	second := writePresetFixture(t, "v1", 1, "second", testPresetPackages())
	if err := runPresetAction(s, "import", first, &bytes.Buffer{}); err != nil {
		t.Fatalf("first import: %v", err)
	}
	if err := runPresetAction(s, "import", second, &bytes.Buffer{}); !errors.Is(err, domain.ErrPresetReleaseVersionConflict) {
		t.Fatalf("want release version conflict, got %v", err)
	}
}

func TestRunPresetActionImportRejectsBadOrMissingFiles(t *testing.T) {
	t.Run("hash mismatch", func(t *testing.T) {
		s, err := repo.OpenTest()
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		path := writePresetFixture(t, "v1", 1, "first", testPresetPackages())
		target := filepath.Join(filepath.Dir(path), "packages/preset-core/README.md")
		if err := os.WriteFile(target, []byte("# changed\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := runPresetAction(s, "import", path, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "sha256 mismatch") {
			t.Fatalf("want sha256 mismatch, got %v", err)
		}
	})
	t.Run("missing file", func(t *testing.T) {
		s, err := repo.OpenTest()
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		path := writePresetFixture(t, "v1", 1, "first", testPresetPackages())
		target := filepath.Join(filepath.Dir(path), "packages/preset-core/skills/preset-navigation/SKILL.md")
		if err := os.Remove(target); err != nil {
			t.Fatal(err)
		}
		if err := runPresetAction(s, "import", path, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "no such file") {
			t.Fatalf("want missing file rejection, got %v", err)
		}
	})
	t.Run("manifest hash mismatch", func(t *testing.T) {
		s, err := repo.OpenTest()
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		path := writePresetFixture(t, "v1", 1, "first", testPresetPackages())
		sidecarPath := strings.TrimSuffix(path, ".json") + ".sha256"
		if err := os.WriteFile(sidecarPath, []byte(strings.Repeat("0", 64)+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := runPresetAction(s, "import", path, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "manifest hash mismatch") {
			t.Fatalf("want manifest hash rejection, got %v", err)
		}
	})
}

func TestRunPresetActionImportDeduplicatesPackagePins(t *testing.T) {
	s, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	pkgs := testPresetPackages()
	pkgs = append(pkgs, pkgs[0])
	path := writePresetFixture(t, "v1", 1, "duplicated pin", pkgs)
	if err := runPresetAction(s, "import", path, &bytes.Buffer{}); err != nil {
		t.Fatalf("import: %v", err)
	}
	releases, err := s.PresetReleases()
	if err != nil || len(releases) != 1 {
		t.Fatalf("unexpected releases: %+v err=%v", releases, err)
	}
	if len(releases[0].Packages) != 1 {
		t.Fatalf("want one deduplicated pin, got %+v", releases[0].Packages)
	}
	if _, ok := s.CapabilityPackageVersion("preset-core", 1); !ok {
		t.Fatal("deduplicated package version was not imported")
	}
}

func TestShippedPresetReleaseImports(t *testing.T) {
	s, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	path := filepath.Join("..", "..", "deploy", "presets", "v1", "manifest.json")
	if err := runPresetAction(s, "import", path, &bytes.Buffer{}); err != nil {
		t.Fatalf("shipped preset import: %v", err)
	}
	report, err := s.CapabilityPackageIntegrity("preset-core", 1)
	if err != nil || !report.OK {
		t.Fatalf("shipped preset integrity: ok=%t err=%v", report.OK, err)
	}
	releases, err := s.PresetReleases()
	if err != nil || len(releases) != 1 || releases[0].ID != "v1" || releases[0].Version != 1 {
		t.Fatalf("unexpected shipped release: %+v err=%v", releases, err)
	}
}

func TestShippedPstackPresetV2Integrity(t *testing.T) {
	dir := filepath.Join("..", "..", "deploy", "presets", "v2")
	manifest, hash, err := readPresetManifest(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Release != "v2" || manifest.Version != 2 {
		t.Fatalf("release = %s v%d", manifest.Release, manifest.Version)
	}
	if len(manifest.Packages) != 1 || manifest.Packages[0].PackageID != "pstack" {
		t.Fatalf("packages = %+v", manifest.Packages)
	}
	if len(manifest.Packages[0].Files) != 667 {
		t.Fatalf("pstack files = %d, want 667", len(manifest.Packages[0].Files))
	}
	if _, err := buildPresetPackageImport(manifest, manifest.Packages[0], dir, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if len(hash) != 64 {
		t.Fatalf("manifest hash = %q", hash)
	}
}
