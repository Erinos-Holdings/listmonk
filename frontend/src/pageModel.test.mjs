// Fork (page model 2, the user 2026-12-02) -- the guard against page drift. The page model is shared
// code, not a convention: every page's header is components/PageHead.vue, every control's size is the
// stylesheet's one control model, and the old per-page header and sizing patterns cannot come back.
// Run: node --test src/pageModel.test.mjs.
import test from 'node:test';
import assert from 'node:assert/strict';
import { existsSync, readFileSync, readdirSync } from 'node:fs';

const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8');
const views = readdirSync(new URL('./views/', import.meta.url)).filter((f) => f.endsWith('.vue'));
const components = readdirSync(new URL('./components/', import.meta.url)).filter((f) => f.endsWith('.vue'));
const templateOf = (src) => {
  const a = src.indexOf('<template>');
  const b = src.lastIndexOf('</template>');
  return a < 0 ? '' : src.slice(a, b);
};

// Views that are not pages with a header: modals and forms opened from a page, the campaign editor
// (a record, its own status/actions header), panes rendered inside a page, the docs frame, stubs.
const NOT_PAGES = {
  '404.vue': 'error stub',
  'About.vue': 'upstream stub, unrouted',
  'Campaign.vue': 'the campaign editor: a record page with its own status and action header',
  'CampaignReview.vue': 'the Inspect window',
  'DashboardSes.vue': "a pane inside the Dashboard's page header",
  'DocPage.vue': 'frames a documentation page',
  'ListForm.vue': 'modal',
  'RoleForm.vue': 'modal',
  'SubscriberBulkList.vue': 'modal',
  'SubscriberForm.vue': 'modal',
  'TemplateForm.vue': 'modal',
  'UserForm.vue': 'modal',
};

test('every page draws its header with <page-head>, and only there', () => {
  Object.keys(NOT_PAGES).forEach((f) => assert.ok(views.includes(f), `stale exemption ${f}`));
  views.filter((f) => !NOT_PAGES[f]).forEach((f) => {
    const t = templateOf(read(`./views/${f}`));
    assert.match(t, /<page-head[\s>]/, `${f}: the page header is <page-head>`);
    assert.doesNotMatch(t, /<h1 class="title/, `${f}: no hand-made title (PageHead draws it)`);
    assert.doesNotMatch(t, /class="[^"]*page-header/, `${f}: no legacy .page-header`);
  });
  // The retired pieces stay retired.
  assert.ok(!existsSync(new URL('./components/PageTabs.vue', import.meta.url)));
  [...views.map((f) => `./views/${f}`), ...components.map((f) => `./components/${f}`)].forEach((p) => {
    const t = templateOf(read(p));
    assert.doesNotMatch(t, /<page-tabs|page-title-row/, `${p}: PageTabs / page-title-row are retired`);
  });
});

test("a page's New button is the page action, never the legacy solid primary", () => {
  views.forEach((f) => {
    const t = templateOf(read(`./views/${f}`));
    [...t.matchAll(/<b-button\b[^>]*>/gs)].map((m) => m[0]).filter((b) => /btn-new/.test(b)).forEach((b) => {
      assert.match(b, /page-action/, `${f}: ${b.slice(0, 80)}`);
      assert.doesNotMatch(b, /type="is-primary"|\bexpanded\b/, `${f}: ${b.slice(0, 80)}`);
    });
  });
});

test("the paned pages put their tabs in the page header; the matrices' toolbars are .page-toolbar", () => {
  ['CampaignAnalytics.vue', 'Brands.vue', 'Dashboard.vue', 'SmsAdmin.vue'].forEach((f) => {
    assert.match(read(`./views/${f}`), /<page-head[^>]*:tabs="/, f);
  });
  ['CampaignMatrix.vue', 'BrandMatrix.vue'].forEach((f) => {
    const t = templateOf(read(`./components/${f}`));
    assert.match(t, /<div class="page-toolbar" data-cy="/, f);
    assert.doesNotMatch(t, /paneTabs|\$emit\('pane'/, `${f}: the tabs are the page's, not the pane's`);
  });
});

test('every table shows the blue bar (the caption always renders)', () => {
  const pages = ['Bounces.vue', 'Brands.vue', 'Campaigns.vue', 'Lists.vue', 'Subscribers.vue', 'Templates.vue'];
  pages.forEach((f) => {
    const calls = [...read(`./views/${f}`).matchAll(/:caption="\$filterCaption\(([^)]*)\)"/g)];
    assert.ok(calls.length > 0, f);
    calls.forEach((m) => assert.match(m[1], /allBrands: true/, `${f}: ${m[0]}`));
  });
  assert.match(read('./components/BrandUsage.vue'), /<caption class="filter-caption" data-cy="filter-caption">\{\{ \$filterCaption\(\{ allBrands: true \}\) \}\}<\/caption>/);
});

test('one control model: the size tokens are set once and nothing else sizes a control', () => {
  const scss = read('./assets/style.scss');
  assert.match(scss, /^\$control-font: 0\.8125rem;$/m);
  assert.match(scss, /^\$control-h: 1\.875rem;$/m);
  const model = scss.indexOf('the Control model.');
  assert.ok(model > 0);
  // The block that sizes every control, scoped to #app so no page rule outranks it.
  assert.match(scss.slice(model), /#app \{\n {2}\.input,\n {2}\.select select,\n {2}\.button,[\s\S]*?font-size: \$control-font;\n {4}height: \$control-h;/);
  // The pre-model sizing rules (padding-driven heights, the 1rem navbar selects) are gone.
  assert.doesNotMatch(scss, /padding: 10px 20px;|padding: 10px 12px;|padding: 16px 32px 17px 32px;/);
  assert.doesNotMatch(scss, /font-size: 1rem;\n\s*padding-top: 7px;/);
  // No Vue component sizes an input, select or button in its own <style>.
  [...views.map((f) => `./views/${f}`), ...components.map((f) => `./components/${f}`)].forEach((p) => {
    const src = read(p);
    const style = src.slice(src.indexOf('<style'));
    if (src.includes('<style')) {
      assert.doesNotMatch(style, /\.(input|button|select select)\s*\{[^}]*(height|font-size)\s*:/, `${p}: a control's size is the control model's`);
    }
  });
});

test('Reset filters: the global action, no glyph and no hover text', () => {
  const t = templateOf(read('./components/ResetFilters.vue'));
  assert.match(t, /class="button global-action" :class="\{ 'is-idle': !active \}"/);
  assert.doesNotMatch(t, /<b-icon|<b-tooltip/);
});
