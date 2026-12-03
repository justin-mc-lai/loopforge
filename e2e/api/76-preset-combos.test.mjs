// Read-only preset combo catalog and fail-closed preflight. These routes are
// always registered, so the API suite exercises them even when the live
// preset-delivery gate is off.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { get, post } from '../lib/api.mjs';

test('preset combo catalog, detail and preflight are reachable', async () => {
  const catalog = await get('/api/preset-combos');
  const items = catalog?.items ?? catalog;
  assert.equal(items.length, 8, 'eight read-only combos');
  assert.ok(items.every(item => item.readonlyTemplate === true));

  const combo = await get('/api/preset-combos/preset-small-change');
  assert.equal(combo.id, 'preset-small-change');
  assert.equal(combo.deliveryTier, 'small');
  assert.ok(Array.isArray(combo.flow?.nodes) && combo.flow.nodes.length === 6);

  const report = await post('/api/preset-combos/preflight', {
    comboId: 'preset-small-change',
    items: [{ key: 'pinned-binary', status: 'supported' }],
  });
  assert.equal(report.comboId, 'preset-small-change');
  assert.equal(report.items.length, 10);
  assert.equal(report.ready, false, 'missing evidence blocks the start');
  assert.ok(report.blockers.some(blocker => blocker.endsWith(':unverified')));
});
