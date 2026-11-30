// Fork (the documentation library in the app; user 2026-11-30). Run: node --test src/docFrame.test.mjs
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { docLinkAction } from './docFrame.mjs'; // eslint-disable-line import/extensions

const O = 'https://email.curatedfor.you';
const act = (raw) => docLinkAction(new URL(raw, `${O}/admin/docs/brand-affiliates`).href, O, raw);

test('another roster page goes through the router', () => {
  assert.deepEqual(act('/admin/docs/shop-link-attribution'), { kind: 'route', to: { name: 'doc', params: { slug: 'shop-link-attribution' } } });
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
