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
-- run_asset_pins changes for capability package pins:
--   * asset_kind widens VARCHAR(16) -> VARCHAR(32): the pin kind is the
--     18-character "capability_package", which the migration-043 width
--     truncates on MySQL (INSERT IGNORE) or rejects under strict mode.
--   * hash widens VARCHAR(32) -> VARCHAR(64) so a pin can hold an exact
--     sha256 manifest hash. Existing evolution pins keep their 16-character
--     content hashes and are unaffected.
--   * the primary key gains version: one run may bind two agents to different
--     versions of the same package and must keep both pins. Existing rows are
--     unique on the old key, so the wider key accepts them unchanged.
-- Apply this script before starting a binary that writes capability package
-- pins. Run it in a maintenance window: the ALTER TABLE below drops and
-- re-adds the primary key, and rebuilding the primary key rebuilds the whole
-- InnoDB table and its clustered index. That is a full table copy under a
-- metadata lock, not an in-place column widening, so it must not run against
-- live traffic. It is rerunnable: repeated MODIFY statements are no-ops and
-- the primary key is replaced with the same definition.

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

UPDATE run_asset_pins SET version = 0 WHERE version IS NULL;

ALTER TABLE run_asset_pins
  MODIFY asset_kind VARCHAR(32) NOT NULL,
  MODIFY hash VARCHAR(64),
  MODIFY version BIGINT NOT NULL,
  DROP PRIMARY KEY,
  ADD PRIMARY KEY (run_id, asset_kind, asset_id, version);
