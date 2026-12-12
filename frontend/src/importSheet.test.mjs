// Fork (integrations listmonk/IMPORT-SHEET-SPEC I15, I16) -- the Import page's sheet decisions, and
// the page itself read as text (as pageState.test.mjs does).
// Run: node --test src/importSheet.test.mjs.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  canConfirm, canPreview, defaultStatus, freshForm, isPreviewStale, listRows, previewKey, sheetParams,
  summaryRows, warnings,
} from './importSheet.mjs'; // eslint-disable-line import/extensions

const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8');
const file = (name, size = 10, lastModified = 1) => ({ name, size, lastModified });

const subPreview = {
  mode: 'subscribe',
  content_hash: 'h',
  encoding: 'utf-8',
  delimiter: 'comma',
  rows: 7,
  subscribers: 5,
  new: 2,
  existing: 3,
  blocklisted: 1,
  languages: { fr: 2, none: 3 },
  unrecognised_langs: [{ value: 'klingon', count: 1 }],
  blank_names: 1,
  will_fill_name: 1,
  will_fill_lang: 2,
  lists: [{
    id: 4, name: 'Acme news', already: 1, will_add: 3, skipped_optout: 1,
  }],
  skipped: [{ row: 3, email: 'bad', reason: 'invalid email' }],
  skipped_total: 1,
  duplicates: [{ email: 'a@x.test', rows: [2, 5] }],
  duplicates_total: 1,
  duplicate_rows: 1,
};

// I15 -- Confirmed is the status default on load, after a reset and on return to Subscribe.
test('I15: Confirmed is the default status; blocklist has its one value', () => {
  assert.equal(freshForm().subStatus, 'confirmed');
  assert.equal(freshForm().mode, 'subscribe');
  assert.equal(freshForm().backfill, true);
  assert.equal(defaultStatus('subscribe'), 'confirmed');
  assert.equal(defaultStatus('blocklist'), 'unsubscribed');

  const vue = read('./views/Import.vue');
  // On load and after reset: the form IS freshForm(); on a mode change: defaultStatus(mode).
  assert.match(vue, /form: freshForm\(\)/);
  assert.match(vue, /resetForm\(\) \{\s*this\.form = freshForm\(\);/);
  assert.match(vue, /this\.form\.subStatus = defaultStatus\(this\.form\.mode\)/);
  assert.doesNotMatch(vue, /subStatus = 'unconfirmed'/);
});

// I15 -- any change to mode, status, lists, the not-new switch or the file discards a preview.
test('I15: a shown preview is stale once an option or the file changes', () => {
  const form = { ...freshForm(), lists: [{ id: 4 }, { id: 2 }], file: file('a.csv') };
  const shown = { preview: subPreview, key: previewKey(form) };
  assert.equal(isPreviewStale(shown, form), false);
  assert.equal(isPreviewStale(shown, { ...form, lists: [{ id: 2 }, { id: 4 }] }), false, 'list order is not a change');
  assert.equal(isPreviewStale(shown, { ...form, file: file('a.csv') }), false, 'the same file');

  const changes = {
    mode: { mode: 'blocklist' },
    status: { subStatus: 'unconfirmed' },
    lists: { lists: [{ id: 4 }] },
    'not-new switch': { backfill: false },
    'another file': { file: file('b.csv') },
    'the file edited': { file: file('a.csv', 11, 2) },
    'the file removed': { file: null },
  };
  Object.entries(changes).forEach(([what, patch]) => {
    assert.equal(isPreviewStale(shown, { ...form, ...patch }), true, what);
    assert.equal(canConfirm(shown, { ...form, ...patch }), false, `${what}: no confirm on a stale preview`);
  });
  assert.equal(isPreviewStale(null, form), true);
  assert.equal(isPreviewStale({ preview: null, key: previewKey(form) }, form), true);

  // Confirm is disabled at zero subscribers.
  assert.equal(canConfirm(shown, form), true);
  assert.equal(canConfirm({ preview: { ...subPreview, subscribers: 0 }, key: previewKey(form) }, form), false);

  // Preview needs a file, and lists in subscribe mode.
  assert.equal(canPreview(form), true);
  assert.equal(canPreview({ ...form, file: null }), false);
  assert.equal(canPreview({ ...form, lists: [] }), false);
  assert.equal(canPreview({ ...form, mode: 'blocklist', lists: [] }), true);

  // The page wires it: the computed key is watched and discards the preview.
  const vue = read('./views/Import.vue');
  assert.match(vue, /formKey\(\) \{\s*if \(this\.sheet\.preview && isPreviewStale\(this\.sheet, this\.form\)\) \{\s*this\.discardPreview\(\);/);
  assert.match(vue, /formKey\(\) \{\s*return previewKey\(this\.form\);/);
});

test('I15: the params carry no overwrite or merge field', () => {
  const p = sheetParams({ ...freshForm(), lists: [{ id: 4 }], file: file('a.csv') });
  assert.deepEqual(p, {
    mode: 'subscribe', subscription_status: 'confirmed', lists: [4], backfill: true,
  });
  const b = sheetParams({ ...freshForm(), mode: 'blocklist', lists: [{ id: 4 }] });
  assert.deepEqual(b, {
    mode: 'blocklist', subscription_status: 'unsubscribed', lists: [], backfill: false,
  });
});

// I15 -- the summary rows for both modes.
test('I15: summary rows, subscribe mode', () => {
  const rows = summaryRows(subPreview);
  assert.deepEqual(rows.map((r) => r.key), [
    'import.sheet.rows', 'import.sheet.subscribers', 'import.sheet.new', 'import.sheet.existing',
    'import.sheet.blocklisted', 'import.sheet.blankNames', 'import.sheet.willFillName',
    'import.sheet.willFillLang', 'import.sheet.languages', 'import.sheet.encoding', 'import.sheet.delimiter',
  ]);
  assert.equal(rows.find((r) => r.key === 'import.sheet.languages').value, 'FR 2, none 3');
  assert.equal(rows.find((r) => r.key === 'import.sheet.blocklisted').warn, true);
  assert.deepEqual(listRows(subPreview), [{
    id: 4, name: 'Acme news', already: 1, willAdd: 3, skippedOptout: 1,
  }]);

  // A brand-scoped preview carries no new / existing / blocklisted: no rows for them.
  const scoped = { ...subPreview };
  delete scoped.new;
  delete scoped.existing;
  delete scoped.blocklisted;
  const keys = summaryRows(scoped).map((r) => r.key);
  ['import.sheet.new', 'import.sheet.existing', 'import.sheet.blocklisted'].forEach((k) => assert.ok(!keys.includes(k), k));

  // Warnings: unrecognised languages, skipped rows, duplicates, people not added, blocklisted.
  assert.deepEqual(warnings(subPreview).map((w) => w.key), [
    'import.sheet.warnUnrecognised', 'import.sheet.warnSkipped', 'import.sheet.warnDuplicates',
    'import.sheet.warnOptout', 'import.sheet.warnBlocklisted',
  ]);
  assert.deepEqual(warnings(subPreview)[3].params, { num: 1, list: 'Acme news' });
  assert.deepEqual(warnings(scoped).map((w) => w.key).includes('import.sheet.warnBlocklisted'), false);
});

test('I15: summary rows, blocklist mode', () => {
  const p = {
    mode: 'blocklist',
    encoding: 'windows-1252',
    delimiter: 'semicolon',
    rows: 3,
    subscribers: 3,
    new: 1,
    existing: 2,
    blocklisted: 1,
    will_blocklist: 2,
    already_blocklisted: 1,
    languages: {},
    unrecognised_langs: [],
    skipped: [],
    skipped_total: 0,
    duplicates: [],
    duplicate_rows: 0,
  };
  const rows = summaryRows(p);
  assert.deepEqual(rows.map((r) => r.key), [
    'import.sheet.rows', 'import.sheet.subscribers', 'import.sheet.willBlocklist',
    'import.sheet.alreadyBlocklisted', 'import.sheet.encoding', 'import.sheet.delimiter',
  ]);
  assert.equal(rows.find((r) => r.key === 'import.sheet.encoding').warn, true);
  assert.deepEqual(listRows(p), []);
  assert.deepEqual(warnings(p), []);
});

// I16 -- Import.vue's form calls only the sheet endpoints, has no overwrite or delimiter control,
// and renders the one-off banner.
test('I16: Import.vue uses the sheet endpoints only, no overwrite or delimiter, renders the banner', () => {
  const vue = read('./views/Import.vue');
  assert.match(vue, /\$api\.previewImportSheet\(/);
  assert.match(vue, /\$api\.importSheet\(/);
  assert.doesNotMatch(vue, /\$api\.importSubscribers\(/, 'the stock endpoint is not called');
  assert.doesNotMatch(vue, /overwrite/i);
  assert.doesNotMatch(vue, /delim/i);
  assert.doesNotMatch(vue, /subscribeWarning/, 'no overwrite confirmation dialog');
  assert.match(vue, /\$t\('import\.oneOffBanner'\)/);
  assert.match(vue, /<b-message[^>]*:closable="false"[^>]*data-cy="one-off-banner"/);
  assert.match(vue, /href="\/api\/import\/subscribers\/sheet\/template"/);

  const api = read('./api/index.js');
  assert.match(api, /previewImportSheet = \(data\) => http\.post\(\s*'\/api\/import\/subscribers\/sheet\/preview'/);
  assert.match(api, /importSheet = \(data\) => http\.post\(\s*'\/api\/import\/subscribers\/sheet'/);

  const en = JSON.parse(read('../../i18n/en.json'));
  assert.match(en['import.oneOffBanner'], /one-off communications/);
  assert.match(en['import.oneOffBanner'], /charity customers/);
  // Every key the module and the page name exists in en.json.
  const keys = [...read('./importSheet.mjs').matchAll(/'(import\.sheet\.[A-Za-z]+)'/g), ...vue.matchAll(/\$t\('(import\.[A-Za-z.]+)'/g)]
    .map((m) => m[1]);
  keys.forEach((k) => assert.ok(en[k], `i18n key ${k} missing from en.json`));
});
