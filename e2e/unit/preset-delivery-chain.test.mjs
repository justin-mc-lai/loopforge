// Unit / no deployment. Fixture-only contract checks for preset delivery.
// The node chains and MetricStage rules below describe the shape PR09-15 will
// implement; they do not call the API. Live coverage needs PR09-15 merged and
// deployed before AGENTFLOW_E2E_PRESET_READY=1 is allowed.
//   node --test e2e/unit/*.test.mjs
import { test } from 'node:test';
import assert from 'node:assert/strict';

const ALLOWED_STAGES = ['clarification', 'development', 'testing', 'none'];
const STAGE_RANK = { clarification: 0, development: 1, testing: 2, none: 3 };

// Inline fixtures: three delivery combinations (6 / 9 / 11 nodes). Edges are
// described by successor ids in execution order; `independentOf` is the future
// field the independent review gate must carry.
const combos = {
  lite: {
    id: 'lite', nodeCount: 6,
    nodes: [
      { id: 'clarify', role: 'requirement', metricStage: 'clarification' },
      { id: 'implement', role: 'developer', metricStage: 'development' },
      { id: 'review', role: 'reviewer', metricStage: 'testing', independentOf: 'implement', contextSource: 'spec' },
      { id: 'verify', role: 'tester', metricStage: 'testing' },
      { id: 'accept', type: 'approval', metricStage: 'none' },
      { id: 'summary', role: 'delivery', metricStage: 'none' },
    ],
    successors: ['implement', 'review', 'verify', 'accept', 'summary'],
  },
  standard: {
    id: 'standard', nodeCount: 9,
    nodes: [
      { id: 'clarify', role: 'requirement', metricStage: 'clarification' },
      { id: 'plan', role: 'planner', metricStage: 'development' },
      { id: 'implement', role: 'developer', metricStage: 'development' },
      { id: 'review', role: 'reviewer', metricStage: 'testing', independentOf: 'implement', contextSource: 'spec' },
      { id: 'unit-test', role: 'tester', metricStage: 'testing' },
      { id: 'integration-test', role: 'tester', metricStage: 'testing' },
      { id: 'verify', type: 'script', metricStage: 'testing' },
      { id: 'accept', type: 'approval', metricStage: 'none' },
      { id: 'summary', role: 'delivery', metricStage: 'none' },
    ],
    successors: ['plan', 'implement', 'review', 'unit-test', 'integration-test', 'verify', 'accept', 'summary'],
  },
  full: {
    id: 'full', nodeCount: 11,
    nodes: [
      { id: 'clarify', role: 'requirement', metricStage: 'clarification' },
      { id: 'plan', role: 'planner', metricStage: 'development' },
      { id: 'design', role: 'designer', metricStage: 'development' },
      { id: 'implement', role: 'developer', metricStage: 'development' },
      { id: 'review', role: 'reviewer', metricStage: 'testing', independentOf: 'implement', contextSource: 'spec' },
      { id: 'unit-test', role: 'tester', metricStage: 'testing' },
      { id: 'integration-test', role: 'tester', metricStage: 'testing' },
      { id: 'security-scan', type: 'script', metricStage: 'testing' },
      { id: 'verify', type: 'script', metricStage: 'testing' },
      { id: 'accept', type: 'approval', metricStage: 'none' },
      { id: 'summary', role: 'delivery', metricStage: 'none' },
    ],
    successors: ['plan', 'design', 'implement', 'review', 'unit-test', 'integration-test', 'security-scan', 'verify', 'accept', 'summary'],
  },
};

const orderedNodes = combo => [combo.nodes[0], ...combo.successors.map(id => combo.nodes.find(n => n.id === id))];

// validateCombo mirrors the contract a preset release must satisfy before a
// run may start. It is deliberately strict: unknown stages, a stage that goes
// backwards, a missing independent review, or a count mismatch all fail.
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
    if (review.agentId && review.agentId === implement.agentId) errors.push('review must use a different agent from implement');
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
  const typo = structuredClone(combos.lite);
  typo.nodes[1].metricStage = 'develop';
  assert.match(validateCombo(typo).join('; '), /unsupported metricStage develop/);

  const backwards = structuredClone(combos.lite);
  backwards.nodes[3].metricStage = 'development'; // verify now follows testing review but claims development
  assert.match(validateCombo(backwards).join('; '), /goes backwards/);
});

test('the contract rejects a review that is not independent of implement', () => {
  const copy = structuredClone(combos.standard);
  const review = copy.nodes.find(n => n.id === 'review');
  delete review.independentOf;
  review.role = copy.nodes.find(n => n.id === 'implement').role;
  const reasons = validateCombo(copy).join('; ');
  assert.match(reasons, /independentOf must be implement/);
  assert.match(reasons, /different role from implement/);
});
