// Fork (campaign mode, integrations listmonk/CAMPAIGN-MODE-SPEC D1-D13). The pure half of Campaign
// mode: the navbar toggle's value and applicability, the name key's JS half, the Campaign Matrix's
// bucketing by the server's keys and its group rows, the Campaigns page's flattening of the grouped
// response, and the Analytics picker's group labels and fill. No Vue, no DOM; tested by
// campaignGroups.test.mjs (yarn test:groups).
//
// The grouping rule is the server's (internal/core/campaign_groups.go): this module never derives a
// group from names or brands -- it buckets by the set_key / series_key the Matrix returns, or renders
// the groups GET /api/campaigns?grouped=true and GET /api/analytics/campaigns?grouped=true return
// (D2). nameKey exists only because the duplicate-name warning (naming.mjs::duplicateOf) runs in the
// browser; it is pinned with core.NameKeySQL by testdata/campaign-groups.json (I1).
import {
  STATUS_ORDER, filterByName, sortRows, statusRank, sumRows, totalsRow,
} from './campaignMatrix.mjs'; // eslint-disable-line import/extensions
import {
  LANG_VALUES, campaignBrandOf, duplicateOf, isExempt, isNameBlocked, langOf, nameCounter, nameWarnings,
} from './naming.mjs'; // eslint-disable-line import/extensions
import { langApplicability, langParam } from './langScope.mjs'; // eslint-disable-line import/extensions
import { kindStatusParams, listParam } from './campaignsRouteQuery.mjs'; // eslint-disable-line import/extensions
import { pickerLabel as promoPickerLabel } from './promoSeries.mjs'; // eslint-disable-line import/extensions
import { nameKey } from './nameKey.mjs'; // eslint-disable-line import/extensions
import { isGated, isInspectableRow, inspectStateOf } from './campaignGlyph.mjs'; // eslint-disable-line import/extensions
import { toSendOf as audienceToSendOf } from './audience-box.mjs'; // eslint-disable-line import/extensions
import { audienceState } from './audienceFill.mjs'; // eslint-disable-line import/extensions

// D3 -- the name key (defined in the leaf module nameKey.mjs so naming.mjs can import it without an
// import cycle; this module's nameKey is that function).
export { nameKey };

// D1 -- the toggle's values and its pref. An unknown stored value reads 'off' (I14). The pref's ONE
// writer is the store's selectCampaignMode mutation, called only by CampaignModeToggle.vue.
export const MODES = Object.freeze(['off', 'groups']);
export const MODE_PREF = 'campaigns.mode';
export function normalizeMode(v) {
  return MODES.includes(v) ? v : 'off';
}

// D13 -- the mode's applicability per named route (exhaustive over router/index.js, as
// langScope.mjs::LANG_APPLICABILITY): Campaigns and both Analytics panes group; every other route none.
const NONE = Object.freeze({ state: 'none' });
const ALL = Object.freeze({ state: 'all' });
export const MODE_APPLICABILITY = Object.freeze({
  '404_page': NONE,
  doc: NONE, // the documentation library framed in the app (user 2026-11-30)
  dashboard: NONE,
  lists: NONE,
  list: NONE,
  forms: NONE,
  brands: NONE,
  journeyPreview: NONE,
  brand: NONE,
  subscribers: NONE,
  subscribers_list: NONE,
  subscriber: NONE,
  import: NONE,
  bounces: NONE,
  campaigns: ALL,
  media: NONE,
  templates: NONE,
  campaignAnalytics: Object.freeze({
    view: 'analytics',
    defaultPane: 'matrix',
    panes: Object.freeze({ matrix: ALL, campaign: ALL }),
  }),
  campaignReview: NONE,
  // CAMPAIGN-GROUP-MANAGE-SPEC D5 -- the group preview shows exactly its ids.
  campaignGroupPreview: NONE,
  campaign: NONE,
  userProfile: NONE,
  settings: NONE,
  logs: NONE,
  users: NONE,
  userRoles: NONE,
  listRoles: NONE,
  maintenance: NONE,
  // Fork (SMS Admin, integrations SMS-LINKS-ADMIN-SPEC D1) -- short links and SMS codes, no campaigns.
  smsAdmin: NONE,
});

// The applicability state ('all' | 'none') of a route (and its pane value, '<view>:<pane>').
export function modeApplicability(routeName, pane) {
  const def = Object.prototype.hasOwnProperty.call(MODE_APPLICABILITY, routeName) ? MODE_APPLICABILITY[routeName] : NONE;
  if (def.panes) {
    const s = typeof pane === 'string' ? pane : '';
    const prefix = `${def.view}:`;
    const p = s.startsWith(prefix) ? s.slice(prefix.length) : '';
    return (Object.prototype.hasOwnProperty.call(def.panes, p) ? def.panes[p] : def.panes[def.defaultPane]).state;
  }
  return def.state;
}

// D13 -- the toggle's grey line (an i18n key), or null under 'off'. On an `all` route: the
// series-only line exactly when the language toggle applies to that route/pane (its applicability
// is `all`) and the effective language is not All; otherwise the groups line. On a `none` route:
// the none line. langEffective is the language the views apply (the store's langEffective -- never
// the raw selection, which only Subscribers and the language toggle read).
export function modeNote(mode, routeName, { pane, langEffective } = {}) {
  if (normalizeMode(mode) !== 'groups') {
    return null;
  }
  if (modeApplicability(routeName, pane) !== 'all') {
    return 'naming.modeApp.none';
  }
  const lang = langApplicability(routeName, { pane, selection: langEffective });
  const oneLang = lang.state === 'all' && (langEffective || 'all') !== 'all';
  // G5 amendment (2026-11-27): the Campaigns page groups by send (a step's language variants), never
  // by series -- so under one language nothing groups there.
  if (routeName === 'campaigns') {
    return oneLang ? 'naming.modeApp.sendsOneLang' : 'naming.modeApp.sends';
  }
  return oneLang ? 'naming.modeApp.seriesOnly' : 'naming.modeApp.groups';
}

// D8 -- the status summary: [{ status, n }] in STATUS_ORDER (an unknown status last, by name).
export function statusSummary(rows) {
  const counts = new Map();
  (Array.isArray(rows) ? rows : []).forEach((r) => {
    const s = r && typeof r.status === 'string' ? r.status : '';
    if (s) counts.set(s, (counts.get(s) || 0) + 1);
  });
  return [...counts.keys()]
    .sort((a, b) => (statusRank(a) - statusRank(b)) || a.localeCompare(b))
    .map((status) => ({ status, n: counts.get(status) }));
}

// D8 -- the summary's text, e.g. "4 finished, 1 draft"; label(status) is the translated status.
export function statusSummaryText(summary, label = (s) => s) {
  return (Array.isArray(summary) ? summary : []).map((e) => `${e.n} ${String(label(e.status)).toLowerCase()}`).join(', ');
}

// D8 -- the members' languages, distinct, in LANG_VALUES order (an unknown code after them, sorted).
export function langCodes(langs) {
  const set = [...new Set((Array.isArray(langs) ? langs : []).map((l) => (typeof l === 'string' ? l.trim().toLowerCase() : '')).filter(Boolean))];
  const rank = (l) => {
    const i = LANG_VALUES.indexOf(l);
    return i === -1 ? LANG_VALUES.length : i;
  };
  return set.sort((a, b) => (rank(a) - rank(b)) || a.localeCompare(b));
}

const maxBy = (rows, f) => rows.reduce((best, r) => (best === null || f(r) > f(best) ? r : best), null);

// D7/D8 -- a Campaign Matrix group row from its shaped member rows (campaignMatrix.mjs::shapeRow):
// the numbers are sumRows (the totals row's rule -- counts sum, rates over each column's own Sent,
// conversions sum, the gap pooled); Status the summary, sorting as the most active member; Started
// the earliest; Lang the codes; Code for a series, Step for a set when every member agrees; GP shown
// only when every broadcast member carrying a GP value shares one send day (else, with broadcasts on
// several send days, gpMixed -- review S3); views and
// clicks are counted per campaign (perCampaign). The name is the newest member's (max id -- the
// Matrix rows carry no created_at).
export function groupRow(members, { kind = 'set', key = '' } = {}) {
  const m = Array.isArray(members) ? members : [];
  const newest = maxBy(m, (r) => r.id) || {};
  const started = m.filter((r) => r.startedAt).sort((a, b) => (a.startedAt < b.startedAt ? -1 : 1))[0] || null;
  const gpRows = m.filter((r) => !r.evergreen && typeof r.gp_rate === 'number');
  const gpDays = [...new Set(gpRows.map((r) => r.date))];
  const gpOne = gpRows.length > 0 && gpDays.length === 1;
  const sendDays = [...new Set(m.filter((r) => !r.evergreen).map((r) => r.date))];
  const steps = [...new Set(m.map((r) => r.promo_step))];
  const lastSent = m.map((r) => r.lastSent).filter(Boolean).sort().pop() || null;
  return {
    id: newest.id,
    key,
    kind,
    group: true,
    members: m,
    name: typeof newest.name === 'string' ? newest.name : '',
    former_name: null,
    status: m.map((r) => r.status).sort((a, b) => statusRank(a) - statusRank(b))[0] || '',
    statusSummary: statusSummary(m),
    evergreen: m.length > 0 && m.every((r) => r.evergreen),
    brand: newest.brand || '',
    label: newest.label || '',
    lang: langCodes(m.map((r) => r.lang)).join(', '),
    promo_code: kind === 'series' ? (newest.promo_code || '') : '',
    promo_step: kind === 'set' && steps.length === 1 && typeof steps[0] === 'number' ? steps[0] : null,
    date: sendDays.length === 1 ? (sendDays[0] || null) : null,
    lastSent,
    startedAt: started ? started.startedAt : null,
    started: started ? started.started : null,
    gp_rate: gpOne ? gpRows[0].gp_rate : null,
    gpThresholds: gpOne ? gpRows[0].gpThresholds : null,
    // Review S3 -- any group with no shown value whose broadcasts span several send days.
    gpMixed: !gpOne && sendDays.length > 1,
    perCampaign: true,
    totals: false,
    ...sumRows(m),
  };
}

// D8 -- a group row's cell hover as { key } (Views and Clicks: counted per campaign; GP on mixed
// send days), or null.
export function groupCellTip(row, field) {
  if (!row || !row.group) {
    return null;
  }
  if (field === 'views' || field === 'clicks') {
    return { key: 'analytics.matrix.perCampaign' };
  }
  if (field === 'gp_rate' && row.gpMixed) {
    return { key: 'analytics.matrix.gpMixedDays' };
  }
  return null;
}

// The member (campaign) rows of a node ({ row, children }), every depth.
export function nodeMembers(node) {
  if (!node) return [];
  if (!node.children || node.children.length === 0) return [node.row];
  return node.children.flatMap(nodeMembers);
}

// D7 / D10 (I11) -- the Matrix's bucketing: rows are the shaped rows AFTER the language and launch
// filters; they bucket by series_key, then set_key; then the name filter keeps a top-level node when
// any member passes campaignMatrix.mjs::filterByName, and shows it whole. A series is always a group
// row; a set of one is the campaign's own row. Returns nodes { row, children } in first-seen order.
export function bucketMatrix(rows, nameQuery = '') {
  const top = [];
  const series = new Map();
  const sets = new Map();
  (Array.isArray(rows) ? rows : []).forEach((r) => {
    if (r.series_key) {
      let s = series.get(r.series_key);
      if (!s) {
        s = { kind: 'series', key: `s:${r.series_key}`, sets: new Map() };
        series.set(r.series_key, s);
        top.push(s);
      }
      const sk = r.set_key || `c:${r.id}`;
      if (!s.sets.has(sk)) s.sets.set(sk, []);
      s.sets.get(sk).push(r);
    } else if (r.set_key) {
      let s = sets.get(r.set_key);
      if (!s) {
        s = { kind: 'set', key: `e:${r.set_key}`, members: [] };
        sets.set(r.set_key, s);
        top.push(s);
      }
      s.members.push(r);
    } else {
      top.push({ kind: 'campaign', key: `c:${r.id}`, members: [r] });
    }
  });

  const leaf = (r) => ({ row: r, children: [] });
  const setNode = (key, members) => (members.length === 1 ? leaf(members[0])
    : { row: groupRow(members, { kind: 'set', key }), children: members.map(leaf) });
  const nodes = top.map((e) => {
    if (e.kind === 'series') {
      const children = [...e.sets.entries()].map(([k, members]) => setNode(`e:${k}`, members));
      const members = [...e.sets.values()].flat();
      return { row: groupRow(members, { kind: 'series', key: e.key }), children };
    }
    if (e.kind === 'set') return setNode(e.key, e.members);
    return leaf(e.members[0]);
  });

  return nodes.filter((n) => filterByName(nodeMembers(n), nameQuery).length > 0);
}

// D7 -- the sort: top-level nodes by their row's value (a group's aggregate), children within their
// parent by the same sort (campaignMatrix.mjs::sortRows, the one rule).
export function sortTree(nodes, sort, mode, locale = 'en') {
  const list = Array.isArray(nodes) ? nodes : [];
  const byRow = new Map(list.map((n) => [n.row, n]));
  return sortRows(list.map((n) => n.row), sort, mode, locale).map((r) => {
    const n = byRow.get(r);
    return { row: n.row, children: sortTree(n.children, sort, mode, locale) };
  });
}

// Integrations MATRIX-EXPORT-UNSUB-SPEC D12 -- an `expanded` that holds every group key: the
// Matrix's export asks groupedTableRows for every group's children with it.
export const ALL_EXPANDED = Object.freeze({ has: () => true });

// D7 -- the rows shown: each node's row with { depth, rowKey, expandable, expanded }, its children
// following only when expanded (the in-page set of expanded keys). Member rows are copied, never
// mutated.
export function flattenTree(nodes, expanded = new Set(), depth = 0) {
  const out = [];
  (Array.isArray(nodes) ? nodes : []).forEach((n) => {
    const expandable = n.children.length > 0;
    const rowKey = n.row.group ? n.row.key : `c:${n.row.id}`;
    const open = expandable && expanded.has(rowKey);
    out.push({
      ...n.row, depth, rowKey, expandable, expanded: open,
    });
    if (open) out.push(...flattenTree(n.children, expanded, depth + 1));
  });
  return out;
}

// D7 -- the Matrix's table in Campaign mode: the bucketed, name-filtered, sorted, flattened rows,
// with the totals row over every member that passed the filters, expanded or not (pinned last).
export function groupedTableRows(rows, {
  nameQuery = '', sort, mode, locale = 'en', totalsLabel = 'Total', expanded = new Set(),
} = {}) {
  const nodes = sortTree(bucketMatrix(rows, nameQuery), sort, mode, locale);
  const flat = flattenTree(nodes, expanded);
  const t = totalsRow(nodes.flatMap(nodeMembers), totalsLabel);
  return t ? [...flat, t] : flat;
}

// --- The Campaigns page (D9) -------------------------------------------------------------------

// Whether results are the grouped response's top-level rows.
export function isGroupedResults(results) {
  return Array.isArray(results) && results.some((r) => r && typeof r.kind === 'string' && Array.isArray(r.campaigns));
}

// D9 (I12, review R5) -- every member of every top-level row, expanded or not (ungrouped: the rows
// themselves). The page's poll (stale / displayedRunning) and the clone-name list read this.
export function memberRows(results) {
  const r = Array.isArray(results) ? results : [];
  return isGroupedResults(r) ? r.flatMap((g) => (Array.isArray(g.campaigns) ? g.campaigns : [])) : r;
}

// A grouped top-level row's in-page key (its kind and newest member id).
export function groupKey(g) {
  const ids = (g && Array.isArray(g.campaigns) ? g.campaigns : []).map((c) => c.id);
  return `${g && g.kind}:${ids.length ? ids[0] : ''}`;
}

const sum = (rows, k) => rows.reduce((t, r) => t + (Number.isFinite(r[k]) ? r[k] : 0), 0);

// D9 -- the group row the page renders for a top-level series / set: the Status summary, the name
// and the returned (group) brand, Lang codes, Code / Step, Lists (distinct), Started earliest, the
// summed Sent, Views, Clicks, H. Bounces, Complaints, and every member id (the analytics glyph's
// ?id=). Members are the camelCased server rows of the same response.
export function groupView(g) {
  const members = Array.isArray(g.campaigns) ? g.campaigns : [];
  const lists = [];
  const seen = new Set();
  members.forEach((c) => (Array.isArray(c.lists) ? c.lists : []).forEach((l) => {
    if (l && !seen.has(l.id)) {
      seen.add(l.id);
      lists.push(l);
    }
  }));
  const started = members.map((c) => c.startedAt).filter(Boolean).sort()[0] || null;
  return {
    group: true,
    key: groupKey(g),
    kind: g.kind,
    brand: typeof g.brand === 'string' ? g.brand : '',
    // G5 amendment: a send row (set) is a promo step -- it shows its Code beside its Step.
    code: (g.kind === 'series' || g.kind === 'set') && typeof g.code === 'string' ? g.code : '',
    step: g.kind === 'set' && Number.isInteger(g.step) ? g.step : null,
    name: typeof g.name === 'string' ? g.name : '',
    count: members.length,
    memberIds: members.map((c) => c.id),
    statusSummary: statusSummary(members),
    langs: langCodes(members.map((c) => (c.attribs && c.attribs.lang) || '')),
    lists,
    startedAt: started,
    sent: sum(members, 'sent'),
    views: sum(members, 'views'),
    clicks: sum(members, 'clicks'),
    hardBounces: sum(members, 'hardBounces'),
    complaints: sum(members, 'complaints'),
  };
}

// CAMPAIGN-INSPECT-ROW D4 (amended 2026-12-09, the user) -- the inspection row's language buttons in
// the fixed order EN ES FR DE IT (the language picker's), any other language after them; members
// sharing a language (a series' steps) keep member order. `EN+` reads as EN.
const INSPECT_LANG_ORDER = Object.freeze(['en', 'es', 'fr', 'de', 'it']);
export function inspectButtonOrder(members) {
  const rank = (c) => {
    const l = String((c && c.attribs && c.attribs.lang) || '').trim().toLowerCase().replace(/\+$/, '');
    const i = INSPECT_LANG_ORDER.indexOf(l);
    return i === -1 ? INSPECT_LANG_ORDER.length : i;
  };
  return (Array.isArray(members) ? members : []).filter(Boolean)
    .map((c, i) => ({ c, i, r: rank(c) }))
    .sort((a, b) => a.r - b.r || a.i - b.i)
    .map((x) => x.c);
}

// CAMPAIGN-INSPECT-ROW D4 (amended 2026-12-09, the user: multi-tab) -- the group AI glyph's click:
// every member's own D5 decision (decide(c) -> 'open' | 'start' | 'disabled'), in button order,
// disabled members dropped -- one checklist tab per member, a never-inspected inspectable member
// started first. The glyph is enabled exactly when this is non-empty.
export function groupOpenPlan(members, decide) {
  return inspectButtonOrder(members)
    .map((c) => ({ c, decision: decide(c) }))
    .filter((p) => p.decision === 'open' || p.decision === 'start');
}

// The Campaigns table's per-page and total (2026-12-09 fix). The server pages; but Buefy's b-table,
// even with backend-pagination, SLICES its data client-side whenever it holds more rows than
// per-page ((page-1)*perPage onward) -- so an expanded group (member rows added to the page's top-level
// rows) emptied any page past 1 ("Nothing here") and cut the tail off page 1. With more rows than
// per-page the table is told per-page = the rows shown and a total of the same page count at that
// size: nothing is sliced and the pager is unchanged. Non-numeric sizes pass through.
export function tablePaging(rowCount, perPage, total) {
  const pp = Number(perPage);
  const n = Number(rowCount);
  const t = Number(total);
  if (!(pp > 0) || !(n > pp) || !(t >= 0)) return { perPage, total };
  return { perPage: n, total: Math.ceil(t / pp) * n };
}

// D9 (I12) -- the table's data: a singleton (kind campaign) is its own unmodified row; a series / set
// is its group row, followed by its members -- the unmodified server rows -- only when expanded.
export function flattenGroups(results, expanded = new Set()) {
  if (!isGroupedResults(results)) {
    return Array.isArray(results) ? results : [];
  }
  const out = [];
  results.forEach((g) => {
    const members = Array.isArray(g.campaigns) ? g.campaigns : [];
    if (g.kind === 'campaign') {
      out.push(...members);
      return;
    }
    const v = groupView(g);
    v.expanded = expanded.has(v.key);
    out.push(v);
    if (v.expanded) out.push(...members);
  });
  return out;
}

// G5 amendment (2026-11-27) -- a group row's send line, the sum of what each member row shows: an
// unstarted member its To send (toSendOf(c), the live audience; "…"/"—" while its read is pending
// or failed -- stateOf), a started member its Sent / To send (statsOf(c): the live poll's row when
// running), an evergreen member its Sent with no denominator. label 'toSend' while nothing has
// started (the draft row's line); total null when every member is evergreen.
export function groupSendLine(members, { statsOf = (c) => c, toSendOf = () => null, stateOf = () => null } = {}) {
  const rows = Array.isArray(members) ? members : [];
  let sent = 0;
  let total = 0;
  let started = 0;
  let pending = false;
  let unknown = false;
  rows.forEach((c) => {
    const st = stateOf(c);
    if (st === 'pending') {
      pending = true;
      return;
    }
    if (st === 'unknown') {
      unknown = true;
      return;
    }
    const ts = c.evergreen ? null : toSendOf(c);
    if (ts) {
      total += Number(ts.count) || 0;
      return;
    }
    const s = statsOf(c) || c;
    started += 1;
    sent += Number(s.sent) || 0;
    if (!c.evergreen) total += Number(s.toSend) || 0;
  });
  const allEvergreen = rows.length > 0 && rows.every((c) => c.evergreen);
  return {
    label: started === 0 && !allEvergreen ? 'toSend' : 'sent',
    sent,
    total: allEvergreen ? null : total,
    state: (pending && 'pending') || (unknown && 'unknown') || null,
  };
}

// The Campaigns page's Status cell attributes: upstream's utils.js tdID reads row.id, which a group
// row (groupView: a key, no id) lacks -- it threw inside Buefy and the table read "Nothing here".
export function statusTdAttrs(row) {
  if (!row || row.group) return {};
  return { 'data-id': String(row.id) };
}

// D9 (I12) -- a group row's actions. Integrations CAMPAIGN-GROUP-ACTIONS-SPEC D2 (I1): Start and
// Pause work (each per groupActionState, below), and Analytics; Start sends `running`,
// which starts a draft and resumes a paused member, so there is no separate Resume.
// CAMPAIGN-GROUP-MANAGE-SPEC D2 (M1): Cancel, Preview and Delete work too. Clone is "not available"
// permanently. An enabled entry's hover is its label. CAMPAIGN-INSPECT-ROW-SPEC D4: Inspect left this
// row -- it is the inspection row's AI glyph (groupActionState('inspect') still decides it).
// CAMPAIGN-GROUP-RENAME-SPEC D2/D6 (S1): Rename (first) and Schedule work too.
export const GROUP_ACTIONS = Object.freeze([
  {
    action: 'rename', icon: 'pencil-outline', label: 'campaigns.group.rename', tip: 'campaigns.group.rename', enabled: true,
  },
  {
    action: 'start', icon: 'rocket-launch-outline', label: 'campaigns.start', tip: 'campaigns.start', enabled: true,
  },
  {
    action: 'pause', icon: 'pause-circle-outline', label: 'campaigns.pause', tip: 'campaigns.pause', enabled: true,
  },
  {
    action: 'schedule', icon: 'clock-start', label: 'campaigns.schedule', tip: 'campaigns.schedule', enabled: true,
  },
  {
    action: 'cancel', icon: 'cancel', label: 'globals.buttons.cancel', tip: 'globals.buttons.cancel', enabled: true,
  },
  {
    action: 'preview', icon: 'file-find-outline', label: 'campaigns.preview', tip: 'campaigns.preview', enabled: true,
  },
  {
    action: 'clone', icon: 'file-multiple-outline', label: 'globals.buttons.clone', tip: 'campaigns.group.notForGroups',
  },
  {
    action: 'analytics', icon: 'chart-bar', label: 'globals.terms.analytics', tip: 'globals.terms.analytics', enabled: true,
  },
  {
    action: 'delete', icon: 'trash-can-outline', label: 'globals.buttons.delete', tip: 'globals.buttons.delete', enabled: true,
  },
].map((a) => Object.freeze({ enabled: false, ...a })));

// --- Group Inspect, Start and Pause (integrations CAMPAIGN-GROUP-ACTIONS-SPEC) -------------------
//
// Every function below reads the Campaigns page's member rows as the API client delivers them
// (camelCased: status, type, sendAt, reviewPassed, evergreen, attribs.lang, lists). The client's
// enablement and preflight are courtesy (D1): the server's per-campaign checks are the control.

// The gate test of campaignGlyph.mjs::listGlyph, over a camelCased member (§1 "Gated").
const gatedMember = (c, reviewEnabled) => isGated({ status: c.status, type: c.type }, reviewEnabled);

// §1 -- the member predicates. Inspectable is campaignGlyph.mjs's one rule (CAMPAIGN-INSPECT-ROW D5).
export function isInspectable(c, reviewEnabled) {
  return isInspectableRow(c, reviewEnabled);
}

export function isStartable(c) {
  return c.status === 'paused' || (c.status === 'draft' && !c.sendAt);
}

export function isReady(c, reviewEnabled) {
  return !gatedMember(c, reviewEnabled) || c.reviewPassed === true;
}

export function isPausable(c) {
  return c.status === 'running';
}

// CAMPAIGN-GROUP-MANAGE-SPEC §1 -- Cancellable is exactly the server's rule
// (internal/core/campaigns.go::UpdateCampaignStatus, campaigns.onlyActiveCancel); Deletable skips a
// member that is sending or about to (the server itself deletes any status).
export function isCancellable(c) {
  return c.status === 'running' || c.status === 'paused';
}

export function isDeletable(c) {
  return c.status !== 'running' && c.status !== 'scheduled';
}

// CAMPAIGN-GROUP-MANAGE-SPEC D4 (M8) -- a member "has sent": its row's sent > 0 (the Will-delete
// row's "Sent N" marker).
export function hasSent(c) {
  return !!c && Number(c.sent) > 0;
}

// A Start/Pause skip reason: 'draftSendAt' for a draft with a send time, else the status.
const statusReason = (c) => (c.status === 'draft' && c.sendAt ? 'draftSendAt' : c.status);

// CAMPAIGN-GROUP-MANAGE-SPEC D2 (Stage 2 S2) -- a Cancel skip reason: a scheduled member (or a
// draft with a send time) is `stillScheduled` -- it will send at its time, and the server cannot
// cancel it; else statusReason.
const cancelReason = (c) => (c.status === 'scheduled' || (c.status === 'draft' && c.sendAt) ? 'stillScheduled' : statusReason(c));

// CAMPAIGN-GROUP-MANAGE-SPEC D2 (Stage 2 S5) -- a Delete skip reason, exactly two keys.
const deleteReason = (c) => (c.status === 'running' ? 'pauseOrCancelFirst' : 'unscheduleFirst');

// The reasons shown in danger colour (CAMPAIGN-GROUP-MANAGE-SPEC D2: a still-scheduled member
// will send).
const DANGER_REASONS = Object.freeze(['stillScheduled']);
export function reasonDanger(reason) {
  return DANGER_REASONS.includes(reason);
}

// The i18n key of a skip / block reason (statuses read as the status label).
export function reasonKey(reason) {
  if (['draftSendAt', 'notAccepted', 'inspecting', 'accepted', 'notGated'].includes(reason)) {
    return `campaigns.group.reason.${reason}`;
  }
  if (['stillScheduled', 'pauseOrCancelFirst', 'unscheduleFirst', 'noSendTime', 'sendTimePast'].includes(reason)) {
    return `campaigns.group.${reason}`;
  }
  // CAMPAIGN-GROUP-RENAME-SPEC D4 -- the two Rename block reasons.
  if (reason === 'exempt') return 'campaigns.group.renameExempt';
  if (reason === 'startedAdminOnly') return 'campaigns.group.renameStartedAdminOnly';
  return `campaigns.status.${reason}`;
}

// CAMPAIGN-GROUP-RENAME-SPEC §2 -- the server's editable statuses (cmd/campaigns.go::canEditCampaign).
const EDITABLE_STATUSES = Object.freeze(['draft', 'paused', 'scheduled']);
export function isEditable(c) {
  return !!c && EDITABLE_STATUSES.includes(c.status);
}

// §2 -- Schedulable: a draft with a send time (the row glyph's rule, Campaigns.vue::canSchedule), never
// the server's wider one (which also takes a paused campaign).
export function isSchedulable(c) {
  return !!c && c.status === 'draft' && !!c.sendAt;
}

// D6 -- a member's send_at as epoch ms (NaN when absent or unparseable).
const sendAtMs = (c) => (c && c.sendAt ? Date.parse(c.sendAt) : NaN);

const actionEntry = (action) => GROUP_ACTIONS.find((a) => a.action === action) || null;
const disabledState = (tip) => ({
  enabled: false, tip, eligible: [], skipped: [], blocked: [],
});

// D2 (I2, I3) -- whether a group glyph acts, its hover, and the members it would act on.
// ctx = { canSend, canManage, reviewEnabled, inspecting: Set<id> } (inspecting: the ids whose
// displayed inspection state is `running`, CAMPAIGN-INSPECT-ROW D3). Inspect is the inspection row's
// AI glyph (CAMPAIGN-INSPECT-ROW D4). eligible / skipped / blocked are in member order; blocked is non-empty only for
// Start (the eligible members not ready, or still inspecting -- the confirm sends nothing then).
// A user without the permission gets nothing eligible. Clone returns its table hover, disabled;
// Analytics its table entry (its permission is the view's). CAMPAIGN-GROUP-RENAME-SPEC D2/D6: ctx also
// carries adminRename (the admin rename pair), narrowed (narrowsSet) and now (epoch ms, Schedule).
export function groupActionState(action, members, ctx = {}) {
  const m = Array.isArray(members) ? members.filter(Boolean) : [];
  const reviewEnabled = !!ctx.reviewEnabled;
  const inspecting = ctx.inspecting instanceof Set ? ctx.inspecting : new Set();
  const entry = actionEntry(action);

  if (action === 'inspect') {
    if (!ctx.canManage) return disabledState('campaigns.group.noPermission');
    if (!reviewEnabled) return disabledState('campaigns.group.reviewOff');
    const eligible = m.filter((c) => isInspectable(c, reviewEnabled)).map((c) => c.id);
    const skipped = m.filter((c) => !isInspectable(c, reviewEnabled)).map((c) => ({
      id: c.id, reason: gatedMember(c, reviewEnabled) ? 'accepted' : 'notGated',
    }));
    return {
      enabled: eligible.length > 0,
      tip: eligible.length > 0 ? 'campaigns.group.inspectAll' : 'campaigns.group.noneToInspect',
      eligible,
      skipped,
      blocked: [],
    };
  }

  if (action === 'start') {
    if (!ctx.canSend) return disabledState('campaigns.group.noPermission');
    const startable = m.filter(isStartable);
    const blocked = [];
    startable.forEach((c) => {
      if (inspecting.has(c.id)) {
        blocked.push({ id: c.id, reason: 'inspecting' });
      } else if (!isReady(c, reviewEnabled)) {
        blocked.push({ id: c.id, reason: 'notAccepted' });
      }
    });
    return {
      enabled: startable.length > 0,
      tip: startable.length > 0 ? entry.tip : 'campaigns.group.noneToStart',
      eligible: startable.map((c) => c.id),
      skipped: m.filter((c) => !isStartable(c)).map((c) => ({ id: c.id, reason: statusReason(c) })),
      blocked,
    };
  }

  if (action === 'pause') {
    if (!ctx.canSend) return disabledState('campaigns.group.noPermission');
    const eligible = m.filter(isPausable).map((c) => c.id);
    return {
      enabled: eligible.length > 0,
      tip: eligible.length > 0 ? entry.tip : 'campaigns.group.noneToPause',
      eligible,
      skipped: m.filter((c) => !isPausable(c)).map((c) => ({ id: c.id, reason: statusReason(c) })),
      blocked: [],
    };
  }

  // CAMPAIGN-GROUP-MANAGE-SPEC D2 (M2) -- Cancel: the running and paused members; no readiness gate.
  if (action === 'cancel') {
    if (!ctx.canSend) return disabledState('campaigns.group.noPermission');
    const eligible = m.filter(isCancellable).map((c) => c.id);
    return {
      enabled: eligible.length > 0,
      tip: eligible.length > 0 ? entry.tip : 'campaigns.group.noneToCancel',
      eligible,
      skipped: m.filter((c) => !isCancellable(c)).map((c) => ({ id: c.id, reason: cancelReason(c) })),
      blocked: [],
    };
  }

  // CAMPAIGN-GROUP-MANAGE-SPEC D2 (M3) -- Delete: every member but a running or scheduled one.
  if (action === 'delete') {
    if (!ctx.canManage) return disabledState('campaigns.group.noPermission');
    const eligible = m.filter(isDeletable).map((c) => c.id);
    return {
      enabled: eligible.length > 0,
      tip: eligible.length > 0 ? entry.tip : 'campaigns.group.noneToDelete',
      eligible,
      skipped: m.filter((c) => !isDeletable(c)).map((c) => ({ id: c.id, reason: deleteReason(c) })),
      blocked: [],
    };
  }

  // CAMPAIGN-GROUP-RENAME-SPEC D2 (R4) -- Rename, in order: no manage permission; a narrowed view
  // (a partial rename would split the set); no member; else every member eligible, blocked per member
  // (first match) -- a code-named (exempt) name, then a started member when the user is not an admin
  // renamer. All-or-nothing by confirmable / renameConfirmable.
  if (action === 'rename') {
    if (!ctx.canManage) return disabledState('campaigns.group.noPermission');
    if (ctx.narrowed) return disabledState('campaigns.group.renameNarrowed');
    if (m.length === 0) return disabledState(entry.tip);
    const blocked = [];
    m.forEach((c) => {
      if (isExempt('campaign', c.name)) {
        blocked.push({ id: c.id, reason: 'exempt' });
      } else if (!ctx.adminRename && !isEditable(c)) {
        blocked.push({ id: c.id, reason: 'startedAdminOnly' });
      }
    });
    return {
      enabled: true, tip: entry.tip, eligible: m.map((c) => c.id), skipped: [], blocked,
    };
  }

  // CAMPAIGN-GROUP-RENAME-SPEC D6 (S2) -- Schedule: the schedulable members (a draft with a send time)
  // are eligible; every non-draft member is skipped; every draft is checked, first match -- no send
  // time, a send time at or before ctx.now (epoch ms), still inspecting, not ready. A draft without a
  // send time is BLOCKED, never skipped (U1: no half-scheduled set). Enabled when any member is a draft.
  if (action === 'schedule') {
    if (!ctx.canSend) return disabledState('campaigns.group.noPermission');
    const now = Number.isFinite(ctx.now) ? ctx.now : Date.now();
    const drafts = m.filter((c) => c.status === 'draft');
    const blocked = [];
    drafts.forEach((c) => {
      if (!c.sendAt) {
        blocked.push({ id: c.id, reason: 'noSendTime' });
      } else if (!(sendAtMs(c) > now)) {
        blocked.push({ id: c.id, reason: 'sendTimePast' });
      } else if (inspecting.has(c.id)) {
        blocked.push({ id: c.id, reason: 'inspecting' });
      } else if (!isReady(c, reviewEnabled)) {
        blocked.push({ id: c.id, reason: 'notAccepted' });
      }
    });
    return {
      enabled: drafts.length > 0,
      tip: drafts.length > 0 ? entry.tip : 'campaigns.group.noneToSchedule',
      eligible: m.filter(isSchedulable).map((c) => c.id),
      skipped: m.filter((c) => c.status !== 'draft').map((c) => ({ id: c.id, reason: statusReason(c) })),
      blocked,
    };
  }

  // CAMPAIGN-GROUP-MANAGE-SPEC D2 (M4) -- Preview: every member, in member order; no permission
  // beyond reading the row. With no member it is disabled with its own label (the spec names no
  // hover for that case).
  if (action === 'preview') {
    return {
      enabled: m.length > 0, tip: entry.tip, eligible: m.map((c) => c.id), skipped: [], blocked: [],
    };
  }

  return { ...disabledState(entry ? entry.tip : ''), enabled: !!(entry && entry.enabled) };
}

// CAMPAIGN-GROUP-MANAGE-SPEC D2a (M13) -- the one action plan the view and the modal read: per
// modal action its permission (a groupActionState ctx flag), its request (a status for the status
// runner, or the delete runner), its keys and its styling; null for any other action (the view
// then does nothing). `run(ids, api)` is the confirm; `outcome(prevStatus)` a successful result's
// word (campaigns.group.result.<word>); `final` the irreversibility line; `markSent` the has-sent
// marker. CAMPAIGN-GROUP-RENAME-SPEC D7 (S3) -- three flags replace Start's `startChecks`, so no view
// branches on an action name: `dupCheck` (Start, Schedule) the duplicate-language line over the
// eligible members, `backlog` (Start) the resume-backlog line, `showSendAt` (Schedule) each Will row's
// send time and the different-send-times line; `partial` the danger line under a result list with a
// failed member (resultNote), or null.
const plan = (permission, status, word, extra = {}) => ({
  permission,
  status,
  title: `campaigns.group.${word}Title`,
  will: `campaigns.group.will${word[0].toUpperCase()}${word.slice(1)}`,
  button: `campaigns.group.${word}N`,
  dismiss: 'globals.buttons.cancel',
  danger: false,
  final: null,
  dupCheck: false,
  backlog: false,
  showSendAt: false,
  partial: null,
  markSent: false,
  ...extra,
});
const PLANS = Object.freeze({
  start: plan('canSend', 'running', 'start', { dupCheck: true, backlog: true }),
  pause: plan('canSend', 'paused', 'pause'),
  schedule: plan('canSend', 'scheduled', 'schedule', {
    dupCheck: true, showSendAt: true, partial: 'campaigns.group.schedulePartial',
  }),
  // Stage 2 S3: the way out reads Close, never "Cancel", beside "Cancel N campaigns".
  cancel: plan('canSend', 'cancelled', 'cancel', { dismiss: 'globals.buttons.close', danger: true, final: 'campaigns.group.cancelFinal' }),
  delete: plan('canManage', null, 'delete', { danger: true, final: 'campaigns.group.deleteFinal', markSent: true }),
});

export function groupActionPlan(action) {
  const p = Object.prototype.hasOwnProperty.call(PLANS, action) ? PLANS[action] : null;
  if (!p) return null;
  return Object.freeze({
    action,
    ...p,
    // eslint-disable-next-line no-use-before-define
    run: (ids, api) => (p.status ? runGroupStatus(ids, p.status, api) : runGroupDelete(ids, api)),
    // eslint-disable-next-line no-use-before-define
    outcome: (prevStatus) => (p.status ? outcomeKey(prevStatus, p.status) : 'deleted'),
  });
}

// --- Integrations CAMPAIGN-INSPECT-ROW-SPEC D3/D4/D7 ------------------------------------------------
//
// The page's click overlay is one map keyed by campaign id, { startFailed, message, latest }, written
// by any Inspect click on the page (the group AI glyph, a language button, a row glyph) and by the
// quiet poll. latest is GET /reviews/latest's document: null after a start answered 200/409 and
// before the first poll read.

const latestStatus = (o) => (o && o.latest && o.latest.review ? o.latest.review.status : null);

// The overlay's `running`: every entry whose start was not refused (and no poll read failed) -- a
// start answered 200/409 and not yet read, a read still running, or a read that saw the run end and
// waits for the list refetch (Stage 4 R1: the row never falls back to its pre-click server state,
// so a finished run is never offered as "inspect" again). The refetch drops a settled entry.
export function overlayRunning(o) {
  return !!o && !o.startFailed;
}

// The overlay's `failed`: the start was refused or a poll read failed (a failed RUN is settled and
// read from the server's state after the refetch -- Stage 4 R3).
export function overlayFailed(o) {
  return !!o && !!o.startFailed;
}

// A poll read saw the inspection end (complete or failed): the entry waits for the list refetch,
// which carries the server's verdict; it is dropped after that fetch (settledIds).
export function overlaySettled(o) {
  if (!o || o.startFailed || !o.latest) return false;
  return latestStatus(o) !== 'running';
}

// D3 -- a row's displayed state, first match: the overlay's running; the server's passed (it
// outranks a sticky overlay failure -- CAMPAIGN-GROUP-ACTIONS Stage 4b F1); the overlay's failed;
// the server's review_state (absent -> none).
export function displayedState(serverState, o) {
  if (overlayRunning(o)) return 'running';
  const s = inspectStateOf(serverState);
  if (s === 'passed') return 'passed';
  if (overlayFailed(o)) return 'failed';
  return s;
}

// D4 -- a group's state: the first of running, failed, blocked, edited, none, passed held by any
// member's displayed state; passed only when every member is. No member reads none.
const GROUP_STATE_ORDER = Object.freeze(['running', 'failed', 'blocked', 'edited', 'none', 'passed']);
export function groupInspectState(states) {
  const held = new Set((Array.isArray(states) ? states : []).map(inspectStateOf));
  if (held.size === 0) return 'none';
  return GROUP_STATE_ORDER.find((s) => held.has(s));
}

const overlayOf = (overlay, id) => (overlay && Object.prototype.hasOwnProperty.call(overlay, id) ? overlay[id] : null);

// D3 -- the ids among rows (camelCased, reviewState from the server) whose displayed state is
// running: groupActionState's ctx.inspecting.
export function displayedRunningIds(rows, overlay) {
  return (Array.isArray(rows) ? rows : [])
    .filter((c) => c && displayedState(c.reviewState, overlayOf(overlay, c.id)) === 'running')
    .map((c) => c.id);
}

// D3 (Stage 2 S3) -- the poll set: every displayed-running id (overlay or server -- an inspection
// started on the campaign page or by another user is polled too), less the ids a poll read already
// saw end (they wait for the one refetch, which then carries the server's state).
export function pollIds(rows, overlay) {
  return displayedRunningIds(rows, overlay).filter((id) => !overlaySettled(overlayOf(overlay, id)));
}

// The overlay's settled ids (a fetch sent after they settled carries their verdict); refused starts
// and failed reads are never settled and stay until the server passes.
export function settledIds(overlay) {
  return Object.keys(overlay || {}).filter((k) => overlaySettled(overlay[k])).map(Number);
}

// Stage 4 R1 / 4b B2 -- the ids a landed list fetch drops: those settled when it was SENT
// (sentSettled) that are still settled now (a run settling mid-flight, or a new click since, keeps
// its entry for the next fetch).
export function supersededIds(sentSettled, overlay) {
  const now = new Set(settledIds(overlay));
  return (Array.isArray(sentSettled) ? sentSettled : []).filter((id) => now.has(id));
}

// D7 -- refetch the list on return to the page (visible again / focus): never after the page was
// left, never while hidden, never while a refetch is already in flight.
export function refetchOnReturn(isGone, visibilityState, inFlight) {
  return !isGone && visibilityState === 'visible' && !inFlight;
}

// A refused request's message: the server's text, else the error's own.
export function errorMessage(e) {
  if (e && e.response && e.response.data && typeof e.response.data.message === 'string') {
    return e.response.data.message;
  }
  return String((e && e.message) || e || '');
}

// D3 step 1 (I5) -- one quiet startCampaignReview per inspectable member, all in parallel. ctx
// carries the gate flag (inspectable needs it; absent reads off, so nothing starts). Returns, in
// member order, [{ id, failed, message }]: a 200 or a 409 (an inspection already running) is not
// failed; any other refusal is, with the server's message. Never rejects.
export async function runGroupInspect(members, api, ctx = {}) {
  const targets = (Array.isArray(members) ? members : []).filter((c) => c && isInspectable(c, !!ctx.reviewEnabled));
  const settled = await Promise.allSettled(targets.map((c) => api.startCampaignReview(c.id, { quiet: true })));
  return settled.map((s, i) => {
    const { id } = targets[i];
    if (s.status === 'fulfilled') return { id, failed: false, message: '' };
    const e = s.reason;
    if (e && e.response && e.response.status === 409) return { id, failed: false, message: '' };
    return { id, failed: true, message: errorMessage(e) };
  });
}

// The group runners' one sequential loop (CAMPAIGN-GROUP-ACTIONS D4, CAMPAIGN-GROUP-MANAGE D4):
// call(id) for exactly the given (snapshotted) ids, copied first, one at a time in their order,
// every id attempted after a refusal. Returns [{ id, ok, data, message }]. Never rejects.
async function runSequential(ids, call) {
  const out = [];
  const list = Array.isArray(ids) ? [...ids] : [];
  for (let i = 0; i < list.length; i += 1) {
    const id = list[i];
    try {
      // Sequential by design (one at a time, in member order).
      // eslint-disable-next-line no-await-in-loop
      const data = await call(id);
      out.push({
        id, ok: true, data, message: '',
      });
    } catch (e) {
      out.push({
        id, ok: false, data: null, message: errorMessage(e),
      });
    }
  }
  return out;
}

// D4/D5 (I6) -- the confirm: changeCampaignStatus(id, status, { quiet }) for exactly the given
// (snapshotted) ids, on the shared sequential loop. Returns [{ id, ok, warnings, message }]
// (warnings: the response's, [] when none). Never rejects.
export async function runGroupStatus(ids, status, api) {
  const out = await runSequential(ids, (id) => api.changeCampaignStatus(id, status, { quiet: true }));
  return out.map(({
    id, ok, data, message,
  }) => ({
    id, ok, warnings: ok && data && Array.isArray(data.warnings) ? data.warnings : [], message,
  }));
}

// CAMPAIGN-GROUP-MANAGE-SPEC D4 (M5) -- the Delete confirm: deleteCampaign(id, { quiet }) for
// exactly the given (snapshotted) ids, on the shared sequential loop. Returns [{ id, ok, message }].
// Never rejects.
export async function runGroupDelete(ids, api) {
  const out = await runSequential(ids, (id) => api.deleteCampaign(id, { quiet: true }));
  return out.map(({ id, ok, message }) => ({ id, ok, message }));
}

// CAMPAIGN-GROUP-RENAME-SPEC D4 (R7) -- the Rename confirm: renameCampaign(id, name, { quiet }) for
// exactly the snapshotted members (renameSnapshot) whose stored name differs from the trimmed name,
// on the shared sequential loop, every one attempted after a refusal. Sends the trimmed name. Returns
// [{ id, ok, message }]. Never rejects. No rollback.
export async function runGroupRename(snapshot, name, api) {
  const n = String(name || '').trim();
  // eslint-disable-next-line no-use-before-define
  const ids = renameTargets(Array.isArray(snapshot) ? snapshot.map((c) => ({ ...c })) : [], n).map((c) => c.id);
  const out = await runSequential(ids, (id) => api.renameCampaign(id, n, { quiet: true }));
  return out.map(({ id, ok, message }) => ({ id, ok, message }));
}

// D4/D5 -- a successful result's word: `paused`, `cancelled` (CAMPAIGN-GROUP-MANAGE D3), or for
// `running` `resumed` (the member was paused when the modal opened) / `started`.
export function outcomeKey(prevStatus, status) {
  if (status === 'paused') return 'paused';
  if (status === 'cancelled') return 'cancelled';
  if (status === 'scheduled') return 'scheduled';
  return prevStatus === 'paused' ? 'resumed' : 'started';
}

// A result row's warnings ([] when the runner carries none -- runGroupDelete).
export function resultWarnings(r) {
  return r && Array.isArray(r.warnings) ? r.warnings : [];
}

// D3 step 3 (I7) -- a checklist link (a Blocked row's): the member's checklist window with no
// `run` or `base` (the window shows the latest report), in a new window with no opener.
export function reviewLinkAttrs(id, router) {
  const { href } = router.resolve({ name: 'campaignReview', params: { id: String(id) } });
  return { href, target: '_blank', rel: 'noopener' };
}

const memberLang = (c) => String((c && c.attribs && c.attribs.lang) || '').trim().toLowerCase();

// D4 (I11) -- every pair of the given members sharing a language and a list, in member order:
// [{ a, b, lang, list }] (a, b the members; list the first shared { id, name }). Two members with no
// language share the empty language. CAMPAIGN-GROUP-RENAME-SPEC D7 (S3): it reads the members it is
// given -- the caller passes the action's eligible members (Start's startable, Schedule's schedulable).
export function duplicateLangPairs(members) {
  const m = (Array.isArray(members) ? members : []).filter(Boolean);
  const out = [];
  for (let i = 0; i < m.length; i += 1) {
    for (let j = i + 1; j < m.length; j += 1) {
      const a = m[i];
      const b = m[j];
      if (memberLang(a) === memberLang(b)) {
        const bLists = new Set((Array.isArray(b.lists) ? b.lists : []).map((l) => l && l.id));
        const list = (Array.isArray(a.lists) ? a.lists : []).find((l) => l && bLists.has(l.id));
        if (list) {
          out.push({
            a, b, lang: memberLang(a), list,
          });
        }
      }
    }
  }
  return out;
}

// D4 (I10) -- the resume-backlog line: a startable member is a paused evergreen.
export function resumeBacklog(members) {
  return (Array.isArray(members) ? members : []).some((c) => c && isStartable(c) && c.status === 'paused' && c.evergreen === true);
}

// D4 (review S10) -- a page filter narrows the members: any list-request filter but the search
// (D10: a search returns whole groups). params is campaignStatusFilter.mjs::campaignFilterParams'.
// Stage 4 R4: the kind pill (`evergreen`) is not counted -- it is always sent, and a set's language
// variants share a kind, so it would make the line permanent.
export function filterOn(params) {
  return Object.keys(params || {}).some((k) => k !== 'query' && k !== 'evergreen'
    && params[k] !== undefined && params[k] !== null && params[k] !== '');
}

// CAMPAIGN-GROUP-RENAME-SPEC D3 (R5) -- does the page's filter state (Campaigns.vue::filterState, the
// input of campaignStatusFilter.mjs::campaignFilterParams) narrow a set? True when the list request
// carries a status, a language, a tag, the route's campaign ids, or a list_id that is NOT the brand
// scope (the single list filter or the route list scope). The search, the kind pill and the brand
// selector never count. Built from the same param builders the request uses.
export function narrowsSet(state) {
  const s = state || {};
  const ks = kindStatusParams({ routeStatus: s.routeStatus, routeIDs: s.routeIDs });
  const list = listParam({ listID: s.listID, routeListIDs: s.routeListIDs });
  return ks.status !== undefined || ks.id !== undefined || list !== undefined
    || !!langParam(s.langSelection) || !!s.tagSelection;
}

// D7 -- the members a state names as eligible, in member order (the duplicate-language line's input).
export function eligibleMembers(members, state) {
  const ids = new Set((state && Array.isArray(state.eligible)) ? state.eligible : []);
  return (Array.isArray(members) ? members : []).filter((c) => c && ids.has(c.id));
}

// CAMPAIGN-GROUP-RENAME-SPEC D13 -- a campaign row's frozen utm_campaign (the API's utm_campaign,
// camelCased), '' when not frozen.
export function frozenUTM(c) {
  return c && typeof c.utmCampaign === 'string' ? c.utmCampaign : '';
}

// D4 (R9) -- does any member carry a frozen utm_campaign (the Rename modal's link-tag line)?
export function anyFrozen(members) {
  return (Array.isArray(members) ? members : []).some((c) => frozenUTM(c) !== '');
}

// D4 (R9) -- would the new name merge the set into another? naming.mjs::duplicateOf finds the name
// (by the name key) on a loaded campaign of the set's brand that is not a member. A set merges
// whatever the other campaign's language, so each non-member is checked under its own language.
// rows are the page's loaded campaign rows; a row's brand is campaignBrandOf(row, listBrands).
export function renameMerges(name, members, rows, listBrands = {}) {
  const m = (Array.isArray(members) ? members : []).filter(Boolean);
  if (!String(name || '').trim() || m.length === 0) return false;
  const memberIds = new Set(m.map((c) => c.id));
  const brands = new Set(m.map((c) => campaignBrandOf(c, listBrands)));
  return (Array.isArray(rows) ? rows : []).filter((r) => r && !memberIds.has(r.id)).some((r) => {
    const brand = campaignBrandOf(r, listBrands);
    if (!brands.has(brand)) return false;
    const candidate = {
      id: null, name: String(name).trim(), brand, lang: langOf(r),
    };
    return duplicateOf(candidate, [{ ...r, brand }]) !== null;
  });
}

// D4 -- the members whose stored name differs from the trimmed input (the ones a confirm renames).
export function renameTargets(members, name) {
  const n = String(name || '').trim();
  return (Array.isArray(members) ? members : []).filter((c) => c && c.name !== n);
}

// D4 (R6) -- the primary acts only when nothing is blocked, the name is non-empty and passes every
// blocking check (naming.mjs::nameWarnings / isNameBlocked and the nameCounter limit, the campaign
// form's), and at least one member's stored name differs from the trimmed input. ctx.brands feeds
// nameWarnings.
export function renameConfirmable(state, name, members, ctx = {}) {
  if (!state || !Array.isArray(state.blocked) || state.blocked.length > 0) return false;
  const n = String(name || '').trim();
  if (n === '') return false;
  if (nameCounter('campaign', n).over) return false;
  if (isNameBlocked(nameWarnings('campaign', n, { brands: (ctx && ctx.brands) || [] }))) return false;
  return renameTargets(eligibleMembers(members, state), n).length > 0;
}

// D4 -- the Rename modal's snapshot when it opened: the eligible members' { id, name }, copied.
export function renameSnapshot(members, state) {
  return eligibleMembers(members, state).map((c) => ({ id: c.id, name: c.name }));
}

// D4 -- the prefill: the newest member's name (max id, groupRow's rule).
export function newestName(members) {
  const newest = maxBy((Array.isArray(members) ? members : []).filter(Boolean), (c) => c.id);
  return newest && typeof newest.name === 'string' ? newest.name : '';
}

// D7 (S4) -- do the members' send times differ (not all the same instant)? False for one member.
export function sendTimesDiffer(members) {
  const times = new Set((Array.isArray(members) ? members : []).filter(Boolean).map((c) => sendAtMs(c)));
  return times.size > 1;
}

// D4/D7 (S6) -- the danger line under a result list: key when any result failed, else null. The
// Schedule modal reads its plan's `partial`; the Rename modal campaigns.group.renameSplit.
export function resultNote(results, key) {
  return key && (Array.isArray(results) ? results : []).some((r) => r && !r.ok) ? key : null;
}

// D4 -- a member's To send for the modal: null for an automation; { state } while its audience
// read is pending / failed; else { count } -- the live audience of an unstarted broadcast
// (audience-box.mjs::toSendOf), or the row's stored To send.
export function memberToSend(c) {
  if (!c || c.evergreen) return null;
  const state = audienceState(c);
  if (state) return { state, count: null };
  const ts = audienceToSendOf(c);
  return { state: null, count: ts ? ts.count : (Number(c.toSend) || 0) };
}

// D4/D5 -- the modal's sections over its members and the snapshotted state: `will` (the eligible
// members not blocked), `blocked` and `skipped` ({ member, reason }), each in member order.
export function modalSections(members, state) {
  const byId = new Map((Array.isArray(members) ? members : []).filter(Boolean).map((c) => [c.id, c]));
  const s = state || {};
  const blockedIds = new Set((s.blocked || []).map((b) => b.id));
  const pick = (list) => (list || []).filter((e) => byId.has(e.id)).map((e) => ({ member: byId.get(e.id), reason: e.reason }));
  return {
    will: (s.eligible || []).filter((id) => !blockedIds.has(id) && byId.has(id)).map((id) => byId.get(id)),
    blocked: pick(s.blocked),
    skipped: pick(s.skipped),
  };
}

// D4 -- the preflight is all-or-nothing: the primary button acts only with something eligible and
// nothing blocked.
export function confirmable(state) {
  return !!state && Array.isArray(state.eligible) && state.eligible.length > 0
    && Array.isArray(state.blocked) && state.blocked.length === 0;
}

// D4/D5 (review S1) -- the clicked row's members in a refetched grouped response: the top-level
// row with the same key, else null (Stage 4 R3: never a nearby group -- the view says the group
// changed and opens nothing).
export function freshGroupMembers(results, key) {
  const rows = isGroupedResults(results) ? results.filter((g) => g.kind !== 'campaign') : [];
  const byKey = rows.find((g) => groupKey(g) === key);
  return byKey ? byKey.campaigns : null;
}

// D9 -- the analytics glyph's route: every member id of the row as shown.
export function groupAnalyticsRoute(view) {
  return { name: 'campaignAnalytics', query: { id: (view && view.memberIds) || [] } };
}

// CAMPAIGN-GROUP-MANAGE-SPEC D5 (M9) -- the Preview glyph's route: the group preview page with the
// given member ids (groupActionState('preview').eligible -- member order) as one comma list.
export const GROUP_PREVIEW_ROUTE = 'campaignGroupPreview';
export function groupPreviewRoute(ids) {
  return { name: GROUP_PREVIEW_ROUTE, query: { ids: (Array.isArray(ids) ? ids : []).join(',') } };
}

// D5 (M9) -- the preview page's `ids` query back to ids: a comma list (or vue-router's repeated
// value) -> positive integers in order, duplicates and junk dropped.
export function parsePreviewIds(q) {
  const parts = (Array.isArray(q) ? q : [q]).flatMap((v) => (typeof v === 'string' ? v.split(',') : []));
  const out = [];
  parts.forEach((p) => {
    const s = p.trim();
    if (!/^\d+$/.test(s)) return;
    const n = Number(s);
    if (n > 0 && Number.isSafeInteger(n) && !out.includes(n)) out.push(n);
  });
  return out;
}

// D5 -- the preview page's cards: one per id in order, the campaign the one read returned, or
// null (unavailable: no permission, deleted -- never dropped). `name` is the group name, from the
// first readable member.
export function previewCards(ids, results) {
  const byId = new Map((Array.isArray(results) ? results : []).filter((c) => c && c.id != null).map((c) => [c.id, c]));
  const cards = (Array.isArray(ids) ? ids : []).map((id) => ({ id, campaign: byId.get(id) || null }));
  const first = cards.find((c) => c.campaign);
  return { name: first ? String(first.campaign.name || '') : '', cards };
}

// --- The Analytics picker (D6) -----------------------------------------------------------------

// A picker member's chip label: the existing `#id: name` (and the promo Code / Step).
export function memberLabel(c) {
  return promoPickerLabel(`#${c.id}: ${c.name}`, c.promoCode, c.promoStep);
}

// D6 (I16) -- a grouped picker row's label: `<slug> · <Code> · N steps` for a series,
// `<slug> · <name> · N campaigns` for a set, a single campaign its existing label. nSteps / nCampaigns are the caller's
// translations. Never "N languages" (review R2).
export function pickerLabel(row, { nSteps = (n) => `${n} steps`, nCampaigns = (n) => `${n} campaigns` } = {}) {
  const members = row && Array.isArray(row.campaigns) ? row.campaigns : [];
  // Review S4 -- a group row leads with its brand slug, so the same Code or name in two brands reads
  // as two options.
  const slug = row && typeof row.brand === 'string' && row.brand ? `${row.brand} · ` : '';
  if (row && row.kind === 'series') {
    const steps = Array.isArray(row.sets) ? row.sets.length : 0;
    return `${slug}${typeof row.code === 'string' ? row.code : ''} · ${nSteps(steps)}`;
  }
  if (row && row.kind === 'set') {
    return `${slug}${row.name} · ${nCampaigns(members.length)}`;
  }
  return members.length ? memberLabel(members[0]) : String((row && row.name) || '');
}

// D6 (I16) -- choosing a group row puts EVERY member id into the campaigns input, de-duplicated
// against the chips already there (existing chips keep their place). Returns the new selection.
export function pickerFill(selected, row) {
  const out = Array.isArray(selected) ? [...selected] : [];
  const have = new Set(out.map((c) => c.id));
  (row && Array.isArray(row.campaigns) ? row.campaigns : []).forEach((c) => {
    if (!have.has(c.id)) {
      have.add(c.id);
      out.push({ ...c, name: memberLabel(c) });
    }
  });
  return out;
}

export { STATUS_ORDER };
