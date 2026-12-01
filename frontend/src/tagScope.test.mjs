// Fork (global campaign Tags filter) -- integrations listmonk/CAMPAIGN-TAG-FILTER-SPEC I7 and I8:
// tagScope.mjs -- the applicability table covers the router exactly with D5's states, the selector's
// values / visibility / fallback rules, the caption, and the request parameters of the filtered
// reads (the Campaigns list's are campaignStatusFilter.test.mjs's, the Matrix's client filter
// campaignMatrix.test.mjs's). Run: node --test src/tagScope.test.mjs.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  TAG_APPLICABILITY, TAG_PERMS, TAG_PREF, dashboardParams, effectiveTag, pickerParams, tagApplicability, tagMatches,
  tagNote, tagSelectorVisible, tagValues,
} from './tagScope.mjs'; // eslint-disable-line import/extensions
import { viewPaneValue } from './langScope.mjs'; // eslint-disable-line import/extensions
import { filterCaption } from './filterBar.mjs'; // eslint-disable-line import/extensions

const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8');

test('I7: the applicability table covers the router exactly', () => {
  const names = [...read('./router/index.js').matchAll(/^\s*name:\s*'([^']+)'/gm)].map((m) => m[1]).sort();
  assert.ok(names.length >= 20, `router parse found ${names.length} routes`);
  assert.deepEqual(Object.keys(TAG_APPLICABILITY).sort(), names);
});

test('I7: D5 states per route and pane, each with a translated description naming the tag', () => {
  const state = (route, view, pane) => tagApplicability(route, { pane: view ? viewPaneValue(view, pane) : '' }).state;
  assert.equal(state('campaigns'), 'all');
  assert.equal(state('campaignAnalytics', 'analytics', 'matrix'), 'all');
  assert.equal(state('campaignAnalytics', 'analytics', 'campaign'), 'partial');
  assert.equal(state('dashboard'), 'partial');
  assert.equal(state('brands', 'brands', 'matrix'), 'partial');
  assert.equal(state('brands'), 'partial'); // the default pane
  assert.equal(state('brands', 'brands', 'usage'), 'none');
  assert.equal(state('brands', 'brands', 'health'), 'none');
  const filtered = ['campaigns', 'campaignAnalytics', 'dashboard', 'brands'];
  Object.keys(TAG_APPLICABILITY).filter((r) => !filtered.includes(r)).forEach((r) => {
    assert.equal(state(r), 'none', r);
  });
  assert.equal(state('nope'), 'none');

  const en = JSON.parse(read('../../i18n/en.json'));
  Object.keys(TAG_APPLICABILITY).forEach((r) => {
    const def = TAG_APPLICABILITY[r];
    (def.panes ? Object.values(def.panes) : [def]).forEach((e) => {
      assert.match(en[e.desc] || '', /\{tag\}/, `${r}: ${e.desc}`);
    });
  });
});

test('I7: the selector -- values, visibility, fallback and the note', () => {
  assert.equal(TAG_PREF, 'brand.tag');
  assert.deepEqual([...TAG_PERMS], ['campaigns:get', 'campaigns:get_all', 'campaigns:get_analytics']);
  // Without a read permission the selection reads as All and there is no selector.
  assert.equal(effectiveTag('BFCM-2026', false), '');
  assert.equal(effectiveTag('BFCM-2026', true), 'BFCM-2026');
  assert.equal(effectiveTag(null, true), '');
  assert.equal(tagSelectorVisible(false, ['a'], 'a'), false);
  // Hidden only with no tags AND All.
  assert.equal(tagSelectorVisible(true, [], ''), false);
  assert.equal(tagSelectorVisible(true, ['a'], ''), true);
  assert.equal(tagSelectorVisible(true, [], 'gone'), true);
  // A stored tag no longer offered stays shown as the selection.
  assert.deepEqual(tagValues(['b', 'd'], 'c'), ['b', 'c', 'd']);
  assert.deepEqual(tagValues(['b'], 'b'), ['b']);
  assert.deepEqual(tagValues(null, ''), []);

  const a = tagApplicability('campaigns');
  assert.equal(tagNote('', a), null);
  assert.deepEqual(tagNote('BFCM-2026', a), { key: 'tags.app.campaigns', tag: 'BFCM-2026' });

  // The component and store read these rules; selectTag is the pref's one writer.
  const vue = read('./components/TagSelector.vue');
  assert.match(vue, /tagSelectorVisible\(this\.\$can\(\.\.\.TAG_PERMS\), this\.tagOptions, this\.tagSelection\)/);
  assert.match(vue, /@focus="loadOptions"/);
  const store = read('./store/index.js');
  assert.match(store, /prefs\.setPref\(TAG_PREF, v\)/);
  assert.match(store, /tagSelection: \(state\) => effectiveTag\(state\.tagStored, canTags\(\)\)/);
  assert.match(store, /if \(!canTags\(\)\) \{\s*return Promise\.resolve\(\);/);
});

test('I8: tagged means exact membership', () => {
  assert.equal(tagMatches(['a'], ''), true);
  assert.equal(tagMatches(undefined, ''), true);
  assert.equal(tagMatches(['a', 'BFCM-2026'], 'BFCM-2026'), true);
  assert.equal(tagMatches(['BFCM-2026-x'], 'BFCM-2026'), false);
  assert.equal(tagMatches(null, 'a'), false);
});

test('I8: the filtered requests send the tag, absent under All', () => {
  assert.deepEqual(dashboardParams(null, '', ''), {});
  assert.deepEqual(dashboardParams([1, 2], 'fr', 'BFCM-2026'), { list_id: [1, 2], lang: 'fr', tag: 'BFCM-2026' });
  assert.deepEqual(dashboardParams(null, '', 'BFCM-2026'), { tag: 'BFCM-2026' });
  assert.deepEqual(pickerParams({ query: 'x' }), { query: 'x' });
  assert.deepEqual(
    pickerParams({
      query: '', scopeListIds: [3], tag: 'BFCM-2026', grouped: true,
    }),
    {
      query: '', list_id: [3], tag: 'BFCM-2026', grouped: true,
    },
  );
  assert.match(read('./views/Dashboard.vue'), /dashboardParams\(this\.scopeListIds, langParam\(this\.langEffective\), this\.tagSelection\)/);
  assert.match(read('./components/BrandMatrix.vue'), /dashboardParams\(this\.scopeListIds, langParam\(this\.langEffective\), this\.tagSelection\)/);
  assert.match(read('./views/CampaignAnalytics.vue'), /pickerParams\(\{\s*query, scopeListIds: this\.scopeListIds, tag: this\.tagSelection,/);
  // The `none` views that read a filtered endpoint send no tag.
  ['./components/BrandUsage.vue', './views/JourneyPreview.vue'].forEach((p) => {
    assert.doesNotMatch(read(p), /tagSelection|tagScope|dashboardParams/, p);
  });
});

test('D6: the caption names the tag only where it is passed', () => {
  assert.equal(filterCaption({ tag: 'BFCM-2026' }), 'BFCM-2026');
  assert.equal(filterCaption({ selection: { kind: 'all' }, lang: 'fr', tag: 'BFCM-2026' }), 'French · BFCM-2026');
  assert.equal(filterCaption({ selection: { kind: 'all' }, lang: 'fr' }), 'French');
  assert.match(read('./main.js'), /tag: tag === true \? this\.\$store\.getters\.tagSelection : '',/);
  ['./views/Campaigns.vue', './components/CampaignMatrix.vue', './components/BrandMatrix.vue'].forEach((p) => {
    // MATRIX-EXPORT-UNSUB-SPEC D10: the two matrices also pass allBrands.
    assert.match(read(p), /\$filterCaption\(\{ tag: true(, allBrands: true)? \}\)/, p);
  });
  ['./components/BrandUsage.vue', './views/Brands.vue', './views/Lists.vue', './views/Templates.vue'].forEach((p) => {
    assert.doesNotMatch(read(p), /\$filterCaption\(\{[^}]*tag/, p);
  });
});
