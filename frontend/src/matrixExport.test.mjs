// Fork (integrations listmonk/MATRIX-EXPORT-UNSUB-SPEC I11-I15) -- the pure half of the .xlsx export
// (matrixExport.mjs): the columns, the values against the matrix modules' own displayValue / cell
// functions (agreement, not literals), the outline, the sheet names and header merges, and that
// exceljs is reached only through matrixExportWriter.mjs's dynamic import.
// Run: node --test src/matrixExport.test.mjs
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import {
  HEADER_ROWS, NUM_FMT, SHEET_NAMES, outlineLevels, brandColumns, brandGroups, brandMatrixWindow, brandWorkbook, campaignCell, campaignColumns,
  campaignGroups, campaignWorkbook, exportFileName, headerLine, rowOutline, slugCaption,
} from './matrixExport.mjs'; // eslint-disable-line import/extensions
import {
  MISSING, REASON_FIELDS, SHOP_FIELDS, UNSUB_FIELDS, UNSUB_ROUTE_FIELDS, brandCell, displayValue, langCell, leftColumns,
  midColumns, promoCell, shapeRows, statusCell, tableRows,
} from './campaignMatrix.mjs'; // eslint-disable-line import/extensions
import { ALL_EXPANDED, groupedTableRows } from './campaignGroups.mjs'; // eslint-disable-line import/extensions
import {
  conversionValue as bmConversionValue, displayValue as bmDisplayValue, shapeRows as bmShapeRows, tableRows as bmTableRows,
} from './brandMatrix.mjs'; // eslint-disable-line import/extensions
import { scopedCell } from './conversionCells.mjs'; // eslint-disable-line import/extensions

const T = (k) => `T(${k})`;

const api = [
  {
    id: 1,
    name: 'A spring campaign whose stored name is longer than sixty characters, to prove the export never truncates it',
    status: 'finished',
    evergreen: false,
    send_day: '2026-10-20',
    started_at: '2026-10-20T16:00:00Z',
    brand: 'ruze',
    lang: 'en',
    sent: 1000,
    skipped: 6,
    skipped_lookback: 2,
    skipped_lookahead: 1,
    skipped_silent: 2,
    skipped_purchased: 1,
    views: 300,
    clicks: 50,
    shop_founder: 5,
    shop_self: 3,
    shop_creator: 2,
    shop_corp: 0,
    hard_bounces: 10,
    soft_bounces: 4,
    complaints: 1,
    unsub_total: 4,
    unsub_footer: 2,
    unsub_one_click: 1,
    unsub_preferences: 1,
    tracked: { orders: 3, sales_usd: 120.5 },
    matched: null,
    gp_rate: 0.0025,
    gp_thresholds: { warn: 0.001, issues: 0.003 },
    promo_code: 'BFCM',
    promo_step: 2,
    set_key: 'set-a',
  },
  {
    id: 2,
    name: 'Autumn',
    status: 'finished',
    evergreen: false,
    send_day: '2026-09-15',
    started_at: '2026-09-15T16:00:00Z',
    brand: 'thirstygirl',
    lang: 'fr',
    sent: 500,
    skipped: 0,
    smart_off: true,
    views: 100,
    clicks: 10,
    shop_founder: null,
    shop_self: null,
    shop_creator: null,
    shop_corp: null,
    hard_bounces: 0,
    soft_bounces: 0,
    complaints: 0,
    tracked: null,
    matched: null,
    set_key: 'set-a',
  },
  {
    id: 3,
    name: 'Welcome',
    status: 'running',
    evergreen: true,
    started_at: '2026-08-01T16:00:00Z',
    last_sent: '2026-10-25',
    brand: 'ruze',
    sent: 80,
    views: 20,
    clicks: 4,
    unsub_total: 1,
    unsub_preferences: 1,
  },
];

const rows = () => tableRows(shapeRows(api), { field: 'date', order: 'desc' }, 'pct', { totalsLabel: 'Total' });

// --- I11 ---

test('I11: export columns = every left column (expanded) + the Health mids with the UNSUB routes + the shop columns last', () => {
  [true, false].forEach((showBrand) => [true, false].forEach((showLang) => [true, false].forEach((showGp) => {
    const cols = campaignColumns({ showBrand, showLang, showGp }).map((c) => c.field);
    const left = leftColumns(showBrand, showLang, true).map((c) => c.field);
    const health = midColumns(showGp, 'health', true).map((c) => c.field);
    assert.deepEqual(cols, [...left, ...health, ...SHOP_FIELDS]);
    REASON_FIELDS.forEach((f) => assert.ok(cols.includes(f), f));
    UNSUB_FIELDS.forEach((f) => assert.ok(cols.includes(f), f));
    assert.equal(cols.includes('brand'), showBrand);
    assert.equal(cols.includes('lang'), showLang);
    assert.equal(cols.includes('gp_rate'), showGp);
    // UNSUBSCRIBED right after CONVERSIONS; SHOP LINK ATTRIBUTION the far right.
    assert.equal(cols[cols.indexOf('unsub_total') - 1], 'matched');
    assert.deepEqual(cols.slice(-4), [...SHOP_FIELDS]);
  })));
  // The Brand Matrix: its on-screen columns.
  assert.deepEqual(brandColumns().map((c) => c.field), [
    'status', 'brand', 'sent', 'views', 'clicks', 'hard_bounces', 'blocks', 'complaints', 'spam_rate', 'tracked', 'matched',
    'total', 'active', 'held', 'unsubscribed', 'blocked',
  ]);
  const vue = readFileSync(new URL('./components/BrandMatrix.vue', import.meta.url), 'utf8');
  brandColumns().filter((c) => !['status', 'brand', 'sent', 'spam_rate', 'tracked', 'matched'].includes(c.field))
    .forEach((c) => assert.ok(vue.includes(`'${c.label}'`), `${c.label} is the screen's label`));
});

// --- I12 ---

test('I12: every numeric cell agrees with displayValue in both modes; missing is —; text cells agree with the cell functions', () => {
  const r = rows();
  const cols = campaignColumns({ showBrand: true, showLang: true, showGp: true });
  const firstField = cols[0].field;
  ['pct', 'num'].forEach((mode) => r.forEach((row) => cols.forEach((c) => {
    const cell = campaignCell(row, c.field, mode, { t: T, firstField });
    const msg = `${mode} ${row.id} ${c.field}`;
    if (row.totals && c.field === firstField) {
      assert.equal(cell.value, 'Total', msg);
      return;
    }
    switch (c.field) {
      case 'status': assert.equal(cell.value, row.totals ? '' : T(statusCell(row).label), msg); return;
      case 'brand': assert.equal(cell.value, brandCell(row).text, msg); return;
      case 'lang': assert.equal(cell.value, langCell(row), msg); return;
      case 'promo_code': case 'promo_step': assert.equal(cell.value, promoCell(row, c.field), msg); return;
      case 'name': assert.equal(cell.value, row.totals ? '' : row.name, msg); return;
      case 'date':
        if (row.totals) assert.equal(cell.value, '', msg);
        else {
          assert.ok(cell.value instanceof Date, msg);
          assert.equal(cell.value.toISOString().slice(0, 10), row.started, msg);
          assert.equal(cell.numFmt, NUM_FMT.date);
        }
        return;
      default:
        break;
    }
    if (c.field === 'gp_rate' && row.totals) {
      assert.equal(cell.value, '', msg);
      return;
    }
    if (c.field === 'skipped' && row.smartOff && !row.totals) {
      assert.equal(cell.value, T('analytics.matrix.off'), msg);
      return;
    }
    const v = displayValue(row, c.field, mode);
    if (v === null) {
      assert.equal(cell.value, MISSING, msg);
      assert.equal(cell.numFmt, undefined, msg);
    } else {
      assert.equal(cell.value, v, msg);
      assert.ok(Object.values(NUM_FMT).includes(cell.numFmt), msg);
    }
  })));
  // The full stored name (never nameCell's truncation), and the formats per mode.
  assert.equal(campaignCell(r.find((x) => x.id === 1), 'name', 'pct').value, api[0].name);
  const one = r.find((x) => x.id === 1);
  assert.equal(campaignCell(one, 'unsub_total', 'pct').numFmt, NUM_FMT.rate);
  assert.equal(campaignCell(one, 'unsub_total', 'num').numFmt, NUM_FMT.count);
  assert.equal(campaignCell(one, 'tracked', 'pct').numFmt, NUM_FMT.sales);
  assert.equal(campaignCell(one, 'tracked', 'num').numFmt, NUM_FMT.count);
  assert.equal(campaignCell(one, 'sent', 'pct').numFmt, NUM_FMT.count);

  // The Brand Matrix: every numeric cell through brandMatrix.mjs::displayValue.
  const bm = bmTableRows(bmShapeRows([
    {
      brand: 'ruze', sent: 100, views: 10, clicks: 2, hard_bounces: 1, blocks: 0, complaints: 0, subscribers: { total: 5 }, health: { status: 'ok', spam_rate: 0.001 },
    },
    {
      brand: 'bnkd', sent: null, views: 0, subscribers: { total: 3 }, health: { status: 'warn' }, tracked: { orders: 2, sales_usd: 50 },
    },
  ], {}), { field: 'clicks', order: 'desc' }, 'pct', { totalsLabel: 'All brands' });
  // Stage 4 R2: Tracked / Matched follow the SCREEN's rule (BrandMatrix.vue -- scopedCell over the
  // conversions document): '—' with no document, the value with one.
  const DOC = { as_of: '2026-12-01T15:00:00Z', tracked_floor: '2026-03-01', matched_floor: '2026-03-01' };
  [DOC, null].forEach((conversions) => {
    const wb = brandWorkbook({
      rows: bm, caption: 'All brands', t: T, conversions,
    });
    wb.sheets.forEach((s, si) => {
      const mode = si === 0 ? 'pct' : 'num';
      bm.forEach((row, ri) => brandColumns().forEach((c, ci) => {
        const cell = s.rows[HEADER_ROWS + ri][ci];
        const msg = `${mode} ${row.brand} ${c.field} doc=${!!conversions}`;
        if (c.field === 'status') assert.equal(cell.value, row.status ? T(`brands.status.${row.status}`) : '');
        else if (c.field === 'brand') assert.equal(cell.value, row.totals ? row.label : row.brand);
        else if (c.field === 'spam_rate' && row.totals) assert.equal(cell.value, '');
        else if (['tracked', 'matched'].includes(c.field)) {
          const screen = scopedCell(bmConversionValue(row, c.field), conversions, String);
          if (screen.orders === MISSING) assert.equal(cell.value, MISSING, msg);
          else assert.equal(cell.value, bmDisplayValue(row, c.field, mode), msg);
          assert.equal(cell.value === MISSING, !conversions, msg);
        } else {
          const v = bmDisplayValue(row, c.field, mode);
          assert.equal(cell.value, v === null ? MISSING : v, msg);
        }
      }));
    });
  });
});

// --- I13 ---

test('I13: the Skipped reasons and UNSUB routes are level-1 column groups, hidden iff collapsed on screen', () => {
  const cols = campaignColumns({ showBrand: true, showLang: true, showGp: true });
  [[false, false], [true, false], [false, true], [true, true]].forEach(([skippedExpanded, unsubExpanded]) => {
    const wb = campaignWorkbook({
      rows: rows(), showBrand: true, showLang: true, showGp: true, skippedExpanded, unsubExpanded, t: T,
    });
    wb.sheets.forEach((s) => {
      assert.equal(s.columns.length, cols.length);
      assert.deepEqual(s.outline, { summaryRight: false, summaryBelow: false });
      cols.forEach((c, i) => {
        const reason = REASON_FIELDS.includes(c.field);
        const route = UNSUB_ROUTE_FIELDS.includes(c.field);
        assert.equal(s.columns[i].outlineLevel, reason || route ? 1 : 0, c.field);
        let hidden = false;
        if (reason) hidden = !skippedExpanded;
        if (route) hidden = !unsubExpanded;
        assert.equal(s.columns[i].hidden, hidden, `${c.field} ${skippedExpanded} ${unsubExpanded}`);
      });
      // The summary columns (Skipped Total, UNSUB Total) are never in the outline.
      assert.equal(s.columns[cols.findIndex((c) => c.field === 'skipped')].outlineLevel, 0);
      assert.equal(s.columns[cols.findIndex((c) => c.field === 'unsub_total')].outlineLevel, 0);
    });
  });
  // The Brand Matrix has no collapsible group.
  brandWorkbook({ rows: [], t: T }).sheets.forEach((s) => s.columns.forEach((c) => {
    assert.equal(c.outlineLevel, 0);
    assert.equal(c.hidden, false);
  }));
});

test('I13: Campaign mode -- a collapsed group\'s children are present at row level 1 and hidden; the totals row last', () => {
  const shaped = shapeRows(api);
  const opts = {
    sort: { field: 'date', order: 'desc' }, mode: 'pct', totalsLabel: 'Total',
  };
  const all = groupedTableRows(shaped, { ...opts, expanded: ALL_EXPANDED });
  const group = all.find((r) => r.group);
  assert.ok(group, 'the set-a group');
  const onScreen = groupedTableRows(shaped, { ...opts, expanded: new Set() });
  assert.ok(all.length > onScreen.length, 'every child is present in the export');

  [new Set(), new Set([group.rowKey])].forEach((expanded) => {
    const wb = campaignWorkbook({
      rows: all, campaignMode: true, expandedGroups: expanded, t: T, groupStatus: () => 'GROUP STATUS',
    });
    wb.sheets.forEach((s) => {
      const props = s.rowProps.slice(HEADER_ROWS);
      assert.equal(props.length, all.length);
      all.forEach((r, i) => {
        if (r.depth > 0) {
          assert.equal(props[i].outlineLevel, 1, `child ${r.id}`);
          assert.equal(props[i].hidden, !expanded.has(group.rowKey), `child ${r.id}`);
        } else {
          assert.equal(props[i].outlineLevel, 0);
          assert.equal(props[i].hidden, false);
        }
      });
      // The totals row last; the group row carries its status summary.
      assert.equal(all[all.length - 1].totals, true);
      assert.equal(s.rows[s.rows.length - 1][0].value, 'Total');
      const gi = all.indexOf(group);
      assert.equal(s.rows[HEADER_ROWS + gi][0].value, 'GROUP STATUS');
    });
  });
  // Nested groups: a child under a collapsed parent is hidden whatever its own set's state.
  const nested = [
    { group: true, rowKey: 's:x', depth: 0 }, { group: true, rowKey: 'e:y', depth: 1 }, { id: 9, depth: 2 }, { id: 10, depth: 0 },
    { totals: true },
  ];
  assert.deepEqual(rowOutline(nested, new Set(['e:y'])).map((o) => o.hidden), [false, true, true, false, false]);
  assert.deepEqual(rowOutline(nested, new Set(['s:x'])).map((o) => o.hidden), [false, false, true, false, false]);
  assert.deepEqual(rowOutline(nested, new Set(['s:x', 'e:y'])).map((o) => o.hidden), [false, false, false, false, false]);
});

// Stage 4 R1 -- the sheet-wide outline levels the writer hands exceljs (which marks a member
// collapsed when its level >= the sheet's): 1 when any group is collapsed on screen, one above the
// deepest level when none is, 0 with no outline.
test('R1: outlineLevels -- collapsed => 1, all open => max + 1, no outline => 0', () => {
  [[false, false, 1], [true, false, 1], [false, true, 1], [true, true, 2]].forEach(([skippedExpanded, unsubExpanded, want]) => {
    const wb = campaignWorkbook({
      rows: rows(), showGp: true, skippedExpanded, unsubExpanded, t: T,
    });
    wb.sheets.forEach((s) => {
      assert.equal(s.outlineLevels.col, want, `${skippedExpanded} ${unsubExpanded}`);
      assert.equal(s.outlineLevels.row, 0, 'no Campaign mode, no row outline');
      // exceljs's own rule over the model: a visible member is never collapsed when all are open,
      // and every hidden member is collapsed.
      s.columns.filter((c) => c.outlineLevel).forEach((c) => {
        const collapsed = c.outlineLevel >= s.outlineLevels.col;
        if (c.hidden) assert.ok(collapsed);
        if (skippedExpanded && unsubExpanded) assert.ok(!collapsed);
      });
    });
  });
  // Campaign mode rows: a collapsed group => 1; all open => deepest + 1.
  const props = (hidden) => [{ outlineLevel: 0 }, { outlineLevel: 1, hidden }, { outlineLevel: 2, hidden }];
  assert.deepEqual(outlineLevels([], props(true)), { col: 0, row: 1 });
  assert.deepEqual(outlineLevels([], props(false)), { col: 0, row: 3 });
  // The Brand Matrix: no outline at all.
  brandWorkbook({ rows: [], t: T }).sheets.forEach((s) => assert.deepEqual(s.outlineLevels, { col: 0, row: 0 }));
  const writer = readFileSync(new URL('./matrixExportWriter.mjs', import.meta.url), 'utf8');
  assert.match(writer, /ws\.properties\.outlineLevelCol = levels\.col;/);
  assert.match(writer, /ws\.properties\.outlineLevelRow = levels\.row;/);
});

// --- I14 ---

test('I14: sheet names "% and $" and "#"; header rows 2-3 with merges matching the group spans', () => {
  assert.deepEqual(SHEET_NAMES, { pct: '% and $', num: '#' });
  [true, false].forEach((showGp) => {
    const wb = campaignWorkbook({
      rows: rows(), showBrand: true, showLang: false, showGp, caption: 'All brands', window: { from: '2026-10-02', to: '2026-12-01' }, t: T,
    });
    assert.deepEqual(wb.sheets.map((s) => s.name), ['% and $', '#']);
    const groups = campaignGroups({ showBrand: true, showLang: false, showGp });
    const cols = campaignColumns({ showBrand: true, showLang: false, showGp });
    wb.sheets.forEach((s) => {
      assert.equal(groups.reduce((t, g) => t + g.span, 0), cols.length);
      assert.equal(s.rows[1].length, cols.length);
      // Polish 2026-12-01: a column under no group carries its header in row 2, merged down over
      // rows 2-3 (row 3 blank); a labelled group spans row 2 and its columns' headers are in row 3.
      let col = 1;
      const want = [];
      groups.forEach((g) => {
        if (!g.label) {
          for (let k = 0; k < g.span; k += 1) {
            const c = col + k;
            assert.equal(s.rows[1][c - 1].value, T(cols[c - 1].label));
            assert.equal(s.rows[2][c - 1].value, '');
            want.push({
              top: 2, left: c, bottom: 3, right: c,
            });
          }
        } else {
          assert.equal(s.rows[1][col - 1].value, T(g.label));
          for (let k = 0; k < g.span; k += 1) assert.equal(s.rows[2][col + k - 1].value, T(cols[col + k - 1].label));
          if (g.span > 1) {
            want.push({
              top: 2, left: col, bottom: 2, right: col + g.span - 1,
            });
          }
        }
        col += g.span;
      });
      assert.deepEqual(s.merges, want);
      // The group spans walk the columns: each column under a span carries that heading.
      let i = 0;
      groups.forEach((g) => {
        cols.slice(i, i + g.span).forEach((c) => assert.equal(c.heading, g.label, c.field));
        i += g.span;
      });
      assert.equal(s.freeze.ySplit, 3);
      assert.equal(s.freeze.xSplit, cols.findIndex((c) => c.field === 'name') + 1);
      assert.equal(s.rows[0][0].value, 'All brands · From 2026-10-02 to 2026-12-01');
    });
  });
  const bw = brandWorkbook({ rows: [], caption: 'All brands', t: T });
  bw.sheets.forEach((s) => {
    assert.equal(brandGroups().reduce((t, g) => t + g.span, 0), brandColumns().length);
    assert.equal(s.freeze.xSplit, 2);
    const mergesOf = (g) => {
      if (!g.label) return g.span;
      return g.span > 1 ? 1 : 0;
    };
    assert.equal(s.merges.length, brandGroups().reduce((n, g) => n + mergesOf(g), 0));
  });
});

test('D14/D16: the header line, the file name and the Brand Matrix window', () => {
  const line = headerLine('BNKD Wellness · English', { from: 'a', to: 'b' }, ['Broadcasts', 'Name contains "x"']);
  assert.equal(line, 'BNKD Wellness · English · From a to b · Broadcasts · Name contains "x"');
  assert.equal(slugCaption('BNKD Wellness · English'), 'bnkd-wellness-english');
  const now = new Date('2026-12-01T20:00:00Z');
  assert.equal(exportFileName('campaign-matrix', 'All brands · French', now), 'campaign-matrix-all-brands-french-2026-12-01.xlsx');
  assert.deepEqual(brandMatrixWindow(now), { from: '2026-10-02', to: '2026-12-01' });
  // Polish 2026-12-01: a Campaign mode export carries "cmode" in its name; otherwise not.
  const wbName = (campaignMode) => campaignWorkbook({
    rows: [], caption: 'All brands', campaignMode, now,
  }).fileName;
  assert.equal(wbName(true), 'campaign-matrix-cmode-all-brands-2026-12-01.xlsx');
  assert.equal(wbName(false), 'campaign-matrix-all-brands-2026-12-01.xlsx');
  // Late evening UTC-wise is still the Mountain day.
  assert.equal(exportFileName('brand-matrix', 'All brands', new Date('2026-12-02T03:00:00Z')), 'brand-matrix-all-brands-2026-12-01.xlsx');
});

// --- I15 ---

test('I15: exceljs is reached only through a dynamic import in matrixExportWriter.mjs', () => {
  const root = fileURLToPath(new URL('.', import.meta.url));
  const files = [];
  const walk = (d) => readdirSync(d).forEach((n) => {
    const p = join(d, n);
    if (statSync(p).isDirectory()) walk(p);
    else if (/\.(m?js|vue|ts)$/.test(n)) files.push(p);
  });
  walk(root);
  const staticImport = /import\s+[^;()]*?from\s+['"]exceljs['"]|require\(\s*['"]exceljs['"]\s*\)|^\s*import\s+['"]exceljs['"]/m;
  files.forEach((p) => {
    const src = readFileSync(p, 'utf8');
    assert.doesNotMatch(src, staticImport, p);
    if (/['"]exceljs['"]/.test(src) && !p.endsWith('.test.mjs')) {
      assert.ok(p.endsWith('matrixExportWriter.mjs'), `${p} names exceljs`);
    }
  });
  const writer = readFileSync(new URL('./matrixExportWriter.mjs', import.meta.url), 'utf8');
  assert.match(writer, /await import\('exceljs'\)/);
  // The components load the writer on click, never statically.
  ['./components/CampaignMatrix.vue', './components/BrandMatrix.vue'].forEach((p) => {
    const vue = readFileSync(new URL(p, import.meta.url), 'utf8');
    assert.match(vue, /await import\('\.\.\/matrixExportWriter\.mjs'\)/, p);
    assert.doesNotMatch(vue, /import\s+[^;()]*from\s+['"]\.\.\/matrixExportWriter\.mjs['"]/, p);
  });
});
