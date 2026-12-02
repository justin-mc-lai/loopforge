package repo

import (
	"errors"
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
)

func presetImportFixture(t *testing.T, id string) (domain.CapabilityPackage, domain.CapabilityPackageVersion, map[string]domain.CapabilityPackageFile) {
	t.Helper()
	in := domain.CapabilityPackageImport{
		Package: domain.CapabilityPackage{ID: id, Name: "Test", Source: domain.CapabilityPackageSource{Provider: "local"}, License: "MIT"},
		Version: 1,
		Files: map[string]domain.CapabilityPackageUpload{
			"README.md": {Content: "# test\n", Mode: 0o644},
		},
	}
	version, files, err := domain.BuildCapabilityPackageVersion(in, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	return in.Package, version, files
}

func TestImportPresetReleaseRollsBackOnPackageFailure(t *testing.T) {
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	pkg, version, files := presetImportFixture(t, "preset-good")
	good := domain.PresetPackageImport{Package: pkg, Version: version, Files: files}

	badPkg := pkg
	badPkg.ID = "preset-bad"
	badVersion := domain.CapabilityPackageVersion{
		PackageID: "preset-bad", Version: 1, ManifestHash: strings.Repeat("b", 64),
		Entries: []domain.CapabilityPackageEntry{{Path: "missing.md", SHA256: strings.Repeat("c", 64), Size: 1, UnixMode: 0o644}},
	}
	bad := domain.PresetPackageImport{Package: badPkg, Version: badVersion, Files: map[string]domain.CapabilityPackageFile{}}

	rel := domain.PresetRelease{ID: "v1", Version: 1, ManifestHash: strings.Repeat("a", 64)}
	if err := s.ImportPresetRelease(rel, []domain.PresetPackageImport{good, bad}); err == nil {
		t.Fatal("expected the missing payload to abort the import")
	}
	if _, ok := s.CapabilityPackageVersion("preset-good", 1); ok {
		t.Fatal("first package version survived the failed transaction")
	}
	if _, ok := s.PresetRelease("v1", 1, rel.ManifestHash); ok {
		t.Fatal("release row survived the failed transaction")
	}
}

func TestImportPresetReleaseReusesAndProtectsStoredPackageVersions(t *testing.T) {
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	pkg, version, files := presetImportFixture(t, "preset-shared")
	if err := s.ImportCapabilityPackage(pkg, version, files); err != nil {
		t.Fatalf("direct import: %v", err)
	}
	in := domain.PresetPackageImport{Package: pkg, Version: version, Files: files}

	rel := domain.PresetRelease{ID: "v1", Version: 1, ManifestHash: strings.Repeat("a", 64)}
	if err := s.ImportPresetRelease(rel, []domain.PresetPackageImport{in}); err != nil {
		t.Fatalf("reuse same package version: %v", err)
	}

	conflicting := in
	conflicting.Version = version
	conflicting.Version.ManifestHash = strings.Repeat("d", 64)
	rel2 := domain.PresetRelease{ID: "v1", Version: 2, ManifestHash: strings.Repeat("e", 64)}
	if err := s.ImportPresetRelease(rel2, []domain.PresetPackageImport{conflicting}); !errors.Is(err, domain.ErrPresetPackageVersionConflict) {
		t.Fatalf("want package version conflict, got %v", err)
	}
	if _, ok := s.PresetRelease("v1", 2, rel2.ManifestHash); ok {
		t.Fatal("conflicting release row was written")
	}
}
