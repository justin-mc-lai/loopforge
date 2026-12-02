package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"
	"unicode/utf8"

	"agentflow/internal/domain"
	"agentflow/internal/repo"
)

// runPresetAction implements -preset-action. It is an explicit administrator
// command: starting the server never imports a release. status reads the
// insert-only release rows and re-hashes every pinned package version; import
// verifies a manifest and writes a release plus its packages in one tx.
func runPresetAction(s *repo.Store, action, release string, out io.Writer) error {
	switch action {
	case "status":
		return writePresetStatus(s, out)
	case "import":
		return importPresetRelease(s, release, out)
	default:
		return errors.New("-preset-action must be status or import")
	}
}

func writePresetStatus(s *repo.Store, out io.Writer) error {
	releases, err := s.PresetReleases()
	if err != nil {
		return fmt.Errorf("preset release list: %w", err)
	}
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "RELEASE\tVERSION\tMANIFEST\tPACKAGE\tPKG_VERSION\tPKG_MANIFEST\tINTEGRITY")
	for _, rel := range releases {
		if len(rel.Packages) == 0 {
			fmt.Fprintf(w, "%s\t%d\t%s\t-\t-\t-\tNO_PACKAGES\n", rel.ID, rel.Version, rel.ManifestHash)
			continue
		}
		for _, ref := range rel.Packages {
			integrity := "OK"
			report, err := s.CapabilityPackageIntegrity(ref.PackageID, ref.Version)
			switch {
			case err == nil && report.OK:
				integrity = "OK"
			case err == nil:
				integrity = fmt.Sprintf("FAIL(missing=%d,mismatched=%d,manifestMatch=%t)", report.Missing, report.Mismatched, report.ManifestMatch)
			case errors.Is(err, repo.ErrCapabilityPackageVersionNotFound):
				integrity = "MISSING"
			default:
				return fmt.Errorf("preset package integrity %s: %w", domain.CapabilityPackageVersionLabel(ref.PackageID, ref.Version), err)
			}
			fmt.Fprintf(w, "%s\t%d\t%s\t%s\t%d\t%s\t%s\n",
				rel.ID, rel.Version, rel.ManifestHash,
				ref.PackageID, ref.Version, ref.ManifestHash, integrity)
		}
	}
	return w.Flush()
}

// resolvePresetManifestPath accepts a release name (deploy/presets/<name>), a
// release directory, or a direct manifest.json path. The sidecar hash always
// lives next to the manifest with the .sha256 suffix.
func resolvePresetManifestPath(value string) (string, string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		value = "v1"
	}
	if strings.HasSuffix(value, ".json") {
		p := filepath.Clean(value)
		return p, filepath.Dir(p), nil
	}
	if info, err := os.Stat(value); err == nil && info.IsDir() {
		dir := filepath.Clean(value)
		return filepath.Join(dir, "manifest.json"), dir, nil
	}
	dir := filepath.Join("deploy", "presets", value)
	return filepath.Join(dir, "manifest.json"), dir, nil
}

func readPresetManifest(path string) (domain.PresetReleaseManifest, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return domain.PresetReleaseManifest{}, "", fmt.Errorf("preset manifest %s: %w", path, err)
	}
	hash := domain.PresetManifestHash(data)
	sidecarPath := strings.TrimSuffix(path, ".json") + ".sha256"
	sidecar, err := os.ReadFile(sidecarPath)
	if err != nil {
		return domain.PresetReleaseManifest{}, "", fmt.Errorf("preset manifest hash %s: %w", sidecarPath, err)
	}
	expected := strings.TrimSpace(string(sidecar))
	if err := domain.ValidatePresetHash(expected); err != nil {
		return domain.PresetReleaseManifest{}, "", fmt.Errorf("preset manifest hash %s: %w", sidecarPath, err)
	}
	if !strings.EqualFold(expected, hash) {
		return domain.PresetReleaseManifest{}, "", fmt.Errorf("preset manifest hash mismatch: sidecar %s, actual %s", expected, hash)
	}
	m, err := domain.ParsePresetReleaseManifest(data)
	if err != nil {
		return domain.PresetReleaseManifest{}, "", err
	}
	return m, hash, nil
}

func importPresetRelease(s *repo.Store, release string, out io.Writer) error {
	manifestPath, dir, err := resolvePresetManifestPath(release)
	if err != nil {
		return err
	}
	m, manifestHash, err := readPresetManifest(manifestPath)
	if err != nil {
		return err
	}
	if _, ok := s.PresetRelease(m.Release, m.Version, manifestHash); ok {
		fmt.Fprintf(out, "preset %s v%d already imported (%s); skipping\n", m.Release, m.Version, manifestHash)
		return nil
	}
	packages, err := m.DeduplicatePackages()
	if err != nil {
		return err
	}
	rel, err := m.Normalize(manifestHash, time.Now().UTC())
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	imports := make([]domain.PresetPackageImport, 0, len(packages))
	for _, pm := range packages {
		in, err := buildPresetPackageImport(m, pm, dir, now)
		if err != nil {
			return err
		}
		imports = append(imports, in)
	}
	if err := s.ImportPresetRelease(rel, imports); err != nil {
		return fmt.Errorf("preset import %s v%d: %w", m.Release, m.Version, err)
	}
	fmt.Fprintf(out, "imported preset %s v%d (%s): %d package version(s)\n", m.Release, m.Version, manifestHash, len(imports))
	return nil
}

// buildPresetPackageImport reads one package's files from the release
// directory and checks every byte against the manifest before the domain
// builder freezes a capability package version.
func buildPresetPackageImport(m domain.PresetReleaseManifest, pm domain.PresetPackageManifest, dir string, now time.Time) (domain.PresetPackageImport, error) {
	label := domain.CapabilityPackageVersionLabel(pm.PackageID, pm.Version)
	files := make(map[string]domain.CapabilityPackageUpload, len(pm.Files))
	entries := make([]domain.CapabilityManifestEntry, 0, len(pm.Files))
	for _, ref := range pm.Files {
		full := filepath.Join(dir, filepath.FromSlash(ref.Path))
		if rel, err := filepath.Rel(dir, full); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return domain.PresetPackageImport{}, fmt.Errorf("preset package %s file %q escapes the release directory", label, ref.Path)
		}
		content, err := os.ReadFile(full)
		if err != nil {
			return domain.PresetPackageImport{}, fmt.Errorf("preset package %s file %q: %w", label, ref.Path, err)
		}
		sum := sha256.Sum256(content)
		actualHash := hex.EncodeToString(sum[:])
		if !strings.EqualFold(actualHash, ref.SHA256) {
			return domain.PresetPackageImport{}, fmt.Errorf("preset package %s file %q sha256 mismatch: manifest %s, actual %s", label, ref.Path, ref.SHA256, actualHash)
		}
		if int64(len(content)) != ref.Size {
			return domain.PresetPackageImport{}, fmt.Errorf("preset package %s file %q size mismatch: manifest %d, actual %d", label, ref.Path, ref.Size, len(content))
		}
		upload := domain.CapabilityPackageUpload{Mode: ref.Mode}
		if utf8.Valid(content) && !strings.ContainsRune(string(content), 0) {
			upload.Content = string(content)
		} else {
			upload.ContentBase64 = base64.StdEncoding.EncodeToString(content)
		}
		files[ref.Path] = upload
		size := ref.Size
		mode := ref.Mode
		entries = append(entries, domain.CapabilityManifestEntry{
			Path: ref.Path, SHA256: ref.SHA256, Size: &size, Mode: &mode,
		})
	}
	in := domain.CapabilityPackageImport{
		Package: domain.CapabilityPackage{
			ID: pm.PackageID, Name: pm.Package.Name, Description: pm.Package.Description,
			Source: m.Upstream, License: pm.Package.License, Shared: pm.Package.Shared,
			LatestVersion: pm.Version,
		},
		Version:      pm.Version,
		ManifestHash: pm.ManifestHash,
		Entries:      entries,
		Files:        files,
	}
	version, payload, err := domain.BuildCapabilityPackageVersion(in, now)
	if err != nil {
		return domain.PresetPackageImport{}, fmt.Errorf("preset package %s: %w", label, err)
	}
	if !strings.EqualFold(version.ManifestHash, pm.ManifestHash) {
		return domain.PresetPackageImport{}, fmt.Errorf("%w: %s declared %s, computed %s", domain.ErrPresetPackageVersionConflict, label, pm.ManifestHash, version.ManifestHash)
	}
	return domain.PresetPackageImport{Package: in.Package, Version: version, Files: payload}, nil
}
