// Fork (campaign list rates, integrations CAMPAIGN-RATES-SPEC I3). Run: npm run test:rates
// (node --test src/campaignRates.test.mjs). No dependency: Node's built-in runner.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  confirmedByCampaign, confirmedRequestIds, measuredGapRows, rateCell, rateTipKey, viewsTip,
} from './campaignRates.mjs'; // eslint-disable-line import/extensions
import { CONFIRMED_FROM, confirmedOpens } from './gmailGap.mjs'; // eslint-disable-line import/extensions

const PAGE = readFileSync(new URL('./views/Campaigns.vue', import.meta.url), 'utf8');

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

test('I3 confirmedRequestIds: only non-automation rows that have been sent to and started on or after CONFIRMED_FROM', () => {
  const day = Date.parse(`${CONFIRMED_FROM}T00:00:00Z`);
  const after = new Date(day + 86400000).toISOString();
  const r = (id, sent, startedAt, evergreen) => ({
    id, sent, startedAt, evergreen,
  });
  const rows = [
    r(1, 500, after, false), // a sent broadcast
    r(2, 40, after, true), // an automation
    r(3, 0, null, false), // a draft or scheduled row
    { id: 4, sent: undefined, startedAt: after }, // nothing recorded
    { id: 5, sent: 12, startedAt: new Date(day).toISOString() }, // sent on the day, evergreen absent
    { id: '6', sent: 10, startedAt: after }, // not a campaign id
    { id: 7, sent: 900, startedAt: new Date(day - 1).toISOString() }, // started before the labels
    { id: 8, sent: 900 }, // no start
    { id: 9, sent: 900, startedAt: 'garbage' }, // unparseable start
    { id: 10, sent: 900, started_at: after }, // the raw key
    null,
  ];
  assert.deepEqual(confirmedRequestIds(rows), [1, 5, 10]);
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
  // Stage 4 F4 -- the Clicks (and bounce) hover is the base alone: Campaigns.vue routes only the
  // views field through viewsTip.
  assert.match(PAGE, /if \(!f \|\| f\.field !== 'views'\) \{\s*return base;\s*\}\s*return viewsTip\(/);
});

test('I3 the group row\'s Views hover ends with the ceiling note; its Clicks hover does not; no Confirmed opens', () => {
  const m = PAGE.match(/groupRateTip\(row, f\) \{([\s\S]*?)\n {4}\},/);
  assert.ok(m, 'groupRateTip found');
  const body = m[1];
  assert.match(body, /const tip = this\.\$t\('analytics\.matrix\.perCampaign'\);\s*return f\.field === 'views' \? `\$\{tip\} \$\{this\.\$t\('analytics\.viewsCeiling'\)\}` : tip;/);
  assert.doesNotMatch(body, /viewsTip|confirmed/);
});

test('I3 measuredGapRows: the pane keeps only rows of selected campaigns started on or after CONFIRMED_FROM', () => {
  const day = Date.parse(`${CONFIRMED_FROM}T00:00:00Z`);
  const iso = (ms) => new Date(ms).toISOString();
  const campaigns = [
    // after (camelCased, as the picker's http returns it)
    {
      id: 1, startedAt: iso(day + 3600000),
    },
    {
      id: 2, startedAt: iso(day - 1),
    }, // before
    {
      id: 3, started_at: iso(day),
    }, // on the day (raw key)
    { id: 4, startedAt: null }, // never started
    { id: 5 }, // no start at all
  ];
  const rows = [1, 2, 3, 4, 5, 6].map((id) => ({
    campaign_id: id, gmail: 100, gmail_proxy: 10, yahoo: 0, yahoo_proxy: 0,
  }));
  assert.deepEqual(measuredGapRows(rows, campaigns).map((r) => r.campaign_id), [1, 3], 'row 6 is not selected');
  assert.deepEqual(measuredGapRows(rows, []), []);
  assert.deepEqual(measuredGapRows(null, campaigns), []);
  // An all-before selection leaves no counts: no figure (journey reason, not a 0%).
  assert.equal(confirmedOpens(measuredGapRows(rows, [campaigns[1]])).rate, null);
});
