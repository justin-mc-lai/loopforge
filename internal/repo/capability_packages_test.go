package repo

import (
	"errors"
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
)

func capabilityTestVersion(t *testing.T, version int, files map[string]domain.CapabilityPackageUpload) (domain.CapabilityPackage, domain.CapabilityPackageVersion, map[string]domain.CapabilityPackageFile) {
	t.Helper()
	in := domain.CapabilityPackageImport{
		Package: domain.CapabilityPackage{
			ID: "pstack-delivery", Name: "pstack delivery", Shared: true,
			Source:  domain.CapabilityPackageSource{Provider: "pstack", Repo: "github.com/example/pstack", Commit: "deadbeef"},
			License: "MIT",
		},
		Version: version,
		Files:   files,
	}
	built, payloads, err := domain.BuildCapabilityPackageVersion(in, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	in.Package.LatestVersion = version
	return in.Package, built, payloads
}

func TestCapabilityPackageImportRoundTrip(t *testing.T) {
	st, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	pkg, version, files := capabilityTestVersion(t, 1, map[string]domain.CapabilityPackageUpload{
		"skills/alpha/SKILL.md": {Content: "# alpha\nsee [beta](../beta/SKILL.md)\n"},
		"skills/beta/SKILL.md":  {Content: "# beta\n"},
		"scripts/run.sh":        {Content: "echo hi", Mode: 0o755},
	})
	if err := st.ImportCapabilityPackage(pkg, version, files); err != nil {
		t.Fatal(err)
	}
	stored, ok := st.CapabilityPackage(pkg.ID)
	if !ok || stored.LatestVersion != 1 || stored.License != "MIT" || stored.Source.Commit != "deadbeef" {
		t.Fatalf("stored package = %+v ok=%v", stored, ok)
	}
	latest, ok := st.LatestCapabilityPackageVersion(pkg.ID)
	if !ok || latest.Version != 1 || latest.ManifestHash != version.ManifestHash {
		t.Fatalf("latest = %+v ok=%v", latest, ok)
	}
	payload, err := st.CapabilityPackageFiles(pkg.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	for p, want := range files {
		got, ok := payload[p]
		if !ok || string(got.Content) != string(want.Content) || got.Mode != want.Mode {
			t.Fatalf("file %s = %+v want %+v", p, got, want)
		}
	}
	report, err := st.CapabilityPackageIntegrity(pkg.ID, 1)
	if err != nil || !report.OK {
		t.Fatalf("integrity = %+v err=%v", report, err)
	}
	if len(report.Entries) != 3 {
		t.Fatalf("integrity entries = %d", len(report.Entries))
	}
}

func TestCapabilityPackageVersionIsImmutable(t *testing.T) {
	st, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	pkg, version, files := capabilityTestVersion(t, 1, map[string]domain.CapabilityPackageUpload{
		"skills/a/SKILL.md": {Content: "# A"},
	})
	if err := st.ImportCapabilityPackage(pkg, version, files); err != nil {
		t.Fatal(err)
	}
	otherPkg, otherVersion, otherFiles := capabilityTestVersion(t, 1, map[string]domain.CapabilityPackageUpload{
		"skills/a/SKILL.md": {Content: "# changed"},
	})
	err = st.ImportCapabilityPackage(otherPkg, otherVersion, otherFiles)
	if !errors.Is(err, ErrCapabilityPackageVersionExists) {
		t.Fatalf("re-import err = %v", err)
	}
	stored, ok := st.CapabilityPackageVersion(pkg.ID, 1)
	if !ok || stored.ManifestHash != version.ManifestHash {
		t.Fatalf("stored version changed: %+v ok=%v", stored, ok)
	}
	payload, err := st.CapabilityPackageFiles(pkg.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if string(payload["skills/a/SKILL.md"].Content) != "# A" {
		t.Fatalf("stored payload changed: %q", payload["skills/a/SKILL.md"].Content)
	}

	p2, v2, f2 := capabilityTestVersion(t, 2, map[string]domain.CapabilityPackageUpload{"skills/a/SKILL.md": {Content: "# v2"}})
	if err := st.ImportCapabilityPackage(p2, v2, f2); err != nil {
		t.Fatalf("second version rejected: %v", err)
	}
	latest, ok := st.LatestCapabilityPackageVersion(pkg.ID)
	if !ok || latest.Version != 2 {
		t.Fatalf("latest after v2 = %+v ok=%v", latest, ok)
	}
	first, ok := st.CapabilityPackageVersion(pkg.ID, 1)
	if !ok || first.ManifestHash != version.ManifestHash {
		t.Fatalf("v1 mutated by v2: %+v", first)
	}
}

func TestCapabilityPackageIntegrityDetectsStoredTampering(t *testing.T) {
	st, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	pkg, version, files := capabilityTestVersion(t, 1, map[string]domain.CapabilityPackageUpload{
		"skills/a/SKILL.md": {Content: "# A"},
		"scripts/run.sh":    {Content: "echo hi", Mode: 0o755},
	})
	if err := st.ImportCapabilityPackage(pkg, version, files); err != nil {
		t.Fatal(err)
	}
	if err := st.DB.Model(&capabilityPackageFileRow{}).
		Where("package_id = ? AND version = ? AND path = ?", pkg.ID, 1, "skills/a/SKILL.md").
		Update("content", []byte("# tampered")).Error; err != nil {
		t.Fatal(err)
	}
	report, err := st.CapabilityPackageIntegrity(pkg.ID, 1)
	if err != nil || report.OK || report.Mismatched != 1 {
		t.Fatalf("tampered report = %+v err=%v", report, err)
	}

	if err := st.DB.Where("package_id = ? AND version = ? AND path = ?", pkg.ID, 1, "scripts/run.sh").
		Delete(&capabilityPackageFileRow{}).Error; err != nil {
		t.Fatal(err)
	}
	report, err = st.CapabilityPackageIntegrity(pkg.ID, 1)
	if err != nil || report.OK || report.Missing != 1 {
		t.Fatalf("missing report = %+v err=%v", report, err)
	}
}

// A read failure must not look like "no packages" or "every file missing".
func TestCapabilityPackageReadFailuresStayErrors(t *testing.T) {
	st, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	pkg, version, files := capabilityTestVersion(t, 1, map[string]domain.CapabilityPackageUpload{
		"skills/a/SKILL.md": {Content: "# A"},
	})
	if err := st.ImportCapabilityPackage(pkg, version, files); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CapabilityPackageIntegrity("missing-package", 1); !errors.Is(err, ErrCapabilityPackageVersionNotFound) {
		t.Fatalf("missing version err = %v", err)
	}
	if err := st.DB.Migrator().DropTable(&capabilityPackageFileRow{}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CapabilityPackageIntegrity(pkg.ID, 1); err == nil {
		t.Fatal("payload read failure returned a report")
	}
	if err := st.DB.Migrator().DropTable(&capabilityPackageRow{}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CapabilityPackages(); err == nil {
		t.Fatal("list read failure returned an empty list")
	}
}

func TestCapabilityPackageDisable(t *testing.T) {
	st, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	pkg, version, files := capabilityTestVersion(t, 1, map[string]domain.CapabilityPackageUpload{
		"skills/a/SKILL.md": {Content: "# A"},
	})
	if err := st.ImportCapabilityPackage(pkg, version, files); err != nil {
		t.Fatal(err)
	}
	if err := st.SetCapabilityPackageDisabled(pkg.ID, true); err != nil {
		t.Fatal(err)
	}
	stored, ok := st.CapabilityPackage(pkg.ID)
	if !ok || !stored.Disabled {
		t.Fatalf("package not disabled: %+v", stored)
	}
	// A re-import must not silently re-enable the package.
	_, v2, f2 := capabilityTestVersion(t, 2, map[string]domain.CapabilityPackageUpload{"skills/a/SKILL.md": {Content: "# v2"}})
	if err := st.ImportCapabilityPackage(pkg, v2, f2); err != nil {
		t.Fatal(err)
	}
	stored, _ = st.CapabilityPackage(pkg.ID)
	if !stored.Disabled || stored.LatestVersion != 2 {
		t.Fatalf("re-import changed disable state: %+v", stored)
	}
	if err := st.SetCapabilityPackageDisabled(pkg.ID, false); err != nil {
		t.Fatal(err)
	}
	stored, _ = st.CapabilityPackage(pkg.ID)
	if stored.Disabled {
		t.Fatalf("package still disabled: %+v", stored)
	}
}

func TestAgentCapabilityPackageBindingValidation(t *testing.T) {
	st, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	base := domain.AgentDefinition{ID: "package-bound-agent", Name: "package bound", ExecutorID: "mock", ProjectID: "platform"}
	base.CapabilityPackage = &domain.AgentCapabilityPackage{ID: "missing-package", Version: 1}
	if err := st.PutAgent(base); err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("missing package err = %v", err)
	}
	pkg, version, files := capabilityTestVersion(t, 1, map[string]domain.CapabilityPackageUpload{
		"skills/a/SKILL.md": {Content: "# A"},
	})
	if err := st.ImportCapabilityPackage(pkg, version, files); err != nil {
		t.Fatal(err)
	}
	base.CapabilityPackage = &domain.AgentCapabilityPackage{ID: pkg.ID, Version: 2}
	if err := st.PutAgent(base); err == nil || !strings.Contains(err.Error(), "版本") {
		t.Fatalf("missing version err = %v", err)
	}
	base.CapabilityPackage = &domain.AgentCapabilityPackage{ID: pkg.ID, Version: 1}
	if err := st.PutAgent(base); err != nil {
		t.Fatalf("valid binding rejected: %v", err)
	}
	stored, ok := st.Agent(base.ID)
	if !ok || stored.CapabilityPackage == nil || stored.CapabilityPackage.Version != 1 {
		t.Fatalf("stored binding = %+v", stored.CapabilityPackage)
	}
	_, v2, f2 := capabilityTestVersion(t, 2, map[string]domain.CapabilityPackageUpload{
		"skills/a/SKILL.md": {Content: "# A v2"},
	})
	if err := st.ImportCapabilityPackage(pkg, v2, f2); err != nil {
		t.Fatal(err)
	}
	if err := st.SetCapabilityPackageDisabled(pkg.ID, true); err != nil {
		t.Fatal(err)
	}
	// A new role cannot bind a disabled package.
	late := domain.AgentDefinition{
		ID: "late-package-agent", Name: "late package agent", ProjectID: "platform",
		CapabilityPackage: &domain.AgentCapabilityPackage{ID: pkg.ID, Version: 1},
	}
	if err := st.PutAgent(late); err == nil || !strings.Contains(err.Error(), "禁用") {
		t.Fatalf("new disabled package binding err = %v", err)
	}
	// An existing role keeps its unchanged binding through an unrelated edit
	// even after the package is disabled.
	base.Name = "package bound renamed"
	if err := st.PutAgent(base); err != nil {
		t.Fatalf("unchanged binding rejected after disable: %v", err)
	}
	stored, ok = st.Agent(base.ID)
	if !ok || stored.Name != "package bound renamed" || stored.CapabilityPackage == nil || stored.CapabilityPackage.Version != 1 {
		t.Fatalf("unchanged binding changed: %+v ok=%v", stored, ok)
	}
	// A changed binding is a new binding and is rejected.
	base.CapabilityPackage = &domain.AgentCapabilityPackage{ID: pkg.ID, Version: 2}
	if err := st.PutAgent(base); err == nil || !strings.Contains(err.Error(), "禁用") {
		t.Fatalf("changed binding to disabled package err = %v", err)
	}
}

// Ownership is written when the package first enters the store. A direct repo
// import cannot move it, so the HTTP authorization pre-check is not the only
// guard: a concurrent or non-HTTP importer cannot claim someone else's
// package or release a project package into the shared namespace.
func TestCapabilityPackageImportCannotMoveOwner(t *testing.T) {
	for _, tc := range []struct {
		name         string
		firstOwner   string
		claimedOwner string
	}{
		{name: "move to another project", firstOwner: "proj-a", claimedOwner: "proj-b"},
		{name: "claim a shared package", firstOwner: "", claimedOwner: "proj-a"},
		{name: "release a project package to shared", firstOwner: "proj-a", claimedOwner: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, err := OpenTest()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(st.Close)
			pkg, version, files := capabilityTestVersion(t, 1, map[string]domain.CapabilityPackageUpload{
				"skills/a/SKILL.md": {Content: "# v1"},
			})
			pkg.ProjectID = tc.firstOwner
			if err := st.ImportCapabilityPackage(pkg, version, files); err != nil {
				t.Fatal(err)
			}

			moved, movedVersion, movedFiles := capabilityTestVersion(t, 2, map[string]domain.CapabilityPackageUpload{
				"skills/a/SKILL.md": {Content: "# v2"},
			})
			moved.ProjectID = tc.claimedOwner
			err = st.ImportCapabilityPackage(moved, movedVersion, movedFiles)
			if !errors.Is(err, ErrCapabilityPackageOwnerMismatch) {
				t.Fatalf("owner move err = %v", err)
			}
			stored, ok := st.CapabilityPackage(pkg.ID)
			if !ok || stored.ProjectID != tc.firstOwner || stored.LatestVersion != 1 {
				t.Fatalf("rejected import changed the package: %+v ok=%v", stored, ok)
			}
			if _, exists := st.CapabilityPackageVersion(pkg.ID, 2); exists {
				t.Fatal("rejected import stored version 2")
			}

			// The same owner may still add a version, so the guard rejects
			// ownership moves only, not imports into an owned package.
			same, sameVersion, sameFiles := capabilityTestVersion(t, 2, map[string]domain.CapabilityPackageUpload{
				"skills/a/SKILL.md": {Content: "# v2"},
			})
			same.ProjectID = tc.firstOwner
			if err := st.ImportCapabilityPackage(same, sameVersion, sameFiles); err != nil {
				t.Fatalf("same-owner import err = %v", err)
			}
			stored, _ = st.CapabilityPackage(pkg.ID)
			if stored.ProjectID != tc.firstOwner || stored.LatestVersion != 2 {
				t.Fatalf("same-owner import = %+v", stored)
			}
		})
	}
}
