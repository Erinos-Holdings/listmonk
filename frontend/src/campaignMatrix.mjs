// Fork (campaign matrix, integrations listmonk/CAMPAIGN-MATRIX-SPEC D4-D9). The pure half of the
// Campaign Matrix pane of Analytics: row shaping (the launch filter), the column
// headers, the %/$ | # cells, the totals row, the sort (Date default, missing last) and the
// per-session state. No Vue, no DOM; tested by campaignMatrix.test.mjs (yarn test).
//
// The rows come from GET /api/analytics/campaigns/matrix verbatim (camelCase: false):
// { id, name, status, evergreen, started_at, send_day, last_sent, brand, sent, views, clicks,
//   shop_founder, shop_self, shop_creator, shop_corp, hard_bounces, soft_bounces, complaints,
//   tracked, matched, gp_rate, gp_thresholds }. Every rate is computed here, over the row's own Sent;
// the server returns counts, the stored GP point and its stored thresholds -- never a rate.
// Fork (matrix polish, integrations MATRIX-POLISH-SPEC D3-D7) -- Views is one column (the Client /
// Proxy / Machine tiers are gone), the Shop Link Attribution group (null = the campaign has no shop
// link), Tracked / Matched headers, the Brand column hidden under a single-brand selection, the
// name truncated to 25 characters.
// Fork (integrations GMAIL-GAP-SPEC D2-D4) -- the GMAIL GAP group (Gmail, Yahoo, Gap) from the
// gmail / gmail_proxy / yahoo / yahoo_proxy counts and gap_thresholds (the stored line) of a SECOND
// request, GET /api/campaigns/analytics/gmail_gap over the broadcast rows, merged in by
// mergeGapCounts after the matrix renders; the arithmetic is gmailGap.mjs's, the fork holds no value.
// Fork (integrations MATRIX-VIEWS-SPEC D2-D4) -- the Health | Attribution view (midColumns /
// groupHeaders per view, the group row derived from the columns, sortForView, `view` in the session
// state). Polish 2026-11-14: the left columns Status, Started, Brand, Campaign, Lang (All languages
// only), Sent, Skipped; the Brand cell the lowercase slug (brandCell; Brand sorts by slug); no chips
// (the language is langCell).
import { matchesLaunch, normalizeLaunch } from './brandScope.mjs'; // eslint-disable-line import/extensions
import { langColumnText, showLangColumn } from './naming.mjs'; // eslint-disable-line import/extensions
import { tagMatches } from './tagScope.mjs'; // eslint-disable-line import/extensions
import { normalizeMeasure } from './conversionCells.mjs'; // eslint-disable-line import/extensions
import {
  gapClass as gapTierClass, gapCounts, gapOf, gapReasonTip, gapText, poolCounts,
} from './gmailGap.mjs'; // eslint-disable-line import/extensions
import { parseGapThresholds } from './campaignTiers.mjs'; // eslint-disable-line import/extensions

// MATRIX-POLISH D5: the shop-link kinds, in column order (Founder, Self, Creator, Corp). The server
// buckets the clicks; null in all four = the campaign's body holds no shop link.
export const SHOP_FIELDS = Object.freeze(['shop_founder', 'shop_self', 'shop_creator', 'shop_corp']);

// Integrations MATRIX-EXPORT-UNSUB-SPEC D6/D7 -- the UNSUBSCRIBED group: Total, then (expanded) the
// three routes. Counts from campaign_unsubscribes (one per person per campaign, the first route); a
// rate over Sent in %/$ mode like every count column.
// MATRIX-EXPORT-UNSUB-SPEC D18: a fourth route, Inferred (pre-record unsubscribes attributed after
// the fact), after the three recorded ones.
export const UNSUB_ROUTE_FIELDS = Object.freeze(['unsub_footer', 'unsub_one_click', 'unsub_preferences', 'unsub_inferred']);
export const UNSUB_FIELDS = Object.freeze(['unsub_total', ...UNSUB_ROUTE_FIELDS]);

// D5: the count columns that read as a rate over Sent in %/$ mode, left to right.
export const COUNT_FIELDS = Object.freeze(['views', 'clicks', ...SHOP_FIELDS, ...UNSUB_FIELDS, 'hard_bounces', 'soft_bounces', 'complaints']);

// MATRIX-EXPORT-UNSUB-SPEC D8 -- the day counting starts (the v6.2.51 release). Earlier unsubscribes
// are not attributed to any campaign; Total's hover names this date. Set to the release day.
export const UNSUB_COUNTED_FROM = '2026-12-01';

// D9: Tracked / Matched -- sales in %/$ mode, orders in # mode; null = not covered.
export const CONVERSION_FIELDS = Object.freeze(['tracked', 'matched']);

// Integrations GMAIL-GAP-SPEC D3: the GMAIL GAP group's columns -- Gmail and Yahoo (the open rate in
// %/$ mode, the opener count in #), Gap (the ratio, both modes). Computed from the row's four counts
// (gmailGap.mjs); null counts = a journey.
export const GAP_FIELDS = Object.freeze(['gmail_open', 'yahoo_open', 'gmail_gap']);

// Integrations SIXTY-DAY-OPENS-SPEC D5 -- Skipped by reason (the server's three counts, which sum to
// skipped): the sub-columns the Skipped header's glyph expands, in this order.
// Integrations PROMO-SERIES-SPEC D5 -- a fourth reason, Purchased, after Unengaged 60d.
// The user, 2026-11-30: look-back and look-ahead are ONE column, J. ±24h (`skipped_journey`, their sum,
// derived in shapeRow) -- the server still returns the two counts separately.
export const REASON_FIELDS = Object.freeze(['skipped_journey', 'skipped_silent', 'skipped_purchased']);

// Integrations PROMO-SERIES-SPEC D7 -- the Code and Step columns after Campaign.
export const PROMO_FIELDS = Object.freeze(['promo_code', 'promo_step']);

export const SORT_FIELDS = Object.freeze([
  'name', ...PROMO_FIELDS, 'brand', 'lang', 'date', 'status', 'sent', 'skipped', ...REASON_FIELDS, ...COUNT_FIELDS,
  ...CONVERSION_FIELDS, 'gp_rate', ...GAP_FIELDS,
]);

// The Matrix's day zone: the window's and the send day's (the get-campaign-matrix zone CTE).
const MATRIX_ZONE = 'America/Denver';

// mountainDay: a timestamp's America/Denver calendar day as YYYY-MM-DD; null when absent/invalid.
export function mountainDay(ts) {
  if (ts === null || ts === undefined || ts === '') {
    return null;
  }
  const d = new Date(ts);
  if (Number.isNaN(d.getTime())) {
    return null;
  }
  // en-CA formats a date as YYYY-MM-DD.
  return new Intl.DateTimeFormat('en-CA', {
    timeZone: MATRIX_ZONE, year: 'numeric', month: '2-digit', day: '2-digit',
  }).format(d);
}

// Integrations SMART-SENDING-SPEC D5 -- the Skipped cell's text on a broadcast that switched Smart
// Sending off and recorded no skips (it still sorts as its count, 0); one that recorded skips before
// it was switched off shows the count (HOLD-SCOPE-SPEC D6).
// The Skipped cell's text on a broadcast that switched Smart Sending off: an i18n key, resolved by
// cellText's `t` (the page passes $t; tests a stub).
export const SMART_OFF_KEY = 'analytics.matrix.off';

// The Matrix's second request (gmail_gap) states; PENDING_MARK is a gap cell while it is in flight.
export const GAP_PENDING = 'pending';
export const GAP_READY = 'ready';
export const GAP_FAILED = 'failed';
export const GAP_STATES = Object.freeze([GAP_PENDING, GAP_READY, GAP_FAILED]);
export const PENDING_MARK = '…';

// HOURLY-HEALTH-SPEC D2: the Status column's ascending order -- still moving first (running,
// paused, scheduled, draft, finished, cancelled); an unknown status ranks after every known one.
export const STATUS_ORDER = Object.freeze(['running', 'paused', 'scheduled', 'draft', 'finished', 'cancelled']);

export function statusRank(status) {
  const i = STATUS_ORDER.indexOf(status);
  return i === -1 ? STATUS_ORDER.length : i;
}

// The left columns, in order (polish 2026-11-14, the user, superseding MATRIX-VIEWS D3's order):
// Status (HOURLY-HEALTH D2), Started (the `date` field), Brand (unless one brand is selected,
// MATRIX-POLISH D6), Campaign, Lang (only under All languages -- otherwise the filter bar says
// which language the rows are; it replaces the old language chip), Sent, Skipped (integrations
// SMART-SENDING-SPEC D5 -- a count, not a rate over Sent).
// SIXTY-DAY-OPENS-SPEC D5: `expanded` (the Skipped glyph; component state, collapsed on every load)
// adds the three reason sub-columns right of Skipped; collapsed, the list is exactly as before.
const SKIP_GROUP = 'bm-skip';
const REASON_COLUMNS = Object.freeze([
  { field: 'skipped_journey', label: 'analytics.matrix.skippedJourney', help: 'analytics.matrix.skippedJourneyHelp' },
  { field: 'skipped_silent', label: 'analytics.matrix.skippedSilent', help: 'analytics.matrix.skippedSilentHelp' },
  // PROMO-SERIES-SPEC D5: already bought this promo (steps 2 and 3 with Purchase tags).
  { field: 'skipped_purchased', label: 'analytics.matrix.skippedPurchased', help: 'analytics.matrix.skippedPurchasedHelp' },
]);

export function leftColumns(showBrand = true, showLang = false, expanded = false) {
  const cols = [
    { field: 'status', label: 'analytics.matrix.status' },
    { field: 'date', label: 'analytics.matrix.started' },
    { field: 'brand', label: 'dashboard.matrix.brand' },
    { field: 'name', label: 'analytics.matrix.campaign' },
    // The user, 2026-11-21: Campaign | Lang | Step | Code (PROMO-SERIES-SPEC D7's Code and Step,
    // blank for a journey and the totals row, follow Lang; Step before Code since 2026-11-25).
    { field: 'lang', label: 'analytics.matrix.lang' },
    { field: 'promo_step', label: 'analytics.matrix.promoStep' },
    { field: 'promo_code', label: 'analytics.matrix.promoCode' },
    { field: 'sent', label: 'dashboard.matrix.sent' },
    // The user, 2026-11-21: SKIPPED is a group in the top row (leftGroupHeaders), light red
    // (`bm-skip`); its first column's sub-header reads "Total", the reasons follow when expanded.
    {
      field: 'skipped', label: 'analytics.matrix.skippedTotal', help: 'analytics.matrix.skippedHelp', group: SKIP_GROUP,
    },
    ...(expanded ? REASON_COLUMNS.map((c) => ({ ...c, group: SKIP_GROUP })) : []),
  ];
  return cols.filter((c) => (showBrand || c.field !== 'brand') && (showLang || c.field !== 'lang'));
}

// The top (group) row over the left columns, DERIVED from leftColumns so a span can never disagree
// with the columns shown: one empty cell over the plain columns, then the SKIPPED group over Total
// and (expanded) the reasons. `expand: true` marks the cell that carries the expand/collapse box.
// Polish 2026-12-01 (the user): the collapsible groups' short labels while collapsed (screen only).
export const COLLAPSED_LABELS = Object.freeze({
  'analytics.matrix.skipped': 'analytics.matrix.skippedShort',
  'analytics.matrix.unsubscribed': 'analytics.matrix.unsubShort',
});

export function leftGroupHeaders(showBrand = true, showLang = false, expanded = false) {
  const cols = leftColumns(showBrand, showLang, expanded);
  const skip = cols.filter((c) => c.group === SKIP_GROUP).length;
  return [
    { label: '', span: cols.length - skip, cls: '' },
    // Polish 2026-12-01 (the user): collapsed, the group reads SKIP to save width; expanded, SKIPPED.
    {
      label: expanded ? 'analytics.matrix.skipped' : COLLAPSED_LABELS['analytics.matrix.skipped'], span: skip, cls: `${SKIP_GROUP} bm-group`, expand: true,
    },
  ];
}

// The Lang column is shown only when the language selection is All (naming.mjs, the one rule).
export { showLangColumn };

// The Status cell: the campaign's status as the Campaigns page's tag ({ status, label } with the
// campaigns.status.<status> key); the totals row's cell is empty (null).
// A Campaign mode group row's cell is its status summary instead (CAMPAIGN-MODE-SPEC D8): null here.
export function statusCell(row) {
  if (!row || row.totals || row.group || !row.status) {
    return null;
  }
  return { status: row.status, label: `campaigns.status.${row.status}` };
}

export const MODES = Object.freeze(['pct', 'num']);

// D4: the kind pill -- the Campaigns page's kinds (campaignsRouteQuery.mjs SCOPE_KINDS); default
// Broadcasts, as on the Campaigns page (the user, 2026-12-02; was All).
export const KINDS = Object.freeze(['all', 'broadcasts', 'automations']);

// MATRIX-VIEWS D2: the Health | Attribution view toggle.
export const VIEWS = Object.freeze(['health', 'attribution']);

// D5: default sort Date descending; mode %/$; kind Broadcasts; view Health (MATRIX-VIEWS D2).
export const DEFAULT_STATE = Object.freeze({
  sort: Object.freeze({ field: 'date', order: 'desc' }), mode: 'pct', kind: 'broadcasts', view: 'health',
});

// The sessionStorage key of { sort, mode, kind, view }.
export const STORAGE_KEY = 'analytics.matrix';

export const RATE_DIGITS = 2;

export const MISSING = '—';

const num = (v) => (typeof v === 'number' && Number.isFinite(v) ? v : 0);
const numOrNull = (v) => (typeof v === 'number' && Number.isFinite(v) ? v : null);
// The sum of the numeric arguments; null when none is a number.
const sumOrNull = (...vs) => {
  const n = vs.map(numOrNull).filter((v) => v !== null);
  return n.length ? n.reduce((t, v) => t + v, 0) : null;
};
const isObj = (v) => !!v && typeof v === 'object' && !Array.isArray(v);
const str = (v) => (typeof v === 'string' ? v : '');

// MATRIX-POLISH D7 (widened 2026-11-06): the name cell shows at most NAME_MAX characters, then '…'
// when longer; the full name is the hover. Counted in characters (code points), so a surrogate pair
// is never split. The hover title is always the stored name. (NAMING-STANDARD-SPEC D14: the
// stripBrand heuristic is retired — a standard name carries no brand; the brand chip does.)
export const NAME_MAX = 60;

// The name filter beside the %/$ | # toggle: a case-insensitive substring of the stored name;
// blank keeps every row. Applied before the totals row, so the
// totals are the rows shown. Fork (naming standard, NAMING-STANDARD-SPEC D9) -- it also matches the
// row's brand, by slug or by display name (the row's `label`), as the Campaigns search does.
export function filterByName(rows, query) {
  const q = str(query).trim().toLowerCase();
  if (!q) return rows;
  return rows.filter((r) => str(r.name).toLowerCase().includes(q)
    || (str(r.brand) !== '' && (str(r.brand).toLowerCase().includes(q) || str(r.label).toLowerCase().includes(q))));
}

export function nameCell(name) {
  const full = str(name);
  const chars = Array.from(full);
  if (chars.length <= NAME_MAX) {
    return { text: full, title: full };
  }
  return { text: `${chars.slice(0, NAME_MAX).join('')}…`, title: full };
}

// MATRIX-POLISH D6: the Brand column is rendered unless the navbar selection is ONE brand (the rows
// are already scoped to it); All brands and No brand keep it.
export function showBrandColumn(selection) {
  return !(selection && selection.kind === 'brand');
}

export const normalizeView = (v) => (VIEWS.includes(v) ? v : DEFAULT_STATE.view);

// The column headers (i18n keys). Each column names its group header (`heading`, '' for none) and
// the views that show it (MATRIX-VIEWS D2): Views, Clicks and CONVERSIONS (Tracked / Matched) in
// both; SHOP LINK ATTRIBUTION (Founder, Self, Creator, Corp) under Attribution; BOUNCES, COMPLAINTS
// (FBL, plus GP S% for a brands:get holder) and GMAIL GAP (Gmail, Yahoo, Gap) under Health, in that
// order. MATRIX-POLISH D4: Views is placed where its group was (no group over Views / Clicks).
const BOTH = Object.freeze(['health', 'attribution']);
const HEALTH = Object.freeze(['health']);
const ATTRIBUTION = Object.freeze(['attribution']);
// MATRIX-EXPORT-UNSUB-SPEC D7: the UNSUBSCRIBED group's tint (its own light class, not bm-skip's red).
export const UNSUB_GROUP = 'bm-unsub';
const ALL_MID = Object.freeze([
  {
    field: 'views', label: 'analytics.matrix.views', help: 'analytics.matrix.viewsHelp', group: '', heading: '', views: BOTH,
  },
  {
    field: 'clicks', label: 'dashboard.matrix.clicks', help: 'analytics.matrix.clicksHelp', group: '', heading: '', views: BOTH,
  },
  {
    field: 'tracked', label: 'analytics.conversions.tracked', group: 'bm-eng', heading: 'analytics.conversions.title', views: BOTH,
  },
  {
    field: 'matched', label: 'analytics.conversions.matched', group: 'bm-eng', heading: 'analytics.conversions.title', views: BOTH,
  },
  // MATRIX-EXPORT-UNSUB-SPEC D7: UNSUBSCRIBED between CONVERSIONS and BOUNCES, Health only; Total
  // always, the three routes only while the group is expanded (`route: true`).
  {
    field: 'unsub_total', label: 'analytics.matrix.unsubTotal', help: 'analytics.matrix.unsubTotalHelp', group: UNSUB_GROUP, heading: 'analytics.matrix.unsubscribed', views: HEALTH,
  },
  {
    field: 'unsub_footer', label: 'analytics.matrix.unsubFooter', help: 'analytics.matrix.unsubFooterHelp', group: UNSUB_GROUP, heading: 'analytics.matrix.unsubscribed', views: HEALTH, route: true,
  },
  {
    field: 'unsub_one_click',
    label: 'analytics.matrix.unsubOneClick',
    help: 'analytics.matrix.unsubOneClickHelp',
    group: UNSUB_GROUP,
    heading: 'analytics.matrix.unsubscribed',
    views: HEALTH,
    route: true,
  },
  {
    field: 'unsub_preferences',
    label: 'analytics.matrix.unsubPreferences',
    help: 'analytics.matrix.unsubPreferencesHelp',
    group: UNSUB_GROUP,
    heading: 'analytics.matrix.unsubscribed',
    views: HEALTH,
    route: true,
  },
  {
    field: 'unsub_inferred',
    label: 'analytics.matrix.unsubInferred',
    help: 'analytics.matrix.unsubInferredHelp',
    group: UNSUB_GROUP,
    heading: 'analytics.matrix.unsubscribed',
    views: HEALTH,
    route: true,
  },
  ...SHOP_FIELDS.map((field) => ({
    field,
    label: `analytics.matrix.${field.slice('shop_'.length)}`,
    help: 'analytics.matrix.shopLinksHelp',
    group: 'bm-shop',
    heading: 'analytics.matrix.shopLinks',
    views: ATTRIBUTION,
  })),
  {
    field: 'hard_bounces', label: 'analytics.matrix.hard', group: 'bm-subs', heading: 'analytics.matrix.bounces', views: HEALTH,
  },
  {
    field: 'soft_bounces', label: 'analytics.matrix.soft', group: 'bm-subs', heading: 'analytics.matrix.bounces', views: HEALTH,
  },
  {
    field: 'complaints', label: 'analytics.matrix.fbl', help: 'analytics.matrix.fblHelp', group: 'bm-subs', heading: 'analytics.matrix.complaints', views: HEALTH,
  },
  {
    field: 'gp_rate', label: 'dashboard.matrix.spam', help: 'analytics.matrix.gpHelp', group: 'bm-subs', heading: 'analytics.matrix.complaints', views: HEALTH, gp: true,
  },
  // GMAIL-GAP-SPEC D3: the right-most group, whatever the GP column.
  {
    field: 'gmail_open', label: 'analytics.matrix.gmail', help: 'analytics.matrix.gmailHelp', group: 'bm-gap', heading: 'analytics.matrix.gmailGap', views: HEALTH,
  },
  {
    field: 'yahoo_open', label: 'analytics.matrix.yahoo', help: 'analytics.matrix.yahooHelp', group: 'bm-gap', heading: 'analytics.matrix.gmailGap', views: HEALTH,
  },
  {
    field: 'gmail_gap', label: 'analytics.matrix.gap', help: 'analytics.matrix.gapHelp', group: 'bm-gap', heading: 'analytics.matrix.gmailGap', views: HEALTH,
  },
]);

// MATRIX-EXPORT-UNSUB-SPEC D7: `unsubExpanded` (the UNSUBSCRIBED group's box; component state,
// collapsed on every load) adds the three route columns after Total; collapsed, only Total.
export function midColumns(showGp, view = DEFAULT_STATE.view, unsubExpanded = false) {
  const v = normalizeView(view);
  return ALL_MID
    .filter((c) => c.views.includes(v) && (!c.gp || showGp) && (!c.route || unsubExpanded))
    .map(({
      field, label, help, group, heading,
    }) => (help ? {
      field, label, help, group, heading,
    } : {
      field, label, group, heading,
    }));
}

// The group header row after the left columns: { label (i18n key or ''), span, cls }, DERIVED from
// midColumns (MATRIX-VIEWS D2) -- consecutive columns under one heading are one span, so a span can
// never disagree with the columns shown. Views and Clicks carry no group (one empty cell over both).
// MATRIX-EXPORT-UNSUB-SPEC D7: the UNSUBSCRIBED cell carries `expand: true` (its expand box).
// groupSpans is that row over any run of mid columns (the screen's and the export's).
export function groupSpans(cols) {
  const out = [];
  cols.forEach((c) => {
    const last = out[out.length - 1];
    if (last && last.label === c.heading) {
      last.span += 1;
      return;
    }
    const cell = { label: c.heading, span: 1, cls: c.heading ? `${c.group} bm-group` : '' };
    if (c.group === UNSUB_GROUP) {
      cell.expand = true;
    }
    out.push(cell);
  });
  return out;
}

// Polish 2026-12-01 (the user): collapsed, the UNSUBSCRIBED group reads UNSUB to save width (the
// screen only -- the export keeps the full name).
export function groupHeaders(showGp, view = DEFAULT_STATE.view, unsubExpanded = false) {
  return groupSpans(midColumns(showGp, view, unsubExpanded)).map((g) => (
    !unsubExpanded && COLLAPSED_LABELS[g.label] ? { ...g, label: COLLAPSED_LABELS[g.label] } : g));
}

// fullGroupLabel: a group cell's label back to its heading key (the collapsed short label's full one).
export function fullGroupLabel(label) {
  return Object.keys(COLLAPSED_LABELS).find((k) => COLLAPSED_LABELS[k] === label) || label;
}

// MATRIX-EXPORT-UNSUB-SPEC D12: the export's mid columns -- every column regardless of view and
// expand state: Views, Clicks, CONVERSIONS, UNSUBSCRIBED (Total + routes), BOUNCES, COMPLAINTS (GP
// for a brands:get holder), GMAIL GAP, then SHOP LINK ATTRIBUTION at the far right.
export function exportMidColumns(showGp) {
  const health = midColumns(showGp, 'health', true);
  const shop = midColumns(showGp, 'attribution').filter((c) => SHOP_FIELDS.includes(c.field));
  return [...health, ...shop];
}

// MATRIX-VIEWS D2: a sort on a column the view does not show falls back to DEFAULT_STATE.sort (Date
// desc); a visible one is kept. Applied when the view changes, when a stored state is loaded and
// (polish 2026-11-14, review R5) when the language selection shows or hides the Lang column.
// MATRIX-EXPORT-UNSUB-SPEC D7: a sort on an UNSUBSCRIBED route falls back when the group collapses or
// the view switches to Attribution (where the group is not shown).
export function sortForView(sort, view = DEFAULT_STATE.view, showGp = false, showLang = true, expanded = false, unsubExpanded = false) {
  const visible = [...leftColumns(true, showLang, expanded), ...midColumns(showGp, view, unsubExpanded)].map((c) => c.field);
  if (sort && visible.includes(sort.field) && (sort.order === 'asc' || sort.order === 'desc')) {
    return { field: sort.field, order: sort.order };
  }
  return { ...DEFAULT_STATE.sort };
}

// MATRIX-VIEWS D4: the Brand cell -- the campaign's slug upper-cased (the chip's and the list-name
// prefix's form), '—' with no brand, '' on the totals row; the display name is the hover.
export function brandCell(row) {
  if (!row || row.totals) {
    return { text: '', title: null };
  }
  const slug = str(row.brand);
  if (!slug) {
    return { text: MISSING, title: null };
  }
  // Polish 2026-11-14 (the user): the slug as stored, all lowercase.
  return { text: slug.toLowerCase(), title: str(row.label) || slug };
}

// Polish 2026-11-14 (the user): the Lang cell -- the campaign's two-letter language upper-cased in
// plain text (no chip); '—' with no language; '' on the totals row.
export function langCell(row) {
  if (!row || row.totals) {
    return '';
  }
  return langColumnText(row.lang);
}

// shapeRow flattens one API row. A missing Sent is null; an uncovered conversion measure is null;
// a campaign with no shop link has null shop-link kinds (MATRIX-POLISH D5). GMAIL-GAP-SPEC D2: the
// four Gmail-gap counts as `gap` (null for a journey) and the response's stored line, validated, as
// `gapThresholds` (null when absent -- the floor is then unknown and nothing is colored). The counts
// and the line arrive in the Matrix's SECOND request (mergeGapCounts); `gapState` is that request's
// state -- 'pending' (the gap cells read '…'), 'failed' ('—', the unavailable wording) or 'ready'.
export function shapeRow(r, brandLabel = (s) => s, gapThresholds = null, gapState = GAP_READY) {
  const brand = str(r && r.brand);
  const out = {
    id: r.id,
    name: str(r.name),
    // Fork (naming standard, NAMING-STANDARD-SPEC D1/D10) -- the language chip and the former-name hover.
    lang: str(r.lang),
    // Integrations CAMPAIGN-TAG-FILTER-SPEC D7 -- the stored tags (filterByTag reads them).
    tags: Array.isArray(r.tags) ? r.tags : [],
    former_name: typeof r.former_name === 'string' && r.former_name !== '' ? r.former_name : null,
    status: str(r.status),
    evergreen: r.evergreen === true,
    brand,
    label: brand ? brandLabel(brand) : '',
    // D4: a broadcast's Mountain send date; a journey's last sent day in the window (its Date cell
    // is '—' with a hover).
    date: r.evergreen === true ? null : (str(r.send_day) || null),
    lastSent: str(r.last_sent) || null,
    // Polish 2026-11-14 (the user): the Started column -- every campaign's started_at (a journey's
    // and a multi-day broadcast's start too) as its Mountain date; startedAt keeps the instant for
    // the sort.
    startedAt: str(r.started_at) || null,
    started: mountainDay(r.started_at),
    sent: numOrNull(r.sent),
    // SMART-SENDING-SPEC D5: a broadcast's recorded skips (null for a journey -- '—') and its bypass.
    skipped: r.evergreen === true ? null : numOrNull(r.skipped),
    smartOff: r.evergreen !== true && r.smart_off === true,
    // SIXTY-DAY-OPENS-SPEC D5: the three reason counts, null for a journey (as skipped is).
    // The user, 2026-11-30: one J. ±24h count -- look-back + look-ahead, null when neither is a number.
    skipped_journey: r.evergreen === true ? null : sumOrNull(r.skipped_lookback, r.skipped_lookahead),
    skipped_silent: r.evergreen === true ? null : numOrNull(r.skipped_silent),
    // PROMO-SERIES-SPEC D5/D7: the fourth reason count; the Code and Step (blank for a journey).
    skipped_purchased: r.evergreen === true ? null : numOrNull(r.skipped_purchased),
    promo_code: r.evergreen === true ? '' : str(r.promo_code),
    promo_step: r.evergreen !== true && [1, 2, 3].includes(r.promo_step) ? r.promo_step : null,
    views: num(r.views),
    clicks: num(r.clicks),
    hard_bounces: num(r.hard_bounces),
    soft_bounces: num(r.soft_bounces),
    complaints: num(r.complaints),
    gp_rate: numOrNull(r.gp_rate),
    gpThresholds: isObj(r.gp_thresholds) ? r.gp_thresholds : null,
    gap: r.evergreen === true ? null : gapCounts(r),
    gapThresholds: parseGapThresholds(gapThresholds),
    gapState: GAP_STATES.includes(gapState) ? gapState : GAP_READY,
    // Integrations CAMPAIGN-MODE-SPEC D7 -- the server's opaque grouping keys (null without a brand,
    // resp. without a brand or a code); Campaign mode buckets by them (campaignGroups.mjs).
    set_key: str(r.set_key) || null,
    series_key: str(r.series_key) || null,
    totals: false,
  };
  SHOP_FIELDS.forEach((k) => { out[k] = numOrNull(r[k]); });
  // MATRIX-EXPORT-UNSUB-SPEC D6: the four unsubscribe counts (0 when absent, as the server COALESCEs).
  UNSUB_FIELDS.forEach((k) => { out[k] = num(r[k]); });
  CONVERSION_FIELDS.forEach((k) => { out[k] = normalizeMeasure(r[k]); });
  return out;
}

// D6: the navbar launch filter narrows rows by the campaign's brand exactly as it narrows Brand
// Matrix rows; a row with no single brand survives only All.
export function filterByLaunch(rows, launch, docs) {
  const l = normalizeLaunch(launch);
  if (l === 'all') {
    return rows;
  }
  return rows.filter((r) => r.brand !== '' && matchesLaunch(r.brand, l, docs));
}

// Integrations CAMPAIGN-TAG-FILTER-SPEC D5/D7 -- the navbar Tag selector over shaped rows, applied as
// the language is: before the totals and the Campaign-mode grouping. The Matrix takes no tag
// parameter.
export function filterByTag(rows, tag) {
  return rows.filter((r) => tagMatches(r.tags, tag));
}

// shapeRows is the API rows flattened, then narrowed by the launch filter. The server has applied
// the permission scope, the brand selector (list_id) and the kind.
export function shapeRows(apiRows, {
  launch = 'all', docs = [], brandLabel, gapThresholds = null, gapState = GAP_READY,
} = {}) {
  const rows = (Array.isArray(apiRows) ? apiRows : []).filter((r) => r && typeof r.id === 'number');
  return filterByLaunch(rows.map((r) => shapeRow(r, brandLabel, gapThresholds, gapState)), launch, docs);
}

// GMAIL-GAP-SPEC D2 (the Matrix's second request, 2026-11-06) -- the broadcast ids to ask
// GET /api/campaigns/analytics/gmail_gap for (journeys are never sent: their counts stay null).
export function gapRequestIds(apiRows) {
  return (Array.isArray(apiRows) ? apiRows : [])
    .filter((r) => r && typeof r.id === 'number' && r.evergreen !== true)
    .map((r) => r.id);
}

// mergeGapCounts writes the gmail_gap response's four counts onto the matching API rows (by id;
// unknown ids are ignored, journey rows are never touched) and returns its gap_thresholds (null when
// absent). It mutates `rows` -- the caller passes a fresh copy and assigns it.
export function mergeGapCounts(rows, resp) {
  const byId = new Map();
  (Array.isArray(rows) ? rows : []).forEach((r) => {
    if (r && typeof r.id === 'number' && r.evergreen !== true) {
      byId.set(r.id, r);
    }
  });
  const got = resp && Array.isArray(resp.rows) ? resp.rows : [];
  got.forEach((g) => {
    const r = g && byId.get(g.campaign_id);
    if (r) {
      ['gmail', 'gmail_proxy', 'yahoo', 'yahoo_proxy'].forEach((k) => { r[k] = g[k]; });
    }
  });
  return resp && isObj(resp.gap_thresholds) ? resp.gap_thresholds : null;
}

// Integrations CAMPAIGN-MODE-SPEC D7/D8 -- the ONE per-column aggregation rule, shared by the totals
// row and Campaign mode's group rows (campaignGroups.mjs::groupRow): Sent, Skipped and its reasons
// summed over the rows carrying a value; each count column summed over the rows carrying it with
// that column's own Sent (colSent) -- never an average of rates; conversions summed over the
// covered rows; the four Gmail-gap counts pooled (gmailGap.mjs::poolCounts) with the first row's
// stored line and state. smartOff is false. rows: shaped rows (shapeRow), at least one.
export function sumRows(rows) {
  const r = Array.isArray(rows) ? rows : [];
  const out = {
    // GMAIL-GAP-SPEC D3: the four counts summed over the rows carrying them (broadcasts), so the
    // totals show the pooled rates and the pooled gap; the stored line is the response's one.
    gap: poolCounts(r.map((x) => x.gap)),
    gapThresholds: (r[0] && r[0].gapThresholds) || null,
    gapState: (r[0] && r[0].gapState) || GAP_READY,
    colSent: {},
  };
  const sends = r.map((x) => x.sent).filter((v) => typeof v === 'number');
  out.sent = sends.length ? sends.reduce((t, v) => t + v, 0) : null;
  // SMART-SENDING-SPEC D5: the skips summed over the broadcasts carrying a count.
  const skips = r.map((x) => x.skipped).filter((v) => typeof v === 'number');
  out.skipped = skips.length ? skips.reduce((t, v) => t + v, 0) : null;
  out.smartOff = false;
  // SIXTY-DAY-OPENS-SPEC D5: each reason summed over the rows carrying it.
  REASON_FIELDS.forEach((k) => {
    const vs = r.map((x) => x[k]).filter((v) => typeof v === 'number');
    out[k] = vs.length ? vs.reduce((t, v) => t + v, 0) : null;
  });
  COUNT_FIELDS.forEach((k) => {
    const valued = r.filter((x) => typeof x[k] === 'number');
    out[k] = valued.length ? valued.reduce((t, x) => t + x[k], 0) : null;
    const s = valued.map((x) => x.sent).filter((v) => typeof v === 'number');
    out.colSent[k] = s.length ? s.reduce((t, v) => t + v, 0) : null;
  });
  CONVERSION_FIELDS.forEach((k) => {
    const covered = r.map((x) => x[k]).filter(Boolean);
    out[k] = covered.length
      ? covered.reduce((t, m) => ({ orders: t.orders + m.orders, sales: t.sales + m.sales }), { orders: 0, sales: 0 })
      : null;
  });
  return out;
}

// D5: the totals row (two or more rows, as the Brand Matrix): per count column the sum over the rows
// carrying a value, with that column's own Sent -- the sum of those same rows' Sent (the
// conversionCells.mjs sumCovered precedent), so a rate is never diluted by rows without the value;
// a column with no valued row is null. Conversions sum the covered rows (null when none is). No
// date, brand or GP. The numbers are sumRows (CAMPAIGN-MODE-SPEC D7).
export function totalsRow(rows, label = 'Total') {
  const r = Array.isArray(rows) ? rows : [];
  if (r.length < 2) {
    return null;
  }
  return {
    id: null,
    name: label,
    status: '',
    evergreen: false,
    brand: '',
    label: '',
    lang: '',
    promo_code: '',
    promo_step: null,
    date: null,
    lastSent: null,
    startedAt: null,
    started: null,
    gp_rate: null,
    gpThresholds: null,
    totals: true,
    ...sumRows(r),
  };
}

// sentFor is a column's denominator: an aggregate row's per-column Sent (the totals row, or a
// Campaign mode group row -- CAMPAIGN-MODE-SPEC D8), else the row's Sent.
function sentFor(row, field) {
  if ((row.totals || row.group) && row.colSent && Object.prototype.hasOwnProperty.call(row.colSent, field)) {
    return row.colSent[field];
  }
  return row.sent;
}

// rateOf is count / Sent, or null when the count is missing or Sent is 0 or absent.
export function rateOf(row, field) {
  const sent = sentFor(row, field);
  const v = row[field];
  if (typeof v !== 'number' || !(typeof sent === 'number' && sent > 0)) {
    return null;
  }
  return v / sent;
}

// GMAIL-GAP-SPEC D3: a Gmail-gap cell's displayed quantity -- Gmail / Yahoo: the open rate (%/$) or
// the opener count (#); Gap: the ratio in both modes. null for a journey, a 0 denominator, or an
// undefined gap.
export function gapValue(row, field, mode = DEFAULT_STATE.mode) {
  const c = row && row.gap;
  if (!c) {
    return null;
  }
  const g = gapOf(c, row.gapThresholds);
  if (field === 'gmail_open') {
    return mode === 'num' ? c.gmail_proxy : g.gmailRate;
  }
  if (field === 'yahoo_open') {
    return mode === 'num' ? c.yahoo_proxy : g.yahooRate;
  }
  return field === 'gmail_gap' ? g.gap : null;
}

// displayValue is the DISPLAYED quantity of a cell (what it shows and sorts by): a count column's
// rate (%/$) or count (#); a conversion's sales (%/$) or orders (#); Sent and GP as they are; null
// when missing.
export function displayValue(row, field, mode = DEFAULT_STATE.mode) {
  if (COUNT_FIELDS.includes(field)) {
    return mode === 'num' ? numOrNull(row[field]) : rateOf(row, field);
  }
  if (CONVERSION_FIELDS.includes(field)) {
    const m = row[field];
    if (!m) {
      return null;
    }
    return mode === 'num' ? m.orders : m.sales;
  }
  if (field === 'sent' || field === 'skipped' || field === 'gp_rate' || field === 'promo_step' || REASON_FIELDS.includes(field)) {
    return numOrNull(row[field]);
  }
  if (GAP_FIELDS.includes(field)) {
    return gapValue(row, field, mode);
  }
  return null;
}

// conversionValue is a row's measure back in the server's shape ({ orders, sales_usd }), or null when
// not covered -- what conversionCells.mjs::scopedCell takes (D9: the cell reuses it).
export function conversionValue(row, field) {
  const m = row && row[field];
  return m ? { orders: m.orders, sales_usd: m.sales } : null;
}

const pct = (v) => `${(v * 100).toFixed(RATE_DIGITS)}%`;

// gapPending: a gap cell of a broadcast (or the totals row) whose counts are still in flight. A
// journey's gap cells never wait (its counts are null by definition).
export function gapPending(row, field = 'gmail_gap') {
  return !!row && GAP_FIELDS.includes(field) && !row.evergreen && row.gapState === GAP_PENDING;
}

// cellText is a numeric cell's text: '—' for a missing value, a rate as a percentage, a count
// through fmt, a sales figure through usd. The conversion cells also have conversionCells.mjs's
// scopedCell for the '—'-with-no-doc rule; this is the same rule over the shaped (normalized) value.
// A broadcast's gap cell reads PENDING_MARK while the second request is in flight (it sorts as
// missing: its value is null until the counts arrive).
export function cellText(row, field, mode, fmt = (n) => String(n), usd = (n) => `$${n}`, t = (k) => k) {
  if (gapPending(row, field)) {
    return PENDING_MARK;
  }
  // Integrations HOLD-SCOPE-SPEC D6 -- "off" only when the campaign is switched off AND recorded no
  // skips: one switched off part-way through a send (skips recorded, paused, then off) shows its count.
  if (field === 'skipped' && row && row.smartOff && !row.totals && !(typeof row.skipped === 'number' && row.skipped > 0)) {
    return t(SMART_OFF_KEY);
  }
  const v = displayValue(row, field, mode);
  if (v === null) {
    return MISSING;
  }
  if (field === 'gmail_gap') {
    return gapText(v, MISSING);
  }
  if (field === 'gp_rate' || ((COUNT_FIELDS.includes(field) || GAP_FIELDS.includes(field)) && mode !== 'num')) {
    return pct(v);
  }
  if (CONVERSION_FIELDS.includes(field) && mode !== 'num') {
    return usd(v);
  }
  return fmt(v);
}

// Integrations DOC-ALIGNMENT-SPEC D7 -- the Skipped figure on Campaign Analytics, through THIS
// module's own shapeRow + cellText so it can never read differently from the Matrix: a journey
// (evergreen) shows '—', a Smart-Sending-off broadcast the Matrix's "off" text, any other broadcast
// its recorded count. `c` is a row of GET /api/analytics/campaigns (the picker's own scope, served
// under campaigns:get_analytics) in the SERVER's key shape, carrying `evergreen`, `skipped` and
// `smart_off` derived in SQL exactly as get-campaign-matrix derives them; the row goes through
// shapeRow unchanged. null for no row.
export function analyticsSkippedCell(c, fmt = (n) => String(n), t = (k) => k) {
  if (!isObj(c)) {
    return null;
  }
  return cellText(shapeRow(c), 'skipped', 'num', fmt, undefined, t);
}

// PROMO-SERIES-SPEC D7: the Code / Step cell text -- the value, blank when absent, for a journey and
// in the totals row (never '—').
export function promoCell(row, field) {
  if (!row || row.totals) {
    return '';
  }
  if (field === 'promo_step') {
    return typeof row.promo_step === 'number' ? String(row.promo_step) : '';
  }
  return typeof row.promo_code === 'string' ? row.promo_code : '';
}

// The view's pure half (CampaignAnalytics.vue): one { id, name, text } per selected picker row, in
// the selection's order -- no second read and no further permission (every selected row came from
// the picker endpoint). The view's rows are CAMEL-CASED by the API module (getAnalyticsCampaigns
// passes no camelCase option, so the interceptor converts every key): the flag arrives as
// `smartOff` and is handed to the cell function under the server's name. A row from a server that
// predates the fields (no `smartOff` key) has no entry rather than a false count.
// SIXTY-DAY-OPENS-SPEC D5: `expanded` (the Skipped line's glyph) adds `reasons` to each entry -- the
// Matrix's reason sub-column cells (four since PROMO-SERIES-SPEC D5) ({ field, label, text }), from the row's skippedLookback /
// skippedLookahead / skippedSilent (camel-cased by the API module). Collapsed, the entries are as before.
export function analyticsSkippedRows(selected, fmt = (n) => String(n), t = (k) => k, expanded = false) {
  return (Array.isArray(selected) ? selected : [])
    .filter((s) => isObj(s) && Object.prototype.hasOwnProperty.call(s, 'smartOff'))
    .map((s) => {
      const server = {
        ...s,
        smart_off: s.smartOff === true,
        skipped_lookback: s.skippedLookback,
        skipped_lookahead: s.skippedLookahead,
        skipped_silent: s.skippedSilent,
        // PROMO-SERIES-SPEC D5: the fourth reason.
        skipped_purchased: s.skippedPurchased,
      };
      const out = {
        id: s.id,
        name: str(s.name),
        text: analyticsSkippedCell(server, fmt, t),
      };
      if (expanded) {
        const row = shapeRow(server);
        out.reasons = REASON_COLUMNS.map((c) => ({ field: c.field, label: c.label, text: cellText(row, c.field, 'num', fmt, undefined, t) }));
      }
      return out;
    });
}

// D7: the GP S% cell's class -- a mechanical comparison of the send day's rate against the
// thresholds STORED on the document that supplied it (Brands.vue's rateLevel rule; the fork holds no
// threshold value): issues when rate >= issues, warn when >= warn, else none. The Brand Matrix's
// status classes (never brandMatrix.mjs::spamCell, which colours by today's status).
export const GP_CLASS = Object.freeze({ issues: 'has-text-danger', warn: 'has-text-warning-dark' });

export function gpLevel(rate, t) {
  if (typeof rate !== 'number' || !isObj(t) || typeof t.warn !== 'number' || typeof t.issues !== 'number') {
    return '';
  }
  if (rate >= t.issues) {
    return 'issues';
  }
  return rate >= t.warn ? 'warn' : '';
}

export function gpClass(row) {
  if (!row || row.totals) {
    return '';
  }
  const level = gpLevel(row.gp_rate, row.gpThresholds);
  return level ? GP_CLASS[level] : '';
}

// gpTip is the GP cell's hover as { key, params } (i18n), or null: a journey has no single send day;
// a broadcast without a brand has no Postmaster domain; a broadcast with no point names the brand
// and day.
export function gpTip(row) {
  if (!row || row.totals) {
    return null;
  }
  // Integrations CAMPAIGN-MODE-SPEC D8 -- a group row whose broadcasts span several send days shows '—'.
  if (row.group && row.gpMixed) {
    return { key: 'analytics.matrix.gpMixedDays', params: {} };
  }
  if (row.evergreen) {
    return { key: 'analytics.matrix.gpJourney', params: {} };
  }
  if (!row.brand) {
    return { key: 'analytics.matrix.gpNoBrand', params: {} };
  }
  if (row.gp_rate === null) {
    return { key: 'analytics.matrix.gpNone', params: { brand: row.label || row.brand, date: row.date || '' } };
  }
  return { key: 'analytics.matrix.gpHelp', params: {} };
}

// GMAIL-GAP-SPEC D4: the Gap cell's class -- the displayed gap against the line STORED on the ses
// document (red at or below red, amber at or below warn; '' otherwise, and with no line). The
// totals row's pooled gap is colored by the same rule.
export function gapClass(row) {
  if (!row || !row.gap) {
    return '';
  }
  return gapTierClass(gapOf(row.gap, row.gapThresholds).gap, row.gapThresholds);
}

// GMAIL-GAP-SPEC D3: a Gmail-gap cell's hover as { key, params } (i18n). Gmail / Yahoo name the
// fraction (fmt formats the counts); Gap names the rule, or why it is '—' (journey, a Yahoo base
// under the stored floor, no Yahoo recipients or opens, no Gmail recipients). A journey's Gmail and
// Yahoo cells carry the journey reason. A broadcast's cells while the second request is in flight
// name the loading; after a failed request (or a broadcast the response did not carry) the neutral
// unavailable wording -- never the journey one.
export function gapTip(row, field, fmt = (n) => String(n)) {
  if (!row) {
    return null;
  }
  if (gapPending(row, field)) {
    return { key: 'analytics.matrix.gapLoading', params: {} };
  }
  const c = row.gap;
  if (!c) {
    if (row.evergreen || (row.totals && row.gapState !== GAP_FAILED)) {
      return gapReasonTip('journey', null);
    }
    return { key: 'analytics.gmailGapUnavailable', params: {} };
  }
  if (field === 'gmail_open') {
    return { key: 'analytics.matrix.gmailTip', params: { n: fmt(c.gmail_proxy), of: fmt(c.gmail) } };
  }
  if (field === 'yahoo_open') {
    return { key: 'analytics.matrix.yahooTip', params: { n: fmt(c.yahoo_proxy), of: fmt(c.yahoo) } };
  }
  return gapReasonTip(gapOf(c, row.gapThresholds).reason, row.gapThresholds, fmt);
}

// The Started cell (polish 2026-11-14): every campaign's start day (Mountain) -- a journey's too,
// with "Journey — last sent <date>" on hover; '—' when it never started.
export function dateCell(row) {
  if (!row || row.totals) {
    return { text: '', tip: null };
  }
  const text = row.started || MISSING;
  if (row.evergreen) {
    return { text, tip: { key: 'analytics.matrix.journeyLastSent', params: { date: row.lastSent || MISSING } } };
  }
  return { text, tip: null };
}

// The first-click direction: text columns and Status (still moving first) ascending, every other
// descending.
export function defaultOrder(field) {
  return field === 'name' || field === 'promo_code' || field === 'brand' || field === 'lang' || field === 'status' ? 'asc' : 'desc';
}

// clickSort: a NEW column takes its default direction, the current column toggles, an unknown field
// leaves the sort unchanged (brandMatrix.mjs::clickSort's rule).
export function clickSort(current, field) {
  const cur = current || DEFAULT_STATE.sort;
  if (!SORT_FIELDS.includes(field)) {
    return { ...cur };
  }
  if (cur.field !== field) {
    return { field, order: defaultOrder(field) };
  }
  return { field, order: cur.order === 'asc' ? 'desc' : 'asc' };
}

const cmpText = (a, b, locale) => a.localeCompare(b, locale, { sensitivity: 'base' });

// sortRows: by the displayed quantity in the mode. A missing value ranks last in BOTH orders; Started
// (the `date` field) sorts every campaign by its start instant, never-started last; an unbranded
// row's Brand and a language-less row's Lang are missing. Ties fall back to the name, then the id. The totals row is
// never passed in.
export function sortRows(rows, sort = DEFAULT_STATE.sort, mode = DEFAULT_STATE.mode, locale = 'en') {
  const field = SORT_FIELDS.includes(sort && sort.field) ? sort.field : DEFAULT_STATE.sort.field;
  const dir = sort && sort.order === 'asc' ? 1 : -1;
  const tie = (a, b) => cmpText(a.name, b.name, locale) || (a.id - b.id);
  const missingLast = (va, vb) => {
    if (va === null && vb === null) {
      return 0;
    }
    return va === null ? 1 : -1;
  };
  return [...(Array.isArray(rows) ? rows : [])].sort((a, b) => {
    if (field === 'name') {
      return (cmpText(a.name, b.name, locale) * dir) || (a.id - b.id);
    }
    if (field === 'brand' || field === 'lang' || field === 'promo_code') {
      // MATRIX-VIEWS D4: by the slug the cell shows, not the display name; Lang by its code. A row
      // without one sorts last in both orders.
      const va = a[field] || null;
      const vb = b[field] || null;
      if (va === null || vb === null) {
        return missingLast(va, vb) || tie(a, b);
      }
      return (cmpText(va, vb, locale) * dir) || tie(a, b);
    }
    if (field === 'status') {
      // HOURLY-HEALTH D2: by the fixed rank; an unknown status ranks last in BOTH orders.
      const ra = statusRank(a.status);
      const rb = statusRank(b.status);
      const unknown = STATUS_ORDER.length;
      if (ra === unknown || rb === unknown) {
        return missingLast(ra === unknown ? null : ra, rb === unknown ? null : rb) || tie(a, b);
      }
      return ((ra - rb) * dir) || tie(a, b);
    }
    if (field === 'date') {
      // Started (polish 2026-11-14): by the start instant, journeys and broadcasts together; a
      // campaign that never started sorts last in both orders.
      const va = a.startedAt;
      const vb = b.startedAt;
      if (!va || !vb) {
        return missingLast(va || null, vb || null) || tie(a, b);
      }
      return ((va < vb ? -1 : va > vb ? 1 : 0) * dir) || tie(a, b); // eslint-disable-line no-nested-ternary
    }
    const va = displayValue(a, field, mode);
    const vb = displayValue(b, field, mode);
    if (va === null || vb === null) {
      return missingLast(va, vb) || tie(a, b);
    }
    return ((va - vb) * dir) || tie(a, b);
  });
}

// tableRows is the sorted rows with the totals row (when present) pinned last.
export function tableRows(rows, sort, mode, { locale = 'en', totalsLabel = 'Total' } = {}) {
  const sorted = sortRows(rows, sort, mode, locale);
  const t = totalsRow(rows, totalsLabel);
  return t ? [...sorted, t] : sorted;
}

// The persisted state, validated -- anything unreadable is the default.
export function normalizeState(s) {
  const sort = s && s.sort;
  const okSort = sort && SORT_FIELDS.includes(sort.field) && (sort.order === 'asc' || sort.order === 'desc');
  return {
    sort: okSort ? { field: sort.field, order: sort.order } : { ...DEFAULT_STATE.sort },
    mode: s && MODES.includes(s.mode) ? s.mode : DEFAULT_STATE.mode,
    kind: s && KINDS.includes(s.kind) ? s.kind : DEFAULT_STATE.kind,
    view: normalizeView(s && s.view),
  };
}

// loadState / saveState: the session state (the Vue passes window.sessionStorage through
// brandMatrix.mjs::sessionStore). A missing store, a throwing accessor or bad JSON is the default.
export function loadState(store) {
  try {
    const raw = store ? store.getItem(STORAGE_KEY) : null;
    return normalizeState(raw ? JSON.parse(raw) : null);
  } catch {
    return normalizeState(null);
  }
}

export function saveState(store, state) {
  try {
    if (!store) {
      return false;
    }
    store.setItem(STORAGE_KEY, JSON.stringify(normalizeState(state)));
    return true;
  } catch {
    return false;
  }
}
