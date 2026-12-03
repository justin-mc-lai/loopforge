# Preset release / upgrade / rollback drills

> PR16 evidence record for the isolated `feat/p16-e2e-docs` worktree.
> Live preset-delivery execution requires PR09-15 to be merged and deployed.
> This document records the fixture contract, the drill scripts, and the
> evidence shape. It does **not** claim a live preset release was executed in
> this worktree.

## Scope

| Area | Coverage in this worktree | Live gate |
| --- | --- | --- |
| Preset delivery chains (6 / 9 / 11 nodes) | `e2e/unit/preset-delivery-chain.test.mjs` fixture contract | PR09-15 merged + deployed, `AGENTFLOW_E2E_PRESET_READY=1` |
| OpenSpec change hash + invalidation | `e2e/unit/openspec-change-hash.test.mjs` fixture contract | PR09-15 merged + deployed |
| High-risk signals / specialized gates / rollback | `e2e/unit/preset-risk-gates.test.mjs` fixture contract | PR09-15 merged + deployed |
| Pre-execution 10-item / 4-state check | `e2e/unit/preset-precheck.test.mjs` fixture contract | PR09-15 merged + deployed |
| Compose/bootstrap upgrade / rollback | Script dry-run evidence below | Real staging/Compose environment |

## Unit fixture contract

Run without a deployment:

```bash
node --test e2e/unit/preset-delivery-chain.test.mjs \
  e2e/unit/openspec-change-hash.test.mjs \
  e2e/unit/preset-risk-gates.test.mjs \
  e2e/unit/preset-precheck.test.mjs
```

The fixtures lock these contracts before PR09-15 lands:

- **Delivery combinations**: lite/standard/full expose 6/9/11 nodes. Every
  combination has an independent review node with `independentOf: "implement"`
  and `contextSource: "spec"`. The review role/agent must differ from the
  implement node.
- **MetricStage**: the chain only moves
  `clarification -> development -> testing -> none`; backwards movement and
  unknown stages are rejected.
- **OpenSpec hash**: canonical hash is over sorted `[path, content]` pairs;
  file reordering does not change the hash. Editing a spec file changes the
  hash and invalidates stored confirmations. A stale confirmation cannot
  restart; only a reconfirmation for the new hash allows start.
- **High-risk gates**: four signals map to four specialized human gates
  (`production_write/release_gate`, `public_write/external_write_gate`,
  `data_loss/irreversible_gate`, `credentials/credential_gate`). Irreversible
  signals cannot be cleared by auto approval. Unknown signals fall back to
  `unverified_gate` and block.
- **Rollback gate**: rollback is a human gate. It preserves `spec`,
  `user_copies`, and `evidence`; it deletes nothing. `auto_merge`,
  `delete_spec`, and `delete_user_copies` are forbidden.
- **Pre-execution check**: ten items, four states
  (`supported`, `needs_approval`, `unverified`, `unsupported`). `unverified`
  is never counted as `supported`; it blocks start. `needs_approval` requires
  explicit human approval.

## Live preset-delivery drills (blocked on PR09-15)

Do not run these as "pass" evidence until PR09-15 is merged and deployed.
When the preset API/CLI is available, the live drill should cover:

1. **Lite/standard/full release**: create a preset release for each
   combination; confirm node count, MetricStage chain, and independent review
   metadata through the real API.
2. **Spec invalidation**: confirm a spec, mutate a spec file, verify the
   confirmation is invalidated, verify restart is rejected, reconfirm with the
   new hash, verify restart is allowed.
3. **Risk gate**: trigger each of the four high-risk signals; verify the
   specialized gate is required; verify irreversible signals reject auto
   approval and accept explicit human approval.
4. **Rollback**: exercise the rollback gate; verify spec/user copies/evidence
   remain; verify no auto-merge and no deletion.
5. **Precheck**: run the pre-execution check with an intentionally
   `unverified` capability; verify start is blocked and `unverified` is not
   reported as supported.

Suggested command shape (to be enabled by PR09-15):

```bash
AGENTFLOW_E2E_PRESET_READY=1 \
AGENTFLOW_E2E_BASE=http://127.0.0.1:8090 \
AGENTFLOW_E2E_TOKEN=<token> \
node --test --test-concurrency=1 e2e/api/*preset*.test.mjs
```

Until then, the CI-safe evidence is the unit fixture suite above.

## Upgrade / rollback drill (Compose/bootstrap scripts)

The following commands were exercised as dry-run evidence in this worktree on
2026-12-03. They do not modify a running deployment.

### Bootstrap dry-run

Command:

```bash
DRY_RUN=1 bash scripts/install.sh
```

Observed evidence:

- The script entered the dry-run path (`[dry-run] 安装将执行以下动作：`).
- It reported the platform image, install dir (`/opt/loopforge`),
  bootstrap script URL, and compose URL.
- It explicitly stated it would not execute commands, write files, or modify
  services.

### Native dev bootstrap dry-run

Command:

```bash
DRY_RUN=1 bash scripts/dev.sh
```

Observed evidence:

- The script entered the dry-run path and printed the planned local
  dependency/startup actions without mutating services.

### Rollback posture (operational)

For a published Compose release, rollback follows the existing deployment
contract:

1. Keep `spec`, user copies, and evidence; do not auto-merge rollback changes.
2. Re-deploy the previous known-good image tag with the same `.env` and data
   volumes.
3. If a schema extension script was applied, confirm the rollback target is
   compatible before restarting; schema rollback is forward-only unless an
   explicit down migration is provided and reviewed.
4. Re-run smoke checks (`/healthz`, login, project list, run detail) before
   reopening traffic.

This worktree did not execute a live rollback against a deployment; it records
the required gates and preserves/no-delete contract in
`e2e/unit/preset-risk-gates.test.mjs`.

## Evidence checklist

- [x] Four unit fixture files added under `e2e/unit/`.
- [x] Unit fixture suite passes locally with `node --test e2e/unit/*.test.mjs`
  except pre-existing unrelated failures noted in the PR16 report; the four
  new PR16 tests pass.
- [x] `DRY_RUN=1 bash scripts/install.sh` produces no-write dry-run output.
- [x] `DRY_RUN=1 bash scripts/dev.sh` produces no-write dry-run output.
- [ ] Live preset API/CLI drill (blocked: PR09-15 not merged/deployed).
- [ ] Live Compose upgrade against a staging deployment (not run from isolated
  worktree).
- [ ] Live rollback against a staging deployment (not run from isolated
  worktree).
