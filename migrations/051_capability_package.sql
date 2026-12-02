-- 051: capability package manifest, immutable versions and payload files.
--
-- Manual additive DDL. Code never migrates or seeds: repo.Open() only runs
-- gorm's incremental DDL (missing tables/columns/indexes), so a fresh install
-- gets the same tables from AutoMigrate while an upgrade applies this script.
--
-- capability_packages            package identity and metadata (mutable row)
-- capability_package_versions    one insert-only row per frozen manifest
-- capability_package_files       payload bytes, mode and hash per manifest entry
--
-- The version row and its file rows are written in one transaction. There is
-- no update path for a stored version: re-importing the same version fails.
--
-- run_asset_pins.hash widens from VARCHAR(32) to VARCHAR(64) so a run pin can
-- hold an exact sha256 manifest hash. Existing evolution pins keep their
-- 16-character content hashes and are unaffected. Apply this script before
-- starting a binary that writes capability package pins.

CREATE TABLE IF NOT EXISTS capability_packages (
  id             VARCHAR(64) NOT NULL,
  project_id     VARCHAR(64) NOT NULL DEFAULT '',
  latest_version BIGINT NOT NULL DEFAULT 0,
  payload        JSON,
  created_at     DATETIME(3) NULL,
  updated_at     DATETIME(3) NULL,
  PRIMARY KEY (id),
  KEY idx_capability_packages_project (project_id)
) CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS capability_package_versions (
  package_id    VARCHAR(64) NOT NULL,
  version       BIGINT NOT NULL,
  manifest_hash VARCHAR(64) NOT NULL DEFAULT '',
  payload       JSON,
  created_at    DATETIME(3) NULL,
  PRIMARY KEY (package_id, version)
) CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS capability_package_files (
  package_id     VARCHAR(64) NOT NULL,
  version        BIGINT NOT NULL,
  path           VARCHAR(512) NOT NULL,
  content        MEDIUMBLOB,
  size           BIGINT NOT NULL DEFAULT 0,
  sha256         VARCHAR(64) NOT NULL DEFAULT '',
  unix_mode      BIGINT NOT NULL DEFAULT 0,
  symlink_target TEXT,
  created_at     DATETIME(3) NULL,
  PRIMARY KEY (package_id, version, path)
) CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;

ALTER TABLE run_asset_pins MODIFY hash VARCHAR(64);
