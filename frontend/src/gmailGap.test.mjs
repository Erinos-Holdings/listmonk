// Fork (integrations GMAIL-GAP-SPEC I2/I4) -- the Gmail gap's arithmetic from the server's counts:
// the rates, the gap, every '—' reason, the pooling of a selection (journeys skipped) and the
// Campaign pane's summary. Run: node --test src/gmailGap.test.mjs. The threshold numbers here are
// FIXTURES (the stored line's shape), not the live values -- those live only in the integrations
// lib/ses-health.ts.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  CONFIRMED_FLOOR, CONFIRMED_FROM, REASONS, confirmedMeasured, confirmedOpens, gapClass, gapCounts, gapHint, gapOf,
  gapReasonTip, gapSummary, gapText, poolCounts, ratePct,
} from './gmailGap.mjs'; // eslint-disable-line import/extensions

const T = { warn: 0.8, red: 0.4, minControl: 150 };

const row = (gmail, gp, yahoo, yp, extra = {}) => ({
  gmail, gmail_proxy: gp, yahoo, yahoo_proxy: yp, ...extra,
});

test('gapCounts: the four counts, or null when any is missing (a journey)', () => {
  assert.deepEqual(gapCounts(row(10, 1, 300, 30, { campaign_id: 4 })), row(10, 1, 300, 30));
  assert.equal(gapCounts(row(null, null, null, null)), null);
  assert.equal(gapCounts(row(10, 1, 300, undefined)), null);
  assert.equal(gapCounts(null), null);
});

test('gapOf: rates over each provider, gap = Gmail open rate / Yahoo open rate', () => {
  const g = gapOf(gapCounts(row(1000, 100, 400, 40)), T);
  assert.equal(g.gmailRate, 0.1);
  assert.equal(g.yahooRate, 0.1);
  assert.equal(g.gap, 1);
  assert.equal(g.reason, null);
  // c217's shape: almost no Gmail proxy opens -> a defined, near-zero gap.
  const bulked = gapOf(gapCounts(row(20446, 6, 5000, 480)), T);
  assert.equal(gapText(bulked.gap), '0.00');
});

test('gapOf: every undefined case has its reason', () => {
  assert.equal(gapOf(null, T).reason, REASONS.journey);
  assert.equal(gapOf(gapCounts(row(1000, 100, 149, 20)), T).reason, REASONS.floor);
  assert.equal(gapOf(gapCounts(row(1000, 100, 150, 20)), T).reason, null, 'at the floor is enough');
  assert.equal(gapOf(gapCounts(row(1000, 100, 400, 0)), T).reason, REASONS.noYahooOpens);
  assert.equal(gapOf(gapCounts(row(0, 0, 400, 40)), T).reason, REASONS.noGmail);
  // With no stored line the floor is unknown: a small Yahoo base still gives a (uncolored) gap.
  const noLine = gapOf(gapCounts(row(1000, 100, 20, 2)), null);
  assert.equal(noLine.reason, null);
  assert.equal(noLine.gap, 1);
  assert.equal(gapOf(gapCounts(row(1000, 100, 0, 0)), null).reason, REASONS.noYahoo);
  [REASONS.journey, REASONS.floor, REASONS.noYahooOpens, REASONS.noGmail, REASONS.noYahoo].forEach((r) => {
    assert.ok(gapReasonTip(r, T).key.startsWith('analytics.matrix.gap'), r);
  });
  assert.deepEqual(gapReasonTip(REASONS.floor, T), { key: 'analytics.matrix.gapFloor', params: { floor: '150' } });
  // The caller's formatter formats {floor}, once, here (no second patch at the call sites).
  assert.deepEqual(gapReasonTip(REASONS.floor, { ...T, minControl: 1500 }, (n) => `#${n}`).params, { floor: '#1500' });
  assert.equal(gapReasonTip(REASONS.floor, null, (n) => `#${n}`).params.floor, '');
  const s = gapSummary([row(1000, 100, 149, 20)], T, { fmt: (n) => `#${n}` });
  assert.deepEqual(s.tip, { key: 'analytics.matrix.gapFloor', params: { floor: '#150' } });
  assert.equal(gapReasonTip(null, T).key, 'analytics.matrix.gapHelp');
});

test('poolCounts: sums the rows carrying counts, skips journeys; null when none does', () => {
  assert.deepEqual(poolCounts([row(10, 1, 300, 30), row(null, null, null, null), row(5, 4, 100, 10)]), row(15, 5, 400, 40));
  assert.equal(poolCounts([row(null, null, null, null)]), null);
  assert.equal(poolCounts([]), null);
  assert.equal(poolCounts(undefined), null);
});

test('gapSummary: the pooled selection reads as one audience; all journeys read —', () => {
  const s = gapSummary([row(1000, 23, 500, 108), row(500, 2, 100, 10)], T);
  assert.deepEqual(s.counts, row(1500, 25, 600, 118));
  assert.equal(s.text, gapText((25 / 1500) / (118 / 600)));
  assert.equal(s.text, '0.08');
  assert.equal(s.cls, 'has-text-danger');
  assert.equal(s.tip.key, 'analytics.matrix.gapHelp');
  const j = gapSummary([row(null, null, null, null)], T);
  assert.equal(j.text, '—');
  assert.equal(j.counts, null);
  assert.equal(j.cls, '');
  assert.equal(j.tip.key, 'analytics.matrix.gapJourney');
});

test('gapSummary: a failed or empty read is — with the NEUTRAL unavailable hover, never the journey one', () => {
  [
    gapSummary([row(1000, 100, 400, 40)], T, { failed: true }),
    gapSummary([], T),
    gapSummary(null, null),
  ].forEach((s) => {
    assert.equal(s.text, '—');
    assert.equal(s.counts, null);
    assert.equal(s.cls, '');
    assert.equal(s.reason, REASONS.unavailable);
    assert.deepEqual(s.tip, { key: 'analytics.gmailGapUnavailable', params: {} });
  });
  // A good read is not unavailable by default.
  assert.equal(gapSummary([row(1000, 100, 400, 40)], T).reason, null);
});

test('gapHint: the stored red line interpolated; the no-number wording without a line', () => {
  assert.deepEqual(gapHint(T), { key: 'analytics.gmailGapHint', params: { red: 0.4 } });
  assert.deepEqual(gapHint(null), { key: 'analytics.gmailGapHintNoLine', params: {} });
  assert.deepEqual(gapHint({ warn: 0.8 }), { key: 'analytics.gmailGapHintNoLine', params: {} });
  // The i18n strings: the hint carries the {red} placeholder and no number; the no-line one no number.
  const en = JSON.parse(readFileSync(new URL('../../i18n/en.json', import.meta.url), 'utf8'));
  assert.ok(en['analytics.gmailGapHint'].includes('{red}'));
  ['analytics.gmailGapHint', 'analytics.gmailGapHintNoLine'].forEach((k) => {
    assert.ok(en[k], k);
    assert.ok(!/\d\.\d/.test(en[k]), `${k} holds no threshold literal`);
  });
  assert.equal(en['analytics.gmailGapUnavailable'], 'The Gmail gap could not be read.');
});

test('gapClass: red at or below red, amber at or below warn, on the displayed value; none without a line', () => {
  assert.equal(gapClass(0.4, T), 'has-text-danger');
  assert.equal(gapClass(0.404, T), 'has-text-danger', 'displays 0.40');
  assert.equal(gapClass(0.405, T), 'has-text-warning-dark', 'displays 0.41 (0.405 is stored above the half)');
  assert.equal(gapClass(0.8, T), 'has-text-warning-dark');
  assert.equal(gapClass(0.8049, T), 'has-text-warning-dark', 'displays 0.80');
  assert.equal(gapClass(0.81, T), '');
  assert.equal(gapClass(3.5, T), '');
  assert.equal(gapClass(0.1, null), '');
  assert.equal(gapClass(null, T), '');
});

test('ratePct and gapText', () => {
  assert.equal(ratePct(0.0234), '2.3%');
  assert.equal(ratePct(null), '—');
  assert.equal(gapText(0.1), '0.10');
  assert.equal(gapText(null), '—');
  assert.equal(gapText(Number.NaN, 'x'), 'x');
});

// --- integrations CONFIRMED-OPENS-SPEC I1, I2, I4 ---

test('I1 confirmedOpens: no pooled openers is a null rate (noOpens), never 0%', () => {
  const c = confirmedOpens([row(CONFIRMED_FLOOR, 0, 50, 0), row(null, null, null, null)]);
  assert.equal(c.rate, null);
  assert.equal(c.reason, REASONS.noOpens);
  assert.equal(c.openers, 0);
  assert.equal(c.recipients, CONFIRMED_FLOOR + 50);
  // Below the floor the floor reason wins; one opener anywhere is a rate.
  assert.equal(confirmedOpens([row(CONFIRMED_FLOOR - 1, 0, 0, 0)]).reason, REASONS.floor);
  assert.equal(confirmedOpens([row(CONFIRMED_FLOOR, 0, 0, 0), row(0, 0, 10, 1)]).rate, 1 / (CONFIRMED_FLOOR + 10));
  // The Gmail gap never returns it.
  assert.notEqual(gapOf(row(1000, 0, 400, 40), T).reason, REASONS.noOpens);
});

test('I1 confirmedMeasured: false before CONFIRMED_FROM, missing or unparseable; true on and after it', () => {
  const day = Date.parse(`${CONFIRMED_FROM}T00:00:00Z`);
  const iso = (ms) => new Date(ms).toISOString();
  assert.equal(confirmedMeasured(iso(day - 1)), false, 'the instant before');
  assert.equal(confirmedMeasured(iso(day - 86400000)), false, 'the day before');
  assert.equal(confirmedMeasured(iso(day)), true, 'on the day');
  assert.equal(confirmedMeasured(CONFIRMED_FROM), true, 'the bare date');
  assert.equal(confirmedMeasured(iso(day + 86400000 * 30)), true, 'after');
  assert.equal(confirmedMeasured(new Date(day)), true, 'a Date');
  assert.equal(confirmedMeasured(new Date(day - 1)), false);
  [null, undefined, '', 'not a date', new Date('x'), 0, {}].forEach((v) => {
    assert.equal(confirmedMeasured(v), false, String(v));
  });
});

test('I1 confirmedOpens: pooled (gmail_proxy + yahoo_proxy) / (gmail + yahoo), journeys skipped', () => {
  const rows = [row(300, 60, 100, 30), row(200, 40, 0, 0), row(null, null, null, null, { campaign_id: 9 })];
  const pooled = poolCounts(rows);
  const c = confirmedOpens(rows);
  assert.equal(c.openers, pooled.gmail_proxy + pooled.yahoo_proxy);
  assert.equal(c.recipients, pooled.gmail + pooled.yahoo);
  assert.equal(c.rate, (60 + 40 + 30) / (300 + 200 + 100));
  assert.equal(c.reason, null);
});

test('I1 confirmedOpens: null rate with reason journey when no row has counts', () => {
  [[], null, undefined, [row(null, null, null, null)]].forEach((rows) => {
    const c = confirmedOpens(rows);
    assert.equal(c.rate, null);
    assert.equal(c.reason, REASONS.journey);
  });
});

test('I1 confirmedOpens: the floor -- one below is null (floor), at it a rate', () => {
  const below = confirmedOpens([row(CONFIRMED_FLOOR - 1, 10, 0, 0)]);
  assert.equal(below.rate, null);
  assert.equal(below.reason, REASONS.floor);
  assert.equal(below.recipients, CONFIRMED_FLOOR - 1);
  // Gmail and Yahoo/AOL recipients together reach the floor.
  const at = confirmedOpens([row(CONFIRMED_FLOOR - 40, 10, 40, 5)]);
  assert.equal(at.recipients, CONFIRMED_FLOOR);
  assert.equal(at.rate, 15 / CONFIRMED_FLOOR);
  assert.equal(at.reason, null);
});

test('I2 the Campaign pane shows Confirmed opens from the Gmail gap rows it holds, with one Gmail gap call', () => {
  const view = readFileSync(new URL('./views/CampaignAnalytics.vue', import.meta.url), 'utf8');
  assert.equal((view.match(/getCampaignGmailGap/g) || []).length, 1, 'exactly one Gmail gap call');
  // Stage 4b R1: filtered once where the read lands, against the SEARCHED campaigns -- never the live picker.
  assert.match(view, /this\.gmailGap\.measuredRows = measuredGapRows\(this\.gmailGap\.rows, camps\);/);
  assert.match(view, /confirmedOpens\(this\.gmailGap\.measuredRows\)/);
  assert.doesNotMatch(view, /measuredGapRows\([^)]*form\.campaigns/);
  assert.match(view, /if \(this\.gmailGap\.loading \|\| this\.gmailGap\.failed\) \{\s*return null;/);
  assert.match(view, /k === 'views' && confirmedFigure/);
  assert.match(view, /\$t\('analytics\.confirmedOpensHelp'\)/);
});

test('I4 analytics.viewsCeiling: one definition, referenced at every D4 surface, its text not repeated', () => {
  const raw = readFileSync(new URL('../../i18n/en.json', import.meta.url), 'utf8');
  assert.equal((raw.match(/"analytics\.viewsCeiling":/g) || []).length, 1, 'defined once');
  const en = JSON.parse(raw);
  const text = en['analytics.viewsCeiling'];
  assert.ok(text && /ceiling/.test(text));
  Object.entries(en).forEach(([k, v]) => {
    if (k !== 'analytics.viewsCeiling' && typeof v === 'string') {
      assert.ok(!v.includes(text), `${k} repeats the ceiling note`);
      assert.ok(!/Views are a ceiling/.test(v), `${k} copies the ceiling wording`);
    }
  });
  // The five surfaces (D4): the source that renders each appends the key.
  [
    './campaignRates.mjs', // 1 -- Campaigns page, Views rate hover (viewsTip)
    './views/CampaignAnalytics.vue', // 2 -- Campaign pane, the rate hint
    './components/CampaignMatrix.vue', // 3 -- Campaign Matrix, Views header
    './components/BrandMatrix.vue', // 4 -- Brand Matrix, Views header
    './views/Brands.vue', // 5 -- Brands › Health, the view-rate hover
  ].forEach((f) => {
    const src = readFileSync(new URL(f, import.meta.url), 'utf8');
    assert.match(src, /\$?t\('analytics\.viewsCeiling'\)/, f);
  });
});

// Fork (integrations GMAIL-GAP-BASE-SPEC I6) -- the base is the members the send was addressed to,
// so neither Confirmed opens string nor either guide's Confirmed opens text says "floor" or "list
// members"; the help string (and each guide passage) says skipped and held members are not counted.
test('I6 Confirmed opens: recipients, no floor, skipped and held members not counted', () => {
  const en = JSON.parse(readFileSync(new URL('../../i18n/en.json', import.meta.url), 'utf8'));
  const notCounted = /Members a skip rule or a hold left out of the send are not counted/;
  const clean = (where, text) => {
    assert.ok(text, `${where} missing`);
    assert.doesNotMatch(text, /floor/i, `${where} says floor`);
    assert.doesNotMatch(text, /list members/i, `${where} says list members`);
    assert.match(text, /recipients/, `${where} does not say recipients`);
  };
  ['analytics.confirmedOpensHelp', 'campaigns.confirmedOpensHelp'].forEach((k) => clean(k, en[k]));
  assert.match(en['analytics.confirmedOpensHelp'], notCounted);

  const doc = (name) => readFileSync(new URL(`../public/docs/${name}`, import.meta.url), 'utf8');
  // passage: the one element (tr, li or p) of a guide that contains the anchor text.
  const passage = (html, tag, anchor) => {
    const hits = (html.match(new RegExp(`<${tag}>[\\s\\S]*?</${tag}>`, 'g')) || []).filter((e) => e.includes(anchor));
    assert.equal(hits.length, 1, `one <${tag}> carrying ${anchor}`);
    return hits[0];
  };
  const vo = doc('views-and-opens.html');
  const ca = doc('campaign-analytics.html');
  [
    ['views-and-opens: Campaigns page hover row', passage(vo, 'tr', 'Campaigns page: hover on a Views rate')],
    ['views-and-opens: Campaign pane row', passage(vo, 'tr', 'Analytics, Campaign pane: Confirmed opens')],
    ['views-and-opens: sits beside Views item', passage(vo, 'li', 'Confirmed opens sits beside Views')],
    ['campaign-analytics: Confirmed opens sentence', passage(ca, 'p', '<b>Confirmed opens</b>')],
  ].forEach(([where, text]) => {
    clean(where, text);
    assert.match(text, notCounted, `${where} does not say skipped and held members are not counted`);
  });
});
