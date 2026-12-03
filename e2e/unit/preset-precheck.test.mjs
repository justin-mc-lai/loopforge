// Unit / no deployment. Fixture-only pre-execution check: ten canonical items
// in four states. Mirrors domain.PreflightKeys and internal/preset/preflight.go.
// `unverified` is never promoted to `supported`. No API is called.
//   node --test e2e/unit/*.test.mjs
import { test } from 'node:test';
import assert from 'node:assert/strict';

const STATES = ['supported', 'needs_approval', 'unverified', 'blocked'];

const checks = [
  { id: 'pinned-binary', status: 'supported' },
  { id: 'plugin', status: 'supported' },
  { id: 'skills', status: 'supported' },
  { id: 'agents', status: 'supported' },
  { id: 'route-hook', status: 'needs_approval' },
  { id: 'models', status: 'supported' },
  { id: 'openspec', status: 'supported' },
  { id: 'credentials', status: 'blocked' },
  { id: 'budget', status: 'supported' },
  { id: 'reviewer', status: 'unverified' },
];

function summarize(items) {
  const counts = Object.fromEntries(STATES.map(s => [s, 0]));
  for (const item of items) {
    if (!STATES.includes(item.status)) throw new Error(`unknown status ${item.status} on ${item.id}`);
    counts[item.status]++;
  }
  return counts;
}

function precheck(items, approvals = []) {
  const counts = summarize(items);
  const blockers = items
    .filter(i => i.status === 'unverified' || i.status === 'blocked')
    .map(i => `${i.id}:${i.status}`);
  for (const item of items) {
    if (item.status === 'needs_approval' && !approvals.includes(item.id)) blockers.push(`${item.id}:needs_approval`);
  }
  return { counts, blockers, ready: blockers.length === 0 };
}

const approvedAll = checks
  .filter(i => i.status === 'needs_approval')
  .map(i => i.id);

test('pre-execution has ten items judged in exactly four states', () => {
  assert.equal(checks.length, 10);
  assert.deepEqual(Object.keys(summarize(checks)), STATES);
  for (const state of STATES) assert.ok(checks.some(i => i.status === state), `${state} must be representable`);
});

test('unverified is counted separately and never masquerades as supported', () => {
  const counts = summarize(checks);
  assert.equal(counts.supported, 7);
  assert.equal(counts.unverified, 1);
  assert.equal(counts.blocked, 1);
  assert.equal(counts.needs_approval, 1);

  const onlyConfigured = checks.map(i => ({ ...i, status: 'unverified' }));
  const result = precheck(onlyConfigured, approvedAll);
  assert.equal(result.counts.supported, 0, 'configured is not supported');
  assert.equal(result.ready, false);
  assert.equal(result.blockers.length, 10, 'every unverified item blocks the start');
});

test('a start is blocked while any unverified or blocked item remains', () => {
  const result = precheck(checks, approvedAll);
  assert.equal(result.ready, false);
  assert.ok(result.blockers.includes('reviewer:unverified'));
  assert.ok(result.blockers.includes('credentials:blocked'));

  const resolved = checks.map(i => i.id === 'reviewer' || i.id === 'credentials' ? { ...i, status: 'supported' } : i);
  assert.equal(precheck(resolved, approvedAll).ready, true);
});

test('needs_approval is not auto-approved; explicit approval is required', () => {
  const unresolved = precheck(checks, []);
  assert.equal(unresolved.ready, false);
  assert.ok(unresolved.blockers.includes('route-hook:needs_approval'));

  const resolved = checks.map(i => i.id === 'reviewer' || i.id === 'credentials' ? { ...i, status: 'supported' } : i);
  assert.equal(precheck(resolved).ready, false);
  assert.equal(precheck(resolved, approvedAll).ready, true, 'a human approval marker is required');
});

test('an unknown status fails closed instead of being counted as supported', () => {
  assert.throws(() => summarize([{ id: 'x', status: 'supported ' }]), /unknown status/);
  assert.throws(() => summarize([{ id: 'x', status: 'ok' }]), /unknown status/);
});
