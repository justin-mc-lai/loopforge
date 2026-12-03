// Unit / no deployment. Fixture-only contract checks for preset delivery.
// The node chains below mirror internal/preset/registry.go and the shipped
// preset seed templates: small/complex/high_risk, 6/9/11 nodes, one
// independent review and a monotonic MetricStage chain.
//   node --test e2e/unit/*.test.mjs
import { test } from 'node:test';
import assert from 'node:assert/strict';

const ALLOWED_STAGES = ['clarification', 'development', 'testing', 'none'];
const STAGE_RANK = { clarification: 0, development: 1, testing: 2, none: 3 };

const ROLE = {
  spec: 'preset-role-spec',
  design: 'preset-role-design',
  implement: 'preset-role-implement',
  test: 'preset-role-test',
  review: 'preset-role-review',
  risk: 'preset-role-risk',
};

// Inline fixtures: three delivery combinations (6 / 9 / 11 nodes). The
// independent review reads the spec and is checked against implement.
const combos = {
  small: {
    id: 'preset-small-change', nodeCount: 6,
    nodes: [
      { id: 'spec', role: ROLE.spec, metricStage: 'clarification' },
      { id: 'implement', role: ROLE.implement, metricStage: 'development' },
      { id: 'test', role: ROLE.test, metricStage: 'testing' },
      { id: 'review', role: ROLE.review, metricStage: 'testing', independentOf: 'implement', contextSource: 'spec' },
      { id: 'mr', role: ROLE.implement, metricStage: 'testing' },
      { id: 'accept', type: 'approval', metricStage: 'none' },
    ],
    successors: ['implement', 'test', 'review', 'mr', 'accept'],
  },
  complex: {
    id: 'preset-complex-requirement', nodeCount: 9,
    nodes: [
      { id: 'explore', role: ROLE.design, metricStage: 'clarification' },
      { id: 'design', role: ROLE.design, metricStage: 'clarification' },
      { id: 'spec', role: ROLE.spec, metricStage: 'clarification' },
      { id: 'spec-confirm', type: 'approval', metricStage: 'clarification' },
      { id: 'implement', role: ROLE.implement, metricStage: 'development' },
      { id: 'test', role: ROLE.test, metricStage: 'testing' },
      { id: 'review', role: ROLE.review, metricStage: 'testing', independentOf: 'implement', contextSource: 'spec' },
      { id: 'mr', role: ROLE.implement, metricStage: 'testing' },
      { id: 'accept', type: 'approval', metricStage: 'none' },
    ],
    successors: ['design', 'spec', 'spec-confirm', 'implement', 'test', 'review', 'mr', 'accept'],
  },
  high_risk: {
    id: 'preset-high-risk-change', nodeCount: 11,
    nodes: [
      { id: 'explore', role: ROLE.design, metricStage: 'clarification' },
      { id: 'design', role: ROLE.design, metricStage: 'clarification' },
      { id: 'spec', role: ROLE.spec, metricStage: 'clarification' },
      { id: 'spec-confirm', type: 'approval', metricStage: 'clarification' },
      { id: 'implement', role: ROLE.implement, metricStage: 'development' },
      { id: 'test', role: ROLE.test, metricStage: 'testing' },
      { id: 'review', role: ROLE.review, metricStage: 'testing', independentOf: 'implement', contextSource: 'spec' },
      { id: 'mr', role: ROLE.implement, metricStage: 'testing' },
      { id: 'risk-verify', role: ROLE.risk, metricStage: 'testing' },
      { id: 'rollback-verify', role: ROLE.risk, metricStage: 'testing' },
      { id: 'accept', type: 'approval', metricStage: 'none' },
    ],
    successors: ['design', 'spec', 'spec-confirm', 'implement', 'test', 'review', 'mr', 'risk-verify', 'rollback-verify', 'accept'],
  },
};

const orderedNodes = combo => [combo.nodes[0], ...combo.successors.map(id => combo.nodes.find(n => n.id === id))];

// validateCombo mirrors internal/flow.Validate. Unknown stages, a backwards
// stage, a missing independent review or a count mismatch all fail.
function validateCombo(combo) {
  const errors = [];
  if (combo.nodes.length !== combo.nodeCount) errors.push(`node count ${combo.nodes.length} != ${combo.nodeCount}`);
  const ids = new Set(combo.nodes.map(n => n.id));
  if (ids.size !== combo.nodes.length) errors.push('duplicate node ids');
  for (const id of combo.successors) if (!ids.has(id)) errors.push(`edge target ${id} is not a node`);

  const chain = orderedNodes(combo);
  if (chain.some(n => !n)) return [...errors, 'successor chain does not cover every node'];

  for (const node of chain) {
    if (!ALLOWED_STAGES.includes(node.metricStage)) errors.push(`${node.id}: unsupported metricStage ${node.metricStage}`);
  }
  for (let i = 1; i < chain.length; i++) {
    const before = STAGE_RANK[chain[i - 1].metricStage];
    const after = STAGE_RANK[chain[i].metricStage];
    if (before === undefined || after === undefined) continue;
    if (after < before) errors.push(`${chain[i - 1].id}(${chain[i - 1].metricStage}) -> ${chain[i].id}(${chain[i].metricStage}) goes backwards`);
  }

  const implement = combo.nodes.find(n => n.id === 'implement');
  const review = combo.nodes.find(n => n.id === 'review');
  if (!implement || !review) errors.push('missing implement or review node');
  else {
    if (review.independentOf !== 'implement') errors.push('review.independentOf must be implement');
    if (review.role && review.role === implement.role) errors.push('review must be a different role from implement');
    if (review.contextSource !== 'spec') errors.push('independent review must read the spec, not the implement output');
  }

  if (chain[0].metricStage !== 'clarification') errors.push('chain must start at clarification');
  if (chain.at(-1).metricStage !== 'none') errors.push('chain must end at a non-counted stage');
  return errors;
}

test('three preset combinations expose 6, 9 and 11 nodes with an independent review', () => {
  assert.deepEqual(Object.values(combos).map(c => c.nodes.length), [6, 9, 11]);
  for (const combo of Object.values(combos)) {
    const review = combo.nodes.find(n => n.id === 'review');
    assert.equal(review.independentOf, 'implement', `${combo.id}: review must declare independence`);
    assert.equal(review.contextSource, 'spec', `${combo.id}: review reads the spec`);
    assert.deepEqual(validateCombo(combo), [], `${combo.id}: ${validateCombo(combo).join('; ')}`);
  }
});

test('MetricStage chains only move clarification -> development -> testing -> none', () => {
  for (const combo of Object.values(combos)) {
    const stages = orderedNodes(combo).map(n => n.metricStage);
    assert.equal(stages.at(0), 'clarification', `${combo.id}: first stage`);
    assert.equal(stages.at(-1), 'none', `${combo.id}: terminal stage`);
    const ranks = stages.map(s => STAGE_RANK[s]);
    assert.deepEqual(ranks, [...ranks].sort((a, b) => a - b), `${combo.id}: stages must not go backwards`);
    assert.ok(stages.includes('development') && stages.includes('testing'));
  }
});

test('the contract rejects a mistyped stage and a backwards stage', () => {
  const typo = structuredClone(combos.small);
  typo.nodes[1].metricStage = 'develop';
  assert.match(validateCombo(typo).join('; '), /unsupported metricStage develop/);

  const backwards = structuredClone(combos.small);
  backwards.nodes[3].metricStage = 'development';
  assert.match(validateCombo(backwards).join('; '), /goes backwards/);
});

test('the contract rejects a review that is not independent of implement', () => {
  const copy = structuredClone(combos.complex);
  const review = copy.nodes.find(n => n.id === 'review');
  delete review.independentOf;
  review.role = copy.nodes.find(n => n.id === 'implement').role;
  const reasons = validateCombo(copy).join('; ');
  assert.match(reasons, /independentOf must be implement/);
  assert.match(reasons, /different role from implement/);
});
