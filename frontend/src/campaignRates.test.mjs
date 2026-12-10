// Fork (campaign list rates, integrations CAMPAIGN-RATES-SPEC I3). Run: npm run test:rates
// (node --test src/campaignRates.test.mjs). No dependency: Node's built-in runner.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  confirmedByCampaign, confirmedRequestIds, rateCell, rateTipKey, viewsTip,
} from './campaignRates.mjs'; // eslint-disable-line import/extensions
import { confirmedOpens } from './gmailGap.mjs'; // eslint-disable-line import/extensions

test('sent = 0: no rate, the count stands alone', () => {
  assert.deepEqual(rateCell(12, 0, 1), { pct: null, count: '12' });
});

test('count = 0 with sent > 0 is 0.0%', () => {
  assert.deepEqual(rateCell(0, 500, 1), { pct: '0.0%', count: '0' });
});

test('digits are honoured (1 and 2)', () => {
  assert.equal(rateCell(354, 1389, 1).pct, '25.5%');
  assert.equal(rateCell(2, 1389, 2).pct, '0.14%');
  assert.equal(rateCell(1, 3, 2).pct, '33.33%');
});

test('a ratio above 1 is not capped', () => {
  assert.equal(rateCell(31, 24, 1).pct, '129.2%');
});

test('non-finite sent yields no rate', () => {
  [undefined, null, NaN, Infinity, '100'].forEach((sent) => {
    assert.equal(rateCell(5, sent, 1).pct, null, String(sent));
  });
});

test('count formatting: default en-US separator, explicit formatter honoured', () => {
  assert.equal(rateCell(1234567, 2000000, 1).count, '1,234,567');
  assert.deepEqual(rateCell(1234, 10000, 1, (n) => `<${n}>`), { pct: '12.3%', count: '<1234>' });
});

test('rateTipKey: mode and sent select the key', () => {
  assert.equal(rateTipKey(true, 10), 'campaigns.rateHelpUnique');
  assert.equal(rateTipKey(false, 10), 'campaigns.rateHelpTotal');
  assert.equal(rateTipKey(undefined, 10), 'campaigns.rateHelpTotal');
  assert.equal(rateTipKey(true, 0), null);
  assert.equal(rateTipKey(false, 0), null);
  assert.equal(rateTipKey(true, undefined), null);
});

// --- integrations CONFIRMED-OPENS-SPEC I3 ---

test('I3 confirmedRequestIds: only non-automation rows that have been sent to', () => {
  const rows = [
    { id: 1, sent: 500, evergreen: false }, // a sent broadcast
    { id: 2, sent: 40, evergreen: true }, // an automation
    { id: 3, sent: 0, evergreen: false }, // a draft or scheduled row
    { id: 4, sent: undefined }, // nothing recorded
    { id: 5, sent: 12 }, // sent, evergreen absent
    { id: '6', sent: 10 }, // not a campaign id
    null,
  ];
  assert.deepEqual(confirmedRequestIds(rows), [1, 5]);
  assert.deepEqual(confirmedRequestIds(null), []);
  assert.deepEqual(confirmedRequestIds([]), []);
});

test('I3 confirmedByCampaign: per campaign, the confirmedOpens of its own counts', () => {
  const g = (id, gmail, gp, yahoo, yp) => ({
    campaign_id: id, gmail, gmail_proxy: gp, yahoo, yahoo_proxy: yp,
  });
  const resp = { rows: [g(1, 300, 60, 100, 30), g(5, 10, 1, 0, 0), g(7, null, null, null, null)] };
  const by = confirmedByCampaign(resp);
  resp.rows.forEach((r) => assert.deepEqual(by[r.campaign_id], confirmedOpens([r])));
  assert.equal(by[1].rate, 90 / 400);
  assert.equal(by[5].rate, null);
  assert.equal(by[7].rate, null);
  assert.deepEqual(confirmedByCampaign(null), {});
  assert.deepEqual(confirmedByCampaign({ rows: 'x' }), {});
});

test('I3 viewsTip: base, then Confirmed opens only with a rate, then the ceiling note; the Clicks hover unchanged', () => {
  const t = (k, p) => (p ? `[${k} ${JSON.stringify(p)}]` : `[${k}]`);
  const fmt = (n) => `n${n}`;
  const base = 'Of 1,000 sent.';
  const withRate = {
    rate: 0.225, openers: 90, recipients: 400, reason: null,
  };
  assert.equal(
    viewsTip(base, withRate, t, fmt),
    `${base} ${t('campaigns.confirmedOpensHelp', { rate: '22.5%', openers: 'n90', recipients: 'n400' })} ${t('analytics.viewsCeiling')}`,
  );
  // No rate (floor, journey, no counts, a failed read): base then the ceiling note.
  [{ rate: null, reason: 'floor' }, { rate: null, reason: 'journey' }, undefined, null].forEach((c) => {
    assert.equal(viewsTip(base, c, t, fmt), `${base} ${t('analytics.viewsCeiling')}`);
  });
  // Nothing sent: no rate, no hover.
  assert.equal(viewsTip(null, withRate, t, fmt), null);
  // The Clicks hover is rateTipKey's sentence alone -- viewsTip is never applied to it.
  assert.equal(rateTipKey(true, 10), 'campaigns.rateHelpUnique');
});
