// Integrations EXCLUSION-TAGS-SPEC I1-I3. Run: npm run test:exclusion-tags
// (node --test src/exclusionTags.test.mjs). No dependency: Node's built-in runner.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  exclusionTagsOf, exclusionValue, hasExclusionLine, purchasedApplies,
} from './exclusionTags.mjs'; // eslint-disable-line import/extensions
import { toSendOf } from './audience-box.mjs'; // eslint-disable-line import/extensions

const REGISTRY = [{ key: 'charity', label: 'campaigns.audience.charity' }];

// A draft broadcast with served audience fields; `audienceSkipped` is the TOTAL (Smart Sending +
// purchased + silent), as the server serves it.
const row = (o = {}) => ({
  id: 7,
  status: 'draft',
  type: 'regular',
  evergreen: false,
  audience: 10000,
  audienceNoLang: 0,
  audienceSkipped: 0,
  audiencePurchasedSkipped: 0,
  audienceSilentSkipped: 0,
  audienceExcluded: 0,
  audienceKey: null,
  smartSending: true,
  silentSkip: false,
  promoCode: '',
  promoStep: null,
  promoTags: [],
  ...o,
});

const promo = { promoCode: 'SPRING', promoStep: 2, promoTags: ['SPR-1'] };
const keys = (tags) => tags.map((t) => t.key);
const countedSum = (tags) => tags.reduce((s, t) => s + (typeof t.count === 'number' ? t.count : 0), 0);

// I1 -- the shown counts reconcile with To send.
const reconciles = (c) => {
  const tags = exclusionTagsOf(c, REGISTRY);
  assert.ok(tags);
  assert.equal(countedSum(tags), c.audience - toSendOf(c).count);
  return tags;
};

test('I1: all four exclusions, in send-time precedence order, add up to audience - To send', () => {
  const c = row({
    audienceKey: 'charity',
    audienceExcluded: 8000,
    audienceSkipped: 30 + 12 + 50,
    audiencePurchasedSkipped: 12,
    audienceSilentSkipped: 50,
    silentSkip: true,
    ...promo,
  });
  const tags = reconciles(c);
  assert.deepEqual(keys(tags), ['audience', 'smart', 'purchased', 'silent']);
  assert.deepEqual(tags.map((t) => t.count), [8000, 30, 12, 50]);
  assert.ok(tags.every((t) => t.state === 'on'));
  assert.equal(tags[0].labelKey, 'campaigns.audience.charity');
  assert.deepEqual(tags.map((t) => t.helpKey), [
    'campaigns.audienceHelp', 'campaigns.smartSendingRowHelp', 'campaigns.purchasedSkipHelp', 'campaigns.silentSkipHelp',
  ]);
  assert.deepEqual(tags.map((t) => t.labelKey).slice(1), [
    'campaigns.smartSendingRow', 'campaigns.purchasedSkip', 'campaigns.silentSkip',
  ]);
});

test('I1: each exclusion alone reconciles', () => {
  reconciles(row({ audienceKey: 'charity', audienceExcluded: 1204 }));
  reconciles(row({ audienceSkipped: 41 }));
  reconciles(row({ ...promo, audienceSkipped: 9, audiencePurchasedSkipped: 9 }));
  reconciles(row({ silentSkip: true, audienceSkipped: 300, audienceSilentSkipped: 300 }));
  // Nothing excluded at all: an on tag with count 0 shows 0.
  const none = reconciles(row());
  assert.deepEqual(none.map((t) => [t.key, t.state, t.count]), [['smart', 'on', 0], ['silent', 'off', null]]);
});

test('I1: Smart Sending off reconciles, its tag off and uncounted', () => {
  const c = row({
    smartSending: false, silentSkip: true, audienceSkipped: 70, audienceSilentSkipped: 70,
  });
  const tags = reconciles(c);
  assert.deepEqual(tags.map((t) => [t.key, t.state, t.count]), [['smart', 'off', null], ['silent', 'on', 70]]);
});

test('Audience: only with a key; an unknown key carries the raw key and no label key', () => {
  assert.ok(!keys(exclusionTagsOf(row(), REGISTRY)).includes('audience'));
  const t = exclusionTagsOf(row({ audienceKey: 'mystery', audienceExcluded: 3 }), REGISTRY)[0];
  assert.equal(t.key, 'audience');
  assert.equal(t.labelKey, null);
  assert.equal(t.text, 'mystery');
  assert.equal(t.count, 3);
});

test('Series purchase: only when the stored fields apply (Code, step 2 or 3, a Purchase tag); never off', () => {
  assert.equal(purchasedApplies(row(promo)), true);
  assert.equal(purchasedApplies(row({ ...promo, promoStep: 3 })), true);
  assert.equal(purchasedApplies(row({ ...promo, promoStep: 1 })), false);
  assert.equal(purchasedApplies(row({ ...promo, promoStep: null })), false);
  assert.equal(purchasedApplies(row({ ...promo, promoCode: '' })), false);
  assert.equal(purchasedApplies(row({ ...promo, promoTags: [] })), false);
  assert.ok(!keys(exclusionTagsOf(row({ ...promo, promoStep: 1 }), REGISTRY)).includes('purchased'));
});

// I2 -- off is never counted; unknown is never zero.
test('I2: an off switch is state off with a null count', () => {
  const tags = exclusionTagsOf(row({ smartSending: false, silentSkip: false }), REGISTRY);
  tags.forEach((t) => {
    assert.equal(t.state, 'off');
    assert.equal(t.count, null);
  });
});

test('I2: a pending or unknown row has no numeric count on any tag; on/off and the label still render', () => {
  const base = {
    audience: null, audienceExcluded: null, audienceKey: 'charity', smartSending: false, silentSkip: true, ...promo,
  };
  [['pending', { audiencePending: true }], ['unknown', { audienceUnknown: true }]].forEach(([state, mark]) => {
    const tags = exclusionTagsOf(row({ ...base, ...mark }), REGISTRY);
    assert.deepEqual(keys(tags), ['audience', 'smart', 'purchased', 'silent']);
    assert.ok(tags.every((t) => t.count === null));
    assert.deepEqual(tags.map((t) => t.state), [state, 'off', state, state]);
    assert.equal(tags[0].labelKey, 'campaigns.audience.charity');
  });
});

// I3 -- line presence follows D2.
test('I3: draft and scheduled broadcasts give a line, also while pending', () => {
  assert.ok(exclusionTagsOf(row(), REGISTRY));
  assert.ok(exclusionTagsOf(row({ status: 'scheduled' }), REGISTRY));
  assert.ok(exclusionTagsOf(row({ audience: null, audiencePending: true }), REGISTRY));
  assert.ok(exclusionTagsOf(row({ status: 'scheduled', audience: null, audienceUnknown: true }), REGISTRY));
});

test('I3: evergreen, optin, running, paused, finished and cancelled rows give null', () => {
  assert.equal(exclusionTagsOf(row({ evergreen: true }), REGISTRY), null);
  assert.equal(exclusionTagsOf(row({ evergreen: true, audience: null, audiencePending: true }), REGISTRY), null);
  assert.equal(exclusionTagsOf(row({ type: 'optin' }), REGISTRY), null);
  ['running', 'paused', 'finished', 'cancelled'].forEach((status) => {
    assert.equal(exclusionTagsOf(row({ status }), REGISTRY), null, status);
    assert.equal(exclusionTagsOf(row({ status, audience: null, audiencePending: true }), REGISTRY), null, status);
  });
});

test('I2 (Stage 4 R3): the shown figure is never a number for a waiting tag, never a count for an off one', () => {
  const fmt = (n) => (n === null ? '0' : String(n)); // a formatter that would render null as 0
  assert.equal(exclusionValue({ key: 'smart', state: 'pending', count: null }, fmt, 'off'), '…');
  assert.equal(exclusionValue({ key: 'audience', state: 'unknown', count: null }, fmt, 'off'), '—');
  assert.equal(exclusionValue({ key: 'silent', state: 'off', count: null }, fmt, 'off'), 'off');
  assert.equal(exclusionValue({ key: 'smart', state: 'on', count: 0 }, fmt, 'off'), '0');
  assert.equal(exclusionValue({ key: 'audience', state: 'on', count: 1204 }, fmt, 'off'), '−1204');
  assert.equal(exclusionValue(null, fmt, 'off'), '…');
});

test('I3: a draft with no audience and no pending/unknown mark gives null', () => {
  assert.equal(hasExclusionLine(row({ audience: null })), false);
  assert.equal(exclusionTagsOf(row({ audience: undefined }), REGISTRY), null);
  assert.equal(exclusionTagsOf(null, REGISTRY), null);
});
