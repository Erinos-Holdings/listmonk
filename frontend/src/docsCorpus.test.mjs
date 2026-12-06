// Fork (integrations DOCS-ASK-V2-SPEC). Run: node --test src/docsCorpus.test.mjs
// V5: the in-app corpus -- only help-suffix keys; every one maps to an APP_SCREENS row or an explicit
// exclude (an unmapped key throws); labels paired; no "{" in any text; every lifecycle item and guide
// step present; refs unique and sorted; output deterministic; every row's route valid and in the
// router. Over the REAL en.json and lifecycle.json.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  APP_ROUTE_RE, APP_SCREENS, HELP_SUFFIX, USAGE_ROUTE, buildCorpus, humanise, neutralise, screenOf, serialiseCorpus,
  translator,
} from './docsCorpus.mjs'; // eslint-disable-line import/extensions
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
  const help = Object.keys(en).filter((k) => HELP_SUFFIX.test(k.split('.').pop()));
  assert.ok(help.length > 200, `${help.length} help keys`);
  help.forEach((k) => {
    const row = screenOf(k);
    assert.ok(row, `${k} has an APP_SCREENS row`);
    if (row.exclude) {
      assert.ok(!byRef.has(k), `${k} is excluded`);
      return;
    }
    const e = byRef.get(k);
    assert.ok(e, `${k} is in the corpus`);
    assert.equal(e.text, neutralise(en[k]));
    const label = k.replace(HELP_SUFFIX, '');
    assert.equal(e.field, label in en ? neutralise(en[label]) : humanise(label.split('.').pop()), `${k} field`);
    assert.equal(e.page, row.page);
    assert.equal(e.section, row.section);
    assert.equal(e.route, row.route);
  });
  corpus.entries.filter((e) => !e.ref.startsWith('usage.')).forEach((e) => {
    assert.match(e.ref.split('.').pop(), HELP_SUFFIX, `${e.ref} is a help key`);
    assert.ok(e.ref in en, e.ref);
  });
  // The subscriber-facing pages and emails are not admin-screen help.
  assert.ok(!corpus.entries.some((e) => /^(public|email)\./.test(e.ref)));
  // Paired labels: a real one, and a humanised one when the label key does not exist.
  assert.equal(byRef.get('lists.optinHelp').field, en['lists.optin']);
  assert.equal(humanise('twoFAEnabled'), 'Two FA Enabled');
  assert.equal(humanise('bounces'), 'Bounces');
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
  assert.ok(paths.has(USAGE_ROUTE));
  corpus.entries.forEach((e) => assert.match(e.route, APP_ROUTE_RE, e.ref));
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
