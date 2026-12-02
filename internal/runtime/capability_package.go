package runtime

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"agentflow/internal/domain"
)

// MaterializeCapabilityPackage writes one frozen capability package tree.
//
// It is the strict counterpart of WriteSkillTree. A manifest entry with no
// payload, a byte, size or mode mismatch, a payload file the manifest does not
// list, or a symlink that leaves the package root fails the whole write; the
// target directory is removed again so no half-materialized tree survives.
func MaterializeCapabilityPackage(dir string, version domain.CapabilityPackageVersion, files map[string]domain.CapabilityPackageFile) error {
	report := domain.VerifyCapabilityPackage(version, files)
	if !report.OK {
		return fmt.Errorf("capability package %s failed integrity: %s", domain.CapabilityPackageVersionLabel(version.PackageID, version.Version), capabilityReportError(report))
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	entries := make([]domain.CapabilityPackageEntry, len(version.Entries))
	copy(entries, version.Entries)
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	// Regular files first, links last: a link can then never receive a later
	// file write through its target.
	for _, entry := range entries {
		if entry.SymlinkTarget != "" {
			continue
		}
		file, ok := files[entry.Path]
		if err := materializeCapabilityFile(dir, version, entry, file, ok); err != nil {
			os.RemoveAll(dir)
			return err
		}
	}
	for _, entry := range entries {
		if entry.SymlinkTarget == "" {
			continue
		}
		if err := domain.ValidateCapabilityPackagePath(entry.Path); err != nil {
			os.RemoveAll(dir)
			return err
		}
		if err := domain.ValidateCapabilitySymlinkTarget(entry.Path, entry.SymlinkTarget); err != nil {
			os.RemoveAll(dir)
			return err
		}
		target := filepath.Join(dir, filepath.FromSlash(entry.Path))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			os.RemoveAll(dir)
			return err
		}
		if err := os.Symlink(filepath.FromSlash(entry.SymlinkTarget), target); err != nil {
			os.RemoveAll(dir)
			return err
		}
	}
	return nil
}

func materializeCapabilityFile(dir string, version domain.CapabilityPackageVersion, entry domain.CapabilityPackageEntry, file domain.CapabilityPackageFile, present bool) error {
	if err := domain.ValidateCapabilityPackagePath(entry.Path); err != nil {
		return err
	}
	if !present {
		return fmt.Errorf("capability package %s has no payload for %q", domain.CapabilityPackageVersionLabel(version.PackageID, version.Version), entry.Path)
	}
	target := filepath.Join(dir, filepath.FromSlash(entry.Path))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	mode := os.FileMode(domain.NormalizeSkillFileMode(file.Mode))
	if err := os.WriteFile(target, file.Content, mode); err != nil {
		return err
	}
	// WriteFile applies the process umask; an explicit chmod keeps the frozen
	// executable bit.
	return os.Chmod(target, mode)
}

func capabilityReportError(report domain.CapabilityIntegrityReport) string {
	parts := make([]string, 0, 4)
	if !report.ManifestMatch {
		parts = append(parts, fmt.Sprintf("manifest hash %s does not describe the entries (%s)", report.ManifestHash, report.ComputedHash))
	}
	if report.Missing > 0 {
		parts = append(parts, fmt.Sprintf("%d manifest entries have no payload", report.Missing))
	}
	if report.Mismatched > 0 {
		parts = append(parts, fmt.Sprintf("%d entries do not match their bytes, size or mode", report.Mismatched))
	}
	if len(report.Unexpected) > 0 {
		parts = append(parts, "payload not listed by the manifest: "+strings.Join(report.Unexpected, ", "))
	}
	if len(parts) == 0 {
		return "unknown integrity failure"
	}
	return strings.Join(parts, "; ")
}
