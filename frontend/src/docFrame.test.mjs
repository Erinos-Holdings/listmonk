// Fork (the documentation library in the app; user 2026-11-30). Run: node --test src/docFrame.test.mjs
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { docLinkAction } from './docFrame.mjs'; // eslint-disable-line import/extensions

const O = 'https://email.curatedfor.you';
const act = (raw) => docLinkAction(new URL(raw, `${O}/admin/docs/brand-affiliates`).href, O, raw);

test('another roster page goes through the router', () => {
  assert.deepEqual(act('/admin/docs/shop-link-attribution'), { kind: 'route', to: { name: 'doc', params: { slug: 'shop-link-attribution' } } });
});

// User 2026-12-04: an analysis has its own address, so the hub's link to it and its "All analyses"
// link back both go through the router (the contents column and the address bar follow).
test('an analysis and its hub route to each other; a link to the page already shown loads in the frame', () => {
  const hub = `${O}/admin/docs/analysis`;
  const a = 'analysis-joybelle-glue-replenish';
  const toAnalysis = docLinkAction(new URL(`/admin/docs/${a}`, hub).href, O, `/admin/docs/${a}`, 'analysis');
  assert.deepEqual(toAnalysis, { kind: 'route', to: { name: 'doc', params: { slug: a } } });
  const from = `${O}/admin/docs/${a}`;
  const toHub = docLinkAction(new URL('/admin/docs/analysis', from).href, O, '/admin/docs/analysis', a);
  assert.deepEqual(toHub, { kind: 'route', to: { name: 'doc', params: { slug: 'analysis' } } });
  assert.deepEqual(docLinkAction(new URL('/admin/docs/analysis', from).href, O, '/admin/docs/analysis', 'analysis'), { kind: 'frame' });
});

test('an unknown doc page and a static asset stay in the frame', () => {
  assert.deepEqual(act('/admin/docs/nope'), { kind: 'frame' });
  assert.deepEqual(act('/admin/static/x.png'), { kind: 'frame' });
});

test('an admin screen goes through the router, never inside the frame', () => {
  assert.deepEqual(act('/admin/brands'), { kind: 'route', to: '/brands' });
  assert.deepEqual(act('/admin/sms?tab=codes#x'), { kind: 'route', to: '/sms?tab=codes#x' });
  assert.deepEqual(act('/admin'), { kind: 'route', to: '/' });
});

test('an in-page anchor stays in the frame', () => {
  assert.deepEqual(act('#summary'), { kind: 'frame' });
});

test('another site, a public page and mailto open a new tab', () => {
  assert.equal(act('https://listmonk.app/docs').kind, 'external');
  assert.equal(act('/subscription/form').kind, 'external');
  assert.equal(act('mailto:a@b.c').kind, 'external');
});
