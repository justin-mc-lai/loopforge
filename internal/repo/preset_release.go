package repo

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"agentflow/internal/domain"

	"gorm.io/gorm"
)

// presetReleaseRow is insert-only. The composite primary key is the
// idempotency contract: one release version has exactly one manifest hash,
// and re-importing the same manifest is a no-op.
type presetReleaseRow struct {
	ID           string     `gorm:"column:id;primaryKey;size:64"`
	Version      int        `gorm:"column:version;primaryKey;autoIncrement:false"`
	ManifestHash string     `gorm:"column:manifest_hash;primaryKey;size:64"`
	Payload      []byte     `gorm:"column:payload;type:json"`
	Created      *time.Time `gorm:"column:created_at"`
}

func (presetReleaseRow) TableName() string { return "preset_releases" }

// PresetReleaseRepo owns imported preset releases. It has no update path:
// changing a manifest means publishing a new release version.
type PresetReleaseRepo struct {
	*deps
}

func presetReleaseFromRow(row presetReleaseRow) domain.PresetRelease {
	var rel domain.PresetRelease
	if err := jsonUnmarshal(row.Payload, &rel); err != nil {
		rel = domain.PresetRelease{ID: row.ID, Version: row.Version, ManifestHash: row.ManifestHash}
	}
	rel.ID = row.ID
	rel.Version = row.Version
	rel.ManifestHash = row.ManifestHash
	if row.Created != nil {
		rel.CreatedAt = *row.Created
	}
	return rel
}

// PresetReleases lists every imported release, newest first.
func (r *PresetReleaseRepo) PresetReleases() ([]domain.PresetRelease, error) {
	var rows []presetReleaseRow
	if err := r.DB.Order("created_at DESC, id ASC, version ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]domain.PresetRelease, 0, len(rows))
	for _, row := range rows {
		out = append(out, presetReleaseFromRow(row))
	}
	return out, nil
}

// PresetRelease reads one exact release manifest hash.
func (r *PresetReleaseRepo) PresetRelease(id string, version int, manifestHash string) (domain.PresetRelease, bool) {
	id = strings.TrimSpace(id)
	manifestHash = strings.TrimSpace(manifestHash)
	if id == "" || version < 1 || manifestHash == "" {
		return domain.PresetRelease{}, false
	}
	var row presetReleaseRow
	if err := r.DB.Where("id = ? AND version = ? AND manifest_hash = ?", id, version, manifestHash).Take(&row).Error; err != nil {
		return domain.PresetRelease{}, false
	}
	return presetReleaseFromRow(row), true
}

// ImportPresetRelease writes the release row and every new package version in
// one transaction. When the exact release is already stored it is a no-op; a
// different manifest for the same release version is rejected. A package
// version already stored with the same manifest hash is reused, with a
// different hash it is rejected, so a preset can never rewrite frozen bytes.
func (r *PresetReleaseRepo) ImportPresetRelease(rel domain.PresetRelease, packages []domain.PresetPackageImport) error {
	rel.ID = strings.TrimSpace(rel.ID)
	if err := domain.ValidateResourceID(rel.ID); err != nil {
		return fmt.Errorf("preset release id: %w", err)
	}
	if rel.Version < 1 {
		return errors.New("preset release version must be positive")
	}
	if err := domain.ValidatePresetHash(rel.ManifestHash); err != nil {
		return fmt.Errorf("preset release manifest hash: %w", err)
	}
	rel.ManifestHash = strings.ToLower(strings.TrimSpace(rel.ManifestHash))
	return r.DB.Transaction(func(tx *gorm.DB) error {
		var existing presetReleaseRow
		err := tx.Where("id = ? AND version = ?", rel.ID, rel.Version).Take(&existing).Error
		switch {
		case err == nil:
			if !strings.EqualFold(existing.ManifestHash, rel.ManifestHash) {
				return fmt.Errorf("%w: %s v%d", domain.ErrPresetReleaseVersionConflict, rel.ID, rel.Version)
			}
			return nil
		case !errors.Is(err, gorm.ErrRecordNotFound):
			return fmt.Errorf("preset release read: %w", err)
		}

		for _, in := range packages {
			label := domain.CapabilityPackageVersionLabel(in.Version.PackageID, in.Version.Version)
			var stored capabilityPackageVersionRow
			err := tx.Where("package_id = ? AND version = ?", in.Version.PackageID, in.Version.Version).Take(&stored).Error
			switch {
			case err == nil:
				if !strings.EqualFold(stored.ManifestHash, in.Version.ManifestHash) {
					return fmt.Errorf("%w: %s", domain.ErrPresetPackageVersionConflict, label)
				}
				continue
			case !errors.Is(err, gorm.ErrRecordNotFound):
				return fmt.Errorf("capability package version read for %s: %w", label, err)
			}
			if err := importCapabilityPackageTx(tx, in.Package, in.Version, in.Files); err != nil {
				return fmt.Errorf("preset package %s: %w", label, err)
			}
		}

		now := time.Now().UTC()
		if rel.CreatedAt.IsZero() {
			rel.CreatedAt = now
		}
		row := presetReleaseRow{
			ID: rel.ID, Version: rel.Version, ManifestHash: rel.ManifestHash,
			Payload: mustJSON(rel), Created: timePtr(rel.CreatedAt),
		}
		if err := tx.Create(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrDuplicatedKey) {
				return fmt.Errorf("%w: %s v%d", domain.ErrPresetReleaseVersionConflict, rel.ID, rel.Version)
			}
			return fmt.Errorf("preset release write: %w", err)
		}
		return nil
	})
}
