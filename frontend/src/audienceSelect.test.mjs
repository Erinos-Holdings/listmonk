// Fork (audience select, integrations AUDIENCE-SELECT-SPEC A9-A11). node --test src/audienceSelect.test.mjs
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  WHOLE_LIST, audienceOptions, audienceLabelKey, audienceFormOf, audienceSaveKey, foldAudience, previewQueryOf,
  previewKeyOf, withPreview, audienceHelperOf, listSelectOptions, listPick, latest, sendDisplayState, pendingMark,
} from './audienceSelect.mjs'; // eslint-disable-line import/extensions
import { audienceBox, toSendOf } from './audience-box.mjs'; // eslint-disable-line import/extensions

const registry = [{ key: 'charity', label: 'campaigns.audience.charity' }];
const langs = ['en', 'es', 'fr', 'de', 'it'];

test('A10 -- the Audience options: Whole list first, then the registry, by label key', () => {
  assert.deepEqual(audienceOptions(registry), [
    { key: '', labelKey: 'campaigns.audienceWhole' },
    { key: 'charity', labelKey: 'campaigns.audience.charity' },
  ]);
  assert.deepEqual(audienceOptions(null), [{ key: '', labelKey: 'campaigns.audienceWhole' }], 'no registry: the whole list only');
  assert.deepEqual(audienceOptions([{ key: '' }, null, { key: 'x' }]), [{ key: '', labelKey: 'campaigns.audienceWhole' }], 'malformed rows skipped');
  assert.equal(audienceLabelKey(registry, 'charity'), 'campaigns.audience.charity');
  assert.equal(audienceLabelKey(registry, ''), null);
  assert.equal(audienceLabelKey(registry, 'nope'), null);
  // The i18n labels exist; the registry is the server's (Go models.Audiences), never a JS copy.
  const en = JSON.parse(readFileSync(new URL('../../i18n/en.json', import.meta.url), 'utf8'));
  assert.equal(en['campaigns.audienceWhole'], 'Whole list');
  assert.equal(en['campaigns.audience.charity'], 'Charity customers');
  assert.equal(en['campaigns.listSelect'], 'List');
  assert.match(en['campaigns.audienceCount'], /\{n\} of \{total\} on this list/);
  assert.ok(en['campaigns.audienceSaveToCount']);
  assert.ok(en['campaigns.audienceScheduled']);
  assert.ok(en['campaigns.warnAudienceEmpty']);
  ['campaigns.charityAudience', 'campaigns.charityAudienceScheduled', 'campaigns.warnCharityAudienceEmpty',
    'campaigns.toSendCharity'].forEach((k) => assert.equal(en[k], undefined, `${k} retired`));
  const mod = readFileSync(new URL('./audienceSelect.mjs', import.meta.url), 'utf8');
  assert.doesNotMatch(mod, /'charity'/, 'no audience key is hard-coded in the page module');
});

test('A9 -- the form value, the fold and the hidden-Audience save', () => {
  assert.equal(audienceFormOf({ audienceKey: 'charity' }), 'charity');
  assert.equal(audienceFormOf({ audienceKey: null }), WHOLE_LIST);
  assert.equal(audienceFormOf({ attribs: { audience: 'charity' } }), WHOLE_LIST, 'never read from attribs');
  assert.equal(audienceFormOf(null), WHOLE_LIST);
  assert.deepEqual(foldAudience({ lang: 'en', charity_audience: true, charityAudience: true }, 'charity'), { lang: 'en', audience: 'charity' });
  assert.deepEqual(foldAudience({ lang: 'en', audience: 'charity' }, ''), { lang: 'en' }, 'the whole list removes the key');
  assert.deepEqual(foldAudience(null, ''), {});
  const src = { audience: 'charity' };
  foldAudience(src, '');
  assert.equal(src.audience, 'charity', 'input not mutated');
  // Shown: the form's pick. Hidden (Automation on, opt-in): the stored value unchanged.
  assert.equal(audienceSaveKey({ shown: true, formKey: 'charity', storedKey: '' }), 'charity');
  assert.equal(audienceSaveKey({ shown: true, formKey: '', storedKey: 'charity' }), '');
  assert.equal(audienceSaveKey({ shown: false, formKey: '', storedKey: 'charity' }), 'charity');
  assert.equal(audienceSaveKey({ shown: false, formKey: 'charity', storedKey: '' }), '');
});

test('A11 -- the Send display uses the preview exactly when the form differs from the save', () => {
  const q = (form, saved) => previewQueryOf({ form, saved, langs });
  assert.equal(q({ audience: '', lang: 'en' }, { audience: '', lang: 'en' }), null, 'equal: the served fields');
  assert.equal(q({ audience: 'charity', lang: 'fr' }, { audience: 'charity', lang: 'fr' }), null);
  assert.deepEqual(q({ audience: 'charity', lang: 'en' }, { audience: '', lang: 'en' }), { audience: 'charity', lang: 'en' });
  assert.deepEqual(q({ audience: '', lang: 'fr' }, { audience: '', lang: 'en' }), { audience: '', lang: 'fr' }, 'the language alone');
  assert.deepEqual(q({ audience: '', lang: 'en' }, { audience: 'charity', lang: 'en' }), { audience: '', lang: 'en' }, 'back to the whole list');
  // An opt-in "All" (no valid override) over a stored language keeps the served figures.
  assert.equal(q({ audience: '', lang: '' }, { audience: '', lang: 'fr' }), null);
  assert.deepEqual(q({ audience: 'charity', lang: '' }, { audience: '', lang: '' }), { audience: 'charity' });
  // Its key changes with the query and the save.
  const c = { id: 5, updatedAt: 't1' };
  assert.equal(previewKeyOf(c, null), null);
  assert.equal(previewKeyOf({}, { audience: '' }), null);
  assert.notEqual(previewKeyOf(c, { audience: 'charity', lang: 'en' }), previewKeyOf(c, { audience: 'charity', lang: 'fr' }));
  assert.notEqual(previewKeyOf(c, { audience: '', lang: 'en' }), previewKeyOf({ ...c, updatedAt: 't2' }, { audience: '', lang: 'en' }));
  // The preview's figures replace the served ones; the box reads them unchanged.
  const served = {
    id: 5, status: 'draft', evergreen: false, audience: 100, audienceNoLang: 10, audienceSkipped: 4, audienceExcluded: 0, audienceKey: null,
  };
  const pv = {
    total: 80, no_lang: 0, audience_key: 'charity', audience_excluded: 60, skipped: 2, purchased_skipped: 1, silent_skipped: 0,
  };
  assert.equal(withPreview(served, null), served, 'no preview: the served object');
  const v = withPreview(served, pv);
  assert.equal(v.audience, 80);
  assert.equal(v.audienceKey, 'charity');
  assert.equal(v.audienceExcluded, 60);
  assert.deepEqual(toSendOf(v), { count: 18, skipped: 2, total: 80 });
  assert.equal(audienceBox(v).count, 18);
  assert.equal(served.audience, 100, 'the served object is not mutated');
  // Last request wins.
  const l = latest();
  const a = l.start();
  const b = l.start();
  assert.equal(l.isCurrent(a), false);
  assert.equal(l.isCurrent(b), true);
});

test('Stage 4 R1 -- wanted and absent shows no figure; wanted and applied the preview; not wanted the served', () => {
  const key = '5:t1:charity:en';
  const pv = { total: 1 };
  const st = (previewKey, previewFor, preview, loading) => sendDisplayState({
    previewKey, previewFor, preview, loading,
  });
  assert.equal(st(null, null, null, false), 'served');
  assert.equal(st(null, key, pv, false), 'served', 'not wanted: served, whatever is cached');
  assert.equal(st(key, key, pv, false), 'preview');
  assert.equal(st(key, key, null, true), 'loading');
  assert.equal(st(key, key, null, false), 'failed', 'a failed request');
  assert.equal(st(key, '5:t1::en', pv, false), 'failed', 'an answer for another key is not applied');
  assert.equal(pendingMark('served'), null);
  assert.equal(pendingMark('preview'), null);
  assert.equal(pendingMark('loading'), '…');
  assert.equal(pendingMark('failed'), '—');
  const view = readFileSync(new URL('./views/Campaign.vue', import.meta.url), 'utf8');
  assert.match(view, /this\.sendDisplay === 'preview' && q && q\.lang/, 'displayLang names the form language only when applied');
  assert.match(view, /\{\{ sendPendingMark \|\| \$utils\.formatNumber\(audienceBox\.count\) \}\}/, 'the box shows the mark');
  assert.match(view, /if \(this\.sendPendingMark\) \{\s*return this\.sendPendingMark;/, 'the helper shows the mark');
});

test('Stage 4 R2 -- the load helper keeps a stored Audience on a hidden (evergreen / opt-in) campaign', () => {
  // Saved on a broadcast, switched to Automation and saved again: the gate serves null, the attrib stays.
  const camp = (evergreen, type, audience) => ({
    evergreen, type, audienceKey: null, attribs: audience === undefined ? {} : { audience },
  });
  assert.equal(audienceFormOf(camp(true, 'regular', 'charity')), 'charity');
  assert.equal(audienceFormOf(camp(false, 'optin', 'charity')), 'charity');
  assert.equal(audienceFormOf(camp(true, 'regular')), WHOLE_LIST);
  assert.equal(audienceFormOf(camp(true, 'regular', 7)), WHOLE_LIST);
  // A regular broadcast reads the served key only.
  assert.equal(audienceFormOf(camp(false, 'regular', 'charity')), WHOLE_LIST);
  // Switched back to a broadcast and saved: the stored pick is what the form saves.
  const loaded = audienceFormOf(camp(true, 'regular', 'charity'));
  assert.equal(audienceSaveKey({ shown: true, formKey: loaded, storedKey: '' }), 'charity');
  // Every load site goes through the helper.
  const view = readFileSync(new URL('./views/Campaign.vue', import.meta.url), 'utf8');
  assert.match(view, /audience: audienceFormOf\(c\),/, 'draftFromCampaign');
  assert.match(view, /audience: audienceFormOf\(data\),/, 'the campaign load');
  assert.match(view, /this\.form\.audience = audienceFormOf\(d\)/, 'the post-save reload');
});

test('D5 -- the Audience helper line', () => {
  assert.equal(audienceHelperOf({ isNew: false, formKey: '', c: { audience: 10 } }), null, 'the whole list: no line');
  assert.deepEqual(audienceHelperOf({ isNew: true, formKey: 'charity', c: {} }), { saveFirst: true });
  assert.deepEqual(audienceHelperOf({ isNew: false, formKey: 'charity', c: { audience: 10, audienceExcluded: 7 } }), { members: 3, total: 10 });
  assert.deepEqual(audienceHelperOf({ isNew: false, formKey: 'charity', c: { audience: 10, audienceExcluded: 70 } }), { members: 0, total: 10 });
  assert.equal(audienceHelperOf({ isNew: false, formKey: 'charity', c: { audience: null } }), null);
});

test('A10 -- the List: a plain single-select (no chip), label List; a hidden saved list stays offered', () => {
  const choices = [{ id: 1, name: 'A' }, { id: 2, name: 'B' }];
  assert.deepEqual(listSelectOptions(choices, [{ id: 2, name: 'B' }]), choices);
  assert.deepEqual(listSelectOptions(choices, [{ id: 9, name: 'Hidden' }]).map((l) => l.id), [9, 1, 2]);
  assert.deepEqual(listSelectOptions(null, null), []);
  assert.deepEqual(listPick(choices, '2'), [{ id: 2, name: 'B' }]);
  assert.deepEqual(listPick(choices, 7), []);

  const view = readFileSync(new URL('./views/Campaign.vue', import.meta.url), 'utf8');
  const at = view.indexOf('data-cy="audience-select-row"');
  assert.ok(at > 0, 'the List + Audience row exists');
  const row = view.slice(view.lastIndexOf('<div', at), view.indexOf('<!-- READ-ONLY BY DESIGN', at));
  const cols = row.match(/<div class="column is-half">/g) || [];
  assert.equal(cols.length, 2, 'two equal columns');
  assert.ok(row.indexOf('data-cy="list-select"') < row.indexOf('data-cy="audience-select"'), 'List left, Audience right');
  assert.match(row, /\$t\('campaigns\.listSelect'\)/, 'label List');
  assert.doesNotMatch(row, /list-selector|b-taglist|b-tag/, 'no tag chip');
  assert.match(row, /v-model="form\.audience"/);
  assert.match(row, /:disabled="!audienceEditable"/);
  assert.match(row, /v-if="showAudience"/);
  assert.match(row, /audienceScheduled/);
  assert.doesNotMatch(view, /<list-selector/, 'the chip selector is gone from the campaign page');
  assert.doesNotMatch(view, /charity-audience|form\.charityAudience|foldCharityAudience|getCampaignCharityAudience/);
  assert.match(view, /attribs = foldAudience\(attribs, audienceKey\)/);
  assert.match(view, /audienceSaveKey\(\{ shown: this\.showAudience/);
  assert.match(view, /getCampaignAudiencePreview\(id, this\.audienceQuery/);
  assert.match(view, /getCampaignSilentAudience\(id, this\.audienceQuery/);
  assert.match(view, /\.\.\.\(this\.audienceQuery \|\| \{\}\)/, 'the promo preview carries the overrides');
  assert.match(view, /audiences\)/, 'the registry comes from serverConfig');
  const api = readFileSync(new URL('./api/index.js', import.meta.url), 'utf8');
  assert.match(api, /\/api\/campaigns\/\$\{id\}\/audience-preview/);
  assert.doesNotMatch(api, /charity-audience/);
});
