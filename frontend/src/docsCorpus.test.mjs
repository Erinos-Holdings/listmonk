// Fork (integrations DOCS-ASK-V2-SPEC). Run: node --test src/docsCorpus.test.mjs
// V5: the in-app corpus -- only help-suffix keys; every one maps to an APP_SCREENS row or an explicit
// exclude (an unmapped key throws); labels paired; no "{" in any text; every lifecycle item and guide
// step present; refs unique and sorted; output deterministic; every row's route valid and in the
// router. Over the REAL en.json and lifecycle.json.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  APP_ROUTE_RE, APP_SCREENS, EXCLUDED_KEYS, ROUTE_QUERY_VALUES, USAGE_ROUTE, buildCorpus, fieldOf, humanise, isHelpKey,
  labelKeyOf, neutralise, screenOf, serialiseCorpus, translator,
} from './docsCorpus.mjs'; // eslint-disable-line import/extensions
import { SETTINGS_TABS, initialBrandsPane, settingsTabIndex } from './paneState.mjs'; // eslint-disable-line import/extensions
import { seriesGuide } from './brandUsage.mjs'; // eslint-disable-line import/extensions

const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8');
const en = JSON.parse(read('../../i18n/en.json'));
const lifecycle = JSON.parse(read('../../internal/decisions/lifecycle.json'));
const guide = seriesGuide(translator(en));
const build = () => buildCorpus({ en, lifecycle, guide });
const corpus = build();
const byRef = new Map(corpus.entries.map((e) => [e.ref, e]));

// The review Lambda's limits (integrations lambda/campaign-review/docs-ask.ts parseApp).
const LAMBDA = {
  refRe: /^[A-Za-z0-9._-]{1,160}$/, maxEntries: 3000, maxBytes: 512 * 1024, maxLabel: 200, maxRoute: 200, maxText: 4000,
};

test('V5: only help-suffix keys, each paired with its label; every non-excluded help key is present', () => {
  const help = Object.keys(en).filter(isHelpKey);
  assert.ok(help.length > 200, `${help.length} help keys`);
  help.forEach((k) => {
    if (EXCLUDED_KEYS.has(k)) {
      assert.ok(!byRef.has(k), `${k} is excluded by key`);
      return;
    }
    const row = screenOf(k);
    assert.ok(row, `${k} has an APP_SCREENS row`);
    if (row.exclude) {
      assert.ok(!byRef.has(k), `${k} is excluded`);
      return;
    }
    const e = byRef.get(k);
    assert.ok(e, `${k} is in the corpus`);
    assert.equal(e.text, neutralise(en[k]));
    const label = labelKeyOf(k);
    const seg = label.split('.').pop();
    assert.equal(e.field, typeof en[label] === 'string' ? fieldOf(en[label], seg) : humanise(seg), `${k} field`);
    assert.equal(e.page, row.page);
    assert.equal(e.section, row.section);
    assert.equal(e.route, row.route);
  });
  corpus.entries.filter((e) => !e.ref.startsWith('usage.')).forEach((e) => {
    assert.ok(isHelpKey(e.ref), `${e.ref} is a help key`);
    assert.ok(e.ref in en, e.ref);
  });
  // R5: a variant after the suffix, and a whole note / hint / help segment, are help keys.
  ['campaigns.rateHelpTotal', 'dashboard.conversionsChart.note', 'naming.hint', 'maintenance.help'].forEach((k) => {
    assert.ok(byRef.has(k), k);
  });
  assert.equal(labelKeyOf('campaigns.rateHelpTotal'), 'campaigns.rate');
  assert.equal(labelKeyOf('dashboard.conversionsChart.note'), 'dashboard.conversionsChart');
  assert.ok(!isHelpKey('foo.showHelpers'));
  // R2/R3: excluded by key -- the login-page strings and the strings no screen shows.
  ['users.totpCodeHelp', 'users.twoFAEnrollHelp', 'campaigns.contentHelp', 'campaigns.smartSendingHelp', 'media.embedHelp',
    'settings.bounces.folderHelp', 'settings.media.upload.extensionsHelp', 'settings.messengers.skipTLSHelp',
    'decisions.acceptNote', 'import.overwriteUserInfo'].forEach((k) => {
    assert.ok(EXCLUDED_KEYS.has(k), k);
    assert.ok(!byRef.has(k), k);
  });
  // The subscriber-facing pages and emails are not admin-screen help.
  assert.ok(!corpus.entries.some((e) => /^(public|email)\./.test(e.ref)));
  // Paired labels: a real one, and a humanised one when the label key does not exist.
  assert.equal(byRef.get('lists.optinHelp').field, en['lists.optin']);
  assert.equal(humanise('twoFAEnabled'), 'Two FA Enabled');
  assert.equal(humanise('bounces'), 'Bounces');
});

test('R4: a field from a parametrised or plural label -- first form, placeholders dropped, trailing punctuation trimmed', () => {
  const field = (k) => byRef.get(k).field;
  // A parametrised label reads wrongly without its values ("Sent of", "only"): the humanised key.
  assert.equal(field('campaigns.idScopeHelp'), 'Id Scope');
  assert.equal(field('campaigns.shortfallHelp'), 'Shortfall');
  assert.equal(field('campaigns.statusScopeHelp'), 'Status Scope');
  // Re-review F1: the plain suffix is stripped first -- the label "Overwrite user info", not "Overwrite User".
  assert.equal(field('import.overwriteUserInfoHelp'), 'Overwrite user info');
  // Re-review F2: a note segment with a variant is help; its caption sibling is excluded.
  assert.ok(byRef.has('dashboard.matrix.noteListmonk'));
  assert.ok(!byRef.has('dashboard.matrix.noteListmonkShort'));
  assert.equal(field('lists.joinTriggerReplenishHelp'), 'Replenish — remind N days after their most recent purchase of these SKUs');
  assert.equal(field('lists.joinTriggerFirstSkuHelp'), 'First purchase of SKUs — N days after their first purchase of these SKUs');
  assert.equal(field('lists.joinTriggerPostPurchaseHelp'), 'Post-purchase series step — timed from delivery');
  assert.equal(field('lists.joinTriggerNoPurchaseHelp'), 'No-purchase series step — days after joining the newsletter');
  // Nothing left -> the humanised key segment.
  assert.equal(fieldOf('{n} | {n}…', 'idScope'), 'Id Scope');
  assert.equal(fieldOf('Name...', 'x'), 'Name');
  corpus.entries.forEach((e) => {
    assert.ok(!/ \| /.test(e.field), `${e.ref} field has no plural form`);
    assert.ok(!/[…\s.,:;]$/.test(e.field), `${e.ref} field: no trailing punctuation`);
  });
});

test('V5: a help key matching no APP_SCREENS row throws (the build fails until it is placed)', () => {
  const fixture = { 'zzzNew.thingHelp': 'Help for a new screen.', 'lists.optinHelp': 'x', 'lists.optin': 'Opt-in' };
  assert.throws(() => buildCorpus({ en: fixture, lifecycle: { items: [] }, guide: [] }), /zzzNew\.thingHelp/);
  // An explicit exclude is not a failure.
  assert.doesNotThrow(() => buildCorpus({ en: { 'public.fooHelp': 'x' }, lifecycle: { items: [] }, guide: [] }));
  // Longest dot-prefix wins; a prefix must end on a segment boundary.
  assert.equal(screenOf('dashboard.usage.scoreHelp').section, 'Usage');
  assert.equal(screenOf('dashboard.chartsNote').page, 'Dashboard');
  assert.equal(screenOf('subscribers.backfillHelp').section, 'Import');
  assert.equal(screenOf('listsX.fooHelp'), null);
});

test('V5: every APP_SCREENS row names a valid in-app route that exists in the router', () => {
  const router = read('./router/index.js');
  const paths = new Set([...router.matchAll(/path: '([^']+)'/g)].map((m) => m[1]));
  const prefixes = APP_SCREENS.map((r) => r.prefix);
  assert.equal(new Set(prefixes).size, prefixes.length, 'prefixes unique');
  APP_SCREENS.filter((r) => !r.exclude).forEach((r) => {
    assert.match(r.route, APP_ROUTE_RE, r.prefix);
    assert.ok(!r.route.includes('//'), r.prefix);
    assert.ok(paths.has(r.route.split('?')[0]), `${r.prefix}: ${r.route} is a router path`);
    ['page', 'section'].forEach((f) => assert.ok(r[f], `${r.prefix} ${f}`));
  });
  assert.ok(paths.has(USAGE_ROUTE.split('?')[0]));
  corpus.entries.forEach((e) => assert.match(e.route, APP_ROUTE_RE, e.ref));
});

// R1: a route with a query names a pane or tab its view accepts on entry.
test('R1: every route query names a pane or tab the view accepts (one list per view, shared with the view)', () => {
  const routes = new Set([...APP_SCREENS.filter((r) => !r.exclude).map((r) => r.route), ...corpus.entries.map((e) => e.route)]);
  routes.forEach((route) => {
    const [path, query] = route.split('?');
    if (!query) {
      return;
    }
    const accepted = ROUTE_QUERY_VALUES[path];
    assert.ok(accepted, `${route}: ${path} reads no query`);
    new URLSearchParams(query).forEach((v, k) => {
      assert.ok(accepted[k], `${route}: ${path} reads no ?${k}=`);
      assert.ok(accepted[k].includes(v), `${route}: ${v} is not a ${k} of ${path}`);
    });
  });
  assert.equal(USAGE_ROUTE, '/brands?pane=usage');
  assert.equal(byRef.get('settings.privacy.linkFallbackURLHelp').route, '/settings?tab=privacy');
  // The views read them: Brands.vue passes ?pane= to initialBrandsPane, Settings.vue ?tab= to settingsTabIndex.
  assert.match(read('./views/Brands.vue'), /initialBrandsPane\(.*, this\.\$route\.query\.pane\)/);
  assert.match(read('./views/Settings.vue'), /settingsTabIndex\(this\.\$route\.query\.tab\)/);
  // The query wins over the stored choice; an unknown value is ignored.
  assert.equal(initialBrandsPane('matrix', 'usage'), 'usage');
  assert.equal(initialBrandsPane('health', 'bogus'), 'health');
  assert.equal(initialBrandsPane(null, undefined), 'matrix');
  assert.equal(settingsTabIndex('smtp'), 5);
  assert.equal(settingsTabIndex('bogus'), -1);
  // SETTINGS_TABS is Settings.vue's tab order (each tab's label key names it).
  const vue = read('./views/Settings.vue');
  const order = [...vue.matchAll(/<b-tab-item :label="\$t\('settings\.(\w+)\.(?:name|title)'\)">/g)].map((m) => m[1]);
  assert.deepEqual(order, [...SETTINGS_TABS]);
});

test('V5: placeholders neutralised -- no "{" in any text or field', () => {
  assert.equal(neutralise('Cadence {cadence} days,  ratio {ratio}'), 'Cadence … days, ratio …');
  assert.equal(neutralise('use {{ .Campaign.Name }} and [{"X": "v"}] or {}'), 'use … and […] or …');
  assert.equal(neutralise('a stray { brace }}'), 'a stray ……');
  corpus.entries.forEach((e) => {
    assert.ok(!/[{}]/.test(e.text), `${e.ref} text`);
    assert.ok(!/[{}]/.test(e.field), `${e.ref} field`);
    assert.ok(e.text.length > 0, `${e.ref} has text`);
  });
});

test('V5: every lifecycle item, table and guide step is present (Brands › Usage)', () => {
  assert.ok(lifecycle.items.length > 0);
  lifecycle.items.forEach((it) => {
    const e = byRef.get(`usage.item.${it.key}`);
    assert.ok(e, it.key);
    assert.equal(e.field, `Item ${it.n}`);
    assert.equal(e.text, neutralise(it.text));
    assert.equal(e.page, 'Brands');
    assert.equal(e.route, USAGE_ROUTE);
    assert.match(e.section, /^Usage › (No-purchase series|Post-purchase series|Both series|Sunset policy)$/);
  });
  assert.equal(byRef.get('usage.item.np-entry').section, 'Usage › No-purchase series');
  assert.equal(byRef.get('usage.item.sp-scope').section, 'Usage › Sunset policy');
  Object.keys(lifecycle.tables || {}).forEach((id) => {
    const e = byRef.get(`usage.table.${id}`);
    assert.ok(e, id);
    assert.match(e.text, /No engagement for: 0.180 days; What happens: Normal sending/);
  });
  let steps = 0;
  guide.forEach((g) => g.steps.forEach((s) => {
    steps += 1;
    const e = byRef.get(`usage.guide.${g.family}.${s.days}`);
    assert.ok(e, `${g.family} ${s.days}`);
    assert.equal(e.field, `Day ${s.label}`);
    assert.equal(e.section, `Usage › ${en[g.title]}`);
    assert.ok(e.text.includes(neutralise(s.title)), `${g.family} ${s.days} title`);
  }));
  assert.ok(steps >= 10, `${steps} guide steps`);
  assert.equal(corpus.entries.filter((e) => e.ref.startsWith('usage.')).length, lifecycle.items.length + Object.keys(lifecycle.tables || {}).length + steps);
});

test('V5: refs unique and sorted; two runs byte-equal; within the review Lambda\'s limits', () => {
  const refs = corpus.entries.map((e) => e.ref);
  assert.equal(new Set(refs).size, refs.length);
  assert.deepEqual(refs, [...refs].sort((a, b) => (a < b ? -1 : Number(a > b))));
  assert.equal(serialiseCorpus(build()), serialiseCorpus(corpus));
  assert.ok(!/20\d\d-\d\d-\d\dT/.test(serialiseCorpus(corpus)), 'no timestamps');
  const bytes = Buffer.byteLength(serialiseCorpus(corpus));
  assert.ok(corpus.entries.length >= 1 && corpus.entries.length <= LAMBDA.maxEntries, `${corpus.entries.length} entries`);
  assert.ok(bytes <= LAMBDA.maxBytes, `${bytes} bytes`);
  corpus.entries.forEach((e) => {
    assert.deepEqual(Object.keys(e).sort(), ['field', 'page', 'ref', 'route', 'section', 'text']);
    assert.match(e.ref, LAMBDA.refRe);
    ['page', 'section', 'field'].forEach((f) => assert.ok(e[f].length <= LAMBDA.maxLabel, `${e.ref} ${f}`));
    assert.ok(e.route.length <= LAMBDA.maxRoute, e.ref);
    assert.ok(e.text.length <= LAMBDA.maxText, e.ref);
  });
  // A duplicate ref throws.
  const item = (n) => ({
    key: 'a', section: 'both', n, text: 'x',
  });
  assert.throws(() => buildCorpus({ en: {}, lifecycle: { items: [item(1), item(2)] }, guide: [] }), /duplicate ref/);
});

test('the build writes dist/docs-corpus.json after vite build; make rebuilds on its inputs', () => {
  const pkg = JSON.parse(read('../package.json'));
  assert.equal(pkg.scripts.build, 'vite build && node scripts/build-docs-corpus.mjs');
  const script = read('../scripts/build-docs-corpus.mjs');
  assert.match(script, /'dist', 'docs-corpus\.json'/);
  const make = read('../../Makefile');
  const deps = make.slice(make.indexOf('FRONTEND_DEPS ='), make.indexOf('FRONTEND_EMAIL_BUILDER ='));
  ['i18n/en.json', 'internal/decisions/lifecycle.json'].forEach((f) => assert.ok(deps.includes(f), f));
});
