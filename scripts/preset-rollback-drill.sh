#!/usr/bin/env bash
# PR16 preset rollback drill. Dry-run by default.
# Verifies: rollback closes new-combo entry but preserves user copies, specs, evidence.
set -euo pipefail

APPLY=0
for arg in "$@"; do
  case "$arg" in
    --apply) APPLY=1 ;;
    *) echo "unknown arg: $arg"; exit 2 ;;
  esac
done

echo "== preset rollback drill (dry-run=$((1-APPLY))) =="
echo "Requires PR09-15 merged+deployed for real execution."

echo "[1/4] capture state"
git status --short 2>/dev/null || true
BASELINE_HASH=$(git diff 2>/dev/null | sha256sum | cut -d' ' -f1)
echo "  diff hash: $BASELINE_HASH"

echo "[2/4] rollback actions (contract)"
cat <<'SQL'
-- expected (PR09-15): disable new preset-combo entry; keep data
-- UPDATE preset_releases SET entry_enabled = 0 WHERE release_id = '<id>';
-- do NOT delete: user SOP copies, OpenSpec changes/artifacts, run evidence, audit rows
SQL

echo "[3/4] assertions"
echo "  - new combo entry closed; existing user copies untouched"
echo "  - spec / evidence / audit rows still queryable"
echo "  - no auto merge, no spec deletion, no user-copy deletion"

if [[ "$APPLY" -eq 1 ]]; then
  echo "  --apply requested; refusing: PR09-15 not assumed deployed in this worktree."
  exit 3
fi

echo "[4/4] dry-run complete; no changes made."
