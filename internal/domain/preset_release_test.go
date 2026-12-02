package domain

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func validPresetManifestJSON(t *testing.T) []byte {
	t.Helper()
	m := PresetReleaseManifest{
		Release:  "v1",
		Version:  1,
		Upstream: CapabilityPackageSource{Provider: "local", Repo: "deploy/presets/v1"},
		Packages: []PresetPackageManifest{{
			PackageID:    "preset-core",
			Version:      1,
			ManifestHash: strings.Repeat("a", 64),
			Package:      PresetPackageMetadata{Name: "Preset Core", License: "MIT"},
			Files: []PresetPackageFileRef{{
				Path:   "packages/preset-core/README.md",
				SHA256: strings.Repeat("b", 64),
				Size:   12,
				Mode:   0o644,
			}},
		}},
	}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestParsePresetReleaseManifestValid(t *testing.T) {
	m, err := ParsePresetReleaseManifest(validPresetManifestJSON(t))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if m.Release != "v1" || m.Version != 1 || len(m.Packages) != 1 {
		t.Fatalf("unexpected manifest: %+v", m)
	}
	if m.Packages[0].Files[0].Path != "packages/preset-core/README.md" {
		t.Fatalf("unexpected file: %+v", m.Packages[0].Files[0])
	}
	hash := PresetManifestHash(validPresetManifestJSON(t))
	rel, err := m.Normalize(hash, time.Unix(1700000000, 0))
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if rel.ID != "v1" || rel.Version != 1 || rel.ManifestHash != hash {
		t.Fatalf("unexpected release: %+v", rel)
	}
	if len(rel.Packages) != 1 || rel.Packages[0].PackageID != "preset-core" || rel.Packages[0].ManifestHash != strings.Repeat("a", 64) {
		t.Fatalf("unexpected package refs: %+v", rel.Packages)
	}
	if !rel.CreatedAt.Equal(time.Unix(1700000000, 0).UTC()) {
		t.Fatalf("unexpected createdAt: %v", rel.CreatedAt)
	}
}

func TestParsePresetReleaseManifestRejectsInvalid(t *testing.T) {
	base := func() PresetReleaseManifest {
		m, err := ParsePresetReleaseManifest(validPresetManifestJSON(t))
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	cases := []struct {
		name   string
		mutate func(*PresetReleaseManifest)
	}{
		{"empty release", func(m *PresetReleaseManifest) { m.Release = "" }},
		{"release with slash", func(m *PresetReleaseManifest) { m.Release = "v/1" }},
		{"zero version", func(m *PresetReleaseManifest) { m.Version = 0 }},
		{"no upstream", func(m *PresetReleaseManifest) { m.Upstream = CapabilityPackageSource{} }},
		{"no packages", func(m *PresetReleaseManifest) { m.Packages = nil }},
		{"bad package id", func(m *PresetReleaseManifest) { m.Packages[0].PackageID = "" }},
		{"bad package version", func(m *PresetReleaseManifest) { m.Packages[0].Version = 0 }},
		{"short package hash", func(m *PresetReleaseManifest) { m.Packages[0].ManifestHash = "abc" }},
		{"no package name", func(m *PresetReleaseManifest) { m.Packages[0].Package.Name = "" }},
		{"no license", func(m *PresetReleaseManifest) { m.Packages[0].Package.License = "" }},
		{"no files", func(m *PresetReleaseManifest) { m.Packages[0].Files = nil }},
		{"escaping path", func(m *PresetReleaseManifest) { m.Packages[0].Files[0].Path = "../outside.md" }},
		{"bad file hash", func(m *PresetReleaseManifest) { m.Packages[0].Files[0].SHA256 = "xyz" }},
		{"negative size", func(m *PresetReleaseManifest) { m.Packages[0].Files[0].Size = -1 }},
		{
			"duplicate file path",
			func(m *PresetReleaseManifest) {
				m.Packages[0].Files = append(m.Packages[0].Files, m.Packages[0].Files[0])
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := base()
			tc.mutate(&m)
			data, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ParsePresetReleaseManifest(data); err == nil {
				t.Fatal("expected rejection")
			}
		})
	}
}

func TestPresetReleaseManifestDeduplicatesPins(t *testing.T) {
	m, err := ParsePresetReleaseManifest(validPresetManifestJSON(t))
	if err != nil {
		t.Fatal(err)
	}
	duplicate := m.Packages[0]
	duplicate.Package.Name = "same pin, other metadata"
	m.Packages = append(m.Packages, duplicate)

	packages, err := m.DeduplicatePackages()
	if err != nil {
		t.Fatalf("dedupe: %v", err)
	}
	if len(packages) != 1 {
		t.Fatalf("want one package import, got %d", len(packages))
	}
	rel, err := m.Normalize(strings.Repeat("c", 64), time.Now())
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if len(rel.Packages) != 1 {
		t.Fatalf("want one pinned ref, got %d", len(rel.Packages))
	}

	m.Packages[1].ManifestHash = strings.Repeat("d", 64)
	if _, err := m.DeduplicatePackages(); !errors.Is(err, ErrPresetPackageVersionConflict) {
		t.Fatalf("want package version conflict, got %v", err)
	}
}

func TestPresetManifestHashTracksExactBytes(t *testing.T) {
	first := validPresetManifestJSON(t)
	if got := PresetManifestHash(first); got != PresetManifestHash(first) {
		t.Fatal("hash is not deterministic")
	}
	second := append([]byte(nil), first...)
	second[len(second)-1] = ' '
	if PresetManifestHash(first) == PresetManifestHash(second) {
		t.Fatal("hash did not change with manifest bytes")
	}
	if err := ValidatePresetHash(PresetManifestHash(first)); err != nil {
		t.Fatalf("generated hash is not valid: %v", err)
	}
	if err := ValidatePresetHash(strings.ToUpper(PresetManifestHash(first))); err != nil {
		t.Fatalf("uppercase hash should be accepted: %v", err)
	}
}
