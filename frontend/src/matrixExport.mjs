// Fork (integrations listmonk/MATRIX-EXPORT-UNSUB-SPEC D11-D17). The pure half of the .xlsx export
// of the Campaign Matrix and the Brand Matrix: the rows the component already computed (its own row
// pipeline under the current filters -- this module never filters), every column of the matrix, and
// the values through the matrix modules' own displayValue / cell functions, turned into a plain sheet
// model: rows of { value, numFmt } cells, merges, column and row outline levels and hidden flags, the
// frozen panes. matrixExportWriter.mjs (the ONLY exceljs importer, by dynamic import) writes it. No
// Vue, no DOM, no exceljs; tested by matrixExport.test.mjs (yarn test).
import {
  CONVERSION_FIELDS as CM_CONVERSION_FIELDS, COUNT_FIELDS as CM_COUNT_FIELDS, GAP_FIELDS, MISSING, REASON_FIELDS,
  SMART_OFF_KEY, UNSUB_GROUP, UNSUB_ROUTE_FIELDS, brandCell, cellText, displayValue as cmDisplayValue, exportMidColumns,
  groupSpans, langCell, leftColumns, leftGroupHeaders, mountainDay, promoCell, statusCell,
} from './campaignMatrix.mjs'; // eslint-disable-line import/extensions
import {
  CONVERSION_FIELDS as BM_CONVERSION_FIELDS, ENGAGEMENT_FIELDS, SUBSCRIBER_FIELDS, conversionValue as bmConversionValue,
  displayValue as bmDisplayValue,
} from './brandMatrix.mjs'; // eslint-disable-line import/extensions
import { MISSING as CONV_MISSING, scopedCell } from './conversionCells.mjs'; // eslint-disable-line import/extensions

// D13: the two sheets -- Excel forbids '/' in a sheet name.
export const SHEET_NAMES = Object.freeze({ pct: '% and $', num: '#' });
export const MODES = Object.freeze(['pct', 'num']);

// D14: the number formats.
export const NUM_FMT = Object.freeze({
  rate: '0.00%', sales: '$#,##0', count: '#,##0', gap: '0.00', date: 'yyyy-mm-dd',
});

// The header rows: 1 = caption, window and filters; 2 = the group headers; 3 = the column headers.
export const HEADER_ROWS = 3;

// D14: the group header fills, the web groups' thead tints flattened onto white (style.scss) -- ARGB.
export const GROUP_FILLS = Object.freeze({
  'bm-eng': 'FFFFF4E3',
  'bm-subs': 'FFEBEDF9',
  'bm-shop': 'FFE3F2F0',
  'bm-gap': 'FFEFEFEF',
  'bm-skip': 'FFFDE5EA',
  [UNSUB_GROUP]: 'FFF1E8F5',
});

const isNum = (v) => typeof v === 'number' && Number.isFinite(v);
const groupClass = (cls) => String(cls || '').split(/\s+/).find((c) => GROUP_FILLS[c]) || '';

// D16: the file name -- `<prefix>-<caption>-<YYYY-MM-DD>.xlsx`, the caption slugged (lowercase, every
// run of non-alphanumerics one '-', trimmed), the date today's Mountain day.
export function slugCaption(caption) {
  return String(caption || '').toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '');
}

// suffix: the last distinguisher before the date (polish 2026-12-01, the user: `cmode` for a Campaign
// mode export), '' for none.
export function exportFileName(prefix, caption, now = new Date(), suffix = '') {
  const parts = [prefix, slugCaption(caption), suffix].filter(Boolean);
  return `${parts.join('-')}-${mountainDay(now)}.xlsx`;
}

// The Brand Matrix's window (its response carries none): the Mountain days from 60 days ago through
// today, the get-dashboard-brand-matrix window.
export function brandMatrixWindow(now = new Date()) {
  const to = mountainDay(now);
  const [y, m, d] = to.split('-').map(Number);
  const from = new Date(Date.UTC(y, m - 1, d - 60)).toISOString().slice(0, 10);
  return { from, to };
}

// D14 row 1: the caption, then the window, then the active non-caption filters (text built by the
// component), joined as the caption joins its parts.
export function headerLine(caption, window, filters = [], fromTo = (w) => `From ${w.from} to ${w.to}`) {
  const parts = [caption || ''];
  if (window && window.from && window.to) {
    parts.push(fromTo(window));
  }
  (Array.isArray(filters) ? filters : []).filter(Boolean).forEach((f) => parts.push(f));
  return parts.filter(Boolean).join(' · ');
}

// D14: a YYYY-MM-DD Mountain day as a real date (UTC midnight -- Excel's serial carries no zone).
export function dayToDate(day) {
  const m = typeof day === 'string' ? day.match(/^(\d{4})-(\d{2})-(\d{2})$/) : null;
  return m ? new Date(Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3]))) : null;
}

const text = (v) => ({ value: v === null || v === undefined ? '' : String(v) });
const missing = () => ({ value: MISSING });
const numCell = (v, numFmt) => (isNum(v) ? { value: v, numFmt } : missing());

// --- The Campaign Matrix -----------------------------------------------------------------------

// The Campaign Matrix column's numeric kind in a mode (null for a text column).
export function campaignKind(field, mode) {
  if (field === 'sent' || field === 'skipped' || REASON_FIELDS.includes(field)) return 'count';
  if (CM_COUNT_FIELDS.includes(field)) return mode === 'num' ? 'count' : 'rate';
  if (CM_CONVERSION_FIELDS.includes(field)) return mode === 'num' ? 'count' : 'sales';
  if (field === 'gp_rate') return 'rate';
  if (field === 'gmail_gap') return 'gap';
  if (GAP_FIELDS.includes(field)) return mode === 'num' ? 'count' : 'rate';
  return null;
}

// D12: every column regardless of view / expand state -- the left columns (Brand / Lang by the
// screen's rules) with every Skipped reason, then exportMidColumns (UNSUBSCRIBED with its routes,
// SHOP LINK ATTRIBUTION last). Each { field, label, heading, group, collapsible } -- collapsible marks
// the Skipped reasons and the UNSUBSCRIBED routes (D15's column outline groups).
export function campaignColumns({ showBrand = true, showLang = false, showGp = false } = {}) {
  const left = leftColumns(showBrand, showLang, true).map((c) => ({
    field: c.field,
    label: c.label,
    heading: c.group ? 'analytics.matrix.skipped' : '',
    group: c.group || '',
    collapsible: REASON_FIELDS.includes(c.field),
  }));
  const mid = exportMidColumns(showGp).map((c) => ({
    field: c.field,
    label: c.label,
    heading: c.heading,
    group: c.group,
    collapsible: UNSUB_ROUTE_FIELDS.includes(c.field),
  }));
  return [...left, ...mid];
}

// The group row over campaignColumns: the left part as leftGroupHeaders derives it (expanded), then
// the mid groups as groupSpans derives them -- so a span can never disagree with the columns.
export function campaignGroups({ showBrand = true, showLang = false, showGp = false } = {}) {
  const left = leftGroupHeaders(showBrand, showLang, true).filter((g) => g.span > 0);
  return [...left, ...groupSpans(exportMidColumns(showGp))].map((g) => ({ label: g.label, span: g.span, cls: g.cls }));
}

// One Campaign Matrix cell for the export: numbers through campaignMatrix.mjs::displayValue (the
// value the screen shows and sorts by), '—' when missing, Skipped's "off" as its text; text columns
// through the module's own cell functions, except Campaign (the full stored name) and Started (a real
// date). opts: { t, firstField, groupStatus (a group row's status summary text) }.
export function campaignCell(row, field, mode, { t = (k) => k, firstField = '', groupStatus = () => '' } = {}) {
  if (row.totals && field === firstField) {
    return text(row.name);
  }
  switch (field) {
    case 'status': {
      if (row.totals) return text('');
      if (row.group) return text(groupStatus(row));
      const s = statusCell(row);
      return text(s ? t(s.label) : '');
    }
    case 'date': {
      if (row.totals) return text('');
      const d = dayToDate(row.started);
      return d ? { value: d, numFmt: NUM_FMT.date } : missing();
    }
    case 'brand':
      return text(brandCell(row).text);
    case 'name':
      return text(row.totals ? '' : row.name);
    case 'lang':
      return text(langCell(row));
    case 'promo_code':
    case 'promo_step':
      return text(promoCell(row, field));
    default:
      break;
  }
  if (field === 'gp_rate' && row.totals) {
    return text('');
  }
  if (field === 'skipped') {
    const shown = cellText(row, 'skipped', mode, String, undefined, t);
    if (shown === t(SMART_OFF_KEY)) return text(shown);
  }
  const kind = campaignKind(field, mode);
  return numCell(cmDisplayValue(row, field, mode), NUM_FMT[kind]);
}

// --- The Brand Matrix --------------------------------------------------------------------------

// D12: the Brand Matrix's on-screen columns (BrandMatrix.vue), in order.
export const BRAND_ENGAGEMENT_LABELS = Object.freeze({
  views: 'dashboard.matrix.views',
  clicks: 'dashboard.matrix.clicks',
  hard_bounces: 'dashboard.matrix.hardBounces',
  blocks: 'dashboard.matrix.blocks',
  complaints: 'dashboard.matrix.complaints',
});
export const BRAND_SUBSCRIBER_LABELS = Object.freeze({
  total: 'dashboard.matrix.subscr',
  active: 'dashboard.matrix.active',
  held: 'dashboard.matrix.held',
  unsubscribed: 'dashboard.matrix.unsub',
  blocked: 'dashboard.matrix.blocked',
});

export function brandColumns() {
  return [
    ...[['status', 'dashboard.matrix.health'], ['brand', 'dashboard.matrix.brand'], ['sent', 'dashboard.matrix.sent']]
      .map(([field, label]) => ({
        field, label, heading: '', group: '',
      })),
    ...ENGAGEMENT_FIELDS.map((f) => ({
      field: f, label: BRAND_ENGAGEMENT_LABELS[f], heading: 'dashboard.matrix.engagement', group: 'bm-eng',
    })),
    {
      field: 'spam_rate', label: 'dashboard.matrix.spam', heading: 'dashboard.matrix.engagement', group: 'bm-eng',
    },
    ...BM_CONVERSION_FIELDS.map((f) => ({
      field: f, label: `analytics.conversions.${f}`, heading: 'analytics.conversions.title', group: 'bm-eng',
    })),
    ...SUBSCRIBER_FIELDS.map((f) => ({
      field: f, label: BRAND_SUBSCRIBER_LABELS[f], heading: 'globals.terms.subscribers', group: 'bm-subs',
    })),
  ].map((c) => ({ ...c, collapsible: false }));
}

// The group row over brandColumns (consecutive columns under one heading are one span; Engagement and
// Conversions are separate groups on screen even though both are tinted bm-eng).
export function brandGroups() {
  const out = [];
  brandColumns().forEach((c) => {
    const last = out[out.length - 1];
    if (last && last.label === c.heading) {
      last.span += 1;
      return;
    }
    out.push({ label: c.heading, span: 1, cls: c.heading ? `${c.group} bm-group` : '' });
  });
  return out;
}

export function brandKind(field, mode) {
  if (field === 'status' || field === 'brand') return null;
  if (ENGAGEMENT_FIELDS.includes(field)) return mode === 'num' ? 'count' : 'rate';
  if (field === 'spam_rate') return 'rate';
  if (BM_CONVERSION_FIELDS.includes(field)) return mode === 'num' ? 'count' : 'sales';
  return 'count';
}

// One Brand Matrix cell: numbers through brandMatrix.mjs::displayValue; the health status as the
// chip's label; the Brand cell as on screen (the lowercase slug, the totals row its label).
// Stage 4 R2: Tracked / Matched are '—' exactly where the screen's cell is -- conversionCells.mjs's
// scopedCell over the component's conversions document (no document => '—'); otherwise the value.
export function brandMatrixCell(row, field, mode, { t = (k) => k, conversions = null } = {}) {
  if (field === 'status') {
    return text(row.status ? t(`brands.status.${row.status}`) : '');
  }
  if (field === 'brand') {
    return text(row.totals ? row.label : String(row.brand || '').toLowerCase());
  }
  if (field === 'spam_rate' && row.totals) {
    return text('');
  }
  if (BM_CONVERSION_FIELDS.includes(field) && scopedCell(bmConversionValue(row, field), conversions, String).orders === CONV_MISSING) {
    return missing();
  }
  return numCell(bmDisplayValue(row, field, mode), NUM_FMT[brandKind(field, mode)]);
}

// --- The sheet model ---------------------------------------------------------------------------

// rowOutline (Campaign mode, D14): each row's outline level (its depth -- a group's children are level
// 1) and whether it is hidden: a child is hidden iff any group above it is collapsed on screen.
// `expanded` is the on-screen set of expanded group keys. Rows outside Campaign mode are level 0.
export function rowOutline(rows, expanded = new Set()) {
  const stack = [];
  return rows.map((r) => {
    const depth = isNum(r.depth) ? r.depth : 0;
    while (stack.length && stack[stack.length - 1].depth >= depth) stack.pop();
    const hidden = !r.totals && stack.some((a) => !expanded.has(a.key));
    if (r.group && r.rowKey) stack.push({ depth, key: r.rowKey });
    return { level: r.totals ? 0 : Math.min(depth, 7), hidden };
  });
}

// Stage 4 R1 -- the sheet-wide outline levels exceljs compares against: it marks a column / row
// `collapsed` when its outlineLevel >= the sheet's outlineLevelCol / outlineLevelRow. So the level is
// 1 when any group is collapsed on screen (its hidden members are marked collapsed) and one above the
// deepest level when none is (an all-open export is not marked collapsed); 0 with no outline at all.
// One sheet-wide value: a mixed state marks every level-1 member collapsed (exceljs's limit).
export function outlineLevels(columns, rowProps) {
  const level = (items) => {
    const max = items.reduce((m, x) => Math.max(m, x.outlineLevel || 0), 0);
    if (max === 0) return 0;
    return items.some((x) => x.outlineLevel && x.hidden) ? 1 : max + 1;
  };
  return { col: level(columns), row: level(rowProps) };
}

// buildSheet -> { name, rows: [[{ value, numFmt?, bold?, fill? }]], merges: [{ top, left, bottom,
// right }] (1-based), columns: [{ outlineLevel, hidden, width }], rowProps: [{ outlineLevel, hidden }],
// freeze: { xSplit, ySplit }, outline: { summaryRight: false, summaryBelow: false }, outlineLevels:
// { col, row } (outlineLevels below) }.
//   columns / groups: the matrix's (campaignColumns + campaignGroups, or brandColumns + brandGroups);
//   cell(row, field, mode): the matrix's cell function; collapsed(column): whether that collapsible
//   column's group is collapsed on screen; outline: rowOutline's result (or null); freezeField: the
//   last frozen column's field; t: the translator.
export function buildSheet({
  mode, rows, columns, groups, line, cell, collapsed = () => false, outline = null, freezeField, t = (k) => k,
}) {
  const out = {
    name: SHEET_NAMES[mode],
    rows: [],
    merges: [],
    columns: [],
    rowProps: [],
    freeze: { xSplit: Math.max(0, columns.findIndex((c) => c.field === freezeField) + 1), ySplit: HEADER_ROWS },
    outline: { summaryRight: false, summaryBelow: false },
  };

  out.rows.push([{ value: line, bold: true }]);
  out.rowProps.push({ outlineLevel: 0, hidden: false });

  // Polish 2026-12-01 (the user): a column under no group has no blank group cell -- its header is
  // merged down over rows 2-3 (the value in the merge's top cell; Excel's default bottom alignment
  // keeps it level with the other row-3 headers). A labelled group spans row 2 as before.
  const headerRow = columns.map((c) => ({ value: t(c.label), bold: true, fill: GROUP_FILLS[c.group] || null }));
  const groupRow = [];
  let col = 1;
  groups.forEach((g) => {
    const fill = GROUP_FILLS[groupClass(g.cls)] || null;
    if (!g.label) {
      for (let i = 0; i < g.span; i += 1) {
        const c = col + i;
        groupRow.push(headerRow[c - 1]);
        headerRow[c - 1] = { value: '', fill: headerRow[c - 1].fill };
        out.merges.push({
          top: 2, left: c, bottom: 3, right: c,
        });
      }
      col += g.span;
      return;
    }
    for (let i = 0; i < g.span; i += 1) {
      groupRow.push(i === 0 ? { value: t(g.label), bold: true, fill } : { value: '', fill });
    }
    if (g.span > 1) {
      out.merges.push({
        top: 2, left: col, bottom: 2, right: col + g.span - 1,
      });
    }
    col += g.span;
  });
  out.rows.push(groupRow);
  out.rowProps.push({ outlineLevel: 0, hidden: false });

  out.rows.push(headerRow);
  out.rowProps.push({ outlineLevel: 0, hidden: false });

  rows.forEach((r, i) => {
    out.rows.push(columns.map((c) => ({ ...cell(r, c.field, mode), ...(r.totals ? { bold: true } : {}) })));
    const o = outline ? outline[i] : { level: 0, hidden: false };
    out.rowProps.push({ outlineLevel: o.level, hidden: o.hidden });
  });

  out.columns = columns.map((c) => ({
    outlineLevel: c.collapsible ? 1 : 0,
    hidden: !!c.collapsible && collapsed(c),
    width: c.field === 'name' ? 60 : 14,
  }));
  out.outlineLevels = outlineLevels(out.columns, out.rowProps);
  return out;
}

// D11-D17: the Campaign Matrix workbook model. rows: the component's own rows (in Campaign mode
// groupedTableRows with every group expanded, carrying depth / rowKey / group); expandedGroups: the
// on-screen set; skippedExpanded / unsubExpanded: the on-screen group boxes.
export function campaignWorkbook({
  rows, showBrand = true, showLang = false, showGp = false, caption = '', window = null, filters = [],
  skippedExpanded = false, unsubExpanded = false, campaignMode = false, expandedGroups = new Set(),
  t = (k) => k, groupStatus = () => '', fromTo, now = new Date(),
}) {
  const cols = campaignColumns({ showBrand, showLang, showGp });
  const groups = campaignGroups({ showBrand, showLang, showGp });
  const line = headerLine(caption, window, filters, fromTo);
  const outline = campaignMode ? rowOutline(rows, expandedGroups) : null;
  const firstField = cols[0].field;
  const collapsed = (c) => (REASON_FIELDS.includes(c.field) ? !skippedExpanded : !unsubExpanded);
  return {
    // Polish 2026-12-01 (the user): a Campaign mode export says so in its name.
    fileName: exportFileName('campaign-matrix', caption, now, campaignMode ? 'cmode' : ''),
    sheets: MODES.map((mode) => buildSheet({
      mode,
      rows,
      columns: cols,
      groups,
      line,
      cell: (r, f, m) => campaignCell(r, f, m, { t, firstField, groupStatus }),
      collapsed,
      outline,
      freezeField: 'name',
      t,
    })),
  };
}

// The Brand Matrix workbook model: its on-screen rows (sorted, totals last), no collapsible group.
export function brandWorkbook({
  rows, caption = '', window = null, filters = [], t = (k) => k, fromTo, now = new Date(), conversions = null,
}) {
  const line = headerLine(caption, window, filters, fromTo);
  return {
    fileName: exportFileName('brand-matrix', caption, now),
    sheets: MODES.map((mode) => buildSheet({
      mode,
      rows,
      columns: brandColumns(),
      groups: brandGroups(),
      line,
      cell: (r, f, m) => brandMatrixCell(r, f, m, { t, conversions }),
      freezeField: 'brand',
      t,
    })),
  };
}
