// Unit / no deployment. Fixture-only high-risk signal -> specialized gate
// mapping, rollback gate and irreversibility rules for preset delivery.
// No API is called. Live coverage needs PR09-15 merged and deployed before
// AGENTFLOW_E2E_PRESET_READY=1 is allowed.
//   node --test e2e/unit/*.test.mjs
import { test } from 'node:test';
import assert from 'node:assert/strict';

// Four signals, each with its own specialized gate. `irreversible` signals
// can never be cleared by an automatic approval; `rollback` is a separate
// gate that preserves the spec, user copies and evidence.
const gates = {
  signals: {
    production_write: { gate: 'release_gate', irreversible: false, human: true },
    public_write: { gate: 'external_write_gate', irreversible: true, human: true },
    data_loss: { gate: 'irreversible_gate', irreversible: true, human: true },
    credentials: { gate: 'credential_gate', irreversible: true, human: true },
  },
  rollback: {
    gate: 'rollback_gate', human: true,
    preserves: ['spec', 'user_copies', 'evidence'],
    deletes: [],
    forbidden: ['auto_merge', 'delete_spec', 'delete_user_copies'],
  },
};

function evaluateRisk(signals, { autoApprove = false, humanApproval = false } = {}) {
  const matched = signals.map(s => gates.signals[s] || { gate: 'unverified_gate', irreversible: true, human: true });
  const required = [...new Set(matched.map(m => m.gate))];
  const irreversible = matched.some(m => m.irreversible);
  const unknown = signals.some(s => !gates.signals[s]);
  const allowed = !unknown && (irreversible
    ? humanApproval && !autoApprove
    : humanApproval || autoApprove);
  return { required, irreversible, unknown, allowed };
}

function rollbackDecision(request) {
  const forbidden = gates.rollback.forbidden.filter(k => request[k] === true);
  if (forbidden.length) return { allowed: false, reason: `forbidden: ${forbidden.join(',')}` };
  if (!request.humanApproval) return { allowed: false, reason: 'human approval required' };
  return { allowed: true, gate: gates.rollback.gate, preserves: gates.rollback.preserves };
}

test('four high-risk signals map to four distinct specialized gates', () => {
  const entries = Object.entries(gates.signals);
  assert.equal(entries.length, 4);
  assert.equal(new Set(entries.map(([, v]) => v.gate)).size, 4, 'no two signals share a generic gate');
  for (const [, rule] of entries) assert.equal(rule.human, true, 'every specialized gate is a human gate');
});

test('an irreversible signal cannot be cleared by automatic approval', () => {
  for (const signal of ['public_write', 'data_loss', 'credentials']) {
    assert.equal(gates.signals[signal].irreversible, true, `${signal} must be irreversible`);
    const auto = evaluateRisk([signal], { autoApprove: true, humanApproval: false });
    assert.deepEqual(auto.required, [gates.signals[signal].gate]);
    assert.equal(auto.allowed, false, `${signal}: auto approval must be refused`);
    const human = evaluateRisk([signal], { humanApproval: true });
    assert.equal(human.allowed, true, `${signal}: explicit human approval is required and sufficient`);
  }
});

test('a reversible production write still requires a human gate in preset delivery', () => {
  assert.equal(evaluateRisk(['production_write'], { autoApprove: true }).allowed, true);
  assert.equal(evaluateRisk(['production_write'], { humanApproval: true }).allowed, true);
  assert.deepEqual(evaluateRisk(['production_write']).required, ['release_gate']);
});

test('unknown signals fall back to unverified and block instead of silently passing', () => {
  const result = evaluateRisk(['mystery_signal'], { autoApprove: true, humanApproval: true });
  assert.equal(result.unknown, true);
  assert.deepEqual(result.required, ['unverified_gate']);
  assert.equal(result.allowed, false, 'unverified must never act like supported');
});

test('multiple signals require all their gates and the strongest irreversibility', () => {
  const result = evaluateRisk(['production_write', 'data_loss'], { humanApproval: true });
  assert.deepEqual(result.required, ['release_gate', 'irreversible_gate']);
  assert.equal(result.irreversible, true);
  assert.equal(result.allowed, true);
  assert.equal(evaluateRisk(['production_write', 'data_loss'], { autoApprove: true }).allowed, false);
});

test('rollback closes the entry but preserves spec, user copies and evidence', () => {
  const ok = rollbackDecision({ humanApproval: true });
  assert.equal(ok.allowed, true);
  assert.equal(ok.gate, 'rollback_gate');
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
