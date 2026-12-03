// Unit / no deployment. Fixture-only OpenSpec change hash and invalidation
// contract for the preset-delivery flow. No filesystem or API is touched.
// Live coverage needs PR09-15 merged and deployed before
// AGENTFLOW_E2E_PRESET_READY=1 is allowed.
//   node --test e2e/unit/*.test.mjs
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';

// Canonical form mirrors domain.CanonicalChangeHash: sort by path, then hash
// `path + NUL + sha256(content) + newline` for every file. Reordering files
// must not change the hash; changing bytes must.
function specHash(files) {
  const hash = createHash('sha256');
  for (const file of [...files].sort((a, b) => a.path.localeCompare(b.path))) {
    hash.update(`${file.path}\0${createHash('sha256').update(file.content, 'utf8').digest('hex')}\n`, 'utf8');
  }
  return hash.digest('hex');
}

const change = {
  files: [
    { path: 'spec.md', content: '# preset delivery\nscope: lite' },
    { path: 'design.md', content: 'review independentOf implement' },
    { path: 'tasks.md', content: '- implement\n- verify' },
  ],
};
const reordered = { files: [change.files[2], change.files[0], change.files[1]] };
const edited = { files: change.files.map(f => f.path === 'design.md' ? { ...f, content: 'review depends on implement' } : f) };

// A confirmation is only valid for the exact spec hash it was made against.
function confirmationState(confirmation, currentHash) {
  if (!confirmation || confirmation.state !== 'confirmed' || confirmation.specHash !== currentHash) return 'invalidated';
  return 'confirmed';
}
function startDecision(state, reconfirmation, currentHash) {
  if (state === 'confirmed') return 'allowed';
  if (reconfirmation?.state === 'confirmed' && reconfirmation.specHash === currentHash) return 'allowed';
  return 'rejected';
}

test('same spec content in a different file order produces the same hash', () => {
  const a = specHash(change.files);
  const b = specHash(reordered.files);
  assert.match(a, /^[0-9a-f]{64}$/);
  assert.equal(a, b, 'a change hash must not depend on file order');
});

test('editing one spec file changes the hash and invalidates the old confirmation', () => {
  const before = specHash(change.files);
  const after = specHash(edited.files);
  assert.notEqual(after, before);

  const confirmation = { state: 'confirmed', specHash: before };
  assert.equal(confirmationState(confirmation, before), 'confirmed');
  assert.equal(confirmationState(confirmation, after), 'invalidated', 'a spec edit invalidates the stored confirmation');
});

test('a stale confirmation cannot restart; only a reconfirmation of the new hash can', () => {
  const oldHash = specHash(change.files);
  const newHash = specHash(edited.files);
  const stale = { state: 'confirmed', specHash: oldHash };

  assert.equal(startDecision(confirmationState(stale, newHash), undefined, newHash), 'rejected', 'restart with the old confirmation must be refused');
  assert.equal(startDecision(confirmationState(stale, newHash), stale, newHash), 'rejected', 'resenting the same hash is still refused');

  const fresh = { state: 'confirmed', specHash: newHash };
  assert.equal(startDecision(confirmationState(stale, newHash), fresh, newHash), 'allowed');
  assert.equal(startDecision(confirmationState(fresh, newHash), stale, newHash), 'allowed', 'the valid confirmation is already current');
});

test('missing or unknown confirmation state never counts as supported', () => {
  const hash = specHash(change.files);
  for (const value of [undefined, null, {}, { state: 'unverified', specHash: hash }, { state: 'confirmed', specHash: '' }]) {
    assert.equal(confirmationState(value, hash), 'invalidated');
    assert.equal(startDecision(confirmationState(value, hash)), 'rejected');
  }
});
