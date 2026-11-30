// Fork (campaign-page audience box). Run: npm run test:audience
// (node --test src/audience-box.test.mjs). No dependency: Node's built-in runner.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  audienceBox, cloneAttribs, hasEnSplit, enSplit, foldSilentSkip, foldSmartSending, silentSkipOf, skipRowsOf, skipSplitOf,
  smartSendingOf, toSendOf, charityAudienceOf, charityMembersOf, charitySkippedOf, foldCharityAudience,
} from './audience-box.mjs'; // eslint-disable-line import/extensions

test('no box for a new campaign or an estimate the server could not make', () => {
  assert.equal(audienceBox(null), null);
  assert.equal(audienceBox({}), null);
  assert.equal(audienceBox({ id: 1, status: 'draft', evergreen: false }), null);
  assert.equal(audienceBox({
    id: 1, status: 'scheduled', evergreen: false, audience: null,
  }), null);
});

test('draft and scheduled broadcasts show the live audience: green with somebody, red with nobody', () => {
  assert.deepEqual(audienceBox({
    id: 1, status: 'draft', evergreen: false, audience: 1353, audienceNoLang: 1247, sent: 0,
  }), {
    kind: 'audience', tone: 'success', count: 1353, noLang: 1247, skipped: 0, total: 1353,
  });
  assert.deepEqual(audienceBox({
    id: 1, status: 'scheduled', evergreen: false, audience: 0, audienceNoLang: 0, sent: 0,
  }), {
    kind: 'audience', tone: 'danger', count: 0, noLang: 0, skipped: 0, total: 0,
  });
});

// Integrations SMART-SENDING-SPEC I7 -- the box and the list show audience - audience_skipped, and
// carry both numbers for the hover; all skipped is red; a skipped above the audience never goes
// negative.
test('Smart Sending: the count is the audience minus the would-be skips', () => {
  assert.deepEqual(audienceBox({
    id: 1, status: 'draft', evergreen: false, audience: 1353, audienceNoLang: 0, audienceSkipped: 53,
  }), {
    kind: 'audience', tone: 'success', count: 1300, noLang: 0, skipped: 53, total: 1353,
  });
  assert.equal(audienceBox({
    id: 1, status: 'scheduled', evergreen: false, audience: 4, audienceSkipped: 4,
  }).tone, 'danger');
  assert.deepEqual(toSendOf({ audience: 10, audienceSkipped: 3 }), { count: 7, skipped: 3, total: 10 });
  assert.deepEqual(toSendOf({ audience: 2, audienceSkipped: 9 }), { count: 0, skipped: 2, total: 2 });
  assert.deepEqual(toSendOf({ audience: 5, audienceSkipped: null }), { count: 5, skipped: 0, total: 5 });
  assert.equal(toSendOf({ audience: null, audienceSkipped: 3 }), null);
  assert.equal(toSendOf(null), null);
});

// Stage 4 R1 -- the round trip. The campaign reads camelCase nested keys, so a stored
// attribs.smart_sending arrives as attribs.smartSending; the page reads the server's top-level
// effective field instead, and the fold never posts the camelCased junk key.
test('Smart Sending: the switch reads the top-level field, never attribs; the fold drops both keys', () => {
  // A camelCased GET of a switched-off campaign: the top-level field is false, attribs has no
  // smart_sending key (only the camelCased one).
  const off = { id: 1, smartSending: false, attribs: { lang: 'en', smartSending: false } };
  assert.equal(smartSendingOf(off), false);
  assert.equal(smartSendingOf({ id: 1, smartSending: false, attribs: { lang: 'en' } }), false);
  assert.equal(smartSendingOf({ id: 1, smartSending: true, attribs: { smart_sending: false } }), true, 'attribs is never read');
  assert.equal(smartSendingOf({ id: 1, attribs: {} }), true, 'absent = on');
  assert.equal(smartSendingOf(null), true);
  // Off: exactly smart_sending false, the camelCased key gone, other keys kept.
  assert.deepEqual(foldSmartSending(off.attribs, true), { lang: 'en', smart_sending: false });
  // On: both keys removed.
  assert.deepEqual(foldSmartSending({ lang: 'en', smartSending: false, smart_sending: false }, false), { lang: 'en' });
  assert.deepEqual(foldSmartSending(null, true), { smart_sending: false });
  // The input is not mutated.
  const src = { smartSending: false };
  foldSmartSending(src, true);
  assert.deepEqual(src, { smartSending: false });
});

test('running and paused broadcasts show sent so far in blue', () => {
  ['running', 'paused'].forEach((status) => {
    assert.deepEqual(audienceBox({
      id: 1, status, evergreen: false, audience: null, sent: 42,
    }), {
      kind: 'sending', tone: 'info', count: 42, noLang: 0, en: null,
    });
  });
});

test('an evergreen is blue with its sent count until it is done, never an audience', () => {
  ['draft', 'scheduled', 'running', 'paused'].forEach((status) => {
    assert.deepEqual(audienceBox({
      id: 1, status, evergreen: true, audience: 99, sent: 7,
    }), {
      kind: 'sending', tone: 'info', count: 7, noLang: 0, en: 0,
    });
  });
  // The sent split rides on the evergreen's sent_en / sent_no_lang; a broadcast never splits.
  assert.deepEqual(audienceBox({
    id: 1, status: 'running', evergreen: true, sent: 175, sentEn: 52, sentNoLang: 120,
  }), {
    kind: 'sending', tone: 'info', count: 175, noLang: 120, en: 52,
  });
  assert.deepEqual(audienceBox({
    id: 1, status: 'running', evergreen: false, sent: 175, sentEn: 52, sentNoLang: 120,
  }), {
    kind: 'sending', tone: 'info', count: 175, noLang: 0, en: null,
  });
  assert.deepEqual(audienceBox({
    id: 1, status: 'finished', evergreen: true, sent: 7,
  }), {
    kind: 'sent', tone: 'grey', count: 7, noLang: 0,
  });
});

test('finished and cancelled show the sent count in grey', () => {
  ['finished', 'cancelled'].forEach((status) => {
    assert.deepEqual(audienceBox({
      id: 1, status, evergreen: false, sent: 1000, toSend: 1353,
    }), {
      kind: 'sent', tone: 'grey', count: 1000, noLang: 0,
    });
  });
});

test('the EN+ split applies to an English audience with no-language rows only', () => {
  assert.equal(hasEnSplit('en', 'audience', 1247), true);
  assert.equal(hasEnSplit('EN', 'audience', 1), true);
  assert.equal(hasEnSplit('en', 'audience', 0), false);
  assert.equal(hasEnSplit('es', 'audience', 5), false);
  assert.equal(hasEnSplit('', 'audience', 5), false);
  assert.equal(hasEnSplit('en', 'sending', 5), true);
  assert.equal(hasEnSplit('en', 'sending', 0), false);
  assert.equal(hasEnSplit('en', 'sent', 5), false);
});

test('the split arithmetic: an audience derives en, an evergreen carries it, never negative', () => {
  assert.deepEqual(enSplit(1353, 1247), { en: 106, none: 1247 });
  assert.deepEqual(enSplit(1353, 1247, undefined), { en: 106, none: 1247 });
  // Evergreen: sent counter lags the recorded rows (sent 0, one no-language row sent).
  assert.deepEqual(enSplit(0, 1, 0), { en: 0, none: 1 });
  assert.deepEqual(enSplit(175, 120, 52), { en: 52, none: 120 });
  // Defensive: a noLang above count (should not happen) still renders non-negative.
  assert.deepEqual(enSplit(3, 5), { en: 0, none: 5 });
  assert.deepEqual(enSplit(undefined, null), { en: 0, none: 0 });
});

test('the switch previews live: off = nothing skipped and the whole audience (user 2026-11-07)', () => {
  const c = {
    id: 9, status: 'draft', evergreen: false, audience: 2163, audienceSkipped: 6, audienceNoLang: 0,
  };
  assert.deepEqual(toSendOf(c), { count: 2157, skipped: 6, total: 2163 });
  assert.deepEqual(toSendOf(c, false), { count: 2163, skipped: 0, total: 2163 });
  assert.equal(audienceBox(c).count, 2157);
  assert.equal(audienceBox(c).skipped, 6);
  assert.equal(audienceBox(c, false).count, 2163);
  assert.equal(audienceBox(c, false).skipped, 0);
  // A sending or finished campaign ignores the flag (no preview to make).
  assert.equal(audienceBox({ id: 9, status: 'finished', sent: 5 }, false).count, 5);
});

// --- integrations SIXTY-DAY-OPENS-SPEC D4 (frontend tests) ---

test('60-day opens: the three-way arithmetic -- audience minus Smart Sending skips minus silent skips', () => {
  // Stored toggle on: audience_skipped is the TOTAL (6 Smart Sending + 40 silent).
  const on = {
    id: 9, status: 'draft', evergreen: false, audience: 1000, audienceSkipped: 46, audienceSilentSkipped: 40, silentSkip: true,
  };
  assert.deepEqual(skipSplitOf(on), { smart: 6, purchased: 0, silent: 40 });
  assert.deepEqual(toSendOf(on), { count: 954, skipped: 46, total: 1000 }, 'the Campaigns list: the stored total');
  assert.deepEqual(toSendOf(on, true, { on: true, count: null }), { count: 954, skipped: 46, total: 1000 }, 'served share when count is null');
  // The form's 60-day switch turned off before the save: only Smart Sending's 6.
  assert.deepEqual(toSendOf(on, true, { on: false, count: null }), { count: 994, skipped: 6, total: 1000 });
  // Both form switches off: the whole audience.
  assert.deepEqual(toSendOf(on, false, { on: false, count: null }), { count: 1000, skipped: 0, total: 1000 });
  // Smart Sending off on the form, 60-day still on: audience - silent skips (the lower bound).
  assert.deepEqual(toSendOf(on, false, { on: true, count: null }), { count: 960, skipped: 40, total: 1000 });
  // Never negative; the skips never exceed the audience.
  assert.deepEqual(toSendOf({ audience: 10, audienceSkipped: 4, audienceSilentSkipped: 2 }, true, { on: true, count: 50 }), { count: 0, skipped: 10, total: 10 });
  // A server that predates the field: no silent share, the whole skipped count is Smart Sending's.
  assert.deepEqual(skipSplitOf({ audienceSkipped: 6 }), { smart: 6, purchased: 0, silent: 0 });
});

test('60-day opens: the live-switch preview -- the form switch on over a stored off uses the preview count', () => {
  const off = {
    id: 9, status: 'draft', evergreen: false, audience: 1000, audienceSkipped: 6, audienceSilentSkipped: 0, silentSkip: false,
  };
  // Before the preview answers: nothing extra skipped.
  assert.deepEqual(toSendOf(off, true, { on: true, count: null }), { count: 994, skipped: 6, total: 1000 });
  // The preview answers 120 (Smart Sending skips already excluded by the server).
  assert.deepEqual(toSendOf(off, true, { on: true, count: 120 }), { count: 874, skipped: 126, total: 1000 });
  assert.equal(audienceBox(off, true, { on: true, count: 120 }).count, 874);
  assert.equal(audienceBox(off, true, { on: true, count: 120 }).skipped, 126);
  assert.equal(audienceBox(off, true, { on: false, count: 120 }).count, 994);
  // A sending campaign ignores the switch.
  assert.equal(audienceBox({ id: 9, status: 'paused', sent: 5 }, true, { on: true, count: 120 }).count, 5);
});

test('60-day opens: the switch reads the top-level field; the fold owns silent_skip; a clone drops it', () => {
  assert.equal(silentSkipOf({ silentSkip: true }), true);
  assert.equal(silentSkipOf({ silentSkip: false, attribs: { silent_skip: true } }), false, 'attribs is never read');
  assert.equal(silentSkipOf({}), false, 'absent = off');
  assert.equal(silentSkipOf(null), false);
  // On: exactly silent_skip true; off: both keys removed; other keys kept; input not mutated.
  assert.deepEqual(foldSilentSkip({ lang: 'en', silentSkip: true }, true), { lang: 'en', silent_skip: true });
  assert.deepEqual(foldSilentSkip({ lang: 'en', silent_skip: true, silentSkip: true }, false), { lang: 'en' });
  assert.deepEqual(foldSilentSkip(null, true), { silent_skip: true });
  assert.deepEqual(foldSilentSkip(null, false), {});
  const src = { silent_skip: true, smart_sending: false };
  assert.deepEqual(cloneAttribs(src), { smart_sending: false });
  assert.deepEqual(src, { silent_skip: true, smart_sending: false });
  assert.deepEqual(cloneAttribs({ preheader: 'p', silentSkip: true }), { preheader: 'p' });
  assert.equal(cloneAttribs(null), null);
  // The clone path posts the copied attribs through cloneAttribs.
  const view = readFileSync(new URL('./views/Campaigns.vue', import.meta.url), 'utf8');
  assert.match(view, /attribs: cloneAttribs\(c\.attribs\)/);
});

// erinos.476 hid Smart Sending: its row and the 60-day row were each `position: absolute` at the same
// measured top, so the second painted over the first. Both rows must render, in order, inside ONE
// positioned stack, and a row must never be positioned itself.
test('the switch rows render: Smart Sending, Unengaged 60d, then Purchased, in one stack', () => {
  const view = readFileSync(new URL('./views/Campaign.vue', import.meta.url), 'utf8');
  const open = view.indexOf('class="audience-switches"');
  assert.ok(open > 0, 'the stack exists');
  // The stack's markup: from its opening tag to the anchor's closing tag (the tabs follow).
  const stack = view.slice(view.lastIndexOf('<div', open), view.indexOf('<b-tabs', open));
  assert.match(stack.slice(0, stack.indexOf('>')), /v-if="showSmartSending"/);
  assert.match(stack.slice(0, stack.indexOf('>')), /:style="audienceBoxStyle"/);
  const smart = stack.indexOf('data-cy="btn-smart-sending"');
  const silent = stack.indexOf('data-cy="btn-silent-skip"');
  const bought = stack.indexOf('data-cy="row-purchased"');
  assert.ok(smart > 0 && silent > smart && bought > silent, 'Smart Sending, Unengaged 60d, Purchased -- all in the stack');
  // Exactly four rows (Charity customers only last -- integrations CHARITY-AUDIENCE-SPEC D2), and none
  // carries the measured (positioning) style.
  const rows = stack.match(/<div[^>]*class="audience-switch"[^>]*>/g) || [];
  assert.equal(rows.length, 4);
  rows.forEach((r) => assert.doesNotMatch(r, /audienceBoxStyle/));
  assert.match(rows[0], /btn-smart-sending/);
  assert.doesNotMatch(rows[0], /v-if/, 'Smart Sending shows whenever the stack does');
  assert.match(rows[1], /btn-silent-skip/);
  assert.match(rows[2], /v-if="showPurchasedRow"/, 'Purchased only where it applies');
  assert.match(rows[3], /btn-charity-audience/);
  assert.match(rows[3], /v-if="showSilentSkip"/, 'Charity customers only shows where Unengaged 60d does');
  // No switch row exists outside the stack.
  assert.equal((view.match(/class="audience-switch"/g) || []).length, 4);
  // User 2026-11-29: every row ends in its count; the Purchased row has no switch.
  const purchasedRow = stack.slice(bought, stack.indexOf('</div>', bought));
  assert.doesNotMatch(purchasedRow, /<b-switch/, 'Purchased is not a switch');
  ['smart', 'silent', 'purchased'].forEach((k) => assert.match(stack, new RegExp(`data-cy="skip-count-${k}"`)));

  // The stylesheet: the stack is the positioned element; a row is never absolute.
  const css = readFileSync(new URL('./assets/style.scss', import.meta.url), 'utf8');
  const block = (sel) => {
    const at = css.indexOf(`\n  ${sel} {`);
    assert.ok(at > 0, `${sel} rule exists`);
    return css.slice(at, css.indexOf('\n  }', at));
  };
  assert.match(block('.audience-switches'), /position: absolute/);
  assert.match(block('.audience-switches'), /flex-direction: column/);
  assert.doesNotMatch(block('.audience-switch'), /position:/);
  // Three columns, the count column a fixed width so the switches line up.
  assert.match(block('.audience-switch'), /display: grid;/);
  assert.match(block('.audience-switch'), /grid-template-columns: minmax\(0, 1fr\) auto 2\.75rem;/);
});

// User 2026-11-26: a blue spinner while the Unengaged 60d live preview is in flight -- since
// 2026-11-29 in the row's count column, after the switch, where the number will show.
test('the Unengaged 60d row shows a spinner in its count column while the preview loads', () => {
  const view = readFileSync(new URL('./views/Campaign.vue', import.meta.url), 'utf8');
  const at = view.indexOf('data-cy="btn-silent-skip"');
  const row = view.slice(at, view.indexOf('data-cy="row-purchased"', at));
  const label = row.indexOf("$t('campaigns.silentSkip')");
  const sw = row.indexOf('<b-switch');
  const count = row.indexOf('data-cy="skip-count-silent"');
  const spin = row.indexOf('data-cy="silent-skip-loading"');
  assert.ok(label > 0 && sw > label && count > sw && spin > count, 'label, switch, then the spinner inside the count');
  assert.match(row, /v-if="silentPreviewLoading && silentPreviewKey"/);
  // The flag is raised when the watcher starts a request (Stage 4 F1) ...
  assert.match(view, /this\.silentPreview = null;\s*this\.silentPreviewLoading = true;/);
  // ... and cleared when the request settles, failure included.
  assert.match(view, /\.catch\(\(\) => \{\}\)\.finally\(\(\) => \{\s*if \(this\.silentPreviewFor === key\) \{\s*this\.silentPreviewLoading = false;/);
});

// User 2026-11-29: "60-day engaged" read as skipping the engaged; the switch is "Unengaged 60d".
test('the 60-day switch is labelled "Unengaged 60d" everywhere it is shown', () => {
  const en = JSON.parse(readFileSync(new URL('../../i18n/en.json', import.meta.url), 'utf8'));
  assert.equal(en['campaigns.silentSkip'], 'Unengaged 60d');
  assert.equal(en['analytics.matrix.skippedSilent'], 'Unengaged 60d');
  // User 2026-11-29: the campaign page's three rows; the Matrix column is the short "S. purchase".
  assert.equal(en['campaigns.smartSendingRow'], 'Journey ±24h');
  assert.match(en['campaigns.smartSendingRowHelp'], /^Journey ±24h \(aka Smart Sending\)/);
  assert.equal(en['campaigns.purchasedSkip'], 'Series purchase');
  assert.equal(en['analytics.matrix.skippedPurchased'], 'S. purchase');
  // "Smart Sending" stays the feature's name everywhere else.
  assert.equal(en['campaigns.smartSending'], 'Smart Sending');
  const view = readFileSync(new URL('./views/Campaign.vue', import.meta.url), 'utf8');
  assert.match(view, /\$t\('campaigns\.smartSendingRow'\)/);
  Object.entries(en).forEach(([k, v]) => assert.doesNotMatch(String(v), /60-day (opens|engaged)/i, k));
});

// User 2026-11-29 -- the switch rows' counts: each row's share of the badge, '—' (null) while off or
// unsaved, Purchased only where it applies, and none once started.
test('skipRowsOf: the rows add up to the badge, null while off or unsaved', () => {
  // Served: the TOTAL 66 = 6 Smart Sending + 20 purchased + 40 silent, every switch stored on.
  const c = {
    id: 9, status: 'draft', evergreen: false, audience: 1000, audienceSkipped: 66, audiencePurchasedSkipped: 20, audienceSilentSkipped: 40, silentSkip: true,
  };
  const all = {
    smartOn: true, silent: { on: true, count: null }, purchased: null, purchasedApplies: true,
  };
  const r = skipRowsOf(c, all);
  assert.deepEqual(r, { smart: 6, silent: 40, purchased: 20 });
  assert.equal(r.smart + r.silent + r.purchased, audienceBox(c, true, all.silent, null).skipped, 'the rows add up to the badge');
  // Off on the form: '—', and the badge loses that share.
  const off = skipRowsOf(c, { ...all, smartOn: false, silent: { on: false, count: null } });
  assert.deepEqual(off, { smart: null, silent: null, purchased: 20 });
  assert.equal(audienceBox(c, false, { on: false, count: null }, null).skipped, 20);
  // Purchased does not apply: null (the row is hidden).
  assert.equal(skipRowsOf(c, { ...all, purchasedApplies: false }).purchased, null);
  // Smart Sending switched on over a stored off: not counted until saved.
  const storedOff = { ...c, smartSending: false, audienceSkipped: 60 };
  assert.equal(skipRowsOf(storedOff, all).smart, null);
  // Unengaged 60d switched on over a stored off: null while the preview loads, its count after.
  const quiet = {
    ...c, silentSkip: false, audienceSkipped: 26, audienceSilentSkipped: 0,
  };
  assert.equal(skipRowsOf(quiet, { ...all, silent: { on: true, count: 0 }, silentLoading: true }).silent, null);
  assert.equal(skipRowsOf(quiet, { ...all, silent: { on: true, count: 33 } }).silent, 33);
  // No counts once started, for an evergreen, or without an audience.
  assert.equal(skipRowsOf({ ...c, status: 'running' }, all), null);
  assert.equal(skipRowsOf({ ...c, evergreen: true }, all), null);
  assert.equal(skipRowsOf({ ...c, audience: null }, all), null);
  assert.equal(skipRowsOf(null, all), null);
});

// --- integrations PROMO-SERIES-SPEC T14 (I6, I14) ---

test('promo series: the four-way arithmetic -- audience minus Smart Sending, purchased and silent skips', () => {
  // Served: the TOTAL 66 = 6 Smart Sending + 20 purchased + 40 silent.
  const c = {
    id: 9, status: 'draft', evergreen: false, audience: 1000, audienceSkipped: 66, audiencePurchasedSkipped: 20, audienceSilentSkipped: 40, silentSkip: true,
  };
  assert.deepEqual(skipSplitOf(c), { smart: 6, purchased: 20, silent: 40 });
  assert.deepEqual(toSendOf(c), { count: 934, skipped: 66, total: 1000 }, 'the Campaigns list agrees with the claim');
  // Smart Sending off on the form: its share is zero; a purchaser is never labelled a Smart Sending
  // skip and does not vanish (S8).
  assert.deepEqual(skipSplitOf(c, false), { smart: 0, purchased: 20, silent: 40 });
  assert.deepEqual(toSendOf(c, false), { count: 940, skipped: 60, total: 1000 });
  // An unsaved promo edit: the preview's skipped replaces the served share.
  assert.deepEqual(skipSplitOf(c, true, null, 55), { smart: 6, purchased: 55, silent: 40 });
  assert.deepEqual(toSendOf(c, true, null, 0), { count: 954, skipped: 46, total: 1000 });
  assert.equal(audienceBox(c, true, null, 55).count, 899);
  assert.equal(audienceBox(c, true, null, 55).skipped, 101);
  // Never negative, never above the audience.
  assert.deepEqual(toSendOf({ audience: 10, audienceSkipped: 3, audiencePurchasedSkipped: 3 }, true, null, 50), { count: 0, skipped: 10, total: 10 });
  // A server that predates the field: no purchased share.
  assert.deepEqual(skipSplitOf({ audienceSkipped: 6, audienceSilentSkipped: 2 }), { smart: 4, purchased: 0, silent: 2 });
});

test('promo series: a clone keeps Code and Purchase tags and drops the Step (I14)', () => {
  const src = {
    promo_code: 'BFCM-D3', promo_step: 2, promo_tags: ['BFCM*'], silent_skip: true, lang: 'en',
  };
  assert.deepEqual(cloneAttribs(src), { promo_code: 'BFCM-D3', promo_tags: ['BFCM*'], lang: 'en' });
  assert.deepEqual(src.promo_step, 2, 'input not mutated');
  assert.deepEqual(cloneAttribs({ promoStep: 3, promo_code: 'X' }), { promo_code: 'X' });
});

test('promo series: the Promo series group sits in the Campaign tab form flow, never in the positioned stack', () => {
  const view = readFileSync(new URL('./views/Campaign.vue', import.meta.url), 'utf8');
  const group = view.indexOf('data-cy="promo-series"');
  assert.ok(group > 0, 'the group exists');
  assert.ok(group > view.indexOf('<b-tabs'), 'inside the tabs (the Campaign tab), after the audience anchor');
  assert.ok(group < view.indexOf('</form>'), 'inside the Campaign form');
  const tag = view.slice(view.lastIndexOf('<', group), view.indexOf('>', group));
  assert.doesNotMatch(tag, /audienceBoxStyle/, 'not positioned at the measured top');
  // Still exactly the four switch rows in the stack.
  assert.equal((view.match(/class="audience-switch"/g) || []).length, 4);
});

// --- integrations CHARITY-AUDIENCE-SPEC I19 and D2 ---

test('charity audience: a clone carries charity_audience; the fold owns the key (I19)', () => {
  const src = {
    charity_audience: true, silent_skip: true, promo_step: 2, lang: 'fr',
  };
  assert.deepEqual(cloneAttribs(src), { charity_audience: true, lang: 'fr' }, 'carried, unlike silent_skip and the Step');
  assert.equal(src.charity_audience, true, 'input not mutated');
  assert.deepEqual(foldCharityAudience({ lang: 'en', charityAudience: true }, true), { lang: 'en', charity_audience: true });
  assert.deepEqual(foldCharityAudience({ lang: 'en', charity_audience: true }, false), { lang: 'en' });
  assert.deepEqual(foldCharityAudience(null, false), {});
  assert.equal(charityAudienceOf({ charityAudience: true }), true);
  assert.equal(charityAudienceOf({ charityAudience: 'true' }), false);
  assert.equal(charityAudienceOf({ attribs: { charity_audience: true } }), false, 'never read from attribs');
  assert.equal(charityAudienceOf(null), false);
});

test('charity audience: To send subtracts the non-members; the badge and the skip rows never count them (D2/D4)', () => {
  // 1000 in the audience, 900 not charity customers (stored toggle on); of the 100 members 6 are Smart
  // Sending skips (the server's shares already exclude non-members).
  const c = {
    id: 9, status: 'draft', evergreen: false, audience: 1000, audienceSkipped: 6, audienceCharitySkipped: 900, charityAudience: true,
  };
  assert.deepEqual(toSendOf(c), { count: 94, skipped: 6, total: 1000 }, 'the Campaigns list');
  assert.deepEqual(charityMembersOf(c), { members: 100, total: 1000 });
  const box = audienceBox(c);
  assert.equal(box.count, 94);
  assert.equal(box.skipped, 6, 'no share of the red badge');
  const rowArgs = { smartOn: true, silent: { on: false, count: null }, purchasedApplies: false };
  assert.deepEqual(skipRowsOf(c, rowArgs), { smart: 6, silent: null, purchased: null });
  // Off on the form over a stored on: nobody is a non-member.
  assert.equal(toSendOf(c, true, null, null, { on: false, count: null }).count, 994);
  assert.deepEqual(charitySkippedOf(c, { on: false, count: null }), 0);
  // On over a stored off: the live preview's non-members.
  const off = { ...c, charityAudience: false, audienceCharitySkipped: 0 };
  assert.equal(toSendOf(off).count, 994);
  assert.equal(toSendOf(off, true, null, null, { on: true, count: 950 }).count, 44);
  assert.deepEqual(charityMembersOf(off, { on: true, count: 950 }), { members: 50, total: 1000 });
  // Fail closed shows as To send 0 (everybody a non-member), never negative.
  assert.equal(toSendOf({ ...c, audienceCharitySkipped: 1000 }).count, 0);
  assert.equal(toSendOf({ ...c, audienceCharitySkipped: 5000 }).count, 0);
  // A server that predates the field: nothing subtracted.
  assert.deepEqual(toSendOf({ audience: 10, audienceSkipped: 3 }), { count: 7, skipped: 3, total: 10 });
});

test('charity audience: the row is labelled, folded on save and previewed from charity-audience', () => {
  const en = JSON.parse(readFileSync(new URL('../../i18n/en.json', import.meta.url), 'utf8'));
  assert.equal(en['campaigns.charityAudience'], 'Charity customers only');
  assert.match(en['campaigns.charityAudienceCount'], /\{n\} of \{total\}/);
  const view = readFileSync(new URL('./views/Campaign.vue', import.meta.url), 'utf8');
  const at = view.indexOf('data-cy="btn-charity-audience"');
  const row = view.slice(at, view.indexOf('</div>', at));
  assert.match(row, /v-model="form\.charityAudience"/);
  assert.match(row, /:disabled="!silentSkipEditable"/, 'the Unengaged 60d lock (draft or paused)');
  assert.match(row, /data-cy="count-charity"/);
  assert.match(view, /attribs = foldCharityAudience\(attribs, charityOn\)/);
  assert.match(view, /getCampaignCharityAudience\(id\)/);
  const api = readFileSync(new URL('./api/index.js', import.meta.url), 'utf8');
  assert.match(api, /\/api\/campaigns\/\$\{id\}\/charity-audience/);
});
