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

// ---------------------------------------------------------------------------------------------------
// The widened guards (2026-12-02): every .vue under src/views and src/components, recursively. Each
// allowlist is the exact current set with a reason; a stale entry fails too, so the lists only shrink.

function vueFiles(dir) {
  return readdirSync(new URL(dir, import.meta.url), { withFileTypes: true }).flatMap((d) => {
    if (d.isDirectory()) {
      return vueFiles(`${dir}${d.name}/`);
    }
    return d.name.endsWith('.vue') ? [`${dir}${d.name}`.replace(/^\.\//, '')] : [];
  });
}
const allVue = [...vueFiles('./views/'), ...vueFiles('./components/')].sort();
const srcOf = (f) => read(`./${f}`);

// The open tag starting at i, ending at the first '>' outside a quoted attribute value.
function openTag(s, i) {
  let q = null;
  for (let j = i; j < s.length; j += 1) {
    const c = s[j];
    if (q) {
      if (c === q) q = null;
    } else if (c === '"' || c === "'") {
      q = c;
    } else if (c === '>') {
      return s.slice(i, j + 1);
    }
  }
  return s.slice(i);
}

// The argument text of every call `name(...)` in s, balanced on parentheses.
function callArgs(s, name) {
  const out = [];
  let i = s.indexOf(`${name}(`);
  while (i >= 0) {
    let depth = 0;
    const start = i + name.length;
    let j = start;
    for (; j < s.length; j += 1) {
      if (s[j] === '(') depth += 1;
      if (s[j] === ')') { depth -= 1; if (depth === 0) break; }
    }
    out.push(s.slice(start + 1, j));
    i = s.indexOf(`${name}(`, j);
  }
  return out;
}

const STRIP_COMMENTS = (s) => s.replace(/<!--[\s\S]*?-->/g, '');

// (a) Tables that show no blue bar, with the number of such tables in the file.
const UNCAPTIONED_TABLES = {
  'components/BlocklistComposition.vue': [1, "a brand detail's blocklist breakdown: one brand, not a filtered listing"],
  'components/BrandUsage.vue': [1, 'the Sunset Policy decisions table inside the Usage guide (the usage table carries the bar)'],
  'components/SubscriberActivity.vue': [2, "the subscriber modal's activity tab: one person, no page filter applies"],
  'views/Brands.vue': [8, "the brand detail's input tables: one brand's health inputs, not a filtered listing"],
  'views/CampaignAnalytics.vue': [3, 'per-campaign detail tables (orders, location, clients) scoped by the campaign picker'],
  'views/CampaignReview.vue': [1, "the Inspect window's structure table: one campaign"],
  'views/Dashboard.vue': [4, 'Overview tiles (subscriber grid, Location, Email clients, client tiers): dashboard cards, not a listing'],
  'views/Import.vue': [1, "the import preset's sample preview, not a listing"],
  'views/RoleForm.vue': [1, 'modal: the permission grid'],
  'views/Roles.vue': [1, 'roles are account-wide; no brand or language filter applies'],
  'views/SmsAdmin.vue': [2, 'short links and SMS promo codes are not scoped by the global brand/language selection'],
  'views/SubscriberForm.vue': [2, "modal: one subscriber's lists and bounces"],
  'views/Users.vue': [1, 'users are account-wide; no brand or language filter applies'],
};

test('(a) every table in views/ and components/ shows the blue bar, except the named exceptions', () => {
  const uncaptioned = {};
  allVue.forEach((f) => {
    const t = templateOf(srcOf(f));
    let n = 0;
    [...t.matchAll(/<b-table(?=[\s>])|<table(?=[\s>])/g)].forEach((m) => {
      const tag = openTag(t, m.index);
      if (m[0] === '<b-table') {
        if (!/:caption="\$filterCaption\(/.test(tag)) n += 1;
      } else if (/\bclass="(?:[^"]*\s)?table(?:\s[^"]*)?"/.test(tag)) {
        const after = STRIP_COMMENTS(t.slice(m.index + tag.length, m.index + tag.length + 2000)).trimStart();
        const cap = after.match(/^<caption class="filter-caption"[^>]*>([\s\S]*?)<\/caption>/);
        if (!cap || !cap[1].includes('$filterCaption(')) n += 1;
      }
    });
    if (n) uncaptioned[f] = n;
  });
  Object.entries(UNCAPTIONED_TABLES).forEach(([f, [want, why]]) => {
    assert.ok(why, `${f}: an exception names its reason`);
    const got = uncaptioned[f] || 0;
    assert.ok(got <= want, `${f}: ${got} table(s) without the blue bar (allowed ${want}). Give the new table the bar: `
      + 'b-table :caption="$filterCaption({ ..., allBrands: true })", or a hand-built <table class="table"> '
      + 'whose first child is <caption class="filter-caption">{{ $filterCaption({ allBrands: true }) }}</caption>.');
    assert.ok(got >= want, `${f}: only ${got} table(s) without the blue bar now -- lower UNCAPTIONED_TABLES to ${got} `
      + '(remove the entry at 0) so the exception list only shrinks.');
  });
  Object.keys(uncaptioned).filter((f) => !UNCAPTIONED_TABLES[f]).forEach((f) => {
    assert.fail(`${f}: ${uncaptioned[f]} table(s) without the blue bar. Use b-table :caption="$filterCaption({ ..., allBrands: true })" `
      + '(or a <caption class="filter-caption"> as the first child of a hand-built table); a table no filter '
      + 'can apply to goes in UNCAPTIONED_TABLES with its reason.');
  });
  // Every caption call says "All brands" when no brand is selected, so the bar always renders.
  allVue.forEach((f) => {
    callArgs(srcOf(f), '$filterCaption').forEach((args) => {
      assert.match(args, /allBrands: true/, `${f}: $filterCaption(${args}) must carry allBrands: true (the bar always renders)`);
    });
  });
});

// (b) <b-tabs> is the record/settings form's tabbing only; a page's panes are PageHead :tabs.
const B_TABS_ALLOWED = {
  'views/Campaign.vue': 'the campaign editor: a record page with its own tabs',
  'views/Settings.vue': 'the settings form: tabs over one form',
  'views/SubscriberForm.vue': 'modal: the subscriber record',
  'views/settings/appearance.vue': 'a settings sub-form inside the Settings tabs',
  'views/settings/privacy.vue': 'a settings sub-form inside the Settings tabs',
};

test('(b) no <b-tabs> outside the named record/settings forms', () => {
  const using = allVue.filter((f) => /<b-tabs\b/.test(templateOf(srcOf(f))));
  using.filter((f) => !B_TABS_ALLOWED[f]).forEach((f) => {
    assert.fail(`${f}: no <b-tabs> on a page -- put the panes in the header: <page-head :tabs="[...]" v-model="pane">.`);
  });
  Object.keys(B_TABS_ALLOWED).forEach((f) => {
    assert.ok(using.includes(f), `${f}: no longer uses <b-tabs> -- remove it from B_TABS_ALLOWED`);
  });
});

// (c) A page's radio-button group is a segmented filter. Forms and modals keep plain fields.
const RADIO_NOT_SEGMENTED = {
  'views/ListForm.vue': 'modal form: the list type choice',
  'views/UserForm.vue': 'modal form: the user type choice',
};

test('(c) every b-radio-button group on a page sits in a b-field.segmented', () => {
  const offenders = {};
  allVue.forEach((f) => {
    const t = STRIP_COMMENTS(templateOf(srcOf(f)));
    const stack = [];
    [...t.matchAll(/<b-field\b|<\/b-field>|<b-radio-button\b/g)].forEach((m) => {
      if (m[0] === '<b-field') {
        stack.push(openTag(t, m.index));
      } else if (m[0] === '</b-field>') {
        stack.pop();
      } else {
        const field = stack[stack.length - 1] || '';
        if (!/\bclass="(?:[^"]*\s)?segmented(?:\s[^"]*)?"/.test(field)) offenders[f] = (offenders[f] || 0) + 1;
      }
    });
  });
  Object.keys(offenders).filter((f) => !RADIO_NOT_SEGMENTED[f]).forEach((f) => {
    assert.fail(`${f}: a b-radio-button group outside <b-field class="segmented"> -- a page filter is `
      + 'b-field.segmented (All first; the navbar\'s global ones add is-global).');
  });
  Object.keys(RADIO_NOT_SEGMENTED).forEach((f) => {
    assert.ok(offenders[f], `${f}: its radio buttons are segmented now (or gone) -- remove it from RADIO_NOT_SEGMENTED`);
  });
});

// (d) No inline style setting a height or font size: sizes are the Control model's or a class's.
const INLINE_SIZE_ALLOWED = {
  'views/Campaign.vue': [1, 'a zero-size hidden element (height: 0), not a visible size'],
  'views/CampaignAnalytics.vue': [1, "the arrivals chart's bars: a data-driven bar height"],
  'views/DocPage.vue': [3, "the article's, answer's and Sources' scroll thumbs: a data-driven thumb height (docsAsk.mjs scrollThumb)"],
};

test('(d) no inline style="" or :style setting font-size or height', () => {
  const found = {};
  allVue.forEach((f) => {
    const t = templateOf(srcOf(f));
    const n = [...t.matchAll(/(?:^|\s)(?::style|style)="([^"]*)"/g)]
      .filter((m) => /(?:^|[\s;{,'])(?:font-size|fontSize|height)\s*:/.test(m[1])).length;
    if (n) found[f] = n;
  });
  allVue.forEach((f) => {
    const want = (INLINE_SIZE_ALLOWED[f] || [0])[0];
    const got = found[f] || 0;
    assert.ok(got <= want, `${f}: an inline style sets a height or font size -- sizes come from the Control model `
      + '($control-h / $control-font) or a stylesheet class, never style="".');
    assert.ok(got >= want, `${f}: an allowed inline size is gone -- lower INLINE_SIZE_ALLOWED to ${got}.`);
  });
});

// (e) Hex colours in a component's <style> block: a frozen snapshot that only ratchets DOWN. A new
// colour comes from style.scss's variables ($primary, $page-control-bg, $grey-*, ...).
const HEX_IN_STYLE = {
  'components/BlocklistComposition.vue': 1,
  'components/EmojiPickerPopover.vue': 1,
  'components/HealthChip.vue': 8,
  'components/VisualEditor.vue': 1,
  'views/Brands.vue': 7,
  'views/CampaignReview.vue': 21,
  'views/DashboardSes.vue': 12,
};
// Reason for the whole snapshot: these predate the page model; each is lowered as the file is touched.

test("(e) no new hex colour in a component's <style> block (the snapshot only ratchets down)", () => {
  allVue.forEach((f) => {
    const src = srcOf(f);
    const got = [...src.matchAll(/<style\b[^>]*>([\s\S]*?)<\/style>/g)].reduce((sum, m) => {
      const css = m[1].replace(/\/\*[\s\S]*?\*\//g, '').replace(/\/\/[^\n]*/g, '');
      return sum + (css.match(/#(?:[0-9a-fA-F]{8}|[0-9a-fA-F]{6}|[0-9a-fA-F]{4}|[0-9a-fA-F]{3})\b/g) || []).length;
    }, 0);
    const want = HEX_IN_STYLE[f] || 0;
    assert.ok(got <= want, `${f}: ${got} hex colour(s) in <style> (allowed ${want}) -- use a stylesheet variable `
      + '($primary, $page-control-bg, $grey-*, ... in assets/style.scss), never a hard-coded hex.');
    assert.ok(got >= want, `${f}: ${got} hex colour(s) in <style>, the snapshot says ${want} -- lower HEX_IN_STYLE `
      + `to ${got} (remove the entry at 0) so it only ratchets down.`);
  });
});

// (f) A page header's #end buttons are page actions (the light page-control blue).
const END_BUTTON_ALLOWED = {
  'views/Settings.vue': [/data-cy="btn-save"/, "Settings' Save: the form submit (is-primary)"],
};

function slotBody(t, i) {
  let depth = 0;
  const re = /<template\b|<\/template>/g;
  re.lastIndex = i;
  let m = re.exec(t);
  while (m) {
    depth += m[0] === '<template' ? 1 : -1;
    if (depth === 0) return t.slice(i, m.index);
    m = re.exec(t);
  }
  return t.slice(i);
}

test("(f) a page header's #end buttons are .button.page-action", () => {
  const seen = new Set();
  allVue.forEach((f) => {
    const t = STRIP_COMMENTS(templateOf(srcOf(f)));
    [...t.matchAll(/<template\b[^>]*(?:#end|v-slot:end)\b[^>]*>/g)].forEach((m) => {
      const body = slotBody(t, m.index);
      [...body.matchAll(/<b-button\b|<(?:button|a|router-link)\b(?=[^>]*\bclass="[^"]*\bbutton\b)/g)].forEach((b) => {
        const tag = openTag(body, b.index);
        const allow = END_BUTTON_ALLOWED[f];
        if (/\bclass="(?:[^"]*\s)?page-action(?:\s[^"]*)?"/.test(tag)) {
          return;
        }
        if (allow && allow[0].test(tag)) {
          seen.add(f);
          return;
        }
        assert.fail(`${f}: ${tag.slice(0, 90)} -- a page action in the header's #end is class="page-action" `
          + '(New, Upload, ...); a global control is .global-action.');
      });
    });
  });
  Object.keys(END_BUTTON_ALLOWED).forEach((f) => assert.ok(seen.has(f), `${f}: stale END_BUTTON_ALLOWED entry`));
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
