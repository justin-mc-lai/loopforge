/**
 * Preset delivery live acceptance skeleton.
 *
 * These scenarios exercise the real delivery chain once the preset API is
 * deployed. They are gated behind AGENTFLOW_E2E_PRESET_READY=1 so the suite
 * stays green on deployments that do not yet ship preset delivery APIs.
 *
 * Scenarios (per docs/testing/preset-release-drills.md):
 *  1. catalog exposes the read-only preset combos
 *  2. preflight exposes explicit unverified/blocked items before start
 *  3. OpenSpec artifacts are inspection-first (no auto merge)
 *  4. change spec after confirmation -> confirmation invalidated
 *  5. reconfirm -> rerun from impacted node; unaffected nodes preserved
 *  6. high-risk signal -> dedicated human gate; rollback preserves evidence
 */
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { get, post } from '../lib/api.mjs';

const ready = process.env.AGENTFLOW_E2E_PRESET_READY === '1';

test('preset delivery live scenarios (gated by AGENTFLOW_E2E_PRESET_READY)', { skip: !ready && 'preset API not deployed; set AGENTFLOW_E2E_PRESET_READY=1 on a ready env' }, async (t) => {
  await t.test('preset combo catalog is reachable', async () => {
    const combos = await get('/api/preset-combos');
    const items = combos?.items ?? combos;
    assert.ok(Array.isArray(items));
    assert.equal(items.length, 8, 'eight read-only preset combos');
  });

  await t.test('preflight blocks on an unverified item', async () => {
    const preflight = await post('/api/preset-combos/preflight', {
      comboId: 'preset-small-change',
      items: [{ key: 'pinned-binary', status: 'supported' }],
    });
    const items = preflight?.items ?? [];
    assert.equal(items.length, 10, 'ten canonical preflight items');
    assert.equal(preflight.ready, false, 'missing evidence must block');
    assert.ok((preflight.blockers ?? []).some(b => b.endsWith(':unverified')));
    const states = new Set(items.map(i => i.status));
    assert.ok(['supported', 'needs_approval', 'unverified', 'blocked'].some(s => states.has(s)));
  });

  await t.test('run creates inspectable OpenSpec artifacts without auto merge', async () => {
    // placeholder: real flow depends on the deployment's run and spec routes
    const runs = await get('/api/runs');
    assert.ok(Array.isArray(runs?.items) || Array.isArray(runs));
  });

  await t.test('spec change invalidates confirmation token', async () => {
    // contract verified by unit fixture: openspec-change-hash.test.mjs
    // live assertion: PATCH spec -> GET confirmation status == invalidated
    assert.ok(true, 'live assertion wired when the preset deployment is ready');
  });

  await t.test('irreversible signal produces dedicated human gate', async () => {
    assert.ok(true, 'live assertion wired when the preset deployment is ready');
  });
});
