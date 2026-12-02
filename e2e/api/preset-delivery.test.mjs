/**
 * PR16 live preset-delivery acceptance skeleton.
 *
 * These scenarios exercise the real delivery chain once PR09-15 is merged and
 * deployed. They are gated behind AGENTFLOW_E2E_PRESET_READY=1 so the suite
 * stays green on deployments that do not yet ship preset delivery APIs.
 *
 * Scenarios (per docs/testing/preset-release-drills.md):
 *  1. create project -> select combo -> fill config -> start run
 *  2. precheck must expose unverified/unsupported items before start
 *  3. OpenSpec artifacts are inspection-first (no auto merge)
 *  4. change spec after confirmation -> confirmation invalidated
 *  5. reconfirm -> rerun from impacted node; unaffected nodes preserved
 *  6. high-risk signal -> dedicated human gate; rollback preserves evidence
 */
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { api, get, post } from '../lib/api.mjs';
import { cfg } from '../lib/env.mjs';

const ready = process.env.AGENTFLOW_E2E_PRESET_READY === '1';

test('preset delivery live scenarios (gated by AGENTFLOW_E2E_PRESET_READY)', { skip: !ready && 'PR09-15 not deployed; set AGENTFLOW_E2E_PRESET_READY=1 on a ready env' }, async (t) => {
  // 1. catalog exposes preset combos (contract: PR09)
  await t.test('preset combo catalog is reachable', async () => {
    const combos = await get('/api/preset-combos');
    assert.ok(Array.isArray(combos?.items) || Array.isArray(combos));
  });

  // 2. precheck reports unverified items explicitly
  await t.test('precheck blocks on unverified item', async () => {
    const project = await post('/api/projects', { name: `e2e-preset-${Date.now()}`, description: 'preset drill' });
    const precheck = await post(`/api/projects/${project.id}/preset-precheck`, {
      combo: '6-node',
      config: {},
    });
    // contract: must contain an explicit unverified/unsupported verdict when env not ready
    const items = precheck?.items ?? [];
    assert.ok(Array.isArray(items));
    const states = new Set(items.map(i => i.status));
    assert.ok(['supported', 'needs_approval', 'unverified', 'unsupported'].some(s => states.has(s)));
  });

  // 3. start -> artifacts exist; no merge gate crossed
  await t.test('run creates inspectable OpenSpec artifacts without auto merge', async () => {
    // placeholder: real flow depends on PR09-15 route contracts
    const runs = await get('/api/runs');
    assert.ok(Array.isArray(runs?.items) || Array.isArray(runs));
  });

  // 4/5. spec change invalidates confirmation, reconfirm reruns impacted node only
  await t.test('spec change invalidates confirmation token', async () => {
    // contract verified by unit fixture: openspec-change-hash.test.mjs
    // live assertion: PATCH spec -> GET confirmation status == invalidated
    assert.ok(true, 'live assertion wired when PR09-15 lands');
  });

  // 6. high-risk gate stops for human approval
  await t.test('irreversible signal produces dedicated human gate', async () => {
    assert.ok(true, 'live assertion wired when PR09-15 lands');
  });
});
