package repo

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"agentflow/internal/domain"

	"gorm.io/gorm"
)

// ErrCapabilityPackageVersionExists protects the immutable version contract:
// one package version is written once and never updated.
var ErrCapabilityPackageVersionExists = errors.New("capability package version already exists")

// ErrCapabilityPackageVersionNotFound lets handlers answer 404 without
// treating a payload read failure as a missing version.
var ErrCapabilityPackageVersionNotFound = errors.New("capability package version not found")

// ErrCapabilityPackageOwnerMismatch rejects an import that would move an
// existing package to another project. Ownership is written once, when the
// package first enters the store, and the version transaction never rewrites
// it, so a concurrent or non-HTTP importer cannot claim someone else's package.
var ErrCapabilityPackageOwnerMismatch = errors.New("capability package owner cannot change")

type capabilityPackageRow struct {
	ID            string     `gorm:"column:id;primaryKey;size:64"`
	ProjectID     string     `gorm:"column:project_id;size:64;index:idx_capability_packages_project"`
	LatestVersion int        `gorm:"column:latest_version"`
	Payload       []byte     `gorm:"column:payload;type:json"`
	Created       *time.Time `gorm:"column:created_at"`
	Updated       *time.Time `gorm:"column:updated_at"`
}

func (capabilityPackageRow) TableName() string { return "capability_packages" }

type capabilityPackageVersionRow struct {
	PackageID    string     `gorm:"column:package_id;primaryKey;size:64"`
	Version      int        `gorm:"column:version;primaryKey;autoIncrement:false"`
	ManifestHash string     `gorm:"column:manifest_hash;size:64"`
	Payload      []byte     `gorm:"column:payload;type:json"`
	Created      *time.Time `gorm:"column:created_at"`
}

func (capabilityPackageVersionRow) TableName() string { return "capability_package_versions" }

type capabilityPackageFileRow struct {
	PackageID     string     `gorm:"column:package_id;primaryKey;size:64"`
	Version       int        `gorm:"column:version;primaryKey;autoIncrement:false"`
	Path          string     `gorm:"column:path;primaryKey;size:512"`
	Content       []byte     `gorm:"column:content;type:mediumblob"`
	Size          int64      `gorm:"column:size"`
	SHA256        string     `gorm:"column:sha256;size:64"`
	UnixMode      uint32     `gorm:"column:unix_mode"`
	SymlinkTarget string     `gorm:"column:symlink_target;type:text"`
	Created       *time.Time `gorm:"column:created_at"`
}

func (capabilityPackageFileRow) TableName() string { return "capability_package_files" }

func capabilityPackageFromRow(row capabilityPackageRow) domain.CapabilityPackage {
	var pkg domain.CapabilityPackage
	if err := jsonUnmarshal(row.Payload, &pkg); err != nil {
		pkg = domain.CapabilityPackage{ID: row.ID, ProjectID: row.ProjectID}
	}
	pkg.ID = row.ID
	pkg.ProjectID = row.ProjectID
	pkg.LatestVersion = row.LatestVersion
	if row.Created != nil {
		pkg.CreatedAt = *row.Created
	}
	if row.Updated != nil {
		pkg.UpdatedAt = *row.Updated
	}
	return pkg
}

func capabilityPackageFileFromRow(row capabilityPackageFileRow) domain.CapabilityPackageFile {
	return domain.CapabilityPackageFile{Content: row.Content, Mode: row.UnixMode, SymlinkTarget: row.SymlinkTarget}
}

// CapabilityPackages lists every stored package, newest update first. A read
// failure is returned instead of a well-formed empty list.
func (r *CapabilityPackagesRepo) CapabilityPackages() ([]domain.CapabilityPackage, error) {
	var rows []capabilityPackageRow
	if err := r.DB.Order("updated_at DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]domain.CapabilityPackage, 0, len(rows))
	for _, row := range rows {
		out = append(out, capabilityPackageFromRow(row))
	}
	return out, nil
}

// CapabilityPackage reads one package identity and its latest version number.
func (r *CapabilityPackagesRepo) CapabilityPackage(id string) (domain.CapabilityPackage, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return domain.CapabilityPackage{}, false
	}
	var row capabilityPackageRow
	if err := r.DB.Where("id = ?", id).Take(&row).Error; err != nil {
		return domain.CapabilityPackage{}, false
	}
	return capabilityPackageFromRow(row), true
}

// ImportCapabilityPackage stores one whole package version in a single
// transaction. The version row and its files are insert-only: importing an
// existing version fails and leaves the stored version untouched. Package
// metadata (name, source, license) may be refreshed; the disabled flag stays
// with the package so a re-import never silently re-enables it.
func (r *CapabilityPackagesRepo) ImportCapabilityPackage(pkg domain.CapabilityPackage, version domain.CapabilityPackageVersion, files map[string]domain.CapabilityPackageFile) error {
	return r.DB.Transaction(func(tx *gorm.DB) error {
		return importCapabilityPackageTx(tx, pkg, version, files)
	})
}

// importCapabilityPackageTx is the insert-only writer shared by the direct
// import path and the preset release importer. A preset import runs several of
// these inside one transaction so a failure rolls back every package version
// it already wrote.
func importCapabilityPackageTx(tx *gorm.DB, pkg domain.CapabilityPackage, version domain.CapabilityPackageVersion, files map[string]domain.CapabilityPackageFile) error {
	pkg.ID = strings.TrimSpace(pkg.ID)
	if pkg.ID == "" {
		return errors.New("capability package id is required")
	}
	if version.PackageID != pkg.ID || version.Version < 1 {
		return errors.New("capability package version does not belong to the package")
	}
	if version.ManifestHash == "" {
		return errors.New("capability package version needs a manifest hash")
	}
	now := time.Now().UTC()
	if pkg.CreatedAt.IsZero() {
		pkg.CreatedAt = now
	}
	pkg.UpdatedAt = now
	var existing capabilityPackageRow
	err := tx.Where("id = ?", pkg.ID).Take(&existing).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		row := capabilityPackageRow{
			ID: pkg.ID, ProjectID: strings.TrimSpace(pkg.ProjectID), LatestVersion: version.Version,
			Payload: mustJSON(pkg), Created: timePtr(pkg.CreatedAt), Updated: timePtr(pkg.UpdatedAt),
		}
		if err := tx.Create(&row).Error; err != nil {
			return fmt.Errorf("capability package write: %w", err)
		}
	case err != nil:
		return fmt.Errorf("capability package read: %w", err)
	default:
		stored := capabilityPackageFromRow(existing)
		if owner := strings.TrimSpace(pkg.ProjectID); owner != strings.TrimSpace(stored.ProjectID) {
			return fmt.Errorf("%w: %s is owned by %q, import requested %q", ErrCapabilityPackageOwnerMismatch, pkg.ID, stored.ProjectID, owner)
		}
		pkg.CreatedAt = stored.CreatedAt
		pkg.Disabled = stored.Disabled
		if stored.LatestVersion > pkg.LatestVersion {
			pkg.LatestVersion = stored.LatestVersion
		}
		if err := tx.Model(&capabilityPackageRow{}).Where("id = ?", pkg.ID).Updates(map[string]any{
			"latest_version": pkg.LatestVersion,
			"payload":        mustJSON(pkg),
			"updated_at":     timePtr(pkg.UpdatedAt),
		}).Error; err != nil {
			return fmt.Errorf("capability package write: %w", err)
		}
	}
	vrow := capabilityPackageVersionRow{
		PackageID: version.PackageID, Version: version.Version,
		ManifestHash: version.ManifestHash, Payload: mustJSON(version), Created: timePtr(version.CreatedAt),
	}
	if err := tx.Create(&vrow).Error; err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return fmt.Errorf("%w: %s", ErrCapabilityPackageVersionExists, domain.CapabilityPackageVersionLabel(version.PackageID, version.Version))
		}
		return fmt.Errorf("capability package version write: %w", err)
	}
	rows := make([]capabilityPackageFileRow, 0, len(files))
	for _, entry := range version.Entries {
		file, ok := files[entry.Path]
		if !ok {
			return fmt.Errorf("capability package %s is missing payload for %q", domain.CapabilityPackageVersionLabel(version.PackageID, version.Version), entry.Path)
		}
		rows = append(rows, capabilityPackageFileRow{
			PackageID: version.PackageID, Version: version.Version, Path: entry.Path,
			Content: file.Content, Size: entry.Size, SHA256: entry.SHA256, UnixMode: entry.UnixMode,
			SymlinkTarget: entry.SymlinkTarget, Created: timePtr(version.CreatedAt),
		})
	}
	if len(rows) > 0 {
		if err := tx.Create(&rows).Error; err != nil {
			return fmt.Errorf("capability package files write: %w", err)
		}
	}
	if version.Version > pkg.LatestVersion {
		if err := tx.Model(&capabilityPackageRow{}).Where("id = ?", pkg.ID).Update("latest_version", version.Version).Error; err != nil {
			return fmt.Errorf("capability package latest version: %w", err)
		}
	}
	return nil
}

// SetCapabilityPackageDisabled stops or resumes new bindings. Versions and
// pins stay readable either way.
func (r *CapabilityPackagesRepo) SetCapabilityPackageDisabled(id string, disabled bool) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("capability package id is required")
	}
	pkg, ok := r.CapabilityPackage(id)
	if !ok {
		return fmt.Errorf("capability package %q not found", id)
	}
	pkg.Disabled = disabled
	pkg.UpdatedAt = time.Now().UTC()
	return r.DB.Model(&capabilityPackageRow{}).Where("id = ?", id).Updates(map[string]any{
		"payload": mustJSON(pkg), "updated_at": timePtr(pkg.UpdatedAt),
	}).Error
}

// CapabilityPackageVersion reads one exact immutable version.
func (r *CapabilityPackagesRepo) CapabilityPackageVersion(id string, version int) (domain.CapabilityPackageVersion, bool) {
	id = strings.TrimSpace(id)
	if id == "" || version < 1 {
		return domain.CapabilityPackageVersion{}, false
	}
	var row capabilityPackageVersionRow
	if err := r.DB.Where("package_id = ? AND version = ?", id, version).Take(&row).Error; err != nil {
		return domain.CapabilityPackageVersion{}, false
	}
	var out domain.CapabilityPackageVersion
	if err := jsonUnmarshal(row.Payload, &out); err != nil {
		return domain.CapabilityPackageVersion{}, false
	}
	out.PackageID, out.Version, out.ManifestHash = row.PackageID, row.Version, row.ManifestHash
	if row.Created != nil {
		out.CreatedAt = *row.Created
	}
	return out, true
}

// LatestCapabilityPackageVersion reads the highest stored version.
func (r *CapabilityPackagesRepo) LatestCapabilityPackageVersion(id string) (domain.CapabilityPackageVersion, bool) {
	pkg, ok := r.CapabilityPackage(id)
	if !ok || pkg.LatestVersion < 1 {
		return domain.CapabilityPackageVersion{}, false
	}
	return r.CapabilityPackageVersion(pkg.ID, pkg.LatestVersion)
}

// CapabilityPackageFiles loads the frozen payload of one version.
func (r *CapabilityPackagesRepo) CapabilityPackageFiles(id string, version int) (map[string]domain.CapabilityPackageFile, error) {
	if _, ok := r.CapabilityPackageVersion(id, version); !ok {
		return nil, fmt.Errorf("%w: %s", ErrCapabilityPackageVersionNotFound, domain.CapabilityPackageVersionLabel(id, version))
	}
	var rows []capabilityPackageFileRow
	if err := r.DB.Where("package_id = ? AND version = ?", id, version).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string]domain.CapabilityPackageFile, len(rows))
	for _, row := range rows {
		out[row.Path] = capabilityPackageFileFromRow(row)
	}
	return out, nil
}

// CapabilityPackageIntegrity re-hashes the stored payload against the frozen
// manifest. A changed row, a missing row, a mode change or a stale manifest
// hash reports not OK instead of being skipped. A payload read failure is an
// error, never a report that claims every entry is missing.
func (r *CapabilityPackagesRepo) CapabilityPackageIntegrity(id string, version int) (domain.CapabilityIntegrityReport, error) {
	v, ok := r.CapabilityPackageVersion(id, version)
	if !ok {
		return domain.CapabilityIntegrityReport{}, fmt.Errorf("%w: %s", ErrCapabilityPackageVersionNotFound, domain.CapabilityPackageVersionLabel(id, version))
	}
	files, err := r.CapabilityPackageFiles(id, version)
	if err != nil {
		return domain.CapabilityIntegrityReport{}, err
	}
	return domain.VerifyCapabilityPackage(v, files), nil
}

// CapabilityPackagePin resolves the immutable pin a run records for a bound
// agent: the exact version and its manifest hash at freeze time.
func (r *CapabilityPackagesRepo) CapabilityPackagePin(id string, version int) (domain.RunAssetPin, bool) {
	v, ok := r.CapabilityPackageVersion(id, version)
	if !ok {
		return domain.RunAssetPin{}, false
	}
	return domain.RunAssetPin{AssetKind: domain.RunAssetKindCapabilityPackage, AssetID: v.PackageID, Version: v.Version, Hash: v.ManifestHash}, true
}
