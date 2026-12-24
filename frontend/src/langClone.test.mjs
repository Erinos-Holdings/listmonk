// Fork (integrations listmonk/LANGUAGE-CLONE-BUTTON-SPEC B8) -- the Clone dialog's pure helpers.
//   B-I23: for a row that is not a visual English campaign, or a person without
//          campaigns:lang_clone, Clone is today's prompt; a member row of a set qualifies.
//   B-I24: the dialog renders check and report strings as text (no v-html).
// Run: node --test src/langClone.test.mjs.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  BLOCKING_STATES, cloneEntry, confirmLangs, createProgress, createdDraftIds, dialogState, dragHasFiles, langCloneable, noTextTickable,
  openSlots, previewOf, rowBlocks, showCloseInspect, tickableLangs, trackerView, trialProgress,
} from './langClone.mjs'; // eslint-disable-line import/extensions

const yes = (p) => p === 'campaigns:lang_clone';
const no = () => false;
const visual = (lang) => ({
  id: 216, name: 'First order', contentType: 'visual', attribs: lang === undefined ? {} : { lang },
});

test('B-I23: Clone is the prompt without the permission or on a row that is not visual English', () => {
  assert.equal(cloneEntry(visual('en'), no), 'prompt');
  assert.equal(cloneEntry({ ...visual('en'), contentType: 'richtext' }, yes), 'prompt');
  assert.equal(cloneEntry({ ...visual('en'), contentType: 'html' }, yes), 'prompt');
  assert.equal(cloneEntry(visual('es'), yes), 'prompt');
  assert.equal(cloneEntry({ ...visual('en'), group: true, members: [visual('en')] }, yes), 'prompt');
  assert.equal(cloneEntry(null, yes), 'prompt');
  assert.equal(cloneEntry(visual('en'), undefined), 'prompt');
});

test('B-I23: the dialog for a person with the permission on a visual row in en or no language, member rows included', () => {
  assert.equal(cloneEntry(visual('en'), yes), 'dialog');
  assert.equal(cloneEntry(visual(''), yes), 'dialog');
  assert.equal(cloneEntry(visual(undefined), yes), 'dialog');
  assert.equal(cloneEntry({ ...visual('en'), attribs: null }, yes), 'dialog');
  // A member row of an expanded set: a plain campaign row (no group flag).
  assert.equal(cloneEntry({ ...visual('en'), id: 217 }, yes), 'dialog');
  // The raw (snake_case) key is accepted too.
  assert.equal(langCloneable({ content_type: 'visual', attribs: { lang: 'en' } }), true);
});

test('B-I23: the page asks cloneEntry and promptClone stays the prompt for both paths', () => {
  const vue = readFileSync(new URL('./views/Campaigns.vue', import.meta.url), 'utf8');
  assert.match(vue, /cloneEntry\(row, \(p\) => this\.\$can\(p\)\)/);
  assert.match(vue, /@click\.prevent="onClone\(props\.row\)"/);
  // Standard clone in the dialog calls the same promptClone.
  assert.match(vue, /@standard="onStandardClone"/);
  const m = vue.match(/onStandardClone\(\) \{[\s\S]*?\n {4}\},/);
  assert.ok(m && /this\.promptClone\(row\)/.test(m[0]));
});

test('B-I24: LangCloneDialog.vue renders every string as text (no v-html)', () => {
  const src = readFileSync(new URL('./components/LangCloneDialog.vue', import.meta.url), 'utf8');
  assert.doesNotMatch(src, /v-html/);
  assert.doesNotMatch(src, /innerHTML/);
});

const image = (n, state, extra = {}) => ({
  kind: 'Image', n, blockId: `b${n}`, url: `https://x/uploads/${n}.jpg`, w: 1200, h: 800, state, file: null, detail: '', ...extra,
});

test('the tracker: numbered rows, the matched count, live rows, and what blocks', () => {
  const check = {
    ok: true,
    problems: [],
    rows: [
      image(1, 'matched', { file: { fileId: 'f1', name: 'a-01.png', assigned: false } }),
      { kind: 'Text', blockId: 't' },
      image(2, 'empty'),
      image(3, 'wrong_size', { file: { fileId: 'f3', name: 'c-03.png', assigned: false }, detail: '1000×800 px; the English image is 1200×800 px' }),
      { kind: 'Button', blockId: 'btn' },
      { kind: 'Spacer', blockId: 's' },
    ],
    unmatched: [{
      fileId: 'f9', name: 'stray.png', w: 10, h: 10,
    }],
    files: [],
    matched: 1,
    images: 3,
    langs: { existing: [] },
  };
  const v = trackerView(check);
  assert.deepEqual(v.rows.map((r) => r.blockId), ['b1', 't', 'b2', 'b3', 'btn']);
  assert.deepEqual(v.rows.filter((r) => r.live).map((r) => r.kind), ['Text', 'Button']);
  assert.equal(v.matched, 1);
  assert.equal(v.images, 3);
  assert.equal(v.unmatched.length, 1);
  // A file placed by its number at the wrong size, and an empty slot, are shown and do not block.
  assert.equal(v.blocks, false);
  assert.equal(v.rows.find((r) => r.blockId === 'b2').stateKey, 'campaigns.langClone.state.empty');
});

test('blocking: a different picture, two files, a layout reason, an assigned wrong size, or a campaign problem', () => {
  BLOCKING_STATES.forEach((s) => assert.equal(rowBlocks(image(1, s)), true, s));
  assert.equal(rowBlocks(image(1, 'wrong_size', { file: { assigned: true } })), true);
  assert.equal(rowBlocks(image(1, 'wrong_size', { file: { assigned: false } })), false);
  assert.equal(rowBlocks(image(1, 'matched')), false);
  assert.equal(rowBlocks(image(1, 'empty')), false);
  assert.equal(rowBlocks({ kind: 'Text' }), false);
  const v = trackerView({ rows: [image(1, 'two_files', { files: ['a.png', 'b.png'] }), image(2, 'matched')] });
  assert.equal(v.blocks, true);
  assert.deepEqual(v.blockedSlots, [1]);
  assert.equal(trackerView({ problems: ['no fonts for brand thirstygirl'], rows: [image(1, 'matched')] }).blocks, true);
  assert.equal(trackerView(null).blocks, false);
});

test('Run trial waits for every image to be matched or ticked "no text"', () => {
  const v = trackerView({
    rows: [
      image(1, 'matched'), { kind: 'Text', blockId: 't' }, image(2, 'empty'),
      image(3, 'wrong_size', { file: { assigned: false } }), image(4, 'two_files'),
    ],
  });
  // The blocking row is trackerView's business; the empty and ignored-wrong-size rows are open.
  assert.deepEqual(openSlots(v, []), [2, 3]);
  assert.deepEqual(openSlots(v, ['b2']), [3]);
  assert.deepEqual(openSlots(v, ['b2', 'b3']), []);
  // A tick on a matched or blocking row changes nothing; a stale tick is ignored.
  assert.deepEqual(openSlots(v, ['b1', 'b4', 'gone']), [2, 3]);
  assert.deepEqual(openSlots(null, null), []);
  assert.deepEqual(v.rows.map((r) => noTextTickable(r)), [false, false, true, true, false]);
});

test('the trial bar: the share of the run already finished, by each step\'s weight', () => {
  const four = ['es', 'fr', 'de', 'it'];
  // 32 before the languages, 17 per language: 100 for four.
  assert.deepEqual(trialProgress('starting', four), { pct: 0 });
  assert.deepEqual(trialProgress('reading the images', four), { pct: 5 });
  assert.deepEqual(trialProgress('matching the type', four), { pct: 20 });
  assert.deepEqual(trialProgress('translating es', four), { pct: 32 });
  assert.deepEqual(trialProgress('fitting es', four), { pct: 39 });
  assert.deepEqual(trialProgress('fitting it', four), { pct: 90 });
  // One language: the same steps over a smaller total, and it only ever rises.
  const one = ['starting', 'reading the campaign', 'reading the images', 'matching the type', 'reading the glossary',
    'translating de', 'fitting de'].map((p) => trialProgress(p, ['de']).pct);
  assert.deepEqual(one, [...one].sort((a, b) => a - b));
  assert.ok(one[one.length - 1] < 100);
  assert.deepEqual(createProgress('created 2 of 4'), { n: 2, total: 4 });
  assert.deepEqual(createProgress('created 9 of 4'), { n: 4, total: 4 });
  assert.equal(createProgress('creating drafts'), null);
  assert.equal(createProgress(null), null);
  // Unknown line or unknown languages (a reopened dialog): indeterminate.
  assert.equal(trialProgress('something else', ['es']), null);
  assert.equal(trialProgress('starting', []), null);
  assert.equal(trialProgress(null, ['es']), null);
});

test('a drag counts as files only when it carries them (a link from a web page does not)', () => {
  assert.equal(dragHasFiles({ dataTransfer: { types: ['Files'] } }), true);
  assert.equal(dragHasFiles({ dataTransfer: { types: ['text/uri-list', 'text/html'] } }), false);
  assert.equal(dragHasFiles({}), false);
});

test('languages: an existing version shows and cannot be ticked', () => {
  assert.deepEqual(tickableLangs({ langs: { existing: ['de'] } }), [
    { lang: 'es', exists: false, tickable: true },
    { lang: 'fr', exists: false, tickable: true },
    { lang: 'de', exists: true, tickable: false },
    { lang: 'it', exists: false, tickable: true },
  ]);
  assert.equal(tickableLangs(null).every((l) => l.tickable), true);
});

test('the dialog state from a status answer', () => {
  assert.deepEqual(dialogState(null), { step: 'choose', polling: false });
  assert.deepEqual(dialogState({ jobId: 'j', state: 'running' }), { step: 'trial', polling: true });
  assert.deepEqual(dialogState({ jobId: 'j', state: 'creating' }), { step: 'report', polling: true });
  assert.deepEqual(dialogState({ jobId: 'j', state: 'ready' }), { step: 'report', polling: false });
  assert.deepEqual(dialogState({ jobId: 'j', state: 'failed' }), { step: 'failed', polling: false });
});

test('confirm: only built languages not yet created can be ticked; a later confirm sees what was created', () => {
  const status = {
    jobId: 'j',
    state: 'ready',
    report: {
      languages: [
        { lang: 'es', status: 'built' },
        { lang: 'fr', status: 'built' },
        { lang: 'de', status: 'skipped', reason: 'c639 is already the de version' },
        { lang: 'it', status: 'refused', reason: 'does not fit' },
      ],
    },
    created: [{ lang: 'es', campaignId: 900, mediaIds: [1] }],
    images: [{ name: 'preview-fr.jpg', lang: 'fr', kind: 'preview' }, { name: 'slice-fr-0.jpg', lang: 'fr', kind: 'slice' }],
  };
  const rows = confirmLangs(status);
  assert.deepEqual(rows.map((r) => [r.lang, r.confirmable, r.campaignId]), [['es', false, 900], ['fr', true, null], ['de', false, null], ['it', false, null]]);
  assert.equal(rows[2].reason, 'c639 is already the de version');
  const failed = confirmLangs({ ...status, created: [{ lang: 'fr', error: 'upload failed' }] });
  assert.equal(failed.find((r) => r.lang === 'fr').error, 'upload failed');
  assert.equal(failed.find((r) => r.lang === 'fr').confirmable, false);
  assert.equal(previewOf(status, 'fr'), 'preview-fr.jpg');
  assert.equal(previewOf(status, 'es'), null);
});

// Integrations LANGUAGE-CLONE-CLEANUP-SPEC I16 / I17 -- "Close & Inspect drafts".
test('I16: the drafts offered are exactly this trial\'s created drafts, none for a failed or uncreated language', () => {
  const status = {
    jobId: 'j',
    state: 'ready',
    report: {
      languages: [
        { lang: 'es', status: 'built' },
        { lang: 'fr', status: 'built' },
        { lang: 'de', status: 'built' },
        { lang: 'it', status: 'refused', reason: 'does not fit' },
      ],
    },
    // es created; fr created but its read-back failed (the draft exists); de failed to create.
    created: [
      { lang: 'es', campaignId: 900, mediaIds: [1] },
      {
        lang: 'fr', campaignId: 901, mediaIds: [2], error: 'read-back failed',
      },
      { lang: 'de', error: 'upload failed' },
    ],
  };
  assert.deepEqual(createdDraftIds(confirmLangs(status)), [900, 901]);
  assert.deepEqual(createdDraftIds(confirmLangs({ ...status, created: [] })), [], 'nothing created yet');
  assert.deepEqual(createdDraftIds(null), []);
  // S4-1: drafts that existed when the dialog opened are not offered; only the ones made since.
  assert.deepEqual(createdDraftIds(confirmLangs(status), [900]), [901]);
  assert.deepEqual(createdDraftIds(confirmLangs(status), [900, 901]), [], 'a reopened dialog offers none');
  assert.deepEqual(createdDraftIds(confirmLangs(status), null), [900, 901]);
});

test('I17: the button shows only on the report step, with AI-Inspect on, not creating, and a draft', () => {
  const on = {
    step: 'report', reviewEnabled: true, creating: false, draftIds: [900],
  };
  assert.equal(showCloseInspect(on), true);
  assert.equal(showCloseInspect({ ...on, step: 'trial' }), false, 'not the report step');
  assert.equal(showCloseInspect({ ...on, step: 'choose' }), false, 'not the report step');
  assert.equal(showCloseInspect({ ...on, reviewEnabled: false }), false, 'AI-Inspect off');
  assert.equal(showCloseInspect({ ...on, creating: true }), false, 'creating');
  assert.equal(showCloseInspect({ ...on, draftIds: [] }), false, 'no draft');
  assert.equal(showCloseInspect(), false);
});
