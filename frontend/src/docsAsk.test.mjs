// Fork (integrations DOCS-ASK-SPEC, DOCS-ASK-V2-SPEC, DOCS-ASK-GROUNDING-SPEC). Run: node --test src/docsAsk.test.mjs
// V7 (I7): model output reaches the DOM only escaped; links only to roster slugs and appRoute paths.
// V8 (I11): the fade rule and the scrollbar gutter.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import {
  ASK_STATE_KEY, appRoute, appWhere, askOutcome, clearAsk, escapeHTML, isCurrentSource, isGap, isSubmitKey, loadAsk,
  renderAnswer, saveAsk, scrollFade, scrollGutter, sourceRoute,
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
  // no model URL; an app link renders only under its own v-if on the same appRoute(). The Sources
  // block is the answer's only reference (DOCS-ASK-GROUNDING D5 as amended: no separate line).
  const ask = page.slice(page.indexOf('class="doc-ask"'), page.indexOf('</aside>'));
  assert.doesNotMatch(ask, /<a\b|:href=|href=/);
  const links = [...ask.matchAll(/<router-link\b[^>]*>/g)].map((m) => m[0]);
  assert.equal(links.length, 4, 'doc source, doc side, app source, app side');
  links.forEach((l) => assert.match(l, /v-if="(route\((s|d\.doc)\)" :to="route\(\2\)|appRoute\((s\.route|d\.app\.route)\)" :to="appRoute\(\3\))"/, l));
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
  // Both panes' fades are inset by their gutter (the article's top fade also carries the Call-outs
  // pinned head's offset, DOC-CALLOUTS D12 follow-up).
  const insets = [...page.matchAll(/:style="\{ right: `\$\{scroll\.(\w+)\.gutter\}px`/g)].map((x) => x[1]);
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

// DOCS-ASK-GROUNDING-SPEC V13 (D5 as amended): the Sources block is the answer's only reference --
// the separate "Full details" line duplicated it and is gone, with its helper, style and string.
test('V13: no Full details line -- every source carries its own link under Sources', () => {
  const page = read('./views/DocPage.vue');
  const en = JSON.parse(read('../../i18n/en.json'));
  const gone = ['docs', 'askFullDetails'].join('.');
  assert.equal(en[gone], undefined);
  [page, read('./docsAsk.mjs'), read('./assets/style.scss')].forEach((src) => {
    assert.doesNotMatch(src, /fullDetails|askFullDetails|doc-ask-details/);
  });
  // Each source in the Sources block renders with a link to its section or screen.
  const sources = page.slice(page.indexOf('data-cy="doc-ask-sources"'));
  assert.match(sources, /<router-link v-if="route\(s\)" :to="route\(s\)"/);
  assert.match(sources, /<router-link v-if="appRoute\(s\.route\)" :to="appRoute\(s\.route\)"/);
});

test('the last question and answer are kept in the tab until replaced; a restore is re-rendered, never stored HTML', () => {
  const mem = () => {
    const m = new Map();
    return {
      getItem: (k) => (m.has(k) ? m.get(k) : null),
      setItem: (k, v) => m.set(k, String(v)),
      removeItem: (k) => m.delete(k),
    };
  };
  const store = mem();
  assert.equal(loadAsk(store), null);
  const source = {
    kind: 'doc', slug: 'sending-a-campaign', id: 'steps', quote: 'q',
  };
  const data = { status: 'ok', answer: '1. Click <b>New</b>', sources: [source] };
  saveAsk(store, 'How do I send a campaign?', data);
  const kept = loadAsk(store);
  assert.deepEqual(kept, { question: 'How do I send a campaign?', data });
  // The store holds the server response; the HTML is built on restore, escaped (I7).
  assert.doesNotMatch(store.getItem(ASK_STATE_KEY), /<ol>|<li/);
  assert.equal(askOutcome(kept.data, null).html, '<ol><li value="1">Click &lt;b&gt;New&lt;&#47;b&gt;</li></ol>');
  // A not-covered outcome is kept too, and a new question replaces what was kept.
  saveAsk(store, 'DKIM?', { status: 'uncovered' });
  assert.deepEqual(askOutcome(loadAsk(store).data, null), { kind: 'message', key: 'docs.askNotCovered' });
  clearAsk(store);
  assert.equal(loadAsk(store), null);
  // Bad JSON, the wrong shape, a refused store and no store are all "nothing kept".
  [['docs.ask', '{'], ['docs.ask', '"x"'], ['docs.ask', '{"question":"","data":{}}'], ['docs.ask', '{"question":"q","data":"html"}'],
    ['docs.ask', JSON.stringify({ question: 'x'.repeat(1001), data: {} })]].forEach(([k, v]) => {
    const s = mem();
    s.setItem(k, v);
    assert.equal(loadAsk(s), null);
  });
  const blocked = () => { throw new Error('blocked'); };
  const refused = { getItem: blocked, setItem: blocked, removeItem: blocked };
  assert.equal(loadAsk(refused), null);
  assert.equal(loadAsk(null), null);
  saveAsk(refused, 'q', {});
  clearAsk(refused);
  saveAsk(null, 'q', {});
  // The page restores through loadAsk + askOutcome, stores only a response that arrived, and shows
  // a message in place of an answer in red.
  const page = read('./views/DocPage.vue');
  assert.match(page, /result: kept \? askOutcome\(kept\.data, null\) : null/);
  assert.match(page, /if \(!err && data\) \{\s*saveAsk\(sessionStore\(window\), q, data\);/);
  assert.match(page, /class="doc-ask-line is-alert" data-cy="doc-ask-message"/);
});

test('the paragraph naming what the documentation does not cover is red; everything else is ordinary text', () => {
  assert.equal(
    renderAnswer('1. Click **New**\n\nThe documentation does not cover SPF setup for the sending domain.'),
    '<ol><li value="1">Click <strong>New</strong></li></ol><p class="is-alert">The documentation does not cover SPF setup for the sending domain.</p>',
  );
  ['The docs don\'t say how to set up SPF.', 'SPF setup: the help text does not mention it.'].forEach((t) => assert.equal(isGap(t), true, t));
  [
    'Smart Sending does not send a campaign twice.',
    'The documentation covers this under Sending a Campaign.',
    'The sunset policy does not delete subscribers. The documentation lists three ways back.',
    `The documentation does not cover it. ${'word '.repeat(40)}`,
  ].forEach((t) => assert.equal(isGap(t), false, t));
  // A list item or step is never coloured, and model text cannot add a class of its own.
  assert.equal(renderAnswer('- The documentation does not cover SPF.'), '<ul><li>The documentation does not cover SPF.</li></ul>');
  assert.doesNotMatch(renderAnswer('<p class="is-alert">x</p>'), /<p class="is-alert">x/);
  assert.match(read('./assets/style.scss'), /\.doc-ask-text p\.is-alert \{\s*color: \$danger;/);
});

test('Enter asks, Shift+Enter is a new line', () => {
  assert.equal(isSubmitKey({ key: 'Enter', shiftKey: false }), true);
  assert.equal(isSubmitKey({ key: 'Enter', shiftKey: true }), false);
  assert.equal(isSubmitKey({ key: 'Enter', shiftKey: false, isComposing: true }), false);
  assert.equal(isSubmitKey({ key: 'a', shiftKey: false }), false);
});
