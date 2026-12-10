// Fork (campaign mode) -- integrations listmonk/CAMPAIGN-MODE-SPEC I1, I5, I11-I14, I16:
// campaignGroups.mjs -- the name key against the shared fixture (the server's NameKeySQL reads the
// same file), the toggle's value and its one writer, the applicability table over the router and the
// captions, the Matrix group rows (one aggregation rule with the totals row), the bucketing, the
// Campaigns page flattening and the picker's labels and fill.
// Run: node --test src/campaignGroups.test.mjs (yarn test:groups).
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import {
  GROUP_ACTIONS, MODES, MODE_APPLICABILITY, MODE_PREF, bucketMatrix, flattenGroups, flattenTree, groupAnalyticsRoute, tablePaging,
  inspectButtonOrder, groupOpenPlan,
  groupCellTip, groupRow, groupedTableRows, langCodes, memberRows, modeApplicability, modeNote, nameKey, nodeMembers,
  normalizeMode, pickerFill, pickerLabel, sortTree, statusSummary, statusSummaryText, statusTdAttrs, groupSendLine,
  confirmable, duplicateLangPairs, filterOn, freshGroupMembers, groupActionState, isInspectable, isReady,
  memberToSend, modalSections, outcomeKey, reasonKey, resumeBacklog, reviewLinkAttrs, runGroupInspect, runGroupStatus,
  GROUP_PREVIEW_ROUTE, groupActionPlan, groupPreviewRoute, hasSent, isCancellable, parsePreviewIds, previewCards,
  reasonDanger, resultWarnings, runGroupDelete,
  displayedRunningIds, displayedState, groupInspectState, overlayFailed, overlayRunning, overlaySettled, pollIds,
  refetchOnReturn, settledIds, supersededIds,
  anyFrozen, eligibleMembers, frozenUTM, isEditable, isSchedulable, narrowsSet, newestName, renameConfirmable,
  renameMerges, renameSnapshot, renameTargets, resultNote, runGroupRename, sendTimesDiffer,
} from './campaignGroups.mjs'; // eslint-disable-line import/extensions
import * as campaignGroups from './campaignGroups.mjs'; // eslint-disable-line import/extensions
import { GUIDE_MIN_COLUMN } from './brandUsage.mjs'; // eslint-disable-line import/extensions
import {
  cellText, gpTip, rateOf, shapeRow, sumRows, totalsRow,
} from './campaignMatrix.mjs'; // eslint-disable-line import/extensions
import { gapOf } from './gmailGap.mjs'; // eslint-disable-line import/extensions

const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8');

// I1 -- the JS half of the name key against the fixture the Go DB test reads through Postgres.
test('nameKey fixture', () => {
  const fx = JSON.parse(read('./testdata/campaign-groups.json'));
  assert.ok(fx.cases.length >= 10);
  fx.cases.forEach((c) => assert.equal(nameKey(c.name), c.key, JSON.stringify(c)));
  // U+2003 is kept, also at the end; null/undefined fold to ''.
  assert.ok(fx.cases.some((c) => c.key.endsWith('\u2003')));
  assert.equal(nameKey(null), '');
  assert.equal(nameKey(undefined), '');
});

// I14 -- the pref: an unknown stored value reads off; selectCampaignMode is the one writer and only
// the toggle commits it.
test('normalizeMode and the one writer', () => {
  assert.deepEqual([...MODES], ['off', 'groups']);
  assert.equal(MODE_PREF, 'campaigns.mode');
  ['off', 'groups'].forEach((v) => assert.equal(normalizeMode(v), v));
  [null, undefined, '', 'on', 'GROUPS', 1, {}].forEach((v) => assert.equal(normalizeMode(v), 'off'));

  const files = [];
  const walk = (dir) => readdirSync(dir).forEach((f) => {
    const p = `${dir}/${f}`;
    if (statSync(p).isDirectory()) {
      walk(p);
    } else if (/\.(vue|js|mjs)$/.test(f) && !/\.test\.mjs$/.test(f)) {
      files.push(p);
    }
  });
  const root = new URL('.', import.meta.url).pathname.replace(/\/$/, '');
  walk(root);
  const writers = files.filter((p) => /setPref\(\s*(MODE_PREF|'campaigns\.mode')/.test(readFileSync(p, 'utf8')));
  assert.deepEqual(writers.map((p) => p.slice(root.length + 1)), ['store/index.js']);
  const store = read('./store/index.js');
  const mutation = store.slice(store.indexOf('selectCampaignMode(state'), store.indexOf('selectCampaignMode(state') + 300);
  assert.match(mutation, /prefs\.setPref\(MODE_PREF, v\)/);
  assert.equal((store.match(/setPref\(MODE_PREF/g) || []).length, 1);
  const committers = files.filter((p) => /commit\(\s*'selectCampaignMode'/.test(readFileSync(p, 'utf8')));
  assert.deepEqual(committers.map((p) => p.slice(root.length + 1)), ['components/CampaignModeToggle.vue']);
  // The getter normalises.
  assert.match(store, /campaignMode: \(state\) => normalizeMode\(state\.campaignModeStored\)/);
});

// I13 -- the table covers every named route; the captions per D13.
test('MODE_APPLICABILITY covers the router', () => {
  const src = read('./router/index.js');
  const names = [...src.matchAll(/^\s*name:\s*'([^']+)'/gm)].map((m) => m[1]).sort();
  assert.ok(names.length >= 20);
  assert.deepEqual(Object.keys(MODE_APPLICABILITY).sort(), names);
  assert.equal(modeApplicability('campaigns'), 'all');
  assert.equal(modeApplicability('campaignAnalytics'), 'all');
  assert.equal(modeApplicability('campaignAnalytics', 'analytics:matrix'), 'all');
  assert.equal(modeApplicability('campaignAnalytics', 'analytics:campaign'), 'all');
  names.filter((n) => n !== 'campaigns' && n !== 'campaignAnalytics').forEach((n) => assert.equal(modeApplicability(n), 'none', n));
  assert.equal(modeApplicability('nope'), 'none');
});

test('modeNote captions', () => {
  const all = { langEffective: 'all' };
  const fr = { langEffective: 'fr' };
  assert.equal(modeNote('off', 'campaigns', all), null);
  assert.equal(modeNote('off', 'dashboard', fr), null);
  // G5 amendment: the Campaigns page groups by send -- under one language nothing groups there.
  assert.equal(modeNote('groups', 'campaigns', all), 'naming.modeApp.sends');
  assert.equal(modeNote('groups', 'campaigns', fr), 'naming.modeApp.sendsOneLang');
  const en = JSON.parse(read('../../i18n/en.json'));
  ['naming.modeApp.sends', 'naming.modeApp.sendsOneLang'].forEach((k) => assert.ok(en[k], k));
  assert.equal(modeNote('groups', 'campaignAnalytics', { ...fr, pane: 'analytics:matrix' }), 'naming.modeApp.seriesOnly');
  // The picker pane is not language-filtered: the groups line under a single language.
  assert.equal(modeNote('groups', 'campaignAnalytics', { ...fr, pane: 'analytics:campaign' }), 'naming.modeApp.groups');
  // Languages off, or a subscriber-only selection: the effective selection is All.
  assert.equal(modeNote('groups', 'campaigns', { langEffective: 'all' }), 'naming.modeApp.sends');
  assert.equal(modeNote('groups', 'campaigns', {}), 'naming.modeApp.sends');
  assert.equal(modeNote('groups', 'campaignAnalytics', { ...all, pane: 'analytics:matrix' }), 'naming.modeApp.groups');
  assert.equal(modeNote('groups', 'dashboard', all), 'naming.modeApp.none');
  assert.equal(modeNote('groups', 'templates', fr), 'naming.modeApp.none');
});

// Matrix rows in the server's shape.
const api = (over) => ({
  id: 1,
  name: 'Spring Sale',
  status: 'finished',
  evergreen: false,
  started_at: '2026-11-01T18:00:00Z',
  send_day: '2026-11-01',
  brand: 'alpha',
  sent: 100,
  views: 10,
  clicks: 4,
  hard_bounces: 1,
  soft_bounces: 0,
  complaints: 0,
  shop_founder: null,
  shop_self: null,
  shop_creator: null,
  shop_corp: null,
  tracked: { orders: 1, sales_usd: 10 },
  matched: null,
  gp_rate: 0.001,
  gp_thresholds: { warn: 0.001, issues: 0.003 },
  skipped: 2,
  skipped_lookback: 2,
  skipped_lookahead: 0,
  skipped_silent: 0,
  skipped_purchased: 0,
  lang: 'en',
  set_key: 'alpha\u001f\u001fspring sale',
  series_key: null,
  ...over,
});
const gap = (g, gp, y, yp) => ({
  gmail: g, gmail_proxy: gp, yahoo: y, yahoo_proxy: yp,
});

// I5 -- D8 aggregation.
test('groupRow aggregation', () => {
  const a = shapeRow({ ...api({ id: 1, ...gap(100, 50, 400, 200) }) });
  const b = shapeRow(api({
    id: 2,
    lang: 'fr',
    sent: 300,
    views: 30,
    clicks: 30,
    hard_bounces: 3,
    tracked: { orders: 2, sales_usd: 5 },
    matched: { orders: 1, sales_usd: 7 },
    shop_founder: 2,
    shop_self: 1,
    shop_creator: 0,
    shop_corp: 0,
    status: 'running',
    started_at: '2026-10-30T10:00:00Z',
    send_day: '2026-10-30',
    ...gap(300, 30, 600, 300),
  }));
  const g = groupRow([a, b], { kind: 'set', key: 'e:x' });
  // Counts sum; rates over each column's own Sent (shop kinds only b carries).
  assert.equal(g.sent, 400);
  assert.equal(g.views, 40);
  assert.equal(rateOf(g, 'views'), 40 / 400);
  assert.equal(rateOf(g, 'clicks'), 34 / 400);
  assert.equal(g.shop_founder, 2);
  assert.equal(rateOf(g, 'shop_founder'), 2 / 300);
  assert.equal(g.skipped, 4);
  // Conversions sum (covered rows only).
  assert.deepEqual(g.tracked, { orders: 3, sales: 15 });
  assert.deepEqual(g.matched, { orders: 1, sales: 7 });
  // The gap pooled, never averaged.
  assert.deepEqual(g.gap, gap(400, 80, 1000, 500));
  assert.equal(gapOf(g.gap, null).gap, (80 / 400) / (500 / 1000));
  // GP: two broadcasts on two send days -> '—' with the mixed hover.
  assert.equal(g.gp_rate, null);
  assert.equal(g.gpMixed, true);
  assert.deepEqual(gpTip(g), { key: 'analytics.matrix.gpMixedDays', params: {} });
  assert.equal(cellText(g, 'gp_rate', 'pct'), '—');
  assert.deepEqual(groupCellTip(g, 'gp_rate'), { key: 'analytics.matrix.gpMixedDays' });
  // One send day -> shown.
  const one = groupRow([a, shapeRow(api({ id: 3, lang: 'de' }))], { kind: 'set' });
  assert.equal(one.gp_rate, 0.001);
  assert.equal(one.gpMixed, false);
  assert.deepEqual(one.gpThresholds, { warn: 0.001, issues: 0.003 });
  // Review S3 -- several send days and no GP value: still the mixed-days hover, never gpNone's
  // empty date.
  const noGp = groupRow([
    shapeRow(api({ id: 10, gp_rate: null, send_day: '2026-11-01' })),
    shapeRow(api({
      id: 11, gp_rate: null, send_day: '2026-11-02', lang: 'fr',
    })),
    shapeRow(api({
      id: 12, gp_rate: null, send_day: '2026-11-02', lang: 'de',
    })),
  ], { kind: 'set' });
  assert.equal(noGp.gp_rate, null);
  assert.equal(noGp.gpMixed, true);
  assert.deepEqual(gpTip(noGp), { key: 'analytics.matrix.gpMixedDays', params: {} });
  // One send day and no GP value: gpNone with that day.
  const oneNoGp = groupRow([shapeRow(api({ id: 13, gp_rate: null })), shapeRow(api({ id: 14, gp_rate: null, lang: 'fr' }))], { kind: 'set' });
  assert.equal(oneNoGp.gpMixed, false);
  assert.equal(gpTip(oneNoGp).key, 'analytics.matrix.gpNone');
  assert.equal(gpTip(oneNoGp).params.date, '2026-11-01');
  // The per-campaign hover on every group row's Views and Clicks.
  [g, one, groupRow([a], { kind: 'series' })].forEach((r) => {
    assert.deepEqual(groupCellTip(r, 'views'), { key: 'analytics.matrix.perCampaign' });
    assert.deepEqual(groupCellTip(r, 'clicks'), { key: 'analytics.matrix.perCampaign' });
    assert.equal(groupCellTip(r, 'sent'), null);
  });
  assert.equal(groupCellTip(a, 'views'), null);
  // Status: summary in STATUS_ORDER; sorts as the most active member.
  assert.deepEqual(g.statusSummary, [{ status: 'running', n: 1 }, { status: 'finished', n: 1 }]);
  assert.equal(g.status, 'running');
  // Started: the earliest; Lang codes in LANG_VALUES order.
  assert.equal(g.startedAt, '2026-10-30T10:00:00Z');
  assert.equal(g.lang, 'en, fr');
  // Code / Step: a series shows its Code, a set its agreed Step.
  const s1 = shapeRow(api({ id: 4, promo_code: 'BF', promo_step: 1 }));
  const s1b = shapeRow(api({
    id: 5, promo_code: 'BF', promo_step: 1, lang: 'fr',
  }));
  const s2 = shapeRow(api({ id: 6, promo_code: 'BF', promo_step: 2 }));
  assert.equal(groupRow([s1, s1b], { kind: 'set' }).promo_step, 1);
  assert.equal(groupRow([s1, s2], { kind: 'set' }).promo_step, null);
  assert.equal(groupRow([s1, s2], { kind: 'series' }).promo_code, 'BF');
  assert.equal(groupRow([s1, s2], { kind: 'series' }).promo_step, null);
  assert.equal(groupRow([s1, s1b], { kind: 'set' }).promo_code, '');
  // The name is the newest (max id) member's.
  assert.equal(groupRow([s2, s1], { kind: 'series' }).name, 'Spring Sale');
  // Never-started only when none started.
  const ns = groupRow([shapeRow(api({ id: 7, started_at: null })), a], { kind: 'set' });
  assert.equal(ns.startedAt, a.startedAt);
  assert.equal(groupRow([shapeRow(api({ id: 7, started_at: null }))], { kind: 'set' }).startedAt, null);
});

test('statusSummary and langCodes', () => {
  const rows = ['finished', 'draft', 'finished', 'finished', 'finished', 'weird'].map((status) => ({ status }));
  const s = statusSummary(rows);
  assert.deepEqual(s, [{ status: 'draft', n: 1 }, { status: 'finished', n: 4 }, { status: 'weird', n: 1 }]);
  assert.equal(statusSummaryText(statusSummary(rows.slice(0, 5)), (x) => ({ draft: 'Draft', finished: 'Finished' }[x])), '1 draft, 4 finished');
  assert.deepEqual(langCodes(['fr', 'en', '', 'it', 'fr', 'xx', 'DE']), ['en', 'fr', 'de', 'it', 'xx']);
});

// I5 -- the totals row still reads through sumRows (one rule for Totals and groups).
test('totalsRow is sumRows plus the fixed fields', () => {
  const rows = [shapeRow(api({ id: 1 })), shapeRow(api({ id: 2, sent: 50, views: 5 }))];
  const t = totalsRow(rows, 'Total');
  const s = sumRows(rows);
  Object.keys(s).forEach((k) => assert.deepEqual(t[k], s[k], k));
  assert.equal(t.totals, true);
  // A group row of the same members has the same numbers.
  const g = groupRow(rows);
  Object.keys(s).forEach((k) => assert.deepEqual(g[k], s[k], k));
  assert.equal(rateOf(g, 'views'), rateOf(t, 'views'));
  assert.ok(read('./campaignMatrix.mjs').includes('...sumRows(r),'));
});

// I11 -- the Matrix bucketing.
test('bucketMatrix', () => {
  const rows = [
    api({ id: 1, lang: 'en' }),
    api({ id: 2, lang: 'fr' }),
    api({ id: 3, name: 'Alone', set_key: 'alpha\u001f\u001falone' }),
    api({
      id: 4, name: 'No brand', brand: null, set_key: null,
    }),
    api({
      id: 5, name: 'Promo', promo_code: 'BF', promo_step: 1, set_key: 'alpha\u001fbf\u001fpromo', series_key: 'alpha\u001fbf',
    }),
    api({
      id: 6, name: 'Promo', lang: 'fr', promo_code: 'BF', promo_step: 1, set_key: 'alpha\u001fbf\u001fpromo', series_key: 'alpha\u001fbf',
    }),
    api({
      id: 7, name: 'Last call', promo_code: 'BF', promo_step: 2, set_key: 'alpha\u001fbf\u001flast call', series_key: 'alpha\u001fbf',
    }),
    api({
      id: 8, name: 'One-step', promo_code: 'CM', set_key: 'alpha\u001fcm\u001fone-step', series_key: 'alpha\u001fcm',
    }),
  ].map((r) => shapeRow(r));
  const nodes = bucketMatrix(rows);
  assert.equal(nodes.length, 5);
  const [set, alone, nobrand, series, single] = nodes;
  assert.equal(set.row.group, true);
  assert.equal(set.row.kind, 'set');
  assert.deepEqual(set.children.map((c) => c.row.id), [1, 2]);
  // A set of one renders as the campaign row.
  assert.equal(alone.row.group, undefined);
  assert.equal(alone.row.id, 3);
  assert.equal(nobrand.row.id, 4);
  // A series is always a group row; its children are its sets (a set of one is the campaign row).
  assert.equal(series.row.kind, 'series');
  assert.equal(series.row.promo_code, 'BF');
  assert.deepEqual(series.children.map((c) => (c.row.group ? c.row.kind : c.row.id)), ['set', 7]);
  assert.deepEqual(series.children[0].children.map((c) => c.row.id), [5, 6]);
  assert.equal(single.row.kind, 'series');
  assert.deepEqual(nodeMembers(single).map((r) => r.id), [8]);

  // Name filter: any member passing filterByName keeps the whole node.
  const hit = bucketMatrix(rows, 'last call');
  assert.equal(hit.length, 1);
  assert.deepEqual(nodeMembers(hit[0]).map((r) => r.id), [5, 6, 7]);
  assert.deepEqual(bucketMatrix(rows, 'zzz'), []);
  // Bucketing comes after the language filter (the caller's), so a filtered member never joins.
  const fr = bucketMatrix(rows.filter((r) => r.lang !== 'en'));
  assert.ok(fr.every((n) => !nodeMembers(n).some((r) => r.lang === 'en')));

  // Flattening: children only when expanded; members are copies, never the shaped rows mutated.
  const sorted = sortTree(nodes, { field: 'name', order: 'asc' }, 'pct');
  assert.equal(flattenTree(sorted).length, 5);
  const open = flattenTree(sorted, new Set([series.row.key]));
  assert.equal(open.length, 7);
  const expandedSeries = open.find((r) => r.rowKey === series.row.key);
  assert.equal(expandedSeries.expanded, true);
  assert.equal(rows[0].depth, undefined);
  // Children sorted within their parent by the same sort.
  const inner = flattenTree(sorted, new Set([series.row.key, series.children[0].row.key]));
  const iSeries = inner.findIndex((r) => r.rowKey === series.row.key);
  assert.deepEqual(inner.slice(iSeries + 1, iSeries + 3).map((r) => r.name), ['Last call', 'Promo']);
  // Totals over every member that passed the filters, expanded or not.
  const table = groupedTableRows(rows, { sort: { field: 'date', order: 'desc' }, mode: 'pct' });
  const tot = table[table.length - 1];
  assert.equal(tot.totals, true);
  assert.equal(tot.sent, rows.reduce((t, r) => t + r.sent, 0));
  assert.equal(table.length, 6);
});

// I12 -- the Campaigns page flattening.
const member = (id, over) => ({
  id,
  name: `C${id}`,
  status: 'finished',
  evergreen: false,
  sent: 10,
  views: 2,
  clicks: 1,
  hardBounces: 0,
  complaints: 0,
  lists: [{ id: 1, name: 'L1' }],
  attribs: { lang: 'en' },
  startedAt: `2026-11-0${id}T00:00:00Z`,
  ...over,
});
test('flattenGroups and memberRows', () => {
  const running = member(3, {
    status: 'running', attribs: { lang: 'fr' }, lists: [{ id: 2, name: 'L2' }, { id: 1, name: 'L1' }], clicks: 5, hardBounces: 2, complaints: 1,
  });
  const results = [
    {
      kind: 'set', brand: 'alpha', name: 'C3', ids: [3, 1], campaigns: [running, member(1)],
    },
    {
      kind: 'campaign', brand: null, name: 'C2', ids: [2], campaigns: [member(2)],
    },
    {
      kind: 'series', brand: 'alpha', code: 'BF', name: 'C5', ids: [5, 4], sets: [{ name: 'C5', step: 1, ids: [5, 4] }], campaigns: [member(5), member(4)],
    },
  ];
  const flat = flattenGroups(results);
  assert.equal(flat.length, 3);
  assert.equal(flat[0].group, true);
  assert.equal(flat[1], results[1].campaigns[0]); // a singleton is the unmodified row
  assert.equal(flat[2].group, true);
  // Members follow their group row only when expanded, as the unmodified server rows.
  const open = flattenGroups(results, new Set([flat[0].key]));
  assert.equal(open.length, 5);
  assert.equal(open[1], running);
  assert.equal(open[2], results[0].campaigns[1]);
  // The group row's view.
  const v = flat[0];
  assert.equal(v.brand, 'alpha');
  assert.deepEqual(v.memberIds, [3, 1]);
  assert.deepEqual(v.langs, ['en', 'fr']);
  assert.deepEqual(v.lists.map((l) => l.id), [2, 1]);
  assert.equal(v.startedAt, '2026-11-01T00:00:00Z');
  assert.equal(v.sent, 20);
  assert.equal(v.views, 4);
  // Review S6 -- every summed Stats field.
  assert.equal(v.clicks, 6);
  assert.equal(v.hardBounces, 2);
  assert.equal(v.complaints, 1);
  assert.deepEqual(v.statusSummary, [{ status: 'running', n: 1 }, { status: 'finished', n: 1 }]);
  assert.equal(flat[2].code, 'BF');
  // G5 amendment: a send row (set) carrying a Code shows it with its Step.
  const stepRow = flattenGroups([{
    kind: 'set', brand: 'alpha', code: 'BF', step: 2, name: 'C7', ids: [7, 6], campaigns: [member(7), member(6)],
  }])[0];
  assert.equal(stepRow.code, 'BF');
  assert.equal(stepRow.step, 2);
  assert.deepEqual(groupAnalyticsRoute(v), { name: 'campaignAnalytics', query: { id: [3, 1] } });
  // CAMPAIGN-GROUP-RENAME-SPEC S1 (replaces CAMPAIGN-GROUP-MANAGE M1) -- Rename, Start, Pause,
  // Schedule, Cancel, Preview, Analytics and Delete act; Resume is gone; Clone "Not available for a
  // group"; Rename is first; an enabled entry's hover is its label; no entry uses
  // campaigns.group.later and en.json no longer has it. CAMPAIGN-INSPECT-ROW F5: Inspect left the
  // glyph row (the inspection row's AI glyph).
  assert.deepEqual(
    GROUP_ACTIONS.filter((a) => a.enabled).map((a) => a.action).sort(),
    ['analytics', 'cancel', 'delete', 'pause', 'preview', 'rename', 'schedule', 'start'],
  );
  assert.deepEqual(
    GROUP_ACTIONS.filter((a) => !a.enabled).map((a) => [a.action, a.tip]),
    [['clone', 'campaigns.group.notForGroups']],
  );
  GROUP_ACTIONS.filter((a) => a.enabled).forEach((a) => assert.equal(a.tip, a.label, a.action));
  assert.deepEqual(
    GROUP_ACTIONS.map((a) => a.action).sort(),
    ['analytics', 'cancel', 'clone', 'delete', 'pause', 'preview', 'rename', 'schedule', 'start'],
  );
  assert.equal(GROUP_ACTIONS[0].action, 'rename');
  assert.equal(GROUP_ACTIONS[0].icon, 'pencil-outline');
  assert.equal(GROUP_ACTIONS.find((a) => a.action === 'inspect'), undefined);
  GROUP_ACTIONS.forEach((a) => assert.notEqual(a.tip, 'campaigns.group.later', a.action));
  assert.equal(JSON.parse(read('../../i18n/en.json'))['campaigns.group.later'], undefined);

  // memberRows: every member, collapsed or not; a running member of a collapsed group is displayed-running.
  assert.deepEqual(memberRows(results).map((c) => c.id), [3, 1, 2, 5, 4]);
  assert.ok(memberRows(results).some((c) => c.status === 'running' && !c.evergreen));
  // Ungrouped: the rows themselves.
  const plain = [member(9), member(8)];
  assert.equal(memberRows(plain), plain);
  assert.equal(flattenGroups(plain), plain);
  assert.deepEqual(memberRows(null), []);
  // The Status cell's attributes: a group row has no id (upstream tdID threw on it -- G5, "Nothing
  // here"); a member row keeps upstream's data-id.
  assert.deepEqual(statusTdAttrs(flat[0]), {});
  assert.deepEqual(statusTdAttrs(open[1]), { 'data-id': '3' });
  // G5 amendment -- the group send line sums what each member row shows.
  const ts = (c) => (c.audience === undefined ? null : { count: c.audience - (c.skip || 0) });
  const st = (c) => (c.pending ? 'pending' : null);
  const fin = (id, sent) => ({ id, sent, toSend: sent });
  const draft = (id, audience, extra = {}) => ({
    id, sent: 0, toSend: 0, audience, ...extra,
  });
  const live = { 3: { sent: 40, toSend: 100 } };
  const line = (rows) => {
    const l = groupSendLine(rows, { toSendOf: ts, stateOf: st, statsOf: (c) => live[c.id] || c });
    return [l.label, l.sent, l.total, l.state];
  };
  assert.deepEqual(line([fin(1, 342), fin(2, 2260)]), ['sent', 2602, 2602, null]);
  assert.deepEqual(line([draft(1, 337), draft(2, 2010, { skip: 1 })]), ['toSend', 0, 2346, null]);
  // Mixed: the drafts' To send joins the denominator; a running member reads the live poll.
  const running3 = { id: 3, sent: 0, toSend: 0 };
  assert.deepEqual(line([fin(1, 10), draft(2, 50), running3]), ['sent', 50, 160, null]);
  assert.deepEqual(line([draft(1, 5, { pending: true }), fin(2, 9)]), ['sent', 9, 9, 'pending']);
  assert.deepEqual(line([draft(1, 5, { pending: true })]), ['toSend', 0, 0, 'pending']);
  // Evergreen members: Sent alone, never a denominator.
  const ever = {
    id: 1, evergreen: true, sent: 7, toSend: 99, audience: 3,
  };
  assert.deepEqual(line([ever]), ['sent', 7, null, null]);
  // The page renders the guarded cell, never upstream's tdID on a group-capable table.
  // The page reads memberRows for the poll and the clone names.
  const page = read('./views/Campaigns.vue');
  assert.ok(!page.includes(':td-attrs="$utils.tdID"'));
  assert.match(page, /:td-attrs="statusTdAttrs"/);
  // G5 amendment -- the group toggle is the standard +/- box (the icon subset has no chevron-down,
  // so an expanded group drew nothing), and the switch shows no caption line beside it.
  assert.match(page, /<button type="button" class="expand-btn is-inline"[^>]*data-cy="group-toggle"/);
  assert.ok(!page.includes('chevron-down'));
  assert.match(page, /:set="line = groupSendLine\(props\.row\)"/);
  // G5 Step 4 -- a group row's disabled glyph keeps pointer events (upstream's [data-disabled] sets
  // pointer-events: none, which suppressed its hover).
  const groupActions = page.slice(page.indexOf('data-cy="group-actions"'), page.indexOf('<div v-else>', page.indexOf('data-cy="group-actions"')));
  assert.ok(!groupActions.includes('data-disabled'));
  assert.match(groupActions, /class="group-disabled"/);
  const css = read('./assets/style.scss');
  const rule = /\.actions a\.group-disabled \{([^}]*)\}/.exec(css);
  assert.ok(rule && !rule[1].includes('pointer-events'));
  // G5 amendment -- Campaign mode skips the audience count and fills To send after the rows land.
  // (CAMPAIGN-GROUP-ACTIONS-SPEC D4: the fetch now returns its data for the group modal.)
  // (CAMPAIGN-INSPECT-ROW-SPEC D3/D7: both fetches land through one `landed`, which fills To send.)
  assert.match(page, /getCampaignGroups\(\{ \.\.\.params, no_audience: true \}\)\.then\(landed, failed\)/);
  assert.match(page, /const landed = \(data\) => \{[^}]*this\.fillAudiences\(\);[^}]*return data;/);
  const toggle = read('./components/CampaignModeToggle.vue');
  assert.ok(!toggle.includes('campaign-mode-note'));
  assert.match(toggle, /:title="noteText \|\| /);
  assert.match(page, /displayedRunning\(memberRows\(this\.campaigns\.results\)\)/);
  assert.match(page, /const stale = memberRows\(this\.campaigns\.results\)\.some\(/);
  assert.match(page, /let names = memberRows\(/);
  // Review S6 -- the page's group Views and Clicks carry the per-campaign hover (groupRateTip).
  const tip = page.slice(page.indexOf('groupRateTip(row, f) {'), page.indexOf('groupRateTip(row, f) {') + 300);
  assert.match(tip, /f\.field === 'views' \|\| f\.field === 'clicks'/);
  assert.match(tip, /this\.\$t\('analytics\.matrix\.perCampaign'\)/);
  assert.match(page, /:title="groupRateTip\(props\.row, f\)"/);
});

// I16 -- the picker's fill and labels.
test('pickerFill and pickerLabel', () => {
  const pick = (id, over) => ({
    id, name: `N${id}`, promoCode: null, promoStep: null, ...over,
  });
  const set = {
    kind: 'set', brand: 'ruze', name: 'Spring Sale', campaigns: [pick(3), pick(1)],
  };
  const series = {
    kind: 'series', brand: 'ruze', code: 'BF', name: 'Promo', sets: [{}, {}], campaigns: [pick(5, { promoCode: 'BF', promoStep: 1 }), pick(4)],
  };
  const single = {
    kind: 'campaign', brand: 'ruze', name: 'N7', campaigns: [pick(7, { promoCode: 'CM', promoStep: 2 })],
  };
  const labels = { nSteps: (n) => `${n} steps`, nCampaigns: (n) => `${n} campaigns` };
  // Review S4 -- a group row leads with its brand slug; a single campaign keeps its own label.
  assert.equal(pickerLabel(set, labels), 'ruze · Spring Sale · 2 campaigns');
  assert.equal(pickerLabel(series, labels), 'ruze · BF · 2 steps');
  assert.equal(pickerLabel({ ...series, brand: 'bnkd' }, labels), 'bnkd · BF · 2 steps');
  assert.equal(pickerLabel(single, labels), '#7: N7 · CM S2');
  assert.ok(!/language/i.test(pickerLabel(set, labels)));

  const existing = [{ id: 1, name: '#1: N1' }, { id: 9, name: '#9: N9' }];
  const out = pickerFill(existing, set);
  assert.deepEqual(out.map((c) => c.id), [1, 9, 3]);
  assert.equal(out[0], existing[0]); // existing chips keep their place and object
  assert.equal(out[2].name, '#3: N3');
  assert.deepEqual(existing.map((c) => c.id), [1, 9]); // not mutated
  assert.deepEqual(pickerFill([], series).map((c) => [c.id, c.name]), [[5, '#5: N5 · BF S1'], [4, '#4: N4']]);
  assert.deepEqual(pickerFill(out, set).map((c) => c.id), [1, 9, 3]);
});

// --- Integrations CAMPAIGN-GROUP-ACTIONS-SPEC I2-I7, I10, I11 -----------------------------------

// A Campaigns-page member row, camelCased as the API client delivers it.
const cm = (id, status, over = {}) => ({
  id,
  name: `C${id}`,
  status,
  type: 'regular',
  sendAt: null,
  evergreen: false,
  attribs: { lang: 'en' },
  lists: [{ id: 1, name: 'L1' }],
  ...over,
});
const CTX = {
  canSend: true, canManage: true, reviewEnabled: true, inspecting: new Set(),
};

test('I2: groupActionState -- Inspect per permission, gate, inspectable members', () => {
  const members = [
    cm(1, 'draft'), // gated, not passed -> inspectable
    cm(2, 'paused', { reviewPassed: true }), // accepted -> not inspectable
    cm(3, 'paused', { type: 'optin' }), // opt-in -> never inspectable
    cm(4, 'running'), // not gated
    cm(5, 'draft', { reviewPassed: false, sendAt: '2026-12-24T00:00:00Z' }), // gated draft with send_at -> inspectable
  ];
  const st = groupActionState('inspect', members, CTX);
  assert.equal(st.enabled, true);
  assert.equal(st.tip, 'campaigns.group.inspectAll');
  assert.deepEqual(st.eligible, [1, 5]);
  assert.deepEqual(st.skipped, [{ id: 2, reason: 'accepted' }, { id: 3, reason: 'notGated' }, { id: 4, reason: 'notGated' }]);
  assert.deepEqual(st.blocked, []);
  // No manage permission: disabled with the permission hover, nothing eligible.
  const noPerm = groupActionState('inspect', members, { ...CTX, canManage: false });
  assert.deepEqual([noPerm.enabled, noPerm.tip, noPerm.eligible], [false, 'campaigns.group.noPermission', []]);
  // Gate off: reviewOff.
  const off = groupActionState('inspect', members, { ...CTX, reviewEnabled: false });
  assert.deepEqual([off.enabled, off.tip, off.eligible], [false, 'campaigns.group.reviewOff', []]);
  // Nothing inspectable (accepted, opt-in, finished): noneToInspect.
  const none = groupActionState('inspect', [members[1], members[2], cm(6, 'finished')], CTX);
  assert.deepEqual([none.enabled, none.tip, none.eligible], [false, 'campaigns.group.noneToInspect', []]);
  assert.equal(isInspectable(cm(7, 'draft', { type: 'optin' }), true), false);
  assert.equal(isInspectable(cm(7, 'draft'), false), false);
  // Inspect is never blocked by canSend.
  assert.equal(groupActionState('inspect', members, { ...CTX, canSend: false }).enabled, true);
});

test('I2: groupActionState -- Start and Pause per permission and mixed statuses', () => {
  const members = [
    cm(1, 'paused', { reviewPassed: true }),
    cm(2, 'draft', { reviewPassed: true }),
    cm(3, 'draft', { reviewPassed: true, sendAt: '2026-12-24T00:00:00Z' }), // would Schedule: skipped
    cm(4, 'running'),
    cm(5, 'finished'),
    cm(6, 'scheduled'),
    cm(7, 'cancelled'),
  ];
  const st = groupActionState('start', members, CTX);
  assert.equal(st.enabled, true);
  assert.equal(st.tip, 'campaigns.start');
  assert.deepEqual(st.eligible, [1, 2]);
  assert.deepEqual(st.blocked, []);
  assert.deepEqual(st.skipped, [
    { id: 3, reason: 'draftSendAt' }, { id: 4, reason: 'running' }, { id: 5, reason: 'finished' },
    { id: 6, reason: 'scheduled' }, { id: 7, reason: 'cancelled' },
  ]);
  const noSend = groupActionState('start', members, { ...CTX, canSend: false });
  assert.deepEqual([noSend.enabled, noSend.tip, noSend.eligible], [false, 'campaigns.group.noPermission', []]);
  // Start needs no manage permission.
  assert.equal(groupActionState('start', members, { ...CTX, canManage: false }).enabled, true);
  const none = groupActionState('start', [members[2], members[3], members[4]], CTX);
  assert.deepEqual([none.enabled, none.tip, none.eligible], [false, 'campaigns.group.noneToStart', []]);

  const pause = groupActionState('pause', members, CTX);
  assert.deepEqual([pause.enabled, pause.tip, pause.eligible, pause.blocked], [true, 'campaigns.pause', [4], []]);
  assert.equal(pause.skipped.length, 6);
  const pauseNoSend = groupActionState('pause', members, { ...CTX, canSend: false });
  assert.deepEqual([pauseNoSend.enabled, pauseNoSend.tip], [false, 'campaigns.group.noPermission']);
  const pauseNone = groupActionState('pause', [members[0], members[4]], CTX);
  assert.deepEqual([pauseNone.enabled, pauseNone.tip], [false, 'campaigns.group.noneToPause']);

  // The static glyph keeps its table hover (CAMPAIGN-GROUP-RENAME S1: Clone only).
  assert.deepEqual([groupActionState('clone', members, CTX).enabled, groupActionState('clone', members, CTX).tip], [false, 'campaigns.group.notForGroups']);
  assert.equal(reasonKey('draftSendAt'), 'campaigns.group.reason.draftSendAt');
  assert.equal(reasonKey('running'), 'campaigns.status.running');
  const en = JSON.parse(read('../../i18n/en.json'));
  ['noPermission', 'reviewOff', 'noneToInspect', 'noneToStart', 'noneToPause', 'inspectStarted', 'filterOn',
    'duplicateLang', 'resumeBacklog', 'reason.draftSendAt', 'reason.notAccepted', 'reason.inspecting', 'reason.accepted',
    'reason.notGated', 'result.started', 'result.resumed',
    'result.paused', 'inspectAll', 'changed'].forEach((k) => assert.ok(en[`campaigns.group.${k}`], k));
  assert.equal(en['campaigns.group.phase2'], undefined);
});

// CAMPAIGN-INSPECT-ROW F9 -- the chip strip's keys and functions, and the row glyph's "Open to
// inspect", are gone with no remaining reference in the frontend.
test('F9: the retired strip keys, functions and openToInspect have no remaining reference', () => {
  const en = JSON.parse(read('../../i18n/en.json'));
  const retiredKeys = ['campaigns.group.chip.running', 'campaigns.group.chip.failed', 'campaigns.group.chip.ready',
    'campaigns.group.chip.open', 'campaigns.group.chipHelp', 'campaigns.review.openToInspect'];
  retiredKeys.forEach((k) => assert.equal(en[k], undefined, k));
  assert.equal(Object.keys(en).filter((k) => k.startsWith('campaigns.group.chip')).length, 0);
  ['inspectChip', 'stripIds'].forEach((f) => assert.equal(campaignGroups[f], undefined, f));
  const sources = [];
  const walk = (dir) => readdirSync(new URL(dir, import.meta.url)).forEach((f) => {
    const p = `${dir}${f}`;
    if (statSync(new URL(p, import.meta.url)).isDirectory()) {
      walk(`${p}/`);
    } else if (/\.(vue|mjs|js)$/.test(f) && !/\.test\.mjs$/.test(f)) {
      sources.push([p, read(p)]);
    }
  });
  walk('./');
  sources.forEach(([p, src]) => {
    ['campaigns.group.chip', 'chipHelp', 'openToInspect', 'inspectChip', 'stripIds', 'stripOf', 'chipState', 'chipType',
      'chipLang', 'chipTitle', 'group-inspect-strip', 'btn-open-inspect'].forEach((name) => {
      assert.ok(!src.includes(name), `${p} still references ${name}`);
    });
  });
});

test('I3: the Start preflight is all-or-nothing', () => {
  const members = [
    cm(1, 'paused', { reviewPassed: true }),
    cm(2, 'paused', { reviewPassed: false }), // not accepted -> blocked
    cm(3, 'draft'), // review_passed absent -> blocked
    cm(4, 'paused', { reviewPassed: true }), // accepted but still inspecting -> blocked
    cm(5, 'draft', { type: 'optin' }), // opt-in with the gate on -> ready
  ];
  const st = groupActionState('start', members, { ...CTX, inspecting: new Set([4]) });
  assert.deepEqual(st.eligible, [1, 2, 3, 4, 5]);
  assert.deepEqual(st.blocked, [
    { id: 2, reason: 'notAccepted' }, { id: 3, reason: 'notAccepted' }, { id: 4, reason: 'inspecting' },
  ]);
  assert.equal(confirmable(st), false);
  assert.equal(isReady(members[4], true), true);
  // Gate off: none blocked.
  const off = groupActionState('start', members, { ...CTX, reviewEnabled: false });
  assert.deepEqual(off.blocked, []);
  assert.equal(confirmable(off), true);
  // All accepted: confirmable.
  const ok = groupActionState('start', [members[0], members[4]], CTX);
  assert.deepEqual(ok.blocked, []);
  assert.equal(confirmable(ok), true);
  assert.equal(confirmable(groupActionState('start', [cm(9, 'finished')], CTX)), false);
  // The modal's sections: will = eligible minus blocked; blocked and skipped in member order.
  const sec = modalSections([...members, cm(6, 'running')], st);
  assert.deepEqual(sec.will.map((c) => c.id), [1, 5]);
  assert.deepEqual(sec.blocked.map((b) => [b.member.id, b.reason]), [[2, 'notAccepted'], [3, 'notAccepted'], [4, 'inspecting']]);
});

// --- Integrations CAMPAIGN-INSPECT-ROW-SPEC F2, F3, F8 -------------------------------------------

const latestOf = (status) => ({ review: { status } });
const ov = (over = {}) => ({
  startFailed: false, message: '', latest: null, ...over,
});
const SERVER_STATES = ['none', 'running', 'edited', 'blocked', 'failed', 'passed'];

test('F2: displayedState -- overlay running > server passed > overlay failed > server state > none', () => {
  // The overlay's running: every entry not refused -- not yet read, read running, or settled and
  // waiting for the refetch (Stage 4 R1: never back to the pre-click server state).
  assert.equal(overlayRunning(ov()), true);
  assert.equal(overlayRunning(ov({ latest: latestOf('running') })), true);
  assert.equal(overlayRunning(ov({ latest: latestOf('complete') })), true);
  assert.equal(overlayRunning(ov({ latest: latestOf('failed') })), true);
  assert.equal(overlayRunning(ov({ startFailed: true })), false);
  assert.equal(overlayRunning(null), false);
  // The overlay's failed: a refused start or a failed read only (Stage 4 R3: a failed RUN settles
  // and is read from the server after the refetch).
  assert.equal(overlayFailed(ov({ startFailed: true })), true);
  assert.equal(overlayFailed(ov({ latest: latestOf('failed') })), false);
  assert.equal(overlayFailed(ov({ latest: latestOf('complete') })), false);
  assert.equal(overlayFailed(undefined), false);
  assert.equal(overlaySettled(ov({ latest: latestOf('failed') })), true);
  SERVER_STATES.forEach((s) => {
    // 1. overlay running wins over everything, the server's passed included.
    assert.equal(displayedState(s, ov()), 'running', `${s} + overlay running`);
    assert.equal(displayedState(s, ov({ latest: latestOf('running') })), 'running', `${s} + overlay latest running`);
    // 2/3. the server's passed outranks a sticky overlay failure; any other server state does not.
    const failed = displayedState(s, ov({ startFailed: true }));
    assert.equal(failed, s === 'passed' ? 'passed' : 'failed', `${s} + overlay failed`);
    // A settled entry (complete or failed run) reads running until the refetch drops it (Stage 4 R1).
    assert.equal(displayedState(s, ov({ latest: latestOf('failed') })), 'running', `${s} + settled failed`);
    assert.equal(displayedState(s, ov({ latest: latestOf('complete') })), 'running', `${s} + settled`);
    // 4. no overlay: the server's state.
    assert.equal(displayedState(s, null), s, `${s} alone`);
  });
  // 5. absent server state -> none.
  assert.equal(displayedState(undefined, null), 'none');
  assert.equal(displayedState(undefined, ov({ startFailed: true })), 'failed');
});

test('F3: groupInspectState -- first of running, failed, blocked, edited, none, passed; passed only when all', () => {
  assert.equal(groupInspectState(['passed', 'passed']), 'passed');
  assert.equal(groupInspectState(['passed', 'none']), 'none');
  assert.equal(groupInspectState(['passed', 'edited', 'none']), 'edited');
  assert.equal(groupInspectState(['none', 'blocked', 'edited']), 'blocked');
  assert.equal(groupInspectState(['blocked', 'failed', 'passed']), 'failed');
  assert.equal(groupInspectState(['failed', 'running', 'passed']), 'running');
  assert.equal(groupInspectState(['passed', undefined]), 'none'); // absent reads none
  assert.equal(groupInspectState([]), 'none');
  // Every pair follows the order.
  const order = ['running', 'failed', 'blocked', 'edited', 'none', 'passed'];
  order.forEach((a, i) => order.forEach((b, j) => {
    assert.equal(groupInspectState([a, b]), order[Math.min(i, j)], `${a}+${b}`);
  }));
});

test('F8: refetchOnReturn -- no refetch when gone, hidden or in flight', () => {
  assert.equal(refetchOnReturn(false, 'visible', false), true);
  assert.equal(refetchOnReturn(true, 'visible', false), false);
  assert.equal(refetchOnReturn(false, 'hidden', false), false);
  assert.equal(refetchOnReturn(false, 'visible', true), false);
  assert.equal(refetchOnReturn(true, 'hidden', true), false);
});

test('F8: the poll set is the displayed-running ids, the server running included; ctx.inspecting is the same set', () => {
  const rows = [
    cm(1, 'draft', { reviewState: 'none' }), // overlay pending start -> running
    cm(2, 'paused', { reviewState: 'running' }), // server running (campaign page / another user), no overlay
    cm(3, 'draft', { reviewState: 'passed' }), // overlay failed, server passed -> passed
    cm(4, 'draft', { reviewState: 'blocked' }), // nothing running
    cm(5, 'draft', { reviewState: 'running' }), // server running, a poll read saw it end -> awaits the refetch
    cm(6, 'draft', { reviewState: 'none' }), // start refused -> failed
    cm(7, 'finished', { reviewState: 'edited' }), // overlay latest running
  ];
  const overlay = {
    1: ov(),
    3: ov({ startFailed: true }),
    5: ov({ latest: latestOf('complete') }),
    6: ov({ startFailed: true, message: 'nope' }),
    7: ov({ latest: latestOf('running') }),
  };
  assert.deepEqual(displayedRunningIds(rows, overlay), [1, 2, 5, 7]);
  assert.deepEqual(pollIds(rows, overlay), [1, 2, 7]);
  assert.equal(overlaySettled(overlay[5]), true);
  assert.equal(overlaySettled(overlay[1]), false);
  assert.equal(overlaySettled(overlay[6]), false);
  assert.deepEqual(settledIds(overlay), [5]);
  // Stage 4 R1: an overlay-started run whose read saw it complete (server still `none`) stays
  // displayed running -- and its click opens, never a second start -- until the refetch.
  const done = { 1: ov({ latest: latestOf('complete') }) };
  assert.deepEqual(displayedRunningIds([rows[0]], done), [1]);
  assert.deepEqual(pollIds([rows[0]], done), []);
  assert.deepEqual(settledIds(done), [1]);
  // Stage 4b B2: a landed fetch drops only the ids settled when it was SENT and still settled now.
  const now = {
    1: ov({ latest: latestOf('complete') }), // settled at send and now -> dropped
    2: ov({ latest: latestOf('failed') }), // settled only after the send -> kept for the next fetch
    3: ov(), // settled at send, re-clicked (pending) since -> kept
  };
  assert.deepEqual(supersededIds([1, 3], now), [1]);
  assert.deepEqual(supersededIds([], now), []);
  assert.deepEqual(supersededIds(undefined, now), []);
  // groupActionState's ctx.inspecting is the displayed-running set: Start blocks those members.
  const startable = rows.map((c) => ({ ...c, status: 'paused', reviewPassed: true }));
  const st = groupActionState('start', startable, { ...CTX, inspecting: new Set(displayedRunningIds(rows, overlay)) });
  assert.deepEqual(st.blocked.map((b) => b.id), [1, 2, 5, 7]);
  // Nothing running -> nothing polled.
  assert.deepEqual(pollIds([cm(9, 'draft', { reviewState: 'passed' })], {}), []);
  assert.deepEqual(pollIds(null, null), []);
});

const httpErr = (status, message) => Object.assign(new Error(`status ${status}`), { response: { status, data: { message } } });

test('I5: runGroupInspect -- one quiet start per inspectable member; 409 running, 503 failed', async () => {
  const calls = [];
  const stub = {
    startCampaignReview: async (id, opts) => {
      calls.push([id, opts]);
      if (id === 2) throw httpErr(409, 'An inspection of this campaign is already running.');
      if (id === 3) throw httpErr(503, 'Campaign review is not configured.');
      return { id };
    },
  };
  const members = [
    cm(1, 'draft'), cm(2, 'paused'), cm(3, 'draft'),
    cm(4, 'paused', { reviewPassed: true }), cm(5, 'draft', { type: 'optin' }), cm(6, 'running'),
  ];
  const out = await runGroupInspect(members, stub, { reviewEnabled: true });
  assert.deepEqual(calls, [[1, { quiet: true }], [2, { quiet: true }], [3, { quiet: true }]]);
  assert.deepEqual(out, [
    { id: 1, failed: false, message: '' },
    { id: 2, failed: false, message: '' },
    { id: 3, failed: true, message: 'Campaign review is not configured.' },
  ]);
  // As recorded in the overlay (CAMPAIGN-INSPECT-ROW D3): a 409 reads running, a refusal failed.
  assert.equal(displayedState('none', { startFailed: out[1].failed, latest: null }), 'running');
  assert.equal(displayedState('none', { startFailed: out[2].failed, latest: null }), 'failed');
  // Gate off (or absent): nothing starts.
  calls.length = 0;
  assert.deepEqual(await runGroupInspect(members, stub, { reviewEnabled: false }), []);
  assert.deepEqual(await runGroupInspect(members, stub), []);
  assert.deepEqual(calls, []);
});

test('I6: runGroupStatus -- the snapshotted ids, quiet, sequential, every one attempted', async () => {
  const calls = [];
  let inFlight = 0;
  let maxInFlight = 0;
  const stub = {
    changeCampaignStatus: async (id, status, opts) => {
      calls.push([id, status, opts]);
      inFlight += 1;
      maxInFlight = Math.max(maxInFlight, inFlight);
      await new Promise((r) => { setTimeout(r, 1); });
      inFlight -= 1;
      if (id === 2) throw httpErr(400, 'The campaign has no passing inspection.');
      return { id, status, warnings: id === 3 ? ['Gmail may clip this email'] : undefined };
    },
  };
  const snapshot = [1, 2, 3];
  const run = runGroupStatus(snapshot, 'running', stub);
  snapshot.push(4); // a list change after the snapshot changes nothing
  snapshot[0] = 99;
  const out = await run;
  assert.deepEqual(calls, [[1, 'running', { quiet: true }], [2, 'running', { quiet: true }], [3, 'running', { quiet: true }]]);
  assert.equal(maxInFlight, 1);
  assert.deepEqual(out, [
    {
      id: 1, ok: true, warnings: [], message: '',
    },
    {
      id: 2, ok: false, warnings: [], message: 'The campaign has no passing inspection.',
    },
    {
      id: 3, ok: true, warnings: ['Gmail may clip this email'], message: '',
    },
  ]);
  assert.equal(outcomeKey('paused', 'running'), 'resumed');
  assert.equal(outcomeKey('draft', 'running'), 'started');
  assert.equal(outcomeKey('running', 'paused'), 'paused');
  const p = await runGroupStatus([7], 'paused', stub);
  assert.deepEqual(calls.at(-1), [7, 'paused', { quiet: true }]);
  assert.equal(p[0].ok, true);
});

test('I7: reviewLinkAttrs -- the campaignReview route, no run/base, a new window with no opener', () => {
  const seen = [];
  const router = {
    resolve: (loc) => {
      seen.push(loc);
      return { href: `/admin/campaigns/${loc.params.id}/review` };
    },
  };
  const attrs = reviewLinkAttrs(42, router);
  assert.deepEqual(attrs, { href: '/admin/campaigns/42/review', target: '_blank', rel: 'noopener' });
  assert.equal(seen[0].name, 'campaignReview');
  assert.equal(seen[0].query, undefined);
  assert.ok(!/[?&](run|base)=/.test(attrs.href));
});

test('I10: the resume-backlog line iff a startable member is a paused evergreen', () => {
  assert.equal(resumeBacklog([cm(1, 'paused', { evergreen: true })]), true);
  assert.equal(resumeBacklog([cm(1, 'paused'), cm(2, 'draft', { evergreen: true })]), false);
  assert.equal(resumeBacklog([cm(1, 'running', { evergreen: true }), cm(2, 'finished', { evergreen: true })]), false);
  assert.equal(resumeBacklog([]), false);
});

test('I11: duplicateLangPairs names startable members sharing a language and a list', () => {
  // CAMPAIGN-GROUP-RENAME-SPEC D7 (S3): duplicateLangPairs reads the members it is given; the caller
  // passes the action's eligible members -- here Start's, as Campaigns.vue does.
  const startPairs = (members) => duplicateLangPairs(eligibleMembers(members, groupActionState('start', members, CTX)));
  const a = cm(1, 'draft');
  const b = cm(2, 'paused', { lists: [{ id: 9, name: 'L9' }, { id: 1, name: 'L1' }] });
  const pairs = startPairs([a, b, cm(3, 'draft', { attribs: { lang: 'es' } })]);
  assert.equal(pairs.length, 1);
  assert.deepEqual([pairs[0].a.id, pairs[0].b.id, pairs[0].lang, pairs[0].list.id], [1, 2, 'en', 1]);
  // Different lists, different languages, or a non-startable member: none.
  assert.deepEqual(startPairs([a, cm(2, 'draft', { lists: [{ id: 2, name: 'L2' }] })]), []);
  assert.deepEqual(startPairs([a, cm(2, 'draft', { attribs: { lang: 'de' } })]), []);
  assert.deepEqual(startPairs([a, cm(2, 'running'), cm(3, 'finished')]), []);
  assert.deepEqual(startPairs([a, cm(2, 'draft', { sendAt: '2026-12-24T00:00:00Z' })]), []);
  // Three sharing: every pair.
  assert.equal(startPairs([a, cm(2, 'draft'), cm(3, 'paused')]).length, 3);
});

test('D4 helpers: filterOn, memberToSend, freshGroupMembers', () => {
  assert.equal(filterOn({ query: 'x' }), false);
  assert.equal(filterOn({ query: '' }), false);
  assert.equal(filterOn({ query: '', list_id: [3] }), true);
  assert.equal(filterOn({ query: '', lang: 'en' }), true);
  assert.equal(filterOn({ query: '', status: 'paused' }), true);
  // Stage 4 R4: the kind pill alone is not a filter.
  assert.equal(filterOn({ query: '', evergreen: false }), false);
  assert.equal(filterOn({ query: '', evergreen: true }), false);

  assert.equal(memberToSend(cm(1, 'paused', { evergreen: true })), null);
  assert.deepEqual(memberToSend(cm(1, 'draft', { audiencePending: true })), { state: 'pending', count: null });
  assert.deepEqual(memberToSend(cm(1, 'draft', { audienceUnknown: true })), { state: 'unknown', count: null });
  assert.deepEqual(memberToSend(cm(1, 'draft', { audience: 120 })), { state: null, count: 120 });
  assert.deepEqual(memberToSend(cm(1, 'paused', { toSend: 80 })), { state: null, count: 80 });

  const g = (kind, ids) => ({ kind, campaigns: ids.map((id) => cm(id, 'paused')) });
  const results = [g('set', [5, 4]), g('campaign', [3]), g('set', [8, 7, 6])];
  assert.deepEqual(freshGroupMembers(results, 'set:8').map((c) => c.id), [8, 7, 6]);
  // Stage 4 R3: a changed key opens nothing -- never the row sharing the most former members.
  assert.equal(freshGroupMembers(results, 'set:2'), null);
  assert.equal(freshGroupMembers([cm(1, 'draft')], 'set:1'), null);
});

// --- Integrations CAMPAIGN-GROUP-MANAGE-SPEC M2-M10, M13 ---------------------------------------

const enJson = () => JSON.parse(read('../../i18n/en.json'));

test('M2: groupActionState(cancel) -- running and paused only; stillScheduled; permission; none', () => {
  const members = [
    cm(1, 'running'),
    cm(2, 'paused'),
    cm(3, 'draft'),
    cm(4, 'finished'),
    cm(5, 'cancelled'),
    cm(6, 'scheduled'),
    cm(7, 'draft', { sendAt: '2026-12-24T00:00:00Z' }),
  ];
  const st = groupActionState('cancel', members, CTX);
  assert.equal(st.enabled, true);
  assert.equal(st.tip, GROUP_ACTIONS.find((a) => a.action === 'cancel').tip);
  assert.deepEqual(st.eligible, [1, 2]);
  assert.deepEqual(st.blocked, []);
  assert.deepEqual(st.skipped, [
    { id: 3, reason: 'draft' }, { id: 4, reason: 'finished' }, { id: 5, reason: 'cancelled' },
    { id: 6, reason: 'stillScheduled' }, { id: 7, reason: 'stillScheduled' },
  ]);
  // stillScheduled reads in danger colour, with its own key; the status reasons read as the status.
  assert.equal(reasonKey('stillScheduled'), 'campaigns.group.stillScheduled');
  assert.equal(reasonDanger('stillScheduled'), true);
  assert.equal(reasonDanger('finished'), false);
  assert.equal(reasonKey('finished'), 'campaigns.status.finished');
  const noSend = groupActionState('cancel', members, { ...CTX, canSend: false });
  assert.deepEqual([noSend.enabled, noSend.tip, noSend.eligible], [false, 'campaigns.group.noPermission', []]);
  const none = groupActionState('cancel', [members[2], members[3], members[5]], CTX);
  assert.deepEqual([none.enabled, none.tip, none.eligible], [false, 'campaigns.group.noneToCancel', []]);
  // Cancellable is exactly the server's rule: running or paused.
  ['running', 'paused'].forEach((s) => assert.equal(isCancellable(cm(1, s)), true, s));
  ['draft', 'scheduled', 'finished', 'cancelled'].forEach((s) => assert.equal(isCancellable(cm(1, s)), false, s));
});

test('M3: groupActionState(delete) -- all but running/scheduled; two reasons; canManage; none', () => {
  const members = [
    cm(1, 'running'),
    cm(2, 'paused'),
    cm(3, 'draft'),
    cm(4, 'finished', { sent: 10 }),
    cm(5, 'cancelled'),
    cm(6, 'scheduled'),
    cm(7, 'draft', { sendAt: '2026-12-24T00:00:00Z' }),
  ];
  const st = groupActionState('delete', members, CTX);
  assert.equal(st.enabled, true);
  assert.equal(st.tip, GROUP_ACTIONS.find((a) => a.action === 'delete').tip);
  assert.deepEqual(st.eligible, [2, 3, 4, 5, 7]);
  assert.deepEqual(st.blocked, []);
  assert.deepEqual(st.skipped, [{ id: 1, reason: 'pauseOrCancelFirst' }, { id: 6, reason: 'unscheduleFirst' }]);
  assert.equal(reasonKey('pauseOrCancelFirst'), 'campaigns.group.pauseOrCancelFirst');
  assert.equal(reasonKey('unscheduleFirst'), 'campaigns.group.unscheduleFirst');
  const noManage = groupActionState('delete', members, { ...CTX, canManage: false });
  assert.deepEqual([noManage.enabled, noManage.tip, noManage.eligible], [false, 'campaigns.group.noPermission', []]);
  // A manage-only user (no campaigns:send) can Delete.
  const manageOnly = groupActionState('delete', members, { ...CTX, canSend: false });
  assert.deepEqual([manageOnly.enabled, manageOnly.eligible], [true, [2, 3, 4, 5, 7]]);
  const none = groupActionState('delete', [members[0], members[5]], CTX);
  assert.deepEqual([none.enabled, none.tip, none.eligible], [false, 'campaigns.group.noneToDelete', []]);
});

test('M4: groupActionState(preview) -- every member in member order; disabled with none', () => {
  const members = [cm(9, 'running'), cm(3, 'finished'), cm(5, 'draft')];
  const st = groupActionState('preview', members, { canSend: false, canManage: false });
  assert.deepEqual([st.enabled, st.eligible, st.skipped, st.blocked], [true, [9, 3, 5], [], []]);
  assert.equal(st.tip, GROUP_ACTIONS.find((a) => a.action === 'preview').tip);
  const empty = groupActionState('preview', [], CTX);
  assert.deepEqual([empty.enabled, empty.eligible], [false, []]);
});

test('M13: groupActionPlan -- one plan per modal action; null otherwise; the views read only the plan', async () => {
  const calls = [];
  const stub = {
    changeCampaignStatus: async (id, status, opts) => calls.push(['status', id, status, opts]),
    deleteCampaign: async (id, opts) => calls.push(['delete', id, opts]),
  };
  const want = {
    start: ['canSend', 'running'],
    pause: ['canSend', 'paused'],
    schedule: ['canSend', 'scheduled'],
    cancel: ['canSend', 'cancelled'],
    delete: ['canManage', null],
  };
  await Object.entries(want).reduce(async (prev, [action, [permission, status]]) => {
    await prev;
    const p = groupActionPlan(action);
    assert.deepEqual([p.action, p.permission, p.status], [action, permission, status], action);
    // The permission names a groupActionState ctx flag.
    assert.ok(Object.prototype.hasOwnProperty.call(CTX, p.permission), action);
    calls.length = 0;
    await p.run([4], stub);
    assert.deepEqual(calls, status ? [['status', 4, status, { quiet: true }]] : [['delete', 4, { quiet: true }]], action);
  }, Promise.resolve());
  // CAMPAIGN-GROUP-RENAME S3: Schedule has a plan; Rename keeps its own modal (no plan).
  ['inspect', 'preview', 'analytics', 'rename', 'clone', 'resume', '', undefined, 'toString', '__proto__']
    .forEach((a) => assert.equal(groupActionPlan(a), null, String(a)));
  // The outcome word is outcomeKey's for a status plan, `deleted` for Delete.
  assert.equal(groupActionPlan('start').outcome('paused'), 'resumed');
  assert.equal(groupActionPlan('start').outcome('draft'), 'started');
  assert.equal(groupActionPlan('pause').outcome('running'), 'paused');
  assert.equal(groupActionPlan('cancel').outcome('paused'), 'cancelled');
  assert.equal(groupActionPlan('delete').outcome('draft'), 'deleted');
  // Cancel and Delete are danger-styled with their irreversibility line; Cancel's way out is Close
  // (Stage 2 S3); CAMPAIGN-GROUP-RENAME S3: dupCheck (Start, Schedule), backlog (Start) and
  // showSendAt (Schedule) replace startChecks; only Delete the has-sent marker.
  const acts = ['start', 'pause', 'schedule', 'cancel', 'delete'];
  assert.deepEqual(acts.map((a) => groupActionPlan(a).danger), [false, false, false, true, true]);
  assert.equal(groupActionPlan('cancel').dismiss, 'globals.buttons.close');
  assert.deepEqual(acts.map((a) => groupActionPlan(a).dupCheck), [true, false, true, false, false]);
  assert.deepEqual(acts.map((a) => groupActionPlan(a).backlog), [true, false, false, false, false]);
  assert.deepEqual(acts.map((a) => groupActionPlan(a).showSendAt), [false, false, true, false, false]);
  acts.forEach((a) => assert.equal(groupActionPlan(a).startChecks, undefined, a));
  assert.deepEqual(acts.map((a) => groupActionPlan(a).markSent), [false, false, false, false, true]);
  assert.equal(groupActionPlan('schedule').outcome('draft'), 'scheduled');
  // Every key a plan names, and every result word, exists in en.json.
  const en = enJson();
  acts.forEach((a) => {
    const p = groupActionPlan(a);
    [p.title, p.will, p.button, p.dismiss, p.final, p.partial].filter(Boolean).forEach((k) => assert.ok(en[k], `${a}: ${k}`));
  });
  ['started', 'resumed', 'paused', 'scheduled', 'cancelled', 'deleted', 'renamed'].forEach((w) => assert.ok(en[`campaigns.group.result.${w}`], w));
  // The views take the action's permission, runner and words from the plan -- no action-name ternary.
  const page = read('./views/Campaigns.vue');
  const modal = read('./components/GroupActionModal.vue');
  [page, modal].forEach((src) => assert.doesNotMatch(src, /action === 'pause' \?/));
  assert.doesNotMatch(modal, /action === '/);
  assert.match(page, /const plan = groupActionPlan\(action\);\s*if \(!plan \|\| !this\.groupCtx\[plan\.permission\]\)/);
  assert.match(page, /m\.results = await m\.plan\.run\(m\.state\.eligible, this\.\$api\);/);
  assert.match(modal, /return this\.plan\.outcome\(this\.prevStatus\[r\.id\]\);/);
});

test('M5: runGroupDelete -- quiet deleteCampaign for the snapshot, sequential, all attempted; one shared loop', async () => {
  const calls = [];
  let inFlight = 0;
  let maxInFlight = 0;
  const stub = {
    deleteCampaign: async (id, opts) => {
      calls.push([id, opts]);
      inFlight += 1;
      maxInFlight = Math.max(maxInFlight, inFlight);
      await new Promise((r) => { setTimeout(r, 1); });
      inFlight -= 1;
      if (id === 2) throw httpErr(403, 'Permission denied');
      return true;
    },
  };
  const snapshot = [1, 2, 3];
  const run = runGroupDelete(snapshot, stub);
  snapshot.push(4);
  snapshot[0] = 99;
  const out = await run;
  assert.deepEqual(calls, [[1, { quiet: true }], [2, { quiet: true }], [3, { quiet: true }]]);
  assert.equal(maxInFlight, 1);
  assert.deepEqual(out, [
    { id: 1, ok: true, message: '' },
    { id: 2, ok: false, message: 'Permission denied' },
    { id: 3, ok: true, message: '' },
  ]);
  assert.deepEqual(resultWarnings(out[0]), []);
  assert.deepEqual(resultWarnings({ warnings: ['w'] }), ['w']);
  // Neither runner re-implements the loop: one await-in-loop, in the shared helper.
  const src = read('./campaignGroups.mjs');
  assert.equal((src.match(/no-await-in-loop/g) || []).length, 1);
  const body = (name) => src.slice(src.indexOf(`export async function ${name}(`), src.indexOf('\n}\n', src.indexOf(`export async function ${name}(`)));
  ['runGroupStatus', 'runGroupDelete'].forEach((n) => {
    assert.match(body(n), /await runSequential\(ids, /, n);
    assert.doesNotMatch(body(n), /\bfor \(/, n);
  });
});

test('M6: runGroupStatus(ids, cancelled) is quiet; outcomeKey(_, cancelled) is cancelled', async () => {
  const calls = [];
  const stub = { changeCampaignStatus: async (id, status, opts) => { calls.push([id, status, opts]); return {}; } };
  const out = await runGroupStatus([5, 6], 'cancelled', stub);
  assert.deepEqual(calls, [[5, 'cancelled', { quiet: true }], [6, 'cancelled', { quiet: true }]]);
  assert.deepEqual(out.map((r) => [r.id, r.ok, r.warnings]), [[5, true, []], [6, true, []]]);
  assert.equal(outcomeKey('running', 'cancelled'), 'cancelled');
  assert.equal(outcomeKey('paused', 'cancelled'), 'cancelled');
});

test('M8: the has-sent marker iff sent > 0', () => {
  assert.equal(hasSent(cm(1, 'finished', { sent: 1 })), true);
  assert.equal(hasSent(cm(1, 'finished', { sent: 2400 })), true);
  assert.equal(hasSent(cm(1, 'draft', { sent: 0 })), false);
  assert.equal(hasSent(cm(1, 'draft')), false);
  assert.equal(hasSent(null), false);
  // The modal shows it through the helper, on the plan's flag.
  const modal = read('./components/GroupActionModal.vue');
  assert.match(modal, /return this\.plan\.markSent && hasSent\(c\);/);
  assert.ok(enJson()['campaigns.group.hasSent']);
});

test('M9: the preview route -- built from member order; ids parsed back in order, junk and duplicates dropped', () => {
  const route = groupPreviewRoute([9, 3, 5]);
  assert.deepEqual(route, { name: GROUP_PREVIEW_ROUTE, query: { ids: '9,3,5' } });
  assert.deepEqual(parsePreviewIds(route.query.ids), [9, 3, 5]);
  assert.deepEqual(parsePreviewIds('4, 2,x,2,0,-1,1.5,,7,99999999999999999999,4'), [4, 2, 7]);
  assert.deepEqual(parsePreviewIds(['3,1', '1', '8']), [3, 1, 8]);
  assert.deepEqual(parsePreviewIds(undefined), []);
  assert.deepEqual(parsePreviewIds(''), []);
  // The glyph builds the route from groupActionState('preview').eligible (member order).
  const page = read('./views/Campaigns.vue');
  assert.match(page, /const st = groupActionState\('preview', this\.groupMembers\(row\), this\.groupCtx\);/);
  assert.match(page, /this\.\$router\.push\(groupPreviewRoute\(st\.eligible\)\)/);
  // The route: that name, in the campaigns group, declared before /campaigns/:id (Stage 2 S7).
  const router = read('./router/index.js');
  const at = router.indexOf("path: '/campaigns/group-preview'");
  assert.ok(at > -1);
  assert.match(router.slice(at, at + 200), new RegExp(`name: '${GROUP_PREVIEW_ROUTE}',\\s*meta: \\{ title: '[^']+', group: 'campaigns' \\}`));
  assert.ok(at < router.indexOf("path: '/campaigns/:id'"));
  assert.ok(at < router.indexOf("path: '/campaigns/:id/review'"));
  // The cards: one per id in order, an unreadable id kept (null); the group name from the first readable member.
  const pc = previewCards([4, 2, 7], [cm(7, 'paused', { name: 'Welcome' }), cm(2, 'running', { name: 'Welcome' })]);
  assert.equal(pc.name, 'Welcome');
  assert.deepEqual(pc.cards.map((c) => [c.id, c.campaign ? c.campaign.id : null]), [[4, null], [2, 2], [7, 7]]);
  assert.deepEqual(previewCards([1], []), { name: '', cards: [{ id: 1, campaign: null }] });
  assert.ok(enJson()['campaigns.group.previewUnavailable'].includes('{id}'));
});

test('M10: one preview card for both pages; the group preview grid matches the journey preview minimum', () => {
  const card = read('./components/PreviewCard.vue');
  // The card's helpers are journeyPreview.mjs's; it shows the campaign ID beside the name link.
  assert.match(card, /import \{[^}]*\bpreheaderOf\b[^}]*\bpreviewSrc\b[^}]*\bvisualOf\b[^}]*\} from '\.\.\/journeyPreview\.mjs'/s);
  assert.match(card, /data-cy="preview-card-id">\{\{ \$t\('globals\.fields\.id'\) \}\} \{\{ campaign\.id \}\}/);
  ['./views/JourneyPreview.vue', './views/CampaignGroupPreview.vue'].forEach((p) => {
    const src = read(p);
    assert.match(src, /import PreviewCard from '\.\.\/components\/PreviewCard\.vue';/, p);
    assert.match(src, /<preview-card\b/, p);
    // No copy of the card's body or helpers in either page.
    assert.doesNotMatch(src, /<iframe\b|preheaderOf|visualOf|previewSrc|class="jp-subject"/, p);
  });
  // The group grid's column minimum is the journey preview's (brandUsage.mjs::GUIDE_MIN_COLUMN).
  const css = read('./assets/style.scss');
  const m = /\.gp-cards \{[^}]*grid-template-columns: repeat\(auto-fit, minmax\((\d+)px, 1fr\)\)/.exec(css);
  assert.ok(m);
  assert.equal(Number(m[1]), GUIDE_MIN_COLUMN);
  // The page's one read is the quiet id-filtered request without the audience count.
  assert.match(read('./views/CampaignGroupPreview.vue'), /this\.\$api\.getCampaignAudiences\(this\.ids, \{ audience: false \}\)/);
  const apiSrc = read('./api/index.js');
  const at = apiSrc.indexOf('export const getCampaignAudiences = ');
  const blk = apiSrc.slice(at, apiSrc.indexOf('\nexport ', at + 1));
  assert.match(blk, /\.\.\.\(audience \? \{\} : \{ no_audience: true \}\)/);
  assert.match(blk, /disableToast: true/);
  assert.doesNotMatch(blk, /loading:|store:/);
});

test('M2/M3: every new reason and hover key exists in en.json', () => {
  const en = enJson();
  ['noneToCancel', 'noneToDelete', 'stillScheduled', 'pauseOrCancelFirst', 'unscheduleFirst', 'cancelFinal', 'deleteFinal',
    'hasSent', 'previewUnavailable'].forEach((k) => assert.ok(en[`campaigns.group.${k}`], k));
  ['stillScheduled', 'pauseOrCancelFirst', 'unscheduleFirst'].forEach((r) => assert.ok(en[reasonKey(r)], r));
});

// 2026-12-09 fix -- Buefy b-table slices rows client-side ((page-1)*perPage onward) whenever it holds
// more than per-page, even with backend-pagination: an expanded group on page 4 showed "Nothing here".
test('tablePaging: an expanded page is never sliced and the page count is unchanged', () => {
  // Buefy's own visibleData rule, applied to what the table is given.
  const visible = (rows, perPage, page) => (rows <= perPage ? rows : Math.max(0, Math.min(rows, page * perPage) - (page - 1) * perPage));
  const pages = (total, perPage) => Math.ceil(total / perPage);
  [1, 2, 4, 7].forEach((page) => {
    [20, 21, 25, 60].forEach((rows) => {
      const p = tablePaging(rows, 20, 131);
      assert.equal(visible(rows, p.perPage, page), rows, `page ${page}, ${rows} rows: every row shown`);
      assert.equal(pages(p.total, p.perPage), pages(131, 20), `page ${page}, ${rows} rows: 7 pages`);
    });
  });
  // At or under the page size: unchanged.
  assert.deepEqual(tablePaging(20, 20, 131), { perPage: 20, total: 131 });
  assert.deepEqual(tablePaging(3, 20, 3), { perPage: 20, total: 3 });
  // Non-numeric sizes pass through.
  assert.deepEqual(tablePaging(25, 'all', 131), { perPage: 'all', total: 131 });
  assert.deepEqual(tablePaging(25, undefined, undefined), { perPage: undefined, total: undefined });
});

test('D4 (amended 2026-12-09): language buttons in EN ES FR DE IT order, others after, ties in member order', () => {
  const m = (id, lang) => ({ id, attribs: lang === undefined ? {} : { lang } });
  const ids = (xs) => inspectButtonOrder(xs).map((c) => c.id);
  assert.deepEqual(ids([m(1, 'it'), m(2, 'de'), m(3, 'fr'), m(4, 'es'), m(5, 'en')]), [5, 4, 3, 2, 1]);
  assert.deepEqual(ids([m(1, 'pt'), m(2, 'EN+'), m(3, undefined), m(4, 'es')]), [2, 4, 1, 3]);
  assert.deepEqual(ids([m(1, 'en'), m(2, 'fr'), m(3, 'en')]), [1, 3, 2]); // a series' steps keep member order
  assert.deepEqual(ids(null), []);
});

test('D4 (amended 2026-12-09): the AI glyph opens every member per its own D5 decision, in button order', () => {
  const m = (id, lang, d) => ({ id, attribs: { lang }, d });
  const plan = groupOpenPlan([m(1, 'it', 'open'), m(2, 'en', 'start'), m(3, 'fr', 'disabled'), m(4, 'es', 'open')], (c) => c.d);
  assert.deepEqual(plan.map((p) => [p.c.id, p.decision]), [[2, 'start'], [4, 'open'], [1, 'open']]);
  // Nothing to open or start -> empty (the glyph is disabled).
  assert.deepEqual(groupOpenPlan([m(1, 'en', 'disabled')], (c) => c.d), []);
  assert.deepEqual(groupOpenPlan(null, () => 'open'), []);
});

// --- Integrations CAMPAIGN-GROUP-RENAME-SPEC R4-R7, R9, S2-S4, S6, F8 --------------------------------

test('R4: groupActionState(rename) -- D2 rows in order; exempt and startedAdminOnly; an admin renamer', () => {
  const members = [
    cm(1, 'draft', { name: 'Sale' }),
    cm(2, 'running', { name: 'Sale' }),
    cm(3, 'finished', { name: 'CATALOG Sale' }),
    cm(4, 'scheduled', { name: 'Sale' }),
  ];
  // Row 1: no manage permission -- before the narrowed check.
  const noPerm = groupActionState('rename', members, { ...CTX, canManage: false, narrowed: true });
  assert.deepEqual([noPerm.enabled, noPerm.tip, noPerm.eligible], [false, 'campaigns.group.noPermission', []]);
  // Row 2: a narrowed view.
  const narrowed = groupActionState('rename', members, { ...CTX, narrowed: true });
  assert.deepEqual([narrowed.enabled, narrowed.tip], [false, 'campaigns.group.renameNarrowed']);
  // Row 3: no member.
  const none = groupActionState('rename', [], CTX);
  assert.deepEqual([none.enabled, none.tip], [false, 'campaigns.group.rename']);
  // Row 4: every member eligible; blocked first-match -- exempt before startedAdminOnly.
  const editor = groupActionState('rename', members, CTX);
  assert.deepEqual([editor.enabled, editor.tip], [true, 'campaigns.group.rename']);
  assert.deepEqual(editor.eligible, [1, 2, 3, 4]);
  assert.deepEqual(editor.skipped, []);
  assert.deepEqual(editor.blocked, [{ id: 2, reason: 'startedAdminOnly' }, { id: 3, reason: 'exempt' }]);
  // An admin renamer has no startedAdminOnly; exempt still blocks.
  const admin = groupActionState('rename', members, { ...CTX, adminRename: true });
  assert.deepEqual(admin.blocked, [{ id: 3, reason: 'exempt' }]);
  assert.equal(reasonKey('exempt'), 'campaigns.group.renameExempt');
  assert.equal(reasonKey('startedAdminOnly'), 'campaigns.group.renameStartedAdminOnly');
  // Editable is the server's three statuses.
  const statuses = ['draft', 'paused', 'scheduled', 'running', 'finished', 'cancelled'];
  assert.deepEqual(statuses.map((s) => isEditable(cm(1, s))), [true, true, true, false, false, false]);
});

test('R5: narrowsSet -- status, lang, tag, route ids, single list, route list scope; never search, kind or brand', () => {
  assert.equal(narrowsSet({ routeStatus: 'running' }), true);
  assert.equal(narrowsSet({ langSelection: 'es' }), true);
  assert.equal(narrowsSet({ tagSelection: 'promo' }), true);
  assert.equal(narrowsSet({ routeIDs: [4, 5] }), true);
  assert.equal(narrowsSet({ listID: 7 }), true);
  assert.equal(narrowsSet({ routeListIDs: [7, 8] }), true);
  assert.equal(narrowsSet({ query: 'sale' }), false);
  assert.equal(narrowsSet({ evergreen: true }), false);
  assert.equal(narrowsSet({ evergreen: null }), false);
  assert.equal(narrowsSet({ scopeListIds: [1, 2, 3] }), false);
  assert.equal(narrowsSet({ langSelection: 'all' }), false);
  assert.equal(narrowsSet({ routeIDs: [], routeListIDs: [] }), false);
  assert.equal(narrowsSet({}), false);
  assert.equal(narrowsSet(null), false);
});

test('R6: renameConfirmable -- blocked, blocking code, empty, over the limit, nothing differs', () => {
  const members = [cm(1, 'draft', { name: 'Old Sale' }), cm(2, 'paused', { name: 'Old Sale' })];
  const state = groupActionState('rename', members, CTX);
  assert.equal(renameConfirmable(state, 'New Sale', members), true);
  assert.equal(renameConfirmable(state, '  New Sale  ', members), true);
  // A blocked member.
  const withRunning = [...members, cm(3, 'running', { name: 'Old Sale' })];
  assert.equal(renameConfirmable(groupActionState('rename', withRunning, CTX), 'New Sale', withRunning), false);
  // A blocking name code (underscore), an empty name, a name over the limit.
  assert.equal(renameConfirmable(state, 'New_Sale', members), false);
  assert.equal(renameConfirmable(state, '   ', members), false);
  assert.equal(renameConfirmable(state, 'N'.repeat(31), members), false);
  // No member whose name differs.
  assert.equal(renameConfirmable(state, 'Old Sale', members), false);
  // One differing member is enough.
  const mixed = [cm(1, 'draft', { name: 'New Sale' }), cm(2, 'paused', { name: 'Old Sale' })];
  assert.equal(renameConfirmable(groupActionState('rename', mixed, CTX), 'New Sale', mixed), true);
  assert.equal(renameConfirmable(null, 'New Sale', members), false);
  // The snapshot, the targets and the prefill.
  assert.deepEqual(renameSnapshot(mixed, groupActionState('rename', mixed, CTX)), [{ id: 1, name: 'New Sale' }, { id: 2, name: 'Old Sale' }]);
  assert.deepEqual(renameTargets(mixed, ' New Sale ').map((c) => c.id), [2]);
  assert.equal(newestName([cm(3, 'draft', { name: 'Third' }), cm(9, 'draft', { name: 'Ninth' }), cm(4, 'draft')]), 'Ninth');
  assert.equal(newestName([]), '');
});

test('R7: runGroupRename -- quiet, sequential, the snapshotted ids whose name differs, all attempted', async () => {
  const calls = [];
  let inFlight = 0;
  let maxInFlight = 0;
  const stub = {
    renameCampaign: async (id, name, opts) => {
      calls.push([id, name, opts]);
      inFlight += 1;
      maxInFlight = Math.max(maxInFlight, inFlight);
      await new Promise((r) => { setTimeout(r, 1); });
      inFlight -= 1;
      if (id === 2) throw httpErr(403, 'A campaign that has started is renamed by an admin');
      return { id, name };
    },
  };
  const snapshot = [{ id: 1, name: 'Old' }, { id: 2, name: 'Old' }, { id: 5, name: 'New' }, { id: 3, name: 'Old' }];
  const run = runGroupRename(snapshot, '  New ', stub);
  snapshot.push({ id: 4, name: 'Old' }); // a change after the snapshot changes nothing
  const out = await run;
  assert.deepEqual(calls, [[1, 'New', { quiet: true }], [2, 'New', { quiet: true }], [3, 'New', { quiet: true }]]);
  assert.equal(maxInFlight, 1);
  assert.deepEqual(out, [
    { id: 1, ok: true, message: '' },
    { id: 2, ok: false, message: 'A campaign that has started is renamed by an admin' },
    { id: 3, ok: true, message: '' },
  ]);
  assert.deepEqual(await runGroupRename([{ id: 1, name: 'New' }], 'New', stub), []);
});

test('R9: renameMerges -- a same-brand non-member carrying the name; anyFrozen iff a member has utmCampaign', () => {
  const listBrands = { 1: 'curated', 2: 'other' };
  const members = [cm(1, 'draft', { name: 'Sale' }), cm(2, 'draft', { name: 'Sale', attribs: { lang: 'es' } })];
  const rows = [
    ...members,
    cm(10, 'draft', { name: 'Winter Sale', attribs: { lang: 'fr' } }),
    cm(11, 'draft', { name: 'Spring Sale', lists: [{ id: 2, name: 'L2' }] }),
  ];
  // A same-brand non-member with the name (any language) merges.
  assert.equal(renameMerges('Winter Sale', members, rows, listBrands), true);
  assert.equal(renameMerges(' Winter Sale ', members, rows, listBrands), true);
  // Another brand's campaign with the name does not; a member's own name does not; no match does not.
  assert.equal(renameMerges('Spring Sale', members, rows, listBrands), false);
  assert.equal(renameMerges('Sale', members, rows, listBrands), false);
  assert.equal(renameMerges('Autumn Sale', members, rows, listBrands), false);
  assert.equal(renameMerges('', members, rows, listBrands), false);
  assert.equal(renameMerges('Winter Sale', [], rows, listBrands), false);
  // anyFrozen / frozenUTM.
  assert.equal(anyFrozen(members), false);
  assert.equal(anyFrozen([...members, cm(3, 'finished', { utmCampaign: 'curated-sale-en' })]), true);
  assert.equal(anyFrozen([cm(3, 'finished', { utmCampaign: null })]), false);
  assert.equal(frozenUTM({ utmCampaign: 'x-y' }), 'x-y');
  assert.equal(frozenUTM({}), '');
  assert.equal(frozenUTM(null), '');
});

test('S2: groupActionState(schedule) -- eligible, skipped, blocked first-match, the now boundary, gate, none, permission', () => {
  const now = Date.parse('2026-12-10T12:00:00Z');
  const ctx = { ...CTX, now, inspecting: new Set([4]) };
  const future = '2026-12-11T12:00:00Z';
  const members = [
    cm(1, 'draft', { sendAt: future, reviewPassed: true }), // eligible, ready
    cm(2, 'draft'), // no send time -> blocked, never skipped
    cm(3, 'draft', { sendAt: '2026-12-10T12:00:00Z', reviewPassed: true }), // send_at == now -> past
    cm(4, 'draft', { sendAt: future }), // inspecting (before notAccepted)
    cm(5, 'draft', { sendAt: future }), // not accepted
    cm(6, 'running'), // skipped
    cm(7, 'paused'), // skipped
  ];
  const s = groupActionState('schedule', members, ctx);
  assert.deepEqual([s.enabled, s.tip], [true, 'campaigns.schedule']);
  assert.deepEqual(s.eligible, [1, 3, 4, 5]);
  assert.deepEqual(s.skipped, [{ id: 6, reason: 'running' }, { id: 7, reason: 'paused' }]);
  assert.deepEqual(s.blocked, [
    { id: 2, reason: 'noSendTime' }, { id: 3, reason: 'sendTimePast' }, { id: 4, reason: 'inspecting' }, { id: 5, reason: 'notAccepted' },
  ]);
  // First match: a past send time on an inspecting, unaccepted draft is sendTimePast.
  const past = groupActionState('schedule', [cm(4, 'draft', { sendAt: '2026-12-01T00:00:00Z' })], ctx);
  assert.deepEqual(past.blocked, [{ id: 4, reason: 'sendTimePast' }]);
  // One millisecond after now is in the future.
  const justAfter = groupActionState('schedule', [cm(1, 'draft', { sendAt: new Date(now + 1).toISOString(), reviewPassed: true })], ctx);
  assert.deepEqual([justAfter.eligible, justAfter.blocked], [[1], []]);
  // Gate off -> no notAccepted.
  const off = groupActionState('schedule', [cm(5, 'draft', { sendAt: future })], { ...ctx, reviewEnabled: false });
  assert.deepEqual([off.eligible, off.blocked], [[5], []]);
  // No draft -> noneToSchedule; no canSend -> noPermission.
  const noDraft = groupActionState('schedule', [cm(6, 'running'), cm(8, 'scheduled')], ctx);
  assert.deepEqual([noDraft.enabled, noDraft.tip, noDraft.eligible], [false, 'campaigns.group.noneToSchedule', []]);
  const noPerm = groupActionState('schedule', members, { ...ctx, canSend: false });
  assert.deepEqual([noPerm.enabled, noPerm.tip, noPerm.eligible], [false, 'campaigns.group.noPermission', []]);
  assert.equal(reasonKey('noSendTime'), 'campaigns.group.noSendTime');
  assert.equal(reasonKey('sendTimePast'), 'campaigns.group.sendTimePast');
  const sched = [cm(1, 'draft', { sendAt: future }), cm(1, 'draft'), cm(1, 'paused', { sendAt: future })];
  assert.deepEqual(sched.map(isSchedulable), [true, false, false]);
});

test('S3: duplicateLangPairs over two schedulable drafts sharing a language and a list yields the pair', () => {
  const future = '2026-12-31T12:00:00Z';
  const members = [cm(1, 'draft', { sendAt: future }), cm(2, 'draft', { sendAt: future }), cm(3, 'running')];
  const state = groupActionState('schedule', members, { ...CTX, now: Date.parse('2026-12-10T00:00:00Z') });
  const pairs = duplicateLangPairs(eligibleMembers(members, state));
  assert.deepEqual(pairs.map((p) => [p.a.id, p.b.id, p.lang, p.list.id]), [[1, 2, 'en', 1]]);
  const p = groupActionPlan('schedule');
  assert.deepEqual([p.status, p.permission, p.dupCheck, p.showSendAt, p.backlog], ['scheduled', 'canSend', true, true, false]);
  assert.deepEqual([groupActionPlan('start').dupCheck, groupActionPlan('start').backlog], [true, true]);
  assert.equal(outcomeKey('draft', 'scheduled'), 'scheduled');
  ['start', 'pause', 'schedule', 'cancel', 'delete'].forEach((a) => assert.ok(!('startChecks' in groupActionPlan(a)), a));
  [read('./views/Campaigns.vue'), read('./components/GroupActionModal.vue')].forEach((src) => {
    assert.doesNotMatch(src, /startChecks/);
    assert.doesNotMatch(src, /action === 'schedule'/);
  });
});

test('S4: sendTimesDiffer -- false for one member or equal instants, true otherwise', () => {
  assert.equal(sendTimesDiffer([cm(1, 'draft', { sendAt: '2026-12-11T12:00:00Z' })]), false);
  assert.equal(sendTimesDiffer([
    cm(1, 'draft', { sendAt: '2026-12-11T12:00:00Z' }), cm(2, 'draft', { sendAt: '2026-12-11T05:00:00-07:00' }),
  ]), false);
  assert.equal(sendTimesDiffer([
    cm(1, 'draft', { sendAt: '2026-12-11T12:00:00Z' }), cm(2, 'draft', { sendAt: '2026-12-11T12:30:00Z' }),
  ]), true);
  assert.equal(sendTimesDiffer([]), false);
});

test('S6: resultNote -- the partial line iff a member failed (Schedule and Rename)', () => {
  const key = groupActionPlan('schedule').partial;
  assert.equal(key, 'campaigns.group.schedulePartial');
  assert.equal(resultNote([{ id: 1, ok: true }, { id: 2, ok: false }], key), key);
  assert.equal(resultNote([{ id: 1, ok: true }], key), null);
  assert.equal(resultNote(null, key), null);
  assert.equal(resultNote([{ id: 1, ok: false }], null), null);
  assert.equal(resultNote([{ id: 1, ok: false }], 'campaigns.group.renameSplit'), 'campaigns.group.renameSplit');
  assert.equal(groupActionPlan('start').partial, null);
});

test('F8: every new i18n key of CAMPAIGN-GROUP-RENAME exists in en.json', () => {
  const en = enJson();
  [
    'campaigns.group.rename', 'campaigns.group.renameNarrowed', 'campaigns.group.renameTitle', 'campaigns.group.willRename',
    'campaigns.group.renameN', 'campaigns.group.renameMerges', 'campaigns.group.renameExempt',
    'campaigns.group.renameStartedAdminOnly', 'campaigns.group.renameUtmKept', 'campaigns.group.renameSplit',
    'campaigns.group.result.renamed', 'campaigns.group.noneToSchedule', 'campaigns.group.scheduleTitle',
    'campaigns.group.willSchedule', 'campaigns.group.scheduleN', 'campaigns.group.result.scheduled',
    'campaigns.group.sendTimesDiffer', 'campaigns.group.noSendTime', 'campaigns.group.sendTimePast',
    'campaigns.group.schedulePartial', 'campaigns.utmFrozen', 'campaigns.utmUnresolved', 'campaigns.utmNotStarted',
    'campaigns.utmInvalid', 'naming.renameStarted',
  ].forEach((k) => assert.ok(en[k], k));
  assert.match(en['campaigns.utmFrozen'], /\{value\}/);
  // Every key the new views name exists too.
  const keysIn = (src) => [...src.matchAll(/'((?:campaigns|naming)\.[A-Za-z.]+)'/g)].map((x) => x[1]);
  keysIn(read('./components/GroupRenameModal.vue')).forEach((k) => assert.ok(en[k], `GroupRenameModal: ${k}`));
});
