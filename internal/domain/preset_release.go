package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Preset releases are explicit, versioned bundles of capability packages.
// They are installed by an administrator command, never by server startup:
// importing a release only pins package versions that already went through
// the normal capability package import validation.
var (
	// ErrPresetReleaseVersionConflict rejects a second manifest for the same
	// release version. A release version is insert-only; a changed payload must
	// be published under a new version.
	ErrPresetReleaseVersionConflict = errors.New("preset release version already exists with a different manifest hash")
	// ErrPresetPackageVersionConflict rejects a preset that points an existing
	// package version at different bytes. Package versions are immutable.
	ErrPresetPackageVersionConflict = errors.New("capability package version already exists with a different manifest hash")
)

// PresetPackageRef pins one exact package version inside a release. The
// manifest hash is repeated here so the release row can be audited without
// loading the package tables.
type PresetPackageRef struct {
	PackageID    string `json:"packageId"`
	Version      int    `json:"version"`
	ManifestHash string `json:"manifestHash"`
}

// PresetRelease is the stored row. ID is the release name (for example "v1")
// and ManifestHash is the sha256 of the release manifest bytes, which together
// with Version forms the insert-only idempotency key.
type PresetRelease struct {
	ID           string                  `json:"id"`
	Version      int                     `json:"version"`
	ManifestHash string                  `json:"manifestHash"`
	Upstream     CapabilityPackageSource `json:"upstream"`
	Packages     []PresetPackageRef      `json:"packages"`
	TemplateIDs  []string                `json:"templateIds,omitempty"`
	RoleIDs      []string                `json:"roleIds,omitempty"`
	CreatedAt    time.Time               `json:"createdAt"`
}

// PresetPackageMetadata is the mutable identity data of a bundled package.
// The version and its bytes stay immutable in capability_package_versions.
type PresetPackageMetadata struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	License     string `json:"license"`
	Shared      bool   `json:"shared,omitempty"`
}

// PresetPackageFileRef is one file the release manifest checks byte for byte
// at import time. Mode is optional; a zero value is normalized to 0644 by the
// capability package builder.
type PresetPackageFileRef struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
	Mode   uint32 `json:"mode,omitempty"`
}

// PresetPackageManifest declares one capability package inside a release.
type PresetPackageManifest struct {
	PackageID    string                 `json:"packageId"`
	Version      int                    `json:"version"`
	ManifestHash string                 `json:"manifestHash"`
	Package      PresetPackageMetadata  `json:"package"`
	Files        []PresetPackageFileRef `json:"files"`
}

// PresetReleaseManifest is the on-disk deploy/presets/<release>/manifest.json
// shape. The file is not trusted until its sidecar sha256 and every declared
// file hash have been verified.
type PresetReleaseManifest struct {
	Release     string                  `json:"release"`
	Version     int                     `json:"version"`
	Upstream    CapabilityPackageSource `json:"upstream"`
	Packages    []PresetPackageManifest `json:"packages"`
	TemplateIDs []string                `json:"templateIds,omitempty"`
	RoleIDs     []string                `json:"roleIds,omitempty"`
}

// PresetPackageImport carries an already validated package version and its
// payload to the insert-only repo writer.
type PresetPackageImport struct {
	Package CapabilityPackage
	Version CapabilityPackageVersion
	Files   map[string]CapabilityPackageFile
}

// ValidatePresetHash checks the 64-character lowercase-or-uppercase sha256
// form used by both the release manifest sidecar and package file refs.
func ValidatePresetHash(hash string) error {
	raw := strings.TrimSpace(hash)
	if len(raw) != sha256.Size*2 {
		return fmt.Errorf("sha256 必须是 %d 个十六进制字符", sha256.Size*2)
	}
	if _, err := hex.DecodeString(raw); err != nil {
		return fmt.Errorf("sha256 含非法字符: %w", err)
	}
	return nil
}

// PresetManifestHash hashes the exact manifest bytes read from disk. The
// release manifest never embeds its own hash; a sidecar manifest.sha256 does.
func PresetManifestHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// ParsePresetReleaseManifest decodes and validates a manifest before any file
// is read from disk. A malformed manifest is rejected as a whole.
func ParsePresetReleaseManifest(data []byte) (PresetReleaseManifest, error) {
	var m PresetReleaseManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return PresetReleaseManifest{}, fmt.Errorf("preset manifest json: %w", err)
	}
	m.Release = strings.TrimSpace(m.Release)
	if err := ValidateResourceID(m.Release); err != nil {
		return PresetReleaseManifest{}, fmt.Errorf("preset release: %w", err)
	}
	if m.Version < 1 {
		return PresetReleaseManifest{}, errors.New("preset release version must be positive")
	}
	if strings.TrimSpace(m.Upstream.Provider) == "" {
		return PresetReleaseManifest{}, errors.New("preset release needs upstream provider")
	}
	if len(m.Packages) == 0 {
		return PresetReleaseManifest{}, errors.New("preset release has no packages")
	}
	for i := range m.Packages {
		pm := &m.Packages[i]
		pm.PackageID = strings.TrimSpace(pm.PackageID)
		pm.ManifestHash = strings.TrimSpace(pm.ManifestHash)
		if err := ValidateResourceID(pm.PackageID); err != nil {
			return PresetReleaseManifest{}, fmt.Errorf("preset package %d: %w", i, err)
		}
		if pm.Version < 1 {
			return PresetReleaseManifest{}, fmt.Errorf("preset package %s: version must be positive", pm.PackageID)
		}
		if err := ValidatePresetHash(pm.ManifestHash); err != nil {
			return PresetReleaseManifest{}, fmt.Errorf("preset package %s manifest hash: %w", pm.PackageID, err)
		}
		pm.Package.Name = strings.TrimSpace(pm.Package.Name)
		pm.Package.License = strings.TrimSpace(pm.Package.License)
		if pm.Package.Name == "" || pm.Package.License == "" {
			return PresetReleaseManifest{}, fmt.Errorf("preset package %s needs name and license", pm.PackageID)
		}
		if len(pm.Files) == 0 {
			return PresetReleaseManifest{}, fmt.Errorf("preset package %s has no files", pm.PackageID)
		}
		seen := make(map[string]string, len(pm.Files))
		for j := range pm.Files {
			ref := &pm.Files[j]
			ref.Path = strings.TrimSpace(ref.Path)
			ref.SHA256 = strings.TrimSpace(ref.SHA256)
			if err := ValidateCapabilityPackagePath(ref.Path); err != nil {
				return PresetReleaseManifest{}, fmt.Errorf("preset package %s file %d: %w", pm.PackageID, j, err)
			}
			if err := ValidatePresetHash(ref.SHA256); err != nil {
				return PresetReleaseManifest{}, fmt.Errorf("preset package %s file %s: %w", pm.PackageID, ref.Path, err)
			}
			if ref.Size < 0 {
				return PresetReleaseManifest{}, fmt.Errorf("preset package %s file %s has negative size", pm.PackageID, ref.Path)
			}
			key := strings.ToLower(ref.Path)
			if prev, dup := seen[key]; dup {
				return PresetReleaseManifest{}, fmt.Errorf("preset package %s file %q duplicates %q", pm.PackageID, ref.Path, prev)
			}
			seen[key] = ref.Path
		}
	}
	return m, nil
}

// DeduplicatePackages keeps one entry per (packageId, version). Identical pins
// collapse into one import; the same pin with two different hashes is a
// conflict and never silently picks a winner.
func (m PresetReleaseManifest) DeduplicatePackages() ([]PresetPackageManifest, error) {
	seen := make(map[string]string, len(m.Packages))
	out := make([]PresetPackageManifest, 0, len(m.Packages))
	for _, pm := range m.Packages {
		label := CapabilityPackageVersionLabel(pm.PackageID, pm.Version)
		if prev, ok := seen[label]; ok {
			if !strings.EqualFold(prev, pm.ManifestHash) {
				return nil, fmt.Errorf("%w: %s", ErrPresetPackageVersionConflict, label)
			}
			continue
		}
		seen[label] = pm.ManifestHash
		out = append(out, pm)
	}
	return out, nil
}

// Normalize builds the stored release row. Package pins are deduplicated, and
// manifestHash is the verified sha256 of the exact bytes that were parsed.
func (m PresetReleaseManifest) Normalize(manifestHash string, now time.Time) (PresetRelease, error) {
	if err := ValidatePresetHash(manifestHash); err != nil {
		return PresetRelease{}, fmt.Errorf("preset release manifest hash: %w", err)
	}
	packages, err := m.DeduplicatePackages()
	if err != nil {
		return PresetRelease{}, err
	}
	refs := make([]PresetPackageRef, 0, len(packages))
	for _, pm := range packages {
		refs = append(refs, PresetPackageRef{PackageID: pm.PackageID, Version: pm.Version, ManifestHash: pm.ManifestHash})
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	return PresetRelease{
		ID:           m.Release,
		Version:      m.Version,
		ManifestHash: strings.ToLower(strings.TrimSpace(manifestHash)),
		Upstream:     m.Upstream,
		Packages:     refs,
		TemplateIDs:  append([]string(nil), m.TemplateIDs...),
		RoleIDs:      append([]string(nil), m.RoleIDs...),
		CreatedAt:    now.UTC(),
	}, nil
}
