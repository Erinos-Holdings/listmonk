// Fork (integrations DOCS-ASK-SPEC, DOCS-ASK-V2-SPEC, DOCS-ASK-GROUNDING-SPEC). Run: node --test src/docsAsk.test.mjs
// V7 (I7): model output reaches the DOM only escaped; links only to roster slugs and appRoute paths.
// V8 (I11): the fade rule and the scrollbar gutter.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import {
  appRoute, appWhere, askOutcome, escapeHTML, fullDetails, isCurrentSource, isSubmitKey, renderAnswer, scrollFade,
  scrollGutter, sourceRoute,
} from './docsAsk.mjs'; // eslint-disable-line import/extensions

const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8');

test('I7: the answer renderer escapes everything and knows only paragraphs, - bullets and **bold**', () => {
  assert.equal(renderAnswer('One line\nsame paragraph\n\nSecond **bold** para'), '<p>One line same paragraph</p><p>Second <strong>bold</strong> para</p>');
  assert.equal(renderAnswer('Steps:\n- open **Lists**\n- click New'), '<p>Steps:</p><ul><li>open <strong>Lists</strong></li><li>click New</li></ul>');
  // DOCS-ASK-GROUNDING-SPEC D7: numbered steps keep the model's numbers, in one block or split by blank lines.
  assert.equal(renderAnswer('1. Click **New**\n2. Fill in the form'), '<ol><li value="1">Click <strong>New</strong></li><li value="2">Fill in the form</li></ol>');
  assert.equal(renderAnswer('1. First\n\n2. Second'), '<ol><li value="1">First</li></ol><ol><li value="2">Second</li></ol>');
  assert.equal(renderAnswer('Do this:\n1) One\n- a point'), '<p>Do this:</p><ol><li value="1">One</li></ol><ul><li>a point</li></ul>');
  assert.equal(renderAnswer('1. <b>x</b>'), '<ol><li value="1">&lt;b&gt;x&lt;&#47;b&gt;</li></ol>');
  assert.equal(renderAnswer('2024. A year, not a step'), '<p>2024. A year, not a step</p>');
  const evil = renderAnswer('<script>alert(1)</script>\n\n- <img src=x onerror=alert(1)>\n\n**<b onclick=x>hi</b>** [link](javascript:alert(1)) <a href="https://evil.test">x</a>');
  assert.doesNotMatch(evil, /<script|<img|<a |<b |onerror=|onclick=/);
  assert.match(evil, /&lt;script&gt;alert\(1\)&lt;&#47;script&gt;/);
  assert.match(evil, /&lt;img src&#61;x onerror&#61;alert\(1\)&gt;/);
  assert.match(evil, /\[link\]\(javascript:alert\(1\)\)/, 'a markdown link stays text');
  // The only tags in any output are the renderer's own.
  const tags = [...evil.matchAll(/<\/?([a-z]+)/g)].map((m) => m[1]);
  tags.forEach((t) => assert.ok(['p', 'ul', 'li', 'strong'].includes(t), t));
  assert.equal(renderAnswer(null), '');
  assert.equal(escapeHTML('"\'`=/&'), '&quot;&#39;&#96;&#61;&#47;&amp;');
});

test('I7: quotes and notes render as text (interpolation, never v-html); the answer is the only v-html', () => {
  const page = read('./views/DocPage.vue');
  const htmls = [...page.matchAll(/v-html="([^"]+)"/g)].map((m) => m[1]);
  assert.deepEqual(htmls, ['result.html']);
  assert.match(read('./docsAsk.mjs'), /html: renderAnswer\(data\.answer\)/, 'result.html is renderAnswer output');
  ['{{ s.quote }}', '{{ d.doc.quote }}', '{{ d.app.quote }}', '{{ d.note }}']
    .forEach((x) => assert.ok(page.includes(x), x));
  // Every link in the column is a router-link from route() (sourceRoute) or appRoute() -- no href,
  // no model URL; an app link renders only under its own v-if on the same appRoute(). The two Full
  // details links (DOCS-ASK-GROUNDING D5) take `f.to`, which only fullDetails() builds -- from
  // sourceRoute/appRoute (V13 below).
  const ask = page.slice(page.indexOf('class="doc-ask"'), page.indexOf('</aside>'));
  assert.doesNotMatch(ask, /<a\b|:href=|href=/);
  const links = [...ask.matchAll(/<router-link\b[^>]*>/g)].map((m) => m[0]);
  const detailLinks = links.filter((l) => l.includes(':to="f.to"'));
  assert.equal(detailLinks.length, 2, 'full details: doc, app');
  const sourceLinks = links.filter((l) => !detailLinks.includes(l));
  assert.equal(sourceLinks.length, 4, 'doc source, doc side, app source, app side');
  sourceLinks.forEach((l) => assert.match(l, /v-if="(route\((s|d\.doc)\)" :to="route\(\2\)|appRoute\((s\.route|d\.app\.route)\)" :to="appRoute\(\3\))"/, l));
  assert.match(ask, /v-for="\(f, i\) in details"/);
  assert.match(page, /details\(\) \{\s*return this\.result && this\.result\.kind === 'ok' \? fullDetails\(this\.result\.sources\) : \[\];/);
  // The runbook is gone from the column (V2 D1).
  assert.doesNotMatch(page, /runbook/i);
});

test('V7: an in-app source links only to an in-app path; anything else is plain text', () => {
  ['/brands', '/settings', '/', '/lists/forms', '/brands?pane=usage', '/user/profile'].forEach((r) => assert.equal(appRoute(r), r, r));
  [
    '//evil.test', '//evil.test/x', '/a//b', ['java', 'script:alert(1)'].join(''), ['JAVA', 'SCRIPT:x'].join(''), 'https://evil.test/',
    'http://localhost/admin', 'brands', '', null, undefined, 42, '/brands#x', '/brands?x=<y>', ' /brands', '/brands/../x',
    '/\\evil.test',
  ].forEach((r) => assert.equal(appRoute(r), null, String(r)));
  assert.equal(appWhere({ page: 'Brands', section: 'Usage', field: 'Sunset' }), 'Brands › Usage › Sunset');
  const en = JSON.parse(read('../../i18n/en.json'));
  assert.equal(en['docs.askAppSource'], 'In the app: {where}');
  Object.keys(en).filter((k) => k.startsWith('docs.askRunbook')).forEach((k) => assert.fail(`${k} must be deleted`));
});

test('I7: a source links only to a roster or analysis slug, with its section id as the hash', () => {
  assert.deepEqual(sourceRoute('sunset-policy', 'pending'), { name: 'doc', params: { slug: 'sunset-policy' }, hash: '#pending' });
  assert.deepEqual(sourceRoute('matrices', ''), { name: 'doc', params: { slug: 'matrices' } });
  assert.deepEqual(sourceRoute('analysis-joybelle-glue-replenish', 'sources').hash, '#sources');
  assert.equal(sourceRoute('not-a-page', 'x'), null);
  assert.equal(sourceRoute(['java', 'script:alert(1)'].join(''), ''), null);
  assert.equal(sourceRoute('../admin', ''), null);
  assert.deepEqual(sourceRoute('matrices', 'x" onload="y'), { name: 'doc', params: { slug: 'matrices' } }, 'an odd id adds no hash');
});

test('R9: a source click on the page already shown scrolls the frame in place', () => {
  const here = { name: 'doc', params: { slug: 'sunset-policy' }, hash: '#pending' };
  assert.equal(isCurrentSource(sourceRoute('sunset-policy', 'pending'), here), true);
  assert.equal(isCurrentSource(sourceRoute('sunset-policy', 'other'), here), false, 'another section navigates');
  assert.equal(isCurrentSource(sourceRoute('matrices', 'pending'), here), false, 'another page navigates');
  assert.equal(isCurrentSource(sourceRoute('sunset-policy', ''), { params: { slug: 'sunset-policy' }, hash: '' }), true);
  assert.equal(isCurrentSource(null, here), false);
  const page = read('./views/DocPage.vue');
  assert.equal((page.match(/@click\.native="openSource\((s|d\.doc)\)"/g) || []).length, 2, 'both source links scroll in place');
  assert.match(page, /isCurrentSource\(to, this\.\$route\)[\s\S]*?scrollIntoView\(\)/);
});

test('I11: the fades -- top while scrolled down, bottom while more is below, 1px tolerance', () => {
  assert.deepEqual(scrollFade({ scrollTop: 0, scrollHeight: 500, clientHeight: 500 }), { top: false, bottom: false });
  assert.deepEqual(scrollFade({ scrollTop: 0, scrollHeight: 800, clientHeight: 500 }), { top: false, bottom: true });
  assert.deepEqual(scrollFade({ scrollTop: 150, scrollHeight: 800, clientHeight: 500 }), { top: true, bottom: true });
  assert.deepEqual(scrollFade({ scrollTop: 300, scrollHeight: 800, clientHeight: 500 }), { top: true, bottom: false });
  // Within 1px of either edge counts as at the edge (fractional scroll positions).
  assert.deepEqual(scrollFade({ scrollTop: 1, scrollHeight: 800, clientHeight: 500 }), { top: false, bottom: true });
  assert.deepEqual(scrollFade({ scrollTop: 299.5, scrollHeight: 800, clientHeight: 500 }), { top: true, bottom: false });
  assert.deepEqual(scrollFade({ scrollTop: 1.5, scrollHeight: 800, clientHeight: 500 }), { top: true, bottom: true });
});

test('V8 (amended 2026-12-06): the browser scrollbar, shown only on overflow; the fades stop short of it', () => {
  // The gutter is the bar's width: outer less content width, never negative, whole pixels.
  assert.equal(scrollGutter(400, 400), 0);
  assert.equal(scrollGutter(400, 383), 17);
  assert.equal(scrollGutter(400, 383.4), 17);
  assert.equal(scrollGutter(380, 400), 0);
  assert.equal(scrollGutter(undefined, 0), 0);
  const page = read('./views/DocPage.vue');
  // No display-only thumb and no hidden scrollbar any more (the user brought the native bar back).
  assert.doesNotMatch(page, /doc-thumb|scrollbar-width|FRAME_SCROLLBAR_CSS/);
  assert.doesNotMatch(page, /doc-ask-fade/);
  // Both panes' fades are inset by their gutter.
  const insets = [...page.matchAll(/:style="\{ right: `\$\{scroll\.(\w+)\.gutter\}px` \}"/g)].map((x) => x[1]);
  assert.deepEqual(insets, ['article', 'article', 'answer', 'answer']);
  const scss = read('./assets/style.scss');
  assert.match(scss, /\.doc-fade-top,\s*\.doc-fade-bottom \{\s*left: 0;\s*right: 0;\s*height: 70px;/);
  assert.doesNotMatch(scss, /\.doc-thumb/);
  assert.match(scss, /\.doc-ask-scroll \{[^}]*overflow-y: auto;/);
  assert.doesNotMatch(scss, /\.doc-ask-scroll \{[^}]*scrollbar-width/);
});

test('the outcome: ok / timeout / unavailable / 502 / 503 / a client timeout, each one line', () => {
  const src = {
    kind: 'doc', slug: 'sunset-policy', id: 'holds', heading: 'Holds', quote: 'A hold is lifted after 90 days',
  };
  const ok = askOutcome({
    status: 'ok', answer: 'Hi', sources: [src], discrepancies: [],
  });
  assert.deepEqual(Object.keys(ok).sort(), ['discrepancies', 'html', 'kind', 'sources']);
  assert.equal(ok.kind, 'ok');
  assert.equal(ok.html, '<p>Hi</p>');
  assert.deepEqual(ok.sources, [src]);
  assert.deepEqual(askOutcome({ status: 'timeout' }), { kind: 'message', key: 'docs.askTimeout' });
  assert.deepEqual(askOutcome({ status: 'unavailable' }), { kind: 'message', key: 'docs.askUnavailable' });
  assert.deepEqual(askOutcome(null, { response: { status: 502 } }), { kind: 'message', key: 'docs.askUnavailable' });
  assert.deepEqual(askOutcome(null, { response: { status: 503 } }), { kind: 'message', key: 'docs.askNotConfigured' });
  assert.deepEqual(askOutcome(null, { code: 'ECONNABORTED' }), { kind: 'message', key: 'docs.askTimeout' });
  const en = JSON.parse(read('../../i18n/en.json'));
  ['docs.askTimeout', 'docs.askUnavailable', 'docs.askNotConfigured', 'docs.askTooLong', 'docs.askNotCovered', 'docs.askDisagree']
    .forEach((k) => assert.ok(en[k], k));
  assert.equal(en['docs.askDisagree'], 'The documentation and the in-app text disagree');
});

// DOCS-ASK-GROUNDING-SPEC V2 (D1): an answer is shown only when the status is ok AND there is at
// least one source -- the page enforces it too, so a rolled-back Lambda never shows an unsourced answer.
test('V2: uncovered, and ok without a source, show the not-covered message; ok with one source is an answer', () => {
  const notCovered = { kind: 'message', key: 'docs.askNotCovered' };
  const ok = (extra) => ({ status: 'ok', answer: 'Hi', ...extra });
  assert.deepEqual(askOutcome({ status: 'uncovered' }), notCovered);
  assert.deepEqual(askOutcome(ok({ sources: [], discrepancies: [] })), notCovered);
  assert.deepEqual(askOutcome(ok({ discrepancies: [] })), notCovered);
  assert.deepEqual(askOutcome(ok({ sources: 'x', discrepancies: [] })), notCovered);
  assert.deepEqual(askOutcome(ok({ sources: { 0: 'x', length: 1 } })), notCovered);
  const src = {
    kind: 'doc', slug: 'matrices', id: '', heading: 'M', quote: 'q',
  };
  const one = askOutcome(ok({ sources: [src] }));
  assert.equal(one.kind, 'ok');
  assert.equal(one.sources.length, 1);
  assert.deepEqual(one.discrepancies, []);
});

// DOCS-ASK-GROUNDING-SPEC V8: the not-covered string exists; the no-source string is gone from
// en.json and from every source file (this one names it only in pieces).
test('V8: docs.askNotCovered exists; the no-source key is deleted and named nowhere', () => {
  const en = JSON.parse(read('../../i18n/en.json'));
  assert.equal(en['docs.askNotCovered'], "The documentation and the app's help text do not answer this. Try asking it another way.");
  const intro = "Answers come from these documentation pages and the app's own help text, with the passages they drew on under Sources.";
  assert.equal(en['docs.askIntro'], `${intro} A question they do not answer gets no answer.`);
  const gone = ['docs', 'askNoSource'].join('.');
  assert.equal(en[gone], undefined);
  const files = readdirSync(new URL('./', import.meta.url), { recursive: true })
    .filter((f) => /\.(vue|m?js)$/.test(f));
  assert.ok(files.includes('docsAsk.mjs') && files.some((f) => f.endsWith('DocPage.vue')));
  files.forEach((f) => assert.ok(!read(`./${f}`).includes(gone), f));
});

// DOCS-ASK-GROUNDING-SPEC V13 (D5): the "read more" links come only from verified sources --
// distinct, in source order, at most 3, none for a source without a valid location.
test('V13: fullDetails -- distinct destinations from the sources, in order, at most 3', () => {
  const doc = (slug, id) => ({
    kind: 'doc', slug, id, heading: id, quote: 'q',
  });
  const app = (route) => ({
    kind: 'app', ref: 'r', page: 'P', section: 'S', field: 'F', route, quote: 'q',
  });
  // Two sections of one page -> one link, the first cited section.
  const one = fullDetails([doc('sunset-policy', 'pending'), doc('sunset-policy', 'holds')]);
  assert.equal(one.length, 1);
  assert.deepEqual(one[0].to, { name: 'doc', params: { slug: 'sunset-policy' }, hash: '#pending' });
  assert.equal(one[0].kind, 'doc');
  assert.equal(one[0].source.id, 'pending');
  // A doc and an app source -> both, in source order.
  const both = fullDetails([app('/brands'), doc('matrices', '')]);
  assert.deepEqual(both.map((f) => [f.kind, f.to]), [['app', '/brands'], ['doc', { name: 'doc', params: { slug: 'matrices' } }]]);
  // Two app sources on one screen -> one link.
  assert.equal(fullDetails([app('/brands'), app('/brands')]).length, 1);
  // A non-roster slug and a bad route are skipped.
  assert.deepEqual(fullDetails([doc('not-a-page', 'x'), app('https://evil.test/'), app('//evil.test')]), []);
  // Five destinations -> the first three.
  const five = fullDetails([doc('matrices', ''), doc('sunset-policy', ''), app('/brands'), app('/lists'), doc('sms-admin', '')]);
  assert.deepEqual(five.map((f) => (f.kind === 'doc' ? f.source.slug : f.to)), ['matrices', 'sunset-policy', '/brands']);
  // Nothing in, nothing out.
  assert.deepEqual(fullDetails([]), []);
  assert.deepEqual(fullDetails(undefined), []);
  // The template renders them from fullDetails under its i18n label, and en.json carries it.
  const page = read('./views/DocPage.vue');
  assert.match(page, /fullDetails/);
  assert.match(page, /\$t\('docs\.askFullDetails'\)/);
  const en = JSON.parse(read('../../i18n/en.json'));
  assert.equal(en['docs.askFullDetails'], 'Full details:');
  // The line sits under the answer text and above the Sources.
  const at = (s) => page.indexOf(s);
  assert.ok(at('data-cy="doc-ask-text"') < at('data-cy="doc-ask-details"'));
  assert.ok(at('data-cy="doc-ask-details"') < at('data-cy="doc-ask-sources"'));
});

test('Enter asks, Shift+Enter is a new line', () => {
  assert.equal(isSubmitKey({ key: 'Enter', shiftKey: false }), true);
  assert.equal(isSubmitKey({ key: 'Enter', shiftKey: true }), false);
  assert.equal(isSubmitKey({ key: 'Enter', shiftKey: false, isComposing: true }), false);
  assert.equal(isSubmitKey({ key: 'a', shiftKey: false }), false);
});
