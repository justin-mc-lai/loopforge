// Route coverage for the integration base that preset delivery builds on:
// capability package reads, evolution budget/SOP policy writes, and the
// baseline reset entry. These routes ship with the base and are otherwise not
// exercised by the platform suite.
import { test, before, after } from 'node:test';
import assert from 'node:assert/strict';
import { api, get, post, put, del, track, cleanup, ensureProject } from '../lib/api.mjs';
import { cfg, uid } from '../lib/env.mjs';

const P = cfg.projectId;

before(async () => { await ensureProject(); });
after(cleanup);

test('base preset integration routes are exercised', async () => {
  const packages = await get('/api/capability-packages');
  assert.ok(Array.isArray(packages?.items ?? packages));

  const agentId = uid('route-agent');
  track(`agent ${agentId}`, () => del(`/api/agents/${agentId}`));
  await put('/api/agents', {
    id: agentId,
    name: 'Route coverage role',
    projectId: P,
    executorId: cfg.executor,
    prompt: 'route coverage only',
  });

  const wfId = uid('route-sop');
  track(`workflow ${wfId}`, () => del(`/api/workflows/${wfId}`));
  await put('/api/workflows', {
    id: wfId,
    name: 'Route coverage SOP',
    projectId: P,
    description: 'route coverage only',
    status: 'draft',
    revision: 0,
    sandboxProfileId: cfg.sandbox,
    nodes: [
      { id: 'work', name: '处理', type: 'agent', agentId, executorId: cfg.executor, maxAttempts: 1, maxReworks: 0, position: { x: 0, y: 0 } },
    ],
    edges: [],
  });

  await put('/api/evolution/budget', { projectId: P, dailyTokenLimit: 0, monthlyTokenLimit: 0 });
  await put(`/api/evolution/sops/${wfId}/assertions`, { projectId: P, assertions: [] });
  // A fresh SOP has no clean runs, so the expected answer is 400. The route is
  // still covered; the suite records the explicit rejection rather than a pass.
  await api('POST', `/api/evolution/sops/${wfId}/baseline/reset`, { projectId: P }, { expect: [200, 400] });
  await post(`/api/evolution/sops/${wfId}/wake`, { projectId: P });
});
