import test from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import {createContext, runInContext} from 'node:vm';

// preflight.js 是浏览器普通脚本；这里在最小 vm 上下文里直接载入它的纯函数，
// 不需要 DOM 或测试框架适配层。
const source = readFileSync(new URL('./preflight.js', import.meta.url), 'utf8');
const escapeHTML = value => String(value ?? '').replace(/[&<>'"]/g, c => ({'&': '&amp;', '<': '&lt;', '>': '&gt;', "'": '&#39;', '"': '&quot;'}[c]));
const ctx = createContext({
  console,
  escapeHTML,
  huiIcon: name => `<svg data-icon="${name}"></svg>`
});
runInContext(source, ctx);
const formatPreflightItem = ctx.formatPreflightItem;
const orderPreflightItems = ctx.orderPreflightItems;
const preflightItemHTML = ctx.preflightItemHTML;
const KEYS = [...runInContext('PREFLIGHT_KEYS', ctx)];

test('four API statuses map to distinct display text, tone and icon', () => {
  const expected = {
    supported: ['已支持', 'success', 'check'],
    blocked: ['已阻塞', 'error', 'alert'],
    needs_approval: ['需批准', 'warn', 'pending-approval'],
    unverified: ['未验证', 'muted', 'help']
  };
  for (const [status, [text, tone, icon]] of Object.entries(expected)) {
    const view = formatPreflightItem({key: 'models', status, reason: '服务端原文'});
    assert.deepEqual([view.statusText, view.tone, view.icon], [text, tone, icon], status);
  }
  assert.equal(new Set(Object.values(expected).map(v => v[0])).size, 4);
});

test('missing or blank reason shows the placeholder without inventing a cause', () => {
  assert.equal(formatPreflightItem({key: 'models', status: 'blocked'}).reason, '未提供原因');
  assert.equal(formatPreflightItem({key: 'models', status: 'blocked', reason: '   '}).reason, '未提供原因');
  assert.equal(formatPreflightItem({key: 'models', status: 'blocked', reason: null}).reason, '未提供原因');
});

test('all ten preflight keys keep the canonical order', () => {
  assert.deepEqual(KEYS, [
    'pinned-binary', 'plugin', 'skills', 'agents', 'route-hook',
    'models', 'openspec', 'credentials', 'budget', 'reviewer'
  ]);
  const shuffled = [KEYS[5], KEYS[9], KEYS[0], KEYS[7], KEYS[2], KEYS[4], KEYS[8], KEYS[1], KEYS[6], KEYS[3]];
  const items = shuffled.map((key, i) => ({key, status: 'unverified', reason: `第 ${i} 项`}));
  assert.deepEqual([...orderPreflightItems(items)].map(item => item.key), KEYS);
});

test('unverified and unknown statuses never render as supported', () => {
  const unverified = formatPreflightItem({key: 'openspec', status: 'unverified', reason: '尚未绑定'});
  assert.equal(unverified.statusText, '未验证');
  assert.notEqual(unverified.statusText, '已支持');
  assert.ok(!preflightItemHTML(unverified).includes('已支持'));
  const unknown = formatPreflightItem({key: 'budget', status: 'totally-fine', reason: '来源未知'});
  assert.equal(unknown.status, 'unverified');
  assert.equal(unknown.statusText, '未验证');
});

test('reason is displayed verbatim (only HTML-escaped) in the row', () => {
  const reason = '固定二进制哈希与期望哈希不一致，拒绝放行 <script>';
  const view = formatPreflightItem({key: 'pinned-binary', status: 'blocked', reason});
  assert.equal(view.reason, reason);
  const html = preflightItemHTML(view);
  assert.ok(html.includes(escapeHTML(reason)), html);
  assert.ok(html.includes('data-icon="alert"'), html);
});
