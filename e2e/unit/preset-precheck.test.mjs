// Unit / no deployment. Fixture-only pre-execution check: ten items judged in
// four states. `unverified` is never promoted to `supported`. No API is called.
// Live coverage needs PR09-15 merged and deployed before
// AGENTFLOW_E2E_PRESET_READY=1 is allowed.
//   node --test e2e/unit/*.test.mjs
import { test } from 'node:test';
import assert from 'node:assert/strict';

const STATES = ['supported', 'needs_approval', 'unverified', 'unsupported'];

const checks = [
  { id: 'spec_hash', status: 'supported' },
  { id: 'preset_release_compatible', status: 'supported' },
  { id: 'node_contract', status: 'supported' },
  { id: 'metric_stage_chain', status: 'supported' },
  { id: 'independent_review', status: 'supported' },
  { id: 'risk_gates', status: 'needs_approval' },
  { id: 'capability_status', status: 'unverified' },
  { id: 'credentials', status: 'unsupported' },
  { id: 'sandbox', status: 'supported' },
  { id: 'rollback_plan', status: 'supported' },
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
    .filter(i => i.status === 'unverified' || i.status === 'unsupported')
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
  assert.equal(counts.unsupported, 1);
  assert.equal(counts.needs_approval, 1);

  const onlyConfigured = checks.map(i => ({ ...i, status: 'unverified' }));
  const result = precheck(onlyConfigured, approvedAll);
  assert.equal(result.counts.supported, 0, 'configured is not supported');
  assert.equal(result.ready, false);
  assert.equal(result.blockers.length, 10, 'every unverified item blocks the start');
});

test('a start is blocked while any unverified or unsupported item remains', () => {
  const result = precheck(checks, approvedAll);
  assert.equal(result.ready, false);
  assert.ok(result.blockers.includes('capability_status:unverified'));
  assert.ok(result.blockers.includes('credentials:unsupported'));

  const resolved = checks.map(i => i.id === 'capability_status' || i.id === 'credentials' ? { ...i, status: 'supported' } : i);
  assert.equal(precheck(resolved, approvedAll).ready, true);
});

test('needs_approval is not auto-approved; explicit approval is required', () => {
  const unresolved = precheck(checks, []);
  assert.equal(unresolved.ready, false);
  assert.ok(unresolved.blockers.includes('risk_gates:needs_approval'));

  const resolved = checks.map(i => i.id === 'capability_status' || i.id === 'credentials' ? { ...i, status: 'supported' } : i);
  assert.equal(precheck(resolved).ready, false);
  assert.equal(precheck(resolved, approvedAll).ready, true, 'a human approval marker is required');
});

test('an unknown status fails closed instead of being counted as supported', () => {
  assert.throws(() => summarize([{ id: 'x', status: 'supported ' }]), /unknown status/);
  assert.throws(() => summarize([{ id: 'x', status: 'ok' }]), /unknown status/);
});
