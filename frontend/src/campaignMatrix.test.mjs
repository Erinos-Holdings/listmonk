// Fork (campaign matrix, integrations CAMPAIGN-MATRIX-SPEC I6) -- the pure half of the Campaign
// Matrix: the %/$ and # cells, the totals row's covered denominators, '—' sorting last, the Date /
// journey sort, the launch filter, the GP send-day colour and the session state.
// Fork (matrix polish, integrations MATRIX-POLISH-SPEC I8) -- the shop-link cells (%/# and totals,
// '—' for a campaign with no shop link), the header texts (one Views column, the Shop Link
// Attribution group, Tracked / Matched), the Brand column hidden under a single-brand selection, the
// 25-character name with the full title. Run: node --test src/campaignMatrix.test.mjs
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  analyticsSkippedCell, analyticsSkippedRows, REASON_FIELDS, PROMO_FIELDS, promoCell,
  COUNT_FIELDS, DEFAULT_STATE, GAP_FAILED, GAP_PENDING, MISSING, NAME_MAX, PENDING_MARK, SHOP_FIELDS, SORT_FIELDS,
  STATUS_ORDER, STORAGE_KEY, cellText, clickSort, conversionValue, dateCell, displayValue, filterByLaunch, filterByName,
  fullGroupLabel, gapClass, gapRequestIds, gapTip, gpClass, gpLevel, gpTip, groupHeaders, leftColumns, leftGroupHeaders, loadState,
  mergeGapCounts,
  midColumns, nameCell, normalizeState, saveState, shapeRow, shapeRows, showBrandColumn,
  sortRows, statusCell, statusRank, tableRows, totalsRow,
  brandCell, langCell, mountainDay, showLangColumn, sortForView, filterByTag,
  UNSUB_COUNTED_FROM, UNSUB_FIELDS, UNSUB_GROUP, UNSUB_ROUTE_FIELDS,
} from './campaignMatrix.mjs'; // eslint-disable-line import/extensions
import { groupedTableRows } from './campaignGroups.mjs'; // eslint-disable-line import/extensions
import { scopedCell } from './conversionCells.mjs'; // eslint-disable-line import/extensions

const api = [
  {
    id: 1,
    name: 'Spring',
    evergreen: false,
    send_day: '2026-10-20',
    started_at: '2026-10-20T16:00:00Z',
    brand: 'ruze',
    sent: 1000,
    views: 300,
    clicks: 50,
    shop_founder: 5,
    shop_self: 3,
    shop_creator: 2,
    shop_corp: 0,
    hard_bounces: 10,
    soft_bounces: 4,
    complaints: 1,
    tracked: { orders: 3, sales_usd: 120.5 },
    matched: null,
    gp_rate: 0.0025,
    gp_thresholds: { warn: 0.001, issues: 0.003 },
  },
  {
    id: 2,
    name: 'Autumn',
    evergreen: false,
    send_day: '2026-09-15',
    started_at: '2026-09-15T16:00:00Z',
    brand: 'thirstygirl',
    sent: 500,
    views: 100,
    clicks: 10,
    // No shop link in the body: the four kinds are null.
    shop_founder: null,
    shop_self: null,
    shop_creator: null,
    shop_corp: null,
    hard_bounces: 0,
    soft_bounces: 0,
    complaints: 0,
    tracked: null,
    matched: { orders: 1, sales_usd: 40 },
    gp_rate: null,
    gp_thresholds: null,
  },
  {
    id: 3,
    name: 'Welcome',
    evergreen: true,
    last_sent: '2026-10-26',
    started_at: '2026-08-01T16:00:00Z',
    brand: 'ruze',
    sent: 200,
    views: 80,
    clicks: 20,
    shop_founder: 2,
    shop_self: 0,
    shop_creator: 0,
    shop_corp: 4,
    hard_bounces: 2,
    soft_bounces: 0,
    complaints: 0,
    tracked: { orders: 1, sales_usd: 10 },
    matched: { orders: 2, sales_usd: 30 },
    gp_rate: null,
    gp_thresholds: null,
  },
  {
    id: 4,
    name: 'Two brands',
    evergreen: false,
    send_day: '2026-10-01',
    started_at: '2026-10-01T16:00:00Z',
    brand: null,
    sent: 0,
    views: 0,
    clicks: 0,
    shop_founder: 0,
    shop_self: 0,
    shop_creator: 0,
    shop_corp: 0,
    hard_bounces: 0,
    soft_bounces: 0,
    complaints: 0,
    tracked: null,
    matched: null,
    gp_rate: null,
    gp_thresholds: null,
  },
];

test('MATRIX-POLISH I8: shop-link cells -- count / Sent in %/$, counts in #, — with no shop link', () => {
  assert.deepEqual(SHOP_FIELDS, ['shop_founder', 'shop_self', 'shop_creator', 'shop_corp']);
  const r = shapeRow(api[0]);
  assert.equal(cellText(r, 'shop_founder', 'pct'), '0.50%');
  assert.equal(cellText(r, 'shop_self', 'pct'), '0.30%');
  assert.equal(cellText(r, 'shop_corp', 'pct'), '0.00%', 'an unclicked kind is a real zero');
  assert.equal(cellText(r, 'shop_creator', 'num', String), '2');
  const none = shapeRow(api[1]);
  SHOP_FIELDS.forEach((k) => {
    assert.equal(none[k], null);
    assert.equal(cellText(none, k, 'pct'), MISSING, `${k} %`);
    assert.equal(cellText(none, k, 'num'), MISSING, `${k} #`);
  });
  // A row with a shop link but no clicks shows 0, not —.
  assert.equal(cellText(shapeRow(api[3]), 'shop_founder', 'num', String), '0');
});

test('MATRIX-POLISH I8: shop-link totals -- over the rows with a shop link, with those rows\' Sent', () => {
  const t = totalsRow(shapeRows(api), 'Total');
  // shop_founder: rows 1, 3, 4 carry a value (row 2 has no shop link) -> (5 + 2 + 0) / (1000 + 200 + 0).
  assert.equal(t.shop_founder, 7);
  assert.equal(displayValue(t, 'shop_founder', 'pct'), 7 / 1200);
  assert.equal(cellText(t, 'shop_corp', 'num', String), '4');
  // No row with a shop link -> the totals cell is —.
  const noShop = shapeRows([api[1], { ...api[1], id: 9 }]);
  assert.equal(cellText(totalsRow(noShop), 'shop_self', 'pct'), MISSING);
});

test('MATRIX-POLISH I8: header texts -- one Views column, Shop Link Attribution after Conversions, Tracked / Matched', () => {
  // MATRIX-VIEWS D2: the shop-link group is the Attribution view's; the rest is Health's.
  const cols = midColumns(false, 'attribution').concat(midColumns(false, 'health').slice(4));
  assert.deepEqual(cols.map((c) => c.field), [
    'views', 'clicks', 'tracked', 'matched',
    'shop_founder', 'shop_self', 'shop_creator', 'shop_corp', 'unsub_total', 'hard_bounces', 'soft_bounces', 'complaints',
    'gmail_open', 'yahoo_open', 'gmail_gap',
  ]);
  assert.deepEqual(cols.map((c) => c.label), [
    'analytics.matrix.views', 'dashboard.matrix.clicks',
    'analytics.conversions.tracked', 'analytics.conversions.matched',
    'analytics.matrix.founder', 'analytics.matrix.self', 'analytics.matrix.creator', 'analytics.matrix.corp',
    'analytics.matrix.unsubTotal', 'analytics.matrix.hard', 'analytics.matrix.soft', 'analytics.matrix.fbl',
    'analytics.matrix.gmail', 'analytics.matrix.yahoo', 'analytics.matrix.gap',
  ]);
  cols.filter((c) => c.field.startsWith('shop_')).forEach((c) => assert.equal(c.group, 'bm-shop'));
  // GMAIL-GAP-SPEC D3: GP S% closes the Complaints group; the GMAIL GAP group is right-most.
  assert.deepEqual(midColumns(true).slice(-4).map((c) => c.field), ['gp_rate', 'gmail_open', 'yahoo_open', 'gmail_gap']);
  // No tier columns, nowhere.
  ['client', 'proxy', 'machine'].forEach((f) => {
    assert.ok(!COUNT_FIELDS.includes(f), f);
    ['health', 'attribution'].forEach((v) => assert.ok(!midColumns(true, v).some((c) => c.field === f), f));
  });
  // The group row: nothing over Views/Clicks, then the view's groups; spans match the leaves.
  assert.deepEqual(groupHeaders(false, 'health').map((x) => x.label), [
    '', 'analytics.conversions.title', 'analytics.matrix.unsubShort', 'analytics.matrix.bounces', 'analytics.matrix.complaints',
    'analytics.matrix.gmailGap',
  ]);
  // Polish 2026-12-01: expanded, the group reads UNSUBSCRIBED; collapsed, UNSUB.
  assert.equal(groupHeaders(false, 'health', true)[2].label, 'analytics.matrix.unsubscribed');
  const g = groupHeaders(false, 'attribution');
  assert.deepEqual(g.map((x) => x.label), ['', 'analytics.conversions.title', 'analytics.matrix.shopLinks']);
  assert.ok(g[2].cls.includes('bm-shop'));
  // The key texts themselves.
  const en = JSON.parse(readFileSync(new URL('../../i18n/en.json', import.meta.url), 'utf8'));
  assert.equal(en['analytics.conversions.tracked'], 'Tracked');
  assert.equal(en['analytics.conversions.matched'], 'Matched');
  assert.equal(en['analytics.matrix.views'], 'Views');
  assert.equal(en['analytics.matrix.shopLinks'].toUpperCase(), 'SHOP LINK ATTRIBUTION');
  assert.deepEqual(['founder', 'self', 'creator', 'corp'].map((k) => en[`analytics.matrix.${k}`]), ['Founder', 'Self', 'Creator', 'Corp']);
  cols.concat(midColumns(true)).forEach((c) => assert.ok(en[c.label], c.label));
  groupHeaders(true, 'health').concat(groupHeaders(true, 'attribution'))
    .filter((x) => x.label).forEach((x) => assert.ok(en[x.label], x.label));
});

test('MATRIX-POLISH I8: the Brand column is hidden only under a single-brand selection', () => {
  assert.equal(showBrandColumn({ kind: 'all' }), true);
  assert.equal(showBrandColumn({ kind: 'none' }), true);
  assert.equal(showBrandColumn(null), true);
  assert.equal(showBrandColumn({ kind: 'brand', slug: 'ruze' }), false);
  // Fork (integrations BRAND-GROUPS-SPEC I7) -- a group is several brands: the column shows.
  assert.equal(showBrandColumn({ kind: 'group', group: 'established', slugs: ['joybelle', 'shala'] }), true);
});

test('MATRIX-POLISH I8 (widened 2026-11-06): the name shows 60 characters then …, the stored name in the title', () => {
  assert.equal(NAME_MAX, 60);
  const exact = 'A'.repeat(60);
  assert.deepEqual(nameCell(exact), { text: exact, title: exact });
  const long = `Thirsty Girl journey — Re-engagement series — Day 365: ${'x'.repeat(20)}`;
  assert.deepEqual(nameCell(long), { text: `${long.slice(0, 60)}…`, title: long });
  assert.deepEqual(nameCell('Spring'), { text: 'Spring', title: 'Spring' });
  assert.deepEqual(nameCell(undefined), { text: '', title: '' });
  // Characters, not UTF-16 units: an emoji is never split.
  const emoji = `${'x'.repeat(59)}🎉🎉`;
  assert.equal(nameCell(emoji).text, `${'x'.repeat(59)}🎉…`);
  // NAMING-STANDARD-SPEC D14 (R2): stripBrand is retired — a standard name carries no brand (the
  // chip does), so the shown text is the stored name whatever the selection.
  assert.deepEqual(nameCell('Why We Call It RUZE'), { text: 'Why We Call It RUZE', title: 'Why We Call It RUZE' });
});

test('2026-11-06: filterByName is a case-insensitive substring of the stored name; blank keeps all', () => {
  const rows = [{ name: 'Younique Active - Nov 5th' }, { name: 'Shala CNL Oct 28th' }];
  assert.deepEqual(filterByName(rows, ''), rows);
  assert.deepEqual(filterByName(rows, '  '), rows);
  assert.deepEqual(filterByName(rows, 'nov 5'), [rows[0]]);
  assert.deepEqual(filterByName(rows, 'CNL'), [rows[1]]);
  assert.deepEqual(filterByName(rows, 'zzz'), []);
  assert.deepEqual(filterByName(rows, undefined), rows);
});

// Fork (naming standard) -- integrations NAMING-STANDARD-SPEC I13 (the Matrix filter): the filter also
// matches the row's brand by slug and by display name (shapeRow's label); names carry no brand now.
test('I13: filterByName matches the brand slug and display name', () => {
  const row = (id, name, brand) => ({
    id, name, brand, lang: 'en',
  });
  const labels = { thirstygirl: 'Thirsty Girl', ruze: 'Ruze Pouches' };
  const rows = shapeRows([row(1, 'Welcome', 'thirstygirl'), row(2, 'Welcome', 'ruze'), row(3, 'Thirsty days', null)], {
    brandLabel: (s) => labels[s] || s,
  });
  assert.deepEqual(filterByName(rows, 'thirstygirl').map((r) => r.id), [1]);
  assert.deepEqual(filterByName(rows, 'Thirsty Girl').map((r) => r.id), [1]);
  assert.deepEqual(filterByName(rows, 'thirsty').map((r) => r.id), [1, 3]);
  assert.deepEqual(filterByName(rows, 'POUCHES').map((r) => r.id), [2]);
  assert.deepEqual(filterByName(rows, 'welcome').map((r) => r.id), [1, 2]);
  // NAMING-STANDARD-SPEC D1/D10 -- the row carries lang and former_name for the title cell.
  const r = shapeRows([{ ...row(4, 'Welcome', 'ruze'), lang: 'fr', former_name: 'Ruze_Welcome_FR' }])[0];
  assert.equal(r.lang, 'fr');
  assert.equal(r.former_name, 'Ruze_Welcome_FR');
  assert.equal(shapeRows([{ id: 5, name: 'x' }])[0].former_name, null);
});

test('I6: %/$ cells are count / Sent (conversions in $); # cells are counts (conversions in orders)', () => {
  const r = shapeRow(api[0]);
  assert.equal(cellText(r, 'views', 'pct'), '30.00%');
  assert.equal(cellText(r, 'clicks', 'pct'), '5.00%');
  assert.equal(cellText(r, 'hard_bounces', 'pct'), '1.00%');
  assert.equal(cellText(r, 'views', 'num', String), '300');
  assert.equal(cellText(r, 'sent', 'pct', String), '1000');
  assert.equal(cellText(r, 'tracked', 'pct', String, (n) => `$${n}`), '$120.5');
  assert.equal(cellText(r, 'tracked', 'num', String), '3');
  assert.equal(cellText(r, 'matched', 'pct'), MISSING);
  // GP is a rate in both modes.
  assert.equal(cellText(r, 'gp_rate', 'pct'), '0.25%');
  assert.equal(cellText(r, 'gp_rate', 'num'), '0.25%');
  // A zero Sent has no rate.
  assert.equal(cellText(shapeRow(api[3]), 'views', 'pct'), MISSING);
  // D9: the conversion cell reuses conversionCells.mjs::scopedCell over the server-shaped value.
  const meta = { as_of: '2026-10-28' };
  assert.deepEqual(scopedCell(conversionValue(r, 'tracked'), meta, String), { orders: '3', sales: '$121' });
  assert.deepEqual(scopedCell(conversionValue(r, 'matched'), meta, String), { orders: MISSING, sales: '' });
});

test('I6: the totals row -- per column over the rows carrying a value, with those rows\' Sent', () => {
  const rows = shapeRows(api);
  const t = totalsRow(rows, 'Total');
  assert.equal(t.totals, true);
  assert.equal(t.sent, 1700);
  assert.equal(t.views, 480);
  assert.equal(cellText(t, 'views', 'pct'), '28.24%'); // 480 / 1700
  // Conversions sum the covered rows only; GP and date are blank.
  assert.deepEqual(t.tracked, { orders: 4, sales: 130.5 });
  assert.deepEqual(t.matched, { orders: 3, sales: 70 });
  assert.equal(t.gp_rate, null);
  assert.equal(gpClass(t), '');
  assert.deepEqual(dateCell(t), { text: '', tip: null });
  // One row: no totals row (the Brand Matrix's rule).
  assert.equal(totalsRow(shapeRows([api[0]])), null);
  // tableRows pins it last.
  const tr = tableRows(rows, DEFAULT_STATE.sort, 'pct');
  assert.equal(tr[tr.length - 1].totals, true);
});

// Polish 2026-11-14: the Started column -- every campaign's start day (Mountain), journeys included,
// sorted by the start instant with journeys and broadcasts together; never started = last both ways.
test('Started sort and cell', () => {
  const rows = shapeRows([...api, {
    ...api[2], id: 5, name: 'Never started journey', started_at: null,
  }]);
  const ids = (s) => sortRows(rows, s, 'pct').map((r) => r.id);
  assert.deepEqual(ids({ field: 'date', order: 'desc' }), [1, 4, 2, 3, 5]);
  assert.deepEqual(ids({ field: 'date', order: 'asc' }), [3, 2, 4, 1, 5]);
  assert.deepEqual(dateCell(rows.find((r) => r.id === 3)), {
    text: '2026-08-01', tip: { key: 'analytics.matrix.journeyLastSent', params: { date: '2026-10-26' } },
  });
  assert.equal(dateCell(rows.find((r) => r.id === 5)).text, MISSING);
  assert.deepEqual(dateCell(rows[0]), { text: '2026-10-20', tip: null });
  // The Mountain day, not the UTC one: 03:00Z is the previous evening in Denver.
  assert.equal(mountainDay('2026-11-14T03:00:00Z'), '2026-11-13');
  assert.equal(mountainDay(null), null);
  assert.equal(mountainDay('bogus'), null);
});

test('I6: a missing value sorts last in BOTH orders', () => {
  const rows = shapeRows(api);
  const ids = (field, order, mode = 'pct') => sortRows(rows, { field, order }, mode).map((r) => r.id);
  // shop_founder: row 2 has no shop link (null) -> last both ways; row 4 has Sent 0 -> null in pct.
  // Rates: row 1 5/1000, row 3 2/200.
  assert.deepEqual(ids('shop_founder', 'desc'), [3, 1, 2, 4]);
  assert.deepEqual(ids('shop_founder', 'asc'), [1, 3, 2, 4]);
  // gp_rate: only row 1 has one.
  assert.equal(ids('gp_rate', 'asc')[0], 1);
  assert.equal(ids('gp_rate', 'desc')[0], 1);
  // matched in # mode: rows 1 and 4 are uncovered -> last.
  assert.deepEqual(ids('matched', 'asc', 'num'), [2, 3, 1, 4]);
  assert.deepEqual(ids('matched', 'desc', 'num'), [3, 2, 1, 4]);
  // Brand: the two-brand row has none -> last both ways.
  assert.equal(ids('brand', 'asc')[3], 4);
  assert.equal(ids('brand', 'desc')[3], 4);
});

test('I6: clickSort -- a new column takes its default direction, a repeat toggles', () => {
  assert.deepEqual(clickSort(DEFAULT_STATE.sort, 'name'), { field: 'name', order: 'asc' });
  assert.deepEqual(clickSort(DEFAULT_STATE.sort, 'views'), { field: 'views', order: 'desc' });
  assert.deepEqual(clickSort({ field: 'views', order: 'desc' }, 'views'), { field: 'views', order: 'asc' });
  assert.deepEqual(clickSort(DEFAULT_STATE.sort, 'bogus'), DEFAULT_STATE.sort);
  COUNT_FIELDS.forEach((f) => assert.equal(clickSort(DEFAULT_STATE.sort, f).order, 'desc'));
});

test('D6: the launch filter narrows by the campaign brand; an unbranded row survives only All', () => {
  const rows = shapeRows(api);
  // LAUNCH-STAGE-SPEC I10: the store document's stage decides.
  const docs = [{ brand: 'thirstygirl', status: 'unknown', stage: 'presend' }];
  assert.deepEqual(filterByLaunch(rows, 'all', docs).map((r) => r.id), [1, 2, 3, 4]);
  assert.deepEqual(filterByLaunch(rows, 'launched', docs).map((r) => r.id), [1, 3]);
  assert.deepEqual(filterByLaunch(rows, 'presend', docs).map((r) => r.id), [2]);
  assert.deepEqual(filterByLaunch(rows, 'waitlist', docs).map((r) => r.id), []);
  assert.deepEqual(filterByLaunch(rows, 'unlaunched', docs).map((r) => r.id), [1, 2, 3, 4]);
  assert.deepEqual(shapeRows(api, { launch: 'launched', docs }).map((r) => r.id), [1, 3]);
});

test('D7: the GP colour compares the send-day rate against the STORED thresholds', () => {
  const t = { warn: 0.001, issues: 0.003 };
  assert.equal(gpLevel(0.003, t), 'issues');
  assert.equal(gpLevel(0.0025, t), 'warn');
  assert.equal(gpLevel(0.001, t), 'warn');
  assert.equal(gpLevel(0.0009, t), '');
  assert.equal(gpLevel(0.5, null), '');
  assert.equal(gpLevel(null, t), '');
  assert.equal(gpClass(shapeRow(api[0])), 'has-text-warning-dark');
  assert.equal(gpClass(shapeRow({ ...api[0], gp_rate: 0.004 })), 'has-text-danger');
  // Hovers: journey, no brand, no point (names brand and day).
  assert.equal(gpTip(shapeRow(api[2])).key, 'analytics.matrix.gpJourney');
  assert.equal(gpTip(shapeRow(api[3])).key, 'analytics.matrix.gpNoBrand');
  assert.deepEqual(gpTip(shapeRow(api[1], () => 'Thirsty Girl')), {
    key: 'analytics.matrix.gpNone', params: { brand: 'Thirsty Girl', date: '2026-09-15' },
  });
});

test('state: the session state round-trips and anything unreadable is the default', () => {
  const mem = new Map();
  const store = { getItem: (k) => (mem.has(k) ? mem.get(k) : null), setItem: (k, v) => mem.set(k, v) };
  // Kind Broadcasts by default (the user, 2026-12-02; was All).
  assert.deepEqual(loadState(store), {
    sort: { field: 'date', order: 'desc' }, mode: 'pct', kind: 'broadcasts', view: 'health',
  });
  assert.equal(saveState(store, {
    sort: { field: 'views', order: 'asc' }, mode: 'num', kind: 'automations', view: 'attribution',
  }), true);
  assert.deepEqual(JSON.parse(mem.get(STORAGE_KEY)), {
    sort: { field: 'views', order: 'asc' }, mode: 'num', kind: 'automations', view: 'attribution',
  });
  assert.deepEqual(loadState(store).kind, 'automations');
  mem.set(STORAGE_KEY, '{bad');
  assert.deepEqual(loadState(store), loadState(null));
  const throwing = { getItem: () => { throw new Error('x'); }, setItem: () => { throw new Error('x'); } };
  assert.deepEqual(loadState(throwing).mode, 'pct');
  assert.equal(saveState(throwing, {}), false);
});

// HOURLY-HEALTH-SPEC I2 -- the Status column.
test('HOURLY-HEALTH I2: Status sorts running, paused, scheduled, draft, finished, cancelled, unknown last', () => {
  assert.deepEqual([...STATUS_ORDER], ['running', 'paused', 'scheduled', 'draft', 'finished', 'cancelled']);
  assert.equal(statusRank('running'), 0);
  assert.equal(statusRank('cancelled'), 5);
  assert.equal(statusRank('weird'), 6);
  const statuses = ['finished', 'weird', 'draft', 'running', 'cancelled', 'scheduled', 'paused', ''];
  const rows = statuses.map((s, i) => shapeRow({
    ...api[0], id: i + 1, name: `C${i}`, status: s,
  }));
  const asc = sortRows(rows, { field: 'status', order: 'asc' }).map((r) => r.status);
  assert.deepEqual(asc.slice(0, 6), ['running', 'paused', 'scheduled', 'draft', 'finished', 'cancelled']);
  assert.deepEqual([...asc.slice(6)].sort(), ['', 'weird']);
  const desc = sortRows(rows, { field: 'status', order: 'desc' }).map((r) => r.status);
  assert.deepEqual(desc.slice(0, 6), ['cancelled', 'finished', 'draft', 'scheduled', 'paused', 'running']);
  assert.deepEqual([...desc.slice(6)].sort(), ['', 'weird']);
  // First click is ascending (still moving first).
  assert.deepEqual(clickSort({ field: 'date', order: 'desc' }, 'status'), { field: 'status', order: 'asc' });
});

test('HOURLY-HEALTH I2: the Status column (first since polish 2026-11-14); the header and cell texts; the totals cell empty', () => {
  // Integrations SMART-SENDING-SPEC D5: Skipped follows Sent (the full order: leftColumns order below).
  assert.equal(leftColumns(true).map((c) => c.field)[0], 'status');
  assert.deepEqual(leftColumns(true).map((c) => c.field).slice(-2), ['sent', 'skipped']);
  const en = JSON.parse(readFileSync(new URL('../../i18n/en.json', import.meta.url), 'utf8'));
  assert.equal(en['analytics.matrix.status'], 'Status');
  leftColumns(true).forEach((c) => assert.ok(en[c.label], c.label));
  const row = shapeRow({ ...api[0], status: 'running' });
  assert.equal(row.status, 'running');
  assert.deepEqual(statusCell(row), { status: 'running', label: 'campaigns.status.running' });
  STATUS_ORDER.forEach((s) => assert.ok(en[`campaigns.status.${s}`], s));
  assert.equal(statusCell(totalsRow([row, row])), null);
  assert.equal(statusCell(shapeRow({ ...api[0] })), null);
});

test('HOURLY-HEALTH I2: status round-trips normalizeState', () => {
  const s = {
    sort: { field: 'status', order: 'asc' }, mode: 'num', kind: 'broadcasts', view: 'health',
  };
  assert.deepEqual(normalizeState(s), s);
  assert.deepEqual(normalizeState(JSON.parse(JSON.stringify(normalizeState(s)))), s);
});

// --- integrations GMAIL-GAP-SPEC I2 / I3 (fixture threshold values, never the live ones) ---

const GAP_T = { warn: 0.8, red: 0.4, minControl: 150 };
const gapApi = (id, name, counts, extra = {}) => ({
  ...api[0], id, name, gmail_proxy: counts[1], gmail: counts[0], yahoo: counts[2], yahoo_proxy: counts[3], ...extra,
});
const gapRows = (thresholds = GAP_T) => shapeRows([
  gapApi(11, 'Normal', [1000, 100, 400, 40]), // gap 1.00
  gapApi(12, 'Bulked', [2000, 4, 500, 100]), // 0.002 / 0.2 -> 0.01
  gapApi(13, 'Small Yahoo', [1000, 50, 149, 20]), // under the floor
  gapApi(14, 'No Yahoo opens', [1000, 50, 400, 0]),
  gapApi(15, 'Journey', [null, null, null, null], { evergreen: true, last_sent: '2026-10-26' }),
], { gapThresholds: thresholds });

test('GMAIL-GAP I2: Gmail / Yahoo are rates in %/$ and opener counts in #; Gap is the ratio in both', () => {
  const [normal, bulked] = gapRows();
  assert.equal(cellText(normal, 'gmail_open', 'pct'), '10.00%');
  assert.equal(cellText(normal, 'yahoo_open', 'pct'), '10.00%');
  assert.equal(cellText(normal, 'gmail_open', 'num', String), '100');
  assert.equal(cellText(normal, 'yahoo_open', 'num', String), '40');
  assert.equal(cellText(normal, 'gmail_gap', 'pct'), '1.00');
  assert.equal(cellText(normal, 'gmail_gap', 'num'), '1.00');
  assert.equal(cellText(bulked, 'gmail_gap', 'pct'), '0.01');
  assert.equal(displayValue(bulked, 'gmail_gap', 'num'), 0.002 / 0.2);
});

test('GMAIL-GAP I2: — exactly for a Yahoo base under the floor, no Yahoo opens, a 0 denominator, a journey', () => {
  const rows = gapRows();
  const small = rows.find((r) => r.id === 13);
  const noOpens = rows.find((r) => r.id === 14);
  const journey = rows.find((r) => r.id === 15);
  assert.equal(cellText(small, 'gmail_gap', 'pct'), MISSING);
  assert.equal(cellText(small, 'yahoo_open', 'pct'), '13.42%', 'the Yahoo rate itself is still shown');
  assert.equal(gapTip(small, 'gmail_gap').key, 'analytics.matrix.gapFloor');
  assert.equal(gapTip(small, 'gmail_gap', (n) => `#${n}`).params.floor, '#150');
  assert.equal(cellText(noOpens, 'gmail_gap', 'pct'), MISSING);
  assert.equal(gapTip(noOpens, 'gmail_gap').key, 'analytics.matrix.gapNoYahooOpens');
  ['gmail_open', 'yahoo_open', 'gmail_gap'].forEach((f) => {
    ['pct', 'num'].forEach((m) => assert.equal(cellText(journey, f, m), MISSING, `${f} ${m}`));
    assert.equal(gapTip(journey, f).key, 'analytics.matrix.gapJourney');
  });
  const zeroGmail = shapeRows([gapApi(16, 'No Gmail', [0, 0, 400, 40])], { gapThresholds: GAP_T })[0];
  assert.equal(cellText(zeroGmail, 'gmail_open', 'pct'), MISSING);
  assert.equal(cellText(zeroGmail, 'gmail_open', 'num', String), '0');
  assert.equal(cellText(zeroGmail, 'gmail_gap', 'pct'), MISSING);
  // The fraction hovers.
  const normal = rows[0];
  assert.deepEqual(gapTip(normal, 'gmail_open', String), { key: 'analytics.matrix.gmailTip', params: { n: '100', of: '1000' } });
  assert.deepEqual(gapTip(normal, 'yahoo_open', String), { key: 'analytics.matrix.yahooTip', params: { n: '40', of: '400' } });
  assert.equal(gapTip(normal, 'gmail_gap').key, 'analytics.matrix.gapHelp');
  // Without a stored line the floor is unknown: the small-Yahoo row's gap is shown, uncolored.
  const noLine = gapRows(null).find((r) => r.id === 13);
  assert.equal(cellText(noLine, 'gmail_gap', 'pct'), ((50 / 1000) / (20 / 149)).toFixed(2));
  assert.equal(gapClass(noLine), '');
});

test('GMAIL-GAP I2: the totals row pools the four counts over the broadcasts (journeys skipped)', () => {
  const t = totalsRow(gapRows(), 'Total');
  assert.deepEqual(t.gap, {
    gmail: 5000, gmail_proxy: 204, yahoo: 1449, yahoo_proxy: 160,
  });
  assert.equal(displayValue(t, 'gmail_open', 'pct'), 204 / 5000);
  assert.equal(cellText(t, 'yahoo_open', 'num', String), '160');
  assert.equal(cellText(t, 'gmail_gap', 'pct'), ((204 / 5000) / (160 / 1449)).toFixed(2));
  assert.equal(gapClass(t), 'has-text-danger', 'the pooled 0.37 is at or below the stored red');
  // Only journeys -> no counts -> —.
  const jt = totalsRow(gapRows().filter((r) => r.evergreen).concat(gapRows().filter((r) => r.evergreen)), 'Total');
  assert.equal(jt.gap, null);
  assert.equal(cellText(jt, 'gmail_gap', 'pct'), MISSING);
});

test('GMAIL-GAP I3: the Gap cell is colored from the stored line only, on the displayed value', () => {
  const rows = gapRows();
  assert.equal(gapClass(rows[0]), '', '1.00 is above warn');
  assert.equal(gapClass(rows[1]), 'has-text-danger', '0.01 at or below red');
  const amber = shapeRows([gapApi(17, 'Amber', [1000, 80, 400, 40])], { gapThresholds: GAP_T })[0];
  assert.equal(cellText(amber, 'gmail_gap', 'pct'), '0.80');
  assert.equal(gapClass(amber), 'has-text-warning-dark');
  assert.equal(gapClass(gapRows(null)[1]), '', 'no stored line -> no color');
  assert.equal(gapClass(rows.find((r) => r.evergreen)), '');
});

test('GMAIL-GAP I2: the gap columns sort with a missing value last in both orders', () => {
  const rows = gapRows();
  const ids = (s) => sortRows(rows, s, 'pct').map((r) => r.id);
  assert.deepEqual(ids({ field: 'gmail_gap', order: 'desc' }), [11, 12, 15, 14, 13]);
  assert.deepEqual(ids({ field: 'gmail_gap', order: 'asc' }), [12, 11, 15, 14, 13]);
  // # mode sorts by the opener counts (a tie falls back to the name); the journey is last.
  assert.deepEqual(sortRows(rows, { field: 'gmail_open', order: 'desc' }, 'num').map((r) => r.id), [11, 14, 13, 12, 15]);
  assert.deepEqual(sortRows(rows, { field: 'yahoo_open', order: 'asc' }, 'num').map((r) => r.id), [14, 13, 11, 12, 15]);
  assert.ok(SORT_FIELDS.includes('gmail_gap'));
  assert.deepEqual(clickSort(DEFAULT_STATE.sort, 'gmail_gap'), { field: 'gmail_gap', order: 'desc' });
  assert.deepEqual(normalizeState({ sort: { field: 'yahoo_open', order: 'asc' } }).sort, { field: 'yahoo_open', order: 'asc' });
  // The i18n keys the group reads exist.
  const en = JSON.parse(readFileSync(new URL('../../i18n/en.json', import.meta.url), 'utf8'));
  ['gmailGap', 'gmail', 'yahoo', 'gap', 'gmailHelp', 'yahooHelp', 'gapHelp', 'gmailTip', 'yahooTip', 'gapJourney',
    'gapFloor', 'gapNoYahoo', 'gapNoYahooOpens', 'gapNoGmail', 'gapLoading'].forEach((k) => assert.ok(en[`analytics.matrix.${k}`], k));
  assert.equal(en['analytics.matrix.gapLoading'], 'Loading the Gmail gap…');
});

// --- the Matrix's second request (gmail_gap) -- merge and the pending / failed cell states ---

const bareApi = () => [
  { ...api[0], id: 21, name: 'B1' },
  { ...api[0], id: 22, name: 'B2' },
  {
    ...api[2], id: 23, name: 'J', evergreen: true,
  },
];
const gapRow = (id, gmail, gp, yahoo, yp) => ({
  campaign_id: id, gmail, gmail_proxy: gp, yahoo, yahoo_proxy: yp,
});

test('mergeGapCounts: by id, unknown ids ignored, journeys untouched, thresholds returned', () => {
  const rows = bareApi();
  assert.deepEqual(gapRequestIds(rows), [21, 22], 'journeys are never asked for');
  const t = mergeGapCounts(rows, {
    rows: [gapRow(21, 1000, 100, 400, 40), gapRow(99, 5, 5, 5, 5), gapRow(23, 7, 7, 7, 7)],
    gap_thresholds: GAP_T,
  });
  assert.deepEqual(t, GAP_T);
  assert.deepEqual([rows[0].gmail, rows[0].gmail_proxy, rows[0].yahoo, rows[0].yahoo_proxy], [1000, 100, 400, 40]);
  assert.equal(rows[1].gmail, undefined, 'a row the response did not carry stays without counts');
  assert.equal(rows[2].gmail, undefined, 'a journey is never written');
  assert.equal(rows.length, 3);
  assert.equal(mergeGapCounts(bareApi(), { rows: [] }), null, 'no stored line -> null');
  assert.equal(mergeGapCounts(bareApi(), null), null);
  // After the merge the cells, totals and coloring compute from the counts.
  const shaped = shapeRows(rows, { gapThresholds: t });
  assert.equal(cellText(shaped[0], 'gmail_gap', 'pct'), '1.00');
  assert.equal(cellText(totalsRow(shaped), 'gmail_gap', 'pct'), '1.00');
  assert.equal(gapClass(shaped[0]), '');
});

test('the pending state: broadcast gap cells read …, hover the loading text, sort as missing', () => {
  const rows = shapeRows(bareApi(), { gapState: GAP_PENDING });
  const [b1, , j] = rows;
  ['gmail_open', 'yahoo_open', 'gmail_gap'].forEach((f) => {
    ['pct', 'num'].forEach((m) => assert.equal(cellText(b1, f, m), PENDING_MARK, `${f} ${m}`));
    assert.deepEqual(gapTip(b1, f), { key: 'analytics.matrix.gapLoading', params: {} });
    // A journey never waits.
    assert.equal(cellText(j, f, 'pct'), MISSING);
    assert.equal(gapTip(j, f).key, 'analytics.matrix.gapJourney');
  });
  const t = totalsRow(rows);
  assert.equal(cellText(t, 'gmail_gap', 'pct'), PENDING_MARK);
  assert.equal(gapTip(t, 'gmail_gap').key, 'analytics.matrix.gapLoading');
  assert.equal(displayValue(b1, 'gmail_gap', 'pct'), null, 'sorts as missing');
  assert.equal(gapClass(b1), '');
  // Pending rows sort by the tie rule (name), missing last in both orders.
  assert.deepEqual(sortRows(rows, { field: 'gmail_gap', order: 'desc' }, 'pct').map((r) => r.id), [21, 22, 23]);
});

test('the failed state: broadcast gap cells read — with the unavailable wording, never the journey one', () => {
  const rows = shapeRows(bareApi(), { gapState: GAP_FAILED });
  const [b1, , j] = rows;
  ['gmail_open', 'yahoo_open', 'gmail_gap'].forEach((f) => {
    assert.equal(cellText(b1, f, 'pct'), MISSING);
    assert.deepEqual(gapTip(b1, f), { key: 'analytics.gmailGapUnavailable', params: {} });
    assert.equal(gapTip(j, f).key, 'analytics.matrix.gapJourney');
  });
  assert.equal(gapTip(totalsRow(rows), 'gmail_gap').key, 'analytics.gmailGapUnavailable');
  assert.equal(gapClass(b1), '');
  // An unknown state is ready.
  assert.equal(shapeRows(bareApi(), { gapState: 'x' })[0].gapState, 'ready');
});

// --- integrations SMART-SENDING-SPEC I8 ---

test('SMART-SENDING I8: Skipped shows the count, "off" for a bypass, — for a journey; sortable, totals summed', () => {
  const rows = shapeRows([
    {
      ...api[0], id: 31, name: 'Ruled', skipped: 12, smart_off: false,
    },
    {
      ...api[0], id: 32, name: 'Launch', skipped: 0, smart_off: true,
    },
    {
      ...api[0], id: 33, name: 'Welcome', evergreen: true, skipped: null, smart_off: false, last_sent: '2026-10-26',
    },
    {
      ...api[0], id: 34, name: 'Quiet', skipped: 0, smart_off: false,
    },
  ]);
  const [ruled, launch, journey, quiet] = rows;
  const fmt = (n) => String(n);
  assert.equal(cellText(ruled, 'skipped', 'pct', fmt), '12', 'a count in %/$ mode, never a rate');
  assert.equal(cellText(ruled, 'skipped', 'num', fmt), '12');
  // The off text is the i18n key analytics.matrix.off, resolved by the page's $t (a stub here).
  assert.equal(cellText(launch, 'skipped', 'pct', fmt), 'analytics.matrix.off');
  assert.equal(cellText(launch, 'skipped', 'pct', fmt, undefined, (k) => (k === 'analytics.matrix.off' ? 'off' : k)), 'off');
  assert.equal(cellText(journey, 'skipped', 'pct', fmt), MISSING);
  assert.equal(cellText(quiet, 'skipped', 'num', fmt), '0');
  // A journey's smart_off is never set, even if the server sent one.
  assert.equal(shapeRow({ ...api[0], evergreen: true, smart_off: true }).smartOff, false);
  assert.ok(SORT_FIELDS.includes('skipped'));
  assert.deepEqual(sortRows(rows, { field: 'skipped', order: 'desc' }).map((r) => r.id), [31, 32, 34, 33]);
  assert.deepEqual(sortRows(rows, { field: 'skipped', order: 'asc' }).map((r) => r.id), [32, 34, 31, 33]);
  const t = totalsRow(rows);
  assert.equal(cellText(t, 'skipped', 'pct', fmt), '12');
  const en = JSON.parse(readFileSync(new URL('../../i18n/en.json', import.meta.url), 'utf8'));
  ['analytics.matrix.skipped', 'analytics.matrix.skippedHelp'].forEach((k) => assert.ok(en[k], k));
});

// --- integrations HOLD-SCOPE-SPEC D6 / I12 ---

test('HOLD-SCOPE I12: Skipped reads "off" only with zero recorded skips; switched off with recorded skips shows the count', () => {
  const fmt = (n) => `n${n}`;
  const tt = (k) => (k === 'analytics.matrix.off' ? 'off' : k);
  const offNoneApi = { ...api[0], id: 41, skipped: 0 };
  offNoneApi.smart_off = true;
  const offPartWayApi = { ...api[0], id: 42, skipped: 7 };
  offPartWayApi.smart_off = true;
  const offNone = shapeRow(offNoneApi);
  const offPartWay = shapeRow(offPartWayApi);
  assert.equal(cellText(offNone, 'skipped', 'num', fmt, undefined, tt), 'off');
  assert.equal(cellText(offPartWay, 'skipped', 'num', fmt, undefined, tt), 'n7');
  assert.equal(cellText(offPartWay, 'skipped', 'pct', fmt, undefined, tt), 'n7', 'a count in %/$ mode, never a rate');
  // Campaign Analytics uses the same cell and follows.
  assert.equal(analyticsSkippedCell({ ...offPartWayApi, evergreen: false }, fmt, tt), 'n7');
  assert.equal(analyticsSkippedCell({ ...offNoneApi, evergreen: false }, fmt, tt), 'off');
});

// --- integrations DOC-ALIGNMENT-SPEC D7 / I16 ---

test('DOC-ALIGNMENT I16: the Campaign Analytics Skipped figure is the Matrix cell, from the picker row', () => {
  const fmt = (n) => `n${n}`;
  const tt = (k) => (k === 'analytics.matrix.off' ? 'off' : k);
  // A row as GET /api/analytics/campaigns writes it (models.AnalyticsCampaign's JSON keys). The SQL
  // already applies the Matrix's derivation: a journey's skipped is null and its smart_off false.
  const row = (id, name, evergreen, skipped, smartOff) => ({
    id, name, status: 'finished', evergreen, started_at: '2026-11-01T15:00:00Z', created_at: '2026-11-01T14:00:00Z', sent: 100, skipped, smart_off: smartOff,
  });
  const ruled = row(31, '#31: Ruled', false, 12, false);
  const off = row(32, '#32: Launch', false, 0, true);
  const journey = row(33, '#33: Welcome', true, null, false);
  // The same rows as the VIEW holds them: through the API module's own key conversion (the
  // interceptor's default branch -- getAnalyticsCampaigns passes no camelCase option, asserted
  // below so the fixture shape and the wire shape cannot part).
  const camel = (r) => Object.fromEntries(Object.entries(r)
    .map(([k, v]) => [k.replace(/_([a-z])/g, (_, ch) => ch.toUpperCase()), v]));
  const apiSrc = readFileSync(new URL('./api/index.js', import.meta.url), 'utf8');
  const call = apiSrc.slice(apiSrc.indexOf('export const getAnalyticsCampaigns'));
  assert.doesNotMatch(call.slice(0, call.indexOf(');')), /camelCase/);
  assert.ok(Object.prototype.hasOwnProperty.call(camel(off), 'smartOff'));
  // Each equals the Matrix's own cellText over the Matrix's row for the same campaign.
  const matrixOf = (r) => cellText(shapeRow({ ...api[0], ...r }), 'skipped', 'num', fmt, undefined, tt);
  assert.equal(analyticsSkippedCell(ruled, fmt, tt), matrixOf({ id: 31, skipped: 12, smart_off: false }));
  assert.equal(analyticsSkippedCell(ruled, fmt, tt), 'n12');
  assert.equal(analyticsSkippedCell(off, fmt, tt), matrixOf({ id: 32, skipped: 0, smart_off: true }));
  assert.equal(analyticsSkippedCell(off, fmt, tt), 'off');
  assert.equal(analyticsSkippedCell(journey, fmt, tt), matrixOf({
    id: 33, evergreen: true, skipped: null, smart_off: false,
  }));
  assert.equal(analyticsSkippedCell(journey, fmt, tt), MISSING, 'an evergreen shows none');
  assert.equal(analyticsSkippedCell(null), null);
  // The view's pure half: every selected picker row (camel-cased, as the view holds it), in the
  // selection's order; a row from a server that predates the fields (no smartOff key) has no entry.
  const legacy = {
    id: 99, name: '#99: Older server', evergreen: false, sent: 3,
  };
  assert.deepEqual(analyticsSkippedRows([journey, ruled, off, legacy].map(camel), fmt, tt), [
    { id: 33, name: '#33: Welcome', text: MISSING },
    { id: 31, name: '#31: Ruled', text: 'n12' },
    { id: 32, name: '#32: Launch', text: 'off' },
  ]);
  assert.deepEqual(analyticsSkippedRows(null), []);
  // The view renders the selection itself through this helper -- no second read, no gate.
  const view = readFileSync(new URL('./views/CampaignAnalytics.vue', import.meta.url), 'utf8');
  assert.match(view, /analyticsSkippedRows\(this\.form\.campaigns, \(n\)/);
  assert.doesNotMatch(view, /campaignObjs/);
});

// --- integrations MATRIX-VIEWS-SPEC I1-I7 ---

const BOTH_COLS = ['views', 'clicks', 'tracked', 'matched'];
// MATRIX-EXPORT-UNSUB-SPEC D7: UNSUBSCRIBED's Total opens the Health columns (collapsed).
const HEALTH_COLS = ['unsub_total', 'hard_bounces', 'soft_bounces', 'complaints', 'gmail_open', 'yahoo_open', 'gmail_gap'];
const HEALTH_GP_COLS = ['unsub_total', 'hard_bounces', 'soft_bounces', 'complaints', 'gp_rate', 'gmail_open', 'yahoo_open', 'gmail_gap'];

test('midColumns per view', () => {
  const f = (gp, v) => midColumns(gp, v).map((c) => c.field);
  assert.deepEqual(f(false, 'health'), [...BOTH_COLS, ...HEALTH_COLS]);
  assert.deepEqual(f(true, 'health'), [...BOTH_COLS, ...HEALTH_GP_COLS]);
  assert.deepEqual(f(false, 'attribution'), [...BOTH_COLS, ...SHOP_FIELDS]);
  assert.deepEqual(f(true, 'attribution'), [...BOTH_COLS, ...SHOP_FIELDS]);
  // The default and an unknown view are Health.
  assert.deepEqual(f(true), f(true, 'health'));
  assert.deepEqual(f(true, 'bogus'), f(true, 'health'));
});

test('groupHeaders agree with midColumns', () => {
  [false, true].forEach((gp) => ['health', 'attribution'].forEach((v) => {
    const cols = midColumns(gp, v);
    const g = groupHeaders(gp, v);
    assert.equal(g.reduce((t, x) => t + x.span, 0), cols.length, `${gp} ${v}`);
    // Walk the spans over the columns: every column under a span carries that span's heading, and
    // each span is exactly the count of its heading's columns.
    let i = 0;
    g.forEach((x) => {
      cols.slice(i, i + x.span).forEach((c) => assert.equal(c.heading, fullGroupLabel(x.label), `${gp} ${v} ${c.field}`));
      assert.equal(x.span, cols.filter((c) => c.heading === fullGroupLabel(x.label)).length, `${gp} ${v} ${x.label}`);
      if (x.label) assert.ok(x.cls.includes(cols[i].group) && x.cls.includes('bm-group'));
      i += x.span;
    });
  }));
  // Complaints spans 2 with GP, 1 without.
  const span = (gp) => groupHeaders(gp, 'health').find((x) => x.label === 'analytics.matrix.complaints').span;
  assert.equal(span(true), 2);
  assert.equal(span(false), 1);
});

// Polish 2026-11-14: Status far left, Started (the date field), Brand, Campaign, Lang (All only).
// Integrations PROMO-SERIES-SPEC D7 as re-ordered by the user 2026-11-21: Campaign | Lang | Code | Step.
test('leftColumns order', () => {
  assert.deepEqual(leftColumns(true, true).map((c) => c.field), ['status', 'date', 'brand', 'name', 'lang', 'promo_step', 'promo_code', 'sent', 'skipped']);
  assert.deepEqual(leftColumns(true).map((c) => c.field), ['status', 'date', 'brand', 'name', 'promo_step', 'promo_code', 'sent', 'skipped']);
  assert.deepEqual(leftColumns(false, true).map((c) => c.field), ['status', 'date', 'name', 'lang', 'promo_step', 'promo_code', 'sent', 'skipped']);
  assert.equal(leftColumns(true).find((c) => c.field === 'date').label, 'analytics.matrix.started');
  const first = leftColumns(true, true).map((c) => clickSort({ field: 'views', order: 'desc' }, c.field).order);
  assert.deepEqual(first, ['asc', 'desc', 'asc', 'asc', 'asc', 'desc', 'asc', 'desc', 'desc']);
});

// The user, 2026-11-21: SKIPPED is a group in the top row (beside CONVERSIONS), its first column's
// sub-header reads "Total", and the group spans Total plus the reasons when expanded.
test('the SKIPPED group: top-row span derived from the columns; Total sub-header; light-red class', () => {
  const en = JSON.parse(readFileSync(new URL('../../i18n/en.json', import.meta.url), 'utf8'));
  [[true, true], [true, false], [false, true], [false, false]].forEach(([brand, lang]) => {
    [false, true].forEach((expanded) => {
      const cols = leftColumns(brand, lang, expanded);
      const g = leftGroupHeaders(brand, lang, expanded);
      assert.equal(g.length, 2);
      assert.equal(g[0].span + g[1].span, cols.length, 'the two spans cover the left columns');
      assert.equal(g[1].span, expanded ? 4 : 1);
      assert.deepEqual([g[0].label, g[0].cls], ['', '']);
      // Polish 2026-12-01: SKIPPED expanded, SKIP collapsed.
      assert.deepEqual([g[1].label, g[1].cls, g[1].expand], [expanded ? 'analytics.matrix.skipped' : 'analytics.matrix.skippedShort', 'bm-skip bm-group', true]);
      // The group's columns are the LAST columns, contiguous, and only they carry the class.
      const skip = cols.slice(cols.length - g[1].span);
      skip.forEach((c) => assert.equal(c.group, 'bm-skip', c.field));
      cols.slice(0, cols.length - g[1].span).forEach((c) => assert.equal(c.group, undefined, c.field));
      assert.equal(skip[0].field, 'skipped');
    });
  });
  const total = leftColumns(true).find((c) => c.field === 'skipped');
  assert.equal(total.label, 'analytics.matrix.skippedTotal');
  assert.equal(en['analytics.matrix.skippedTotal'], 'Total');
  assert.equal(en['analytics.matrix.skipped'], 'Skipped');
  // The component renders the box in the group cell, left of the label, never in a sort header.
  const vue = readFileSync(new URL('./components/CampaignMatrix.vue', import.meta.url), 'utf8');
  const box = vue.indexOf('data-cy="cm-skipped-expand"');
  assert.ok(box > 0 && box < vue.indexOf('{{ $t(g.label) }}'), 'the box precedes the group label');
  assert.match(vue.slice(vue.lastIndexOf('<button', box), box), /class="expand-btn cm-skip-box"/);
  assert.equal((vue.match(/cm-skipped-expand/g) || []).length, 1);
});

test('loadState view', () => {
  assert.equal(DEFAULT_STATE.view, 'health');
  const mem = new Map();
  const store = { getItem: (k) => (mem.has(k) ? mem.get(k) : null), setItem: (k, v) => mem.set(k, v) };
  assert.equal(loadState(store).view, 'health');
  mem.set(STORAGE_KEY, JSON.stringify({ sort: { field: 'views', order: 'asc' }, mode: 'num', kind: 'all' }));
  assert.equal(loadState(store).view, 'health');
  mem.set(STORAGE_KEY, JSON.stringify({ view: 'bogus' }));
  assert.equal(loadState(store).view, 'health');
  mem.set(STORAGE_KEY, JSON.stringify({ view: 'attribution' }));
  assert.equal(loadState(store).view, 'attribution');
  saveState(store, { ...loadState(store), view: 'health' });
  assert.equal(loadState(store).view, 'health');
});

test('sortForView fallback', () => {
  const def = { ...DEFAULT_STATE.sort };
  assert.deepEqual(sortForView({ field: 'shop_self', order: 'asc' }, 'health', true), def);
  assert.deepEqual(sortForView({ field: 'shop_self', order: 'asc' }, 'attribution', true), { field: 'shop_self', order: 'asc' });
  assert.deepEqual(sortForView({ field: 'gmail_gap', order: 'asc' }, 'attribution', true), def);
  assert.deepEqual(sortForView({ field: 'gmail_gap', order: 'asc' }, 'health', false), { field: 'gmail_gap', order: 'asc' });
  assert.deepEqual(sortForView({ field: 'gp_rate', order: 'desc' }, 'health', false), def);
  assert.deepEqual(sortForView({ field: 'gp_rate', order: 'desc' }, 'health', true), { field: 'gp_rate', order: 'desc' });
  // Columns in both views and the left columns are kept in either.
  ['tracked', 'views', 'brand', 'name', 'skipped'].forEach((field) => ['health', 'attribution'].forEach((v) => {
    assert.deepEqual(sortForView({ field, order: 'asc' }, v, false), { field, order: 'asc' });
  }));
  assert.deepEqual(sortForView(null, 'health', false), def);
  // Review R5: Lang is kept while its column shows, falls back once a language hides it.
  assert.deepEqual(sortForView({ field: 'lang', order: 'asc' }, 'health', false), { field: 'lang', order: 'asc' });
  assert.deepEqual(sortForView({ field: 'lang', order: 'asc' }, 'attribution', false, true), { field: 'lang', order: 'asc' });
  assert.deepEqual(sortForView({ field: 'lang', order: 'asc' }, 'health', false, false), def);
});

test('brandCell', () => {
  const rows = shapeRows(api, { brandLabel: (s) => ({ ruze: 'RUZE Pouches', thirstygirl: 'Thirsty Girl' }[s]) });
  // Polish 2026-11-14: the slug in lowercase.
  assert.deepEqual(brandCell(rows[0]), { text: 'ruze', title: 'RUZE Pouches' });
  assert.deepEqual(brandCell(rows[1]), { text: 'thirstygirl', title: 'Thirsty Girl' });
  assert.deepEqual(brandCell(rows[3]), { text: MISSING, title: null });
  assert.deepEqual(brandCell(totalsRow(rows)), { text: '', title: null });
});

test('sortRows by brand slug', () => {
  // The display names sort the other way round from the slugs: a slug sort is distinguishable.
  const rows = shapeRows([
    { ...api[0], id: 1, brand: 'alpha' },
    { ...api[0], id: 2, brand: 'zeta' },
    { ...api[0], id: 3, brand: null },
  ], { brandLabel: (s) => ({ alpha: 'Zzz Last', zeta: 'Aaa First' }[s]) });
  assert.deepEqual(sortRows(rows, { field: 'brand', order: 'asc' }).map((r) => r.id), [1, 2, 3]);
  assert.deepEqual(sortRows(rows, { field: 'brand', order: 'desc' }).map((r) => r.id), [2, 1, 3]);
});

// Polish 2026-11-14: the Lang column replaced the language chip -- plain upper-cased code, '—' with
// none, '' on totals; shown only under All languages; the component renders no chip at all.
test('langCell and the Lang column', () => {
  assert.equal(langCell({ lang: 'fr' }), 'FR');
  assert.equal(langCell({ lang: '' }), MISSING);
  assert.equal(langCell({ totals: true, lang: 'fr' }), '');
  assert.equal(showLangColumn('all'), true);
  assert.equal(showLangColumn('es'), false);
  const vue = readFileSync(new URL('./components/CampaignMatrix.vue', import.meta.url), 'utf8');
  assert.match(vue, /langCell\(row\)/);
  assert.doesNotMatch(vue, /chipsFor\(|matrixChips|b-tag[^>]*class="is-small lang"/);
  assert.doesNotMatch(vue, /brand-chip/);
  // CAMPAIGN-TAG-FILTER-SPEC D6 -- the Matrix's caption names the tag too; MATRIX-EXPORT-UNSUB-SPEC
  // D10 -- it always renders, "All brands" standing in for a missing brand part.
  assert.match(vue, /<caption class="filter-caption" data-cy="filter-caption">/);
  assert.match(vue, /\$filterCaption\(\{ tag: true, allBrands: true \}\)/);
});

// Integrations CAMPAIGN-TAG-FILTER-SPEC I4 -- the Matrix rows carry tags and are filtered in the
// client, before the totals and the Campaign-mode grouping.
test('filterByTag: exact tag membership; the totals and the groups follow the filtered rows', () => {
  const rows = shapeRows([
    {
      ...api[0], id: 1, name: 'Spring', sent: 100, views: 10, tags: ['x', 'BFCM-2026'], set_key: 'k',
    },
    {
      ...api[0], id: 2, name: 'Spring', sent: 200, views: 20, tags: ['BFCM-2026-other'], set_key: 'k',
    },
    {
      ...api[0], id: 3, name: 'Spring', sent: 300, views: 30, tags: ['BFCM-2026'], set_key: 'k',
    },
    {
      ...api[0], id: 4, name: 'Summer', sent: 400, views: 40,
    },
  ]);
  assert.deepEqual(rows[3].tags, []);
  assert.equal(filterByTag(rows, '').length, 4);
  assert.deepEqual(filterByTag(rows, 'BFCM-2026').map((r) => r.id), [1, 3]);
  assert.deepEqual(filterByTag(rows, 'bfcm-2026'), []);

  const totals = totalsRow(filterByTag(rows, 'BFCM-2026'), 'Total');
  assert.equal(totals.sent, 400);
  assert.equal(totals.views, 40);

  const grouped = groupedTableRows(filterByTag(rows, 'BFCM-2026'), {
    sort: DEFAULT_STATE.sort, mode: 'num', totalsLabel: 'Total',
  });
  const set = grouped.find((r) => r.group);
  assert.equal(set.sent, 400);
  assert.equal(grouped.find((r) => r.totals).sent, 400);
  // The pane applies it with the selector's tag, after the language and before grouping.
  const vue = readFileSync(new URL('./components/CampaignMatrix.vue', import.meta.url), 'utf8');
  assert.match(vue, /filterByTag\(rows\.filter\(\(r\) => langMatches\(r\.lang, this\.langSelection\)\), this\.tagSelection\)/);
  // The Matrix request carries no tag.
  assert.doesNotMatch(vue, /p\.tag\b/);
});

test('sortRows by lang: by code, a row without one last in both orders', () => {
  const rows = shapeRows([
    { ...api[0], id: 1, lang: 'fr' },
    { ...api[0], id: 2, lang: 'de' },
    { ...api[0], id: 3, lang: '' },
  ]);
  assert.deepEqual(sortRows(rows, { field: 'lang', order: 'asc' }).map((r) => r.id), [2, 1, 3]);
  assert.deepEqual(sortRows(rows, { field: 'lang', order: 'desc' }).map((r) => r.id), [1, 2, 3]);
});

// MATRIX-VIEWS-SPEC I8 (S4-3): the declarative wiring, pinned by text -- the root route and its
// query-keeping redirect, one sidebar item outside the Campaigns group, the toggle's wiring, and the
// totals label in the Date cell (S4-1).
test('matrix views wiring', () => {
  const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8');
  const router = read('./router/index.js');
  const redirectAt = router.indexOf("path: '/campaigns/analytics'");
  const rootAt = router.indexOf("path: '/analytics'");
  assert.ok(redirectAt > -1 && rootAt > -1);
  assert.match(router.slice(redirectAt, rootAt), /redirect: \(to\) => \(\{ name: 'campaignAnalytics', query: to\.query/);
  assert.match(router.slice(rootAt, rootAt + 200), /name: 'campaignAnalytics'/);
  assert.ok(redirectAt < router.indexOf("path: '/campaigns/:id'"));

  const nav = read('./components/Navigation.vue');
  assert.equal(nav.match(/data-cy="analytics"/g).length, 1);
  const campaignsGroup = nav.slice(nav.indexOf('data-cy="campaigns"'), nav.indexOf('<!-- campaigns -->'));
  assert.doesNotMatch(campaignsGroup, /campaignAnalytics/);

  const vue = read('./components/CampaignMatrix.vue');
  // MATRIX-EXPORT-UNSUB-SPEC D7: the UNSUBSCRIBED expansion is passed on as well.
  assert.match(vue, /midColumns\(this\.showGp, this\.state\.view, this\.unsubExpanded\)/);
  assert.match(vue, /groupHeaders\(this\.showGp, this\.state\.view, this\.unsubExpanded\)/);
  // SIXTY-DAY-OPENS-SPEC D5: the Skipped expansion is passed on, so a reason-column sort survives
  // only while the sub-columns show (and MATRIX-EXPORT-UNSUB D7's routes only while theirs show).
  const sfv = 'sortForView\\(this\\.state\\.sort, this\\.state\\.view, this\\.showGp, this\\.showLang, this\\.skippedExpanded, this\\.unsubExpanded\\);';
  assert.match(vue, new RegExp(`onView\\(\\) \\{\\s*this\\.state\\.sort = ${sfv}`));
  // Review R5: a language change re-checks the sort.
  assert.match(vue, new RegExp(`showLang\\(\\) \\{\\s*this\\.state\\.sort = ${sfv}`));
  assert.match(vue, new RegExp(`toggleSkipped\\(\\) \\{\\s*this\\.skippedExpanded = !this\\.skippedExpanded;\\s*this\\.state\\.sort = ${sfv}`));
  assert.match(vue, new RegExp(`toggleUnsub\\(\\) \\{\\s*this\\.unsubExpanded = !this\\.unsubExpanded;\\s*this\\.state\\.sort = ${sfv}`));
  assert.match(vue, /created\(\) \{[^}]*sortForView\(/);
  // The totals label sits in whichever left column is first (Status since polish 2026-11-14).
  assert.match(vue, /<template v-if="row\.totals">\{\{ firstField === 'status' \? row\.name : '' \}\}<\/template>/);
  assert.match(vue, /firstField\(\) \{\s*return this\.leftCols\[0\]\.field;/);
  // Analytics sits between the Campaigns group and Users (polish 2026-11-14).
  const at = (s) => nav.indexOf(s);
  assert.ok(at('<!-- campaigns -->') < at('data-cy="analytics"') && at('data-cy="analytics"') < at('data-cy="users"'));
});

// --- integrations SIXTY-DAY-OPENS-SPEC D5 (frontend tests) ---

// PROMO-SERIES-SPEC T14: collapsed, the Skipped section is one column (as before); expanded adds
// exactly FOUR reasons -- Purchased after Unengaged 60d.
test('SIXTY-DAY-OPENS D5 / PROMO-SERIES T14: collapsed columns are today\'s; expanded adds exactly the four reasons right of Skipped', () => {
  const today = ['status', 'date', 'brand', 'name', 'lang', 'promo_step', 'promo_code', 'sent', 'skipped'];
  assert.deepEqual(leftColumns(true, true).map((c) => c.field), today);
  assert.deepEqual(leftColumns(true, true, false).map((c) => c.field), today);
  const exp = leftColumns(true, true, true).map((c) => c.field);
  assert.deepEqual(exp, [...today, 'skipped_journey', 'skipped_silent', 'skipped_purchased']);
  assert.equal(exp.length - today.length, 3);
  assert.deepEqual(exp.slice(today.length), [...REASON_FIELDS]);
  assert.deepEqual(leftColumns(false, false, true).map((c) => c.field).slice(-4), ['skipped', ...REASON_FIELDS]);
  const en = JSON.parse(readFileSync(new URL('../../i18n/en.json', import.meta.url), 'utf8'));
  leftColumns(true, true, true).forEach((c) => {
    assert.ok(en[c.label], c.label);
    if (c.help) assert.ok(en[c.help], c.help);
  });
  ['analytics.matrix.skippedExpand', 'analytics.matrix.skippedCollapse', 'campaigns.silentSkip', 'campaigns.silentSkipHelp',
    'campaigns.silentSkipScheduled', 'campaigns.toSendSilent', 'campaigns.warnSilentSkip', 'campaigns.invalidSilentSkip']
    .forEach((k) => assert.ok(en[k], k));
  // Each is sortable; a sort on one falls back to the default when collapsed.
  REASON_FIELDS.forEach((f) => {
    assert.ok(SORT_FIELDS.includes(f), f);
    assert.equal(clickSort(DEFAULT_STATE.sort, f).order, 'desc');
    assert.deepEqual(sortForView({ field: f, order: 'asc' }, 'health', false, true, true), { field: f, order: 'asc' });
    assert.deepEqual(sortForView({ field: f, order: 'asc' }, 'health', false, true, false), DEFAULT_STATE.sort);
  });
});

test('SIXTY-DAY-OPENS D5: reason cells, totals and the journey; they sum to Skipped', () => {
  const fmt = (n) => `n${n}`;
  const b1 = shapeRow({
    ...api[0], id: 51, skipped: 10, skipped_lookback: 3, skipped_lookahead: 2, skipped_silent: 5, smart_off: false,
  });
  const b2 = shapeRow({
    ...api[0], id: 52, skipped: 7, skipped_lookback: 0, skipped_lookahead: 0, skipped_silent: 7, smart_off: true,
  });
  const j = shapeRow({
    ...api[0], id: 53, evergreen: true, skipped: null, skipped_lookback: 4, skipped_lookahead: 4, skipped_silent: 4,
  });
  assert.equal(cellText(b1, 'skipped_silent', 'pct', fmt), 'n5', 'a count in %/$ mode, never a rate');
  assert.equal(cellText(b1, 'skipped_journey', 'num', fmt), 'n5', 'J. ±24h = look-back 3 + look-ahead 2');
  // One count missing: the other alone; both missing: '—'.
  const oneSide = shapeRow({
    ...api[0], id: 55, skipped: 3, skipped_lookback: 3,
  });
  assert.equal(cellText(oneSide, 'skipped_journey', 'num', fmt), 'n3');
  assert.equal(cellText(shapeRow({ ...api[0], id: 56, skipped: 2 }), 'skipped_journey', 'num', fmt), MISSING);
  assert.equal(cellText(j, 'skipped_silent', 'num', fmt), MISSING, 'a journey has none');
  // Smart Sending off with 60-day skips: the aggregate shows the count, not "off".
  assert.equal(cellText(b2, 'skipped', 'num', fmt), 'n7');
  [b1, b2].forEach((r) => assert.equal(r.skipped_journey + r.skipped_silent, r.skipped));
  const t = totalsRow([b1, b2, j]);
  assert.deepEqual([t.skipped, t.skipped_journey, t.skipped_silent], [17, 5, 12]);
  assert.equal(cellText(t, 'skipped_silent', 'num', fmt), 'n12');
  assert.deepEqual(sortRows([b1, b2, j], { field: 'skipped_silent', order: 'desc' }).map((r) => r.id), [52, 51, 53]);
  // An older server without the fields: null, '—'.
  assert.equal(cellText(shapeRow({ ...api[0], id: 54, skipped: 2 }), 'skipped_silent', 'num', fmt), MISSING);
});

test('SIXTY-DAY-OPENS D5: Campaign Analytics -- the Skipped line expands to the Matrix\'s three reason cells', () => {
  const fmt = (n) => `n${n}`;
  const sel = [{
    id: 61, name: 'Mid', evergreen: false, skipped: 11, smartOff: false, skippedLookback: 1, skippedLookahead: 2, skippedSilent: 6, skippedPurchased: 2,
  }, {
    id: 62, name: 'Welcome', evergreen: true, skipped: null, smartOff: false, skippedLookback: null, skippedLookahead: null, skippedSilent: null, skippedPurchased: null,
  }];
  // Collapsed: exactly the earlier entries.
  assert.deepEqual(analyticsSkippedRows(sel, fmt), [
    { id: 61, name: 'Mid', text: 'n11' }, { id: 62, name: 'Welcome', text: MISSING },
  ]);
  const exp = analyticsSkippedRows(sel, fmt, undefined, true);
  assert.deepEqual(exp[0].reasons.map((r) => [r.field, r.text]), [['skipped_journey', 'n3'], ['skipped_silent', 'n6'], ['skipped_purchased', 'n2']]);
  assert.deepEqual(exp[1].reasons.map((r) => r.text), [MISSING, MISSING, MISSING]);
  const view = readFileSync(new URL('./views/CampaignAnalytics.vue', import.meta.url), 'utf8');
  assert.match(view, /analyticsSkippedRows\(this\.form\.campaigns, \(n\) => this\.\$utils\.formatNumber\(n\), \(k, p\) => this\.\$t\(k, p\), this\.skippedExpanded\)/);
  assert.match(view, /skippedExpanded: false,/);
});

// --- integrations PROMO-SERIES-SPEC T14 / I13 (the Matrix half) and D7 ---

test('PROMO-SERIES D5: the Purchased sub-column -- a count, in the totals, sortable, the four sum to Skipped', () => {
  const fmt = (n) => `n${n}`;
  const b1 = shapeRow({
    ...api[0], id: 71, skipped: 10, skipped_lookback: 3, skipped_lookahead: 1, skipped_silent: 2, skipped_purchased: 4,
  });
  const b2 = shapeRow({
    ...api[0], id: 72, skipped: 5, skipped_lookback: 0, skipped_lookahead: 0, skipped_silent: 0, skipped_purchased: 5,
  });
  const j = shapeRow({
    ...api[0], id: 73, evergreen: true, skipped: null, skipped_purchased: 3,
  });
  [b1, b2].forEach((r) => assert.equal(REASON_FIELDS.reduce((t, k) => t + r[k], 0), r.skipped));
  assert.equal(cellText(b1, 'skipped_purchased', 'pct', fmt), 'n4', 'a count, never a rate');
  assert.equal(cellText(j, 'skipped_purchased', 'num', fmt), MISSING, 'a journey has none');
  const t = totalsRow([b1, b2, j]);
  assert.equal(t.skipped_purchased, 9);
  assert.equal(t.skipped, 15);
  assert.ok(SORT_FIELDS.includes('skipped_purchased'));
  assert.deepEqual(sortRows([b1, b2, j], { field: 'skipped_purchased', order: 'desc' }).map((r) => r.id), [72, 71, 73]);
  const en = JSON.parse(readFileSync(new URL('../../i18n/en.json', import.meta.url), 'utf8'));
  ['analytics.matrix.skippedPurchased', 'analytics.matrix.skippedPurchasedHelp', 'analytics.matrix.promoCode', 'analytics.matrix.promoStep']
    .forEach((k) => assert.ok(en[k], k));
  assert.match(en['analytics.matrix.skippedHelp'], /already bought/);
  assert.match(en['campaigns.skippedHelp'], /already bought/);
});

test('PROMO-SERIES D7: the Code and Step columns -- the served values, blank for a journey and the totals, sortable', () => {
  const a = shapeRow({
    ...api[0], id: 81, name: 'A', promo_code: 'BFCM-D3', promo_step: 2,
  });
  const b = shapeRow({
    ...api[0], id: 82, name: 'B', promo_code: 'AAA', promo_step: 3,
  });
  const c = shapeRow({ ...api[0], id: 83, name: 'C' });
  const j = shapeRow({
    ...api[0], id: 84, name: 'J', evergreen: true, promo_code: 'X', promo_step: 1,
  });
  const odd = shapeRow({
    ...api[0], id: 85, name: 'O', promo_code: 7, promo_step: 4,
  });
  assert.equal(promoCell(a, 'promo_code'), 'BFCM-D3');
  assert.equal(promoCell(a, 'promo_step'), '2');
  assert.equal(promoCell(c, 'promo_code'), '');
  assert.equal(promoCell(c, 'promo_step'), '');
  assert.equal(promoCell(j, 'promo_code'), '', 'blank for a journey');
  assert.equal(promoCell(odd, 'promo_step'), '');
  assert.equal(promoCell(odd, 'promo_code'), '');
  const t = totalsRow([a, b, c]);
  assert.equal(promoCell(t, 'promo_code'), '');
  assert.equal(promoCell(t, 'promo_step'), '');
  PROMO_FIELDS.forEach((f) => assert.ok(SORT_FIELDS.includes(f), f));
  assert.deepEqual(sortRows([a, b, c], { field: 'promo_code', order: 'asc' }).map((r) => r.id), [82, 81, 83], 'missing last');
  assert.deepEqual(sortRows([a, b, c], { field: 'promo_step', order: 'desc' }).map((r) => r.id), [82, 81, 83]);
});

// --- integrations MATRIX-EXPORT-UNSUB-SPEC I10 ---

test('MATRIX-EXPORT-UNSUB I10: UNSUBSCRIBED sits after CONVERSIONS in the Health view only; routes only when expanded', () => {
  [false, true].forEach((gp) => {
    const collapsed = midColumns(gp, 'health').map((c) => c.field);
    const at = collapsed.indexOf('unsub_total');
    assert.equal(collapsed[at - 1], 'matched', 'right after CONVERSIONS');
    assert.equal(collapsed[at + 1], 'hard_bounces', 'right before BOUNCES');
    UNSUB_ROUTE_FIELDS.forEach((f) => assert.ok(!collapsed.includes(f), `${f} hidden when collapsed`));
    const expanded = midColumns(gp, 'health', true).map((c) => c.field);
    assert.deepEqual(expanded.slice(at, at + UNSUB_FIELDS.length), [...UNSUB_FIELDS]);
    assert.equal(expanded.length, collapsed.length + UNSUB_ROUTE_FIELDS.length);
    // D18: Inferred is the last route.
    assert.equal(UNSUB_ROUTE_FIELDS[UNSUB_ROUTE_FIELDS.length - 1], 'unsub_inferred');
    // Attribution never shows the group, expanded or not.
    [false, true].forEach((ex) => UNSUB_FIELDS.forEach((f) => assert.ok(!midColumns(gp, 'attribution', ex).some((c) => c.field === f), f)));
  });
  // Every UNSUB column is its own light group, not bm-skip's red.
  midColumns(true, 'health', true).filter((c) => UNSUB_FIELDS.includes(c.field)).forEach((c) => {
    assert.equal(c.group, UNSUB_GROUP);
    assert.notEqual(c.group, 'bm-skip');
    assert.equal(c.heading, 'analytics.matrix.unsubscribed');
  });
  const en = JSON.parse(readFileSync(new URL('../../i18n/en.json', import.meta.url), 'utf8'));
  midColumns(true, 'health', true).forEach((c) => {
    assert.ok(en[c.label], c.label);
    if (c.help) assert.ok(en[c.help], c.help);
  });
  ['analytics.matrix.unsubscribed', 'analytics.matrix.unsubExpand', 'analytics.matrix.unsubCollapse', 'analytics.matrix.export']
    .forEach((k) => assert.ok(en[k], k));
  assert.match(en['analytics.matrix.unsubTotalHelp'], /\{date\}/);
  assert.match(en['analytics.matrix.unsubPreferencesHelp'], /unticking the brand on the Manage Preferences page reached from this email/);
  // Polish 2026-12-01: the Brands Usage phrasing.
  assert.equal(en['analytics.matrix.unsubPreferences'], 'ManPrf');
  assert.match(en['analytics.matrix.unsubInferredHelp'], /attributed after the fact/);
  assert.match(UNSUB_COUNTED_FROM, /^\d{4}-\d{2}-\d{2}$/);
});

test('MATRIX-EXPORT-UNSUB I10: group spans derive from the columns; the UNSUBSCRIBED cell carries the expand box', () => {
  [false, true].forEach((gp) => [false, true].forEach((ex) => ['health', 'attribution'].forEach((v) => {
    const cols = midColumns(gp, v, ex);
    const g = groupHeaders(gp, v, ex);
    assert.equal(g.reduce((t, x) => t + x.span, 0), cols.length);
    let i = 0;
    g.forEach((x) => {
      cols.slice(i, i + x.span).forEach((c) => assert.equal(c.heading, fullGroupLabel(x.label)));
      assert.equal(!!x.expand, fullGroupLabel(x.label) === 'analytics.matrix.unsubscribed');
      i += x.span;
    });
    const u = g.find((x) => fullGroupLabel(x.label) === 'analytics.matrix.unsubscribed');
    if (u) assert.equal(u.label, ex ? 'analytics.matrix.unsubscribed' : 'analytics.matrix.unsubShort');
    if (v === 'health') {
      assert.equal(u.span, ex ? UNSUB_FIELDS.length : 1);
      assert.ok(u.cls.includes(UNSUB_GROUP) && u.cls.includes('bm-group'));
    } else {
      assert.equal(u, undefined);
    }
  })));
});

test('MATRIX-EXPORT-UNSUB I10: a route sort falls back on collapse and on a switch to Attribution; Total survives a collapse', () => {
  UNSUB_ROUTE_FIELDS.forEach((f) => {
    const s = { field: f, order: 'asc' };
    assert.ok(SORT_FIELDS.includes(f), f);
    assert.deepEqual(sortForView(s, 'health', false, true, false, true), s, 'kept while expanded');
    assert.deepEqual(sortForView(s, 'health', false, true, false, false), DEFAULT_STATE.sort, 'collapse');
    assert.deepEqual(sortForView(s, 'attribution', false, true, false, true), DEFAULT_STATE.sort, 'Attribution');
  });
  const total = { field: 'unsub_total', order: 'desc' };
  assert.deepEqual(sortForView(total, 'health', false, true, false, false), total);
  assert.deepEqual(sortForView(total, 'attribution', false, true, false, false), DEFAULT_STATE.sort);
});

test('MATRIX-EXPORT-UNSUB I10: the four counts are count columns -- a rate over Sent in %/$, the count in #, summed in the totals', () => {
  const rows = shapeRows([
    {
      ...api[0], id: 1, sent: 1000, unsub_total: 4, unsub_footer: 2, unsub_one_click: 1, unsub_preferences: 1,
    },
    {
      ...api[0], id: 2, sent: 500, unsub_total: 1, unsub_footer: 0, unsub_one_click: 1, unsub_preferences: 0,
    },
    { ...api[0], id: 3, sent: 0 },
  ]);
  assert.equal(rows[2].unsub_total, 0, 'absent reads 0');
  UNSUB_FIELDS.forEach((f) => assert.ok(COUNT_FIELDS.includes(f), f));
  assert.equal(displayValue(rows[0], 'unsub_total', 'pct'), 4 / 1000);
  assert.equal(displayValue(rows[0], 'unsub_footer', 'num'), 2);
  assert.equal(cellText(rows[0], 'unsub_total', 'pct'), '0.40%');
  assert.equal(cellText(rows[2], 'unsub_total', 'pct'), MISSING, 'no Sent');
  const t = totalsRow(rows);
  assert.equal(t.unsub_total, 5);
  assert.equal(t.unsub_one_click, 2);
  assert.equal(displayValue(t, 'unsub_total', 'pct'), 5 / 1500);
  assert.deepEqual(sortRows(rows, { field: 'unsub_total', order: 'desc' }, 'num').map((r) => r.id), [1, 2, 3]);
});

test('MATRIX-EXPORT-UNSUB I10: the component wires the expand box, the hover date and the export glyph', () => {
  const vue = readFileSync(new URL('./components/CampaignMatrix.vue', import.meta.url), 'utf8');
  assert.match(vue, /data-cy="cm-unsub-expand"/);
  assert.match(vue, /unsubExpanded: false,/);
  assert.match(vue, /\$t\(c\.help, \{ date: unsubCountedFrom \}\)/);
  assert.match(vue, /data-cy="cm-export"/);
  assert.match(vue, /exportDisabled\(\) \{\s*return this\.loading \|\| this\.exporting \|\| this\.gapState === GAP_PENDING;/);
});
