#!/usr/bin/env bash
# PR16 preset release upgrade drill. Dry-run by default.
# Verifies: importing a new preset release does not overwrite user copies.
# Real execution requires --apply AND a deployed instance with PR09-15 merged.
set -euo pipefail

APPLY=0
PRESET_FILE=""
DB_QUERY="mysql -uroot -p\${DB_PASS:-} agentflow -e"
for arg in "$@"; do
  case "$arg" in
    --apply) APPLY=1 ;;
    --preset-release=*) PRESET_FILE="${arg#*=}" ;;
    *) echo "unknown arg: $arg"; exit 2 ;;
  esac
done

echo "== preset upgrade drill (dry-run=$((1-APPLY))) =="
echo "This drill requires PR09-15 merged + deployed. Without it, only dry-run is meaningful."

echo "[1/4] capture user-copy baseline"
echo "  git status --short -- 'migrations/**' 'internal/presets/**' 'web/app/**'"
git status --short -- migrations internal/presets web/app 2>/dev/null || true
echo "  git diff --name-only (user copies / working tree)"
git diff --name-only 2>/dev/null || true
BASELINE_HASH=$(git diff 2>/dev/null | sha256sum | cut -d' ' -f1)
echo "  baseline diff hash: $BASELINE_HASH"

echo "[2/4] verify preset release file"
if [[ -n "$PRESET_FILE" ]]; then
  [[ -f "$PRESET_FILE" ]] || { echo "missing preset release: $PRESET_FILE"; exit 1; }
  echo "  file: $PRESET_FILE"
  echo "  sha256: $(sha256sum "$PRESET_FILE" | cut -d' ' -f1)"
else
  echo "  no --preset-release provided (dry-run prints expected command)"
fi

echo "[3/4] import command (PR09-15 contract)"
CMD="./agentflow -preset-action import -preset-release ${PRESET_FILE:-<release.json>}"
echo "  $CMD"
if [[ "$APPLY" -eq 1 ]]; then
  echo "  --apply requested; refusing: PR09-15 not assumed deployed in this worktree."
  echo "  After merge+deploy, re-run with a real binary and DB access."
  exit 3
fi

echo "[4/4] post-import assertion (expected after real apply)"
echo "  - user copies diff hash must remain: $BASELINE_HASH"
echo "  - preset_releases has new row; preset release status reachable via -preset-action status"
echo "  - no existing user copy file overwritten without explicit confirmation"
echo "dry-run complete; no changes made."
