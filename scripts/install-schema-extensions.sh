#!/usr/bin/env bash
# Bring the Compose database up to what this release reads but gorm
# AutoMigrate cannot create: the generated columns from migration 001, the
# INSERT IGNORE starter catalog, the 「发起 MR」 node of the built-in code delivery
# LOOPs from migration 033, the MR roles' Git credential instructions from
# migration 038, and the built-in LOOP terminology from migration 043.
# Preset releases are NOT imported here: use the explicit administrator
# command `agentflow -preset-action import -preset-release v1` after startup.
# The installer and `./start.sh pull` replay these steps
# after the platform is healthy.
set -euo pipefail
cd "$(dirname "$0")/.."
source scripts/docker-access.sh

if ! bash scripts/install-observability-schema.sh; then
  printf '\n✗ Could not add the generated columns run details need.\n' >&2
  printf '  Run migrations/001_run_obs_generated_columns.sql against the LoopForge database, then retry.\n' >&2
  exit 1
fi
# Preset releases stay explicit, but the installer is that explicit step: the
# shipped pstack release must exist before seed 003/004 bind it to the preset
# roles. A server restart never imports a release.
# Copy the shipped release into the running platform first: an older image may
# not contain deploy/presets yet, while the host checkout always does.
docker_access compose cp deploy/presets/v2 platform:/app/deploy/presets/v2
docker_access compose exec -T platform /app/bin/agentflow \
  -preset-action import -preset-release /app/deploy/presets/v2/manifest.json
cat migrations/seed/*.sql \
  migrations/033_generic_sop_mr_node.sql \
  migrations/038_generic_sop_host_credentials.sql \
  migrations/043_loop_terminology.sql \
  | docker_access compose exec -T mysql sh -c 'MYSQL_PWD="$MYSQL_PASSWORD" mysql -u loopforge loopforge'
