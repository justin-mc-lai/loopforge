// Unit / no deployment. Fixture-only risk signal -> specialized gate mapping
// for preset delivery. Mirrors internal/preset/risk.go and
// internal/engine/high_risk_gates.go. No API is called.
//   node --test e2e/unit/*.test.mjs
import { test } from 'node:test';
import assert from 'node:assert/strict';

// Four signals. The first three fail the command gate; budget stops for a
// human. Every non-empty signal set also requires the rollback gates.
const gates = {
  signals: {
    permission: { gate: 'risk-permission', onFailure: 'fail', irreversible: false },
    migration: { gate: 'risk-migration', onFailure: 'fail', irreversible: false },
    concurrency: { gate: 'risk-concurrency', onFailure: 'fail', irreversible: false },
    budget: { gate: 'risk-budget', onFailure: 'human', irreversible: true },
  },
  rollback: {
    gates: ['risk-rollback-artifact', 'risk-rollback-feasibility', 'risk-rollback-approval'],
    human: true,
    preserves: ['spec', 'user_copies', 'evidence'],
    deletes: [],
    forbidden: ['auto_merge', 'delete_spec', 'delete_user_copies'],
  },
  irreversible: { gate: 'risk-irreversible-confirm', mode: 'manual', human: true },
};

function evaluateRisk(signals, { autoApprove = false, humanApproval = false } = {}) {
  const matched = signals.map(s => gates.signals[s] || { gate: 'unverified_gate', irreversible: true, onFailure: 'human' });
  const required = [...new Set(matched.map(m => m.gate))];
  const irreversible = matched.some(m => m.irreversible);
  const unknown = signals.some(s => !gates.signals[s]);
  const allowed = !unknown && (irreversible ? humanApproval && !autoApprove : humanApproval || autoApprove);
  return { required, irreversible, unknown, allowed };
}

function rollbackDecision(request) {
  const forbidden = gates.rollback.forbidden.filter(k => request[k] === true);
  if (forbidden.length) return { allowed: false, reason: `forbidden: ${forbidden.join(',')}` };
  if (!request.humanApproval) return { allowed: false, reason: 'human approval required' };
  return { allowed: true, gates: gates.rollback.gates, preserves: gates.rollback.preserves };
}

test('four high-risk signals map to four distinct specialized gates', () => {
  const entries = Object.entries(gates.signals);
  assert.equal(entries.length, 4);
  assert.equal(new Set(entries.map(([, v]) => v.gate)).size, 4, 'no two signals share a generic gate');
  for (const [, rule] of entries) assert.ok(rule.gate.startsWith('risk-'), 'specialized gate id');
});

test('an irreversible signal cannot be cleared by automatic approval', () => {
  const auto = evaluateRisk(['budget'], { autoApprove: true, humanApproval: false });
  assert.deepEqual(auto.required, ['risk-budget']);
  assert.equal(auto.allowed, false, 'auto approval must be refused');
  const human = evaluateRisk(['budget'], { humanApproval: true });
  assert.equal(human.allowed, true, 'explicit human approval is required and sufficient');
});

test('a reversible signal still reports its specialized gate', () => {
  assert.deepEqual(evaluateRisk(['permission']).required, ['risk-permission']);
  assert.equal(evaluateRisk(['permission'], { humanApproval: true }).allowed, true);
});

test('unknown signals fall back to unverified and block instead of silently passing', () => {
  const result = evaluateRisk(['mystery_signal'], { autoApprove: true, humanApproval: true });
  assert.equal(result.unknown, true);
  assert.deepEqual(result.required, ['unverified_gate']);
  assert.equal(result.allowed, false, 'unverified must never act like supported');
});

test('multiple signals require all their gates and the strongest irreversibility', () => {
  const result = evaluateRisk(['permission', 'budget'], { humanApproval: true });
  assert.deepEqual(result.required, ['risk-permission', 'risk-budget']);
  assert.equal(result.irreversible, true);
  assert.equal(result.allowed, true);
  assert.equal(evaluateRisk(['permission', 'budget'], { autoApprove: true }).allowed, false);
});

test('rollback closes the entry but preserves spec, user copies and evidence', () => {
  const ok = rollbackDecision({ humanApproval: true });
  assert.equal(ok.allowed, true);
  assert.deepEqual(ok.gates, gates.rollback.gates);
  assert.deepEqual(ok.preserves, ['spec', 'user_copies', 'evidence']);
  assert.deepEqual(gates.rollback.deletes, [], 'rollback deletes nothing');
  assert.equal(rollbackDecision({}).allowed, false, 'rollback itself is a human gate');
});

test('rollback refuses auto-merge and any deletion of spec or user copies', () => {
  for (const key of ['auto_merge', 'delete_spec', 'delete_user_copies']) {
    const result = rollbackDecision({ humanApproval: true, [key]: true });
    assert.equal(result.allowed, false);
    assert.match(result.reason, new RegExp(key));
  }
});

test('irreversible changes use a manual confirmation gate', () => {
  assert.equal(gates.irreversible.gate, 'risk-irreversible-confirm');
  assert.equal(gates.irreversible.mode, 'manual');
  assert.equal(gates.irreversible.human, true);
});
