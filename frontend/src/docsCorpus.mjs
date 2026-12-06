// Fork (integrations listmonk/DOCS-ASK-V2-SPEC §3.1) -- the in-app corpus of "Ask the docs": the
// site's own on-screen help text (help-type i18n keys, each paired with the label it describes,
// placed on its screen through APP_SCREENS) and Brands › Usage (the decision items of
// internal/decisions/lifecycle.json and the journey guide's steps, brandUsage.mjs::seriesGuide).
// Pure; scripts/build-docs-corpus.mjs runs it after `vite build` and writes dist/docs-corpus.json,
// which cmd/docs_ask.go sends with every question. Tested by docsCorpus.test.mjs.
//
// Every entry is { ref, page, section, field, route, text }. The review Lambda validates the same
// shapes (integrations lambda/campaign-review/docs-ask.ts parseApp -- APP_ROUTE_RE is one literal
// on both sides).

// A key is help-type when its LAST segment ends in one of these.
export const HELP_SUFFIX = /(Help|Hint|Desc|Tooltip|Info|Note)$/;

// An in-app path that opens a screen: no scheme, no host, no hash.
export const APP_ROUTE_RE = /^\/[A-Za-z0-9/_-]*(\?[A-Za-z0-9=&_-]*)?$/;

// Brands › Usage. The pane is the Brands page's (its choice is kept per browser session, not in the
// address), so the route opens the Brands page.
export const USAGE_ROUTE = '/brands';

// The screen table (hand-kept): a help key takes the row with the LONGEST matching dot-prefix. A help
// key matching no row fails the build -- place a new help string here before it ships. `exclude`
// marks keys that are not admin-screen help (the subscriber-facing pages and emails). Rows are
// { prefix, page, section, route } or { prefix, exclude: true }.
const screen = (prefix, page, section, route) => ({
  prefix, page, section, route,
});
const excluded = (prefix) => ({ prefix, exclude: true });

export const APP_SCREENS = Object.freeze([
  screen('analytics', 'Analytics', 'Campaign', '/analytics'),
  screen('analytics.matrix', 'Analytics', 'Matrix', '/analytics'),
  screen('analytics.conversions', 'Analytics', 'Matrix › Conversions', '/analytics'),
  screen('brands', 'Brands', 'Health', '/brands'),
  screen('composition', 'Brands', 'Blocklist composition', '/brands'),
  screen('dashboard', 'Dashboard', 'Overview', '/'),
  screen('dashboard.matrix', 'Brands', 'Matrix', '/brands'),
  screen('dashboard.usage', 'Brands', 'Usage', USAGE_ROUTE),
  screen('decisions', 'Brands', 'Usage › Decisions', USAGE_ROUTE),
  screen('docs', 'Documentation', 'Ask the docs', '/documentation'),
  excluded('email'),
  excluded('public'),
  screen('forms', 'Lists', 'Forms', '/lists/forms'),
  screen('langs', 'Campaigns', 'Language', '/campaigns'),
  screen('lists', 'Lists', 'List', '/lists'),
  screen('lists.grid', 'Lists', 'Language grid', '/lists'),
  screen('maintenance', 'Settings', 'Maintenance', '/settings/maintenance'),
  screen('media', 'Campaigns', 'Media', '/campaigns/media'),
  screen('settings.appearance', 'Settings', 'Appearance', '/settings'),
  screen('settings.bounces', 'Settings', 'Bounces', '/settings'),
  screen('settings.general', 'Settings', 'General', '/settings'),
  screen('settings.mailserver', 'Settings', 'SMTP', '/settings'),
  screen('settings.media', 'Settings', 'Media', '/settings'),
  screen('settings.messengers', 'Settings', 'Messengers', '/settings'),
  screen('settings.performance', 'Settings', 'Performance', '/settings'),
  screen('settings.privacy', 'Settings', 'Privacy', '/settings'),
  screen('settings.security', 'Settings', 'Security', '/settings'),
  screen('settings.smtp', 'Settings', 'SMTP', '/settings'),
  screen('sms', 'SMS Admin', 'Short links and promo codes', '/sms'),
  screen('subscribers', 'Subscribers', 'Subscriber', '/subscribers'),
  screen('subscribers.backfillHelp', 'Subscribers', 'Import', '/subscribers/import'),
  screen('import', 'Subscribers', 'Import', '/subscribers/import'),
  screen('templates', 'Campaigns', 'Templates', '/campaigns/templates'),
  screen('users', 'Users', 'User', '/users'),
  screen('users.brandsHelp', 'Users', 'List roles', '/users/roles/lists'),
  screen('users.twoFAEnabledDesc', 'My profile', 'Two-factor authentication', '/user/profile'),
  screen('users.totpCodeHelp', 'My profile', 'Two-factor authentication', '/user/profile'),
  screen('users.twoFAEnrollHelp', 'My profile', 'Two-factor authentication', '/user/profile'),
  screen('campaigns', 'Campaigns', 'Campaign', '/campaigns'),
  screen('campaigns.review', 'Campaigns', 'Inspect', '/campaigns'),
].map((r) => Object.freeze(r)));

// Brands › Usage sections: the journey guide's English series titles (by i18n key; "Both series" as
// the decisions record shows it), and "Sunset policy" for the sunset section.
const USAGE_SECTIONS = Object.freeze({
  'no-purchase': { key: 'dashboard.usage.noPurchase' },
  'post-purchase': { key: 'dashboard.usage.postPurchase' },
  both: { key: 'decisions.both' },
  'sunset-policy': { text: 'Sunset policy' },
});

// The row a key takes: the longest dot-prefix match, or null.
export function screenOf(key, screens = APP_SCREENS) {
  let best = null;
  screens.forEach((r) => {
    if ((key === r.prefix || key.startsWith(`${r.prefix}.`)) && (!best || r.prefix.length > best.prefix.length)) {
      best = r;
    }
  });
  return best;
}

// "twoFAEnabled" -> "Two FA Enabled": camelCase split, first letter upper.
export function humanise(seg) {
  const s = String(seg || '')
    .replace(/([a-z0-9])([A-Z])/g, '$1 $2')
    .replace(/([A-Z]+)([A-Z][a-z])/g, '$1 $2');
  return s.charAt(0).toUpperCase() + s.slice(1);
}

// Placeholders neutralised: every {name} -- and every other brace group (the JSON and template
// examples some help strings carry) -- becomes "…", innermost first, so no "{" survives; then
// whitespace collapsed.
export function neutralise(text) {
  let s = String(text == null ? '' : text);
  let prev;
  do {
    prev = s;
    s = s.replace(/\{[^{}]*\}/g, '…');
  } while (s !== prev);
  return s.replace(/[{}]/g, '…').replace(/\s+/g, ' ').trim();
}

// A translator over the flat en.json: {name} params filled, an unknown key returned as itself.
export function translator(en) {
  return (k, p = {}) => {
    const v = Object.prototype.hasOwnProperty.call(en, k) ? en[k] : k;
    return String(v).replace(/\{(\w+)\}/g, (m, x) => (Object.prototype.hasOwnProperty.call(p, x) ? String(p[x]) : m));
  };
}

const byRef = (a, b) => {
  if (a.ref < b.ref) return -1;
  return a.ref > b.ref ? 1 : 0;
};

// The help entries (D2b). Throws on a help key that matches no APP_SCREENS row.
export function helpEntries(en, screens = APP_SCREENS) {
  const out = [];
  const unmapped = [];
  Object.keys(en).forEach((key) => {
    const last = key.split('.').pop();
    if (!HELP_SUFFIX.test(last)) {
      return;
    }
    const row = screenOf(key, screens);
    if (!row) {
      unmapped.push(key);
      return;
    }
    if (row.exclude) {
      return;
    }
    const labelKey = key.replace(HELP_SUFFIX, '');
    const label = Object.prototype.hasOwnProperty.call(en, labelKey) && typeof en[labelKey] === 'string'
      ? en[labelKey] : humanise(labelKey.split('.').pop());
    out.push({
      ref: key, page: row.page, section: row.section, field: neutralise(label), route: row.route, text: neutralise(en[key]),
    });
  });
  if (unmapped.length) {
    throw new Error(`docs corpus: help keys with no APP_SCREENS row (place them in frontend/src/docsCorpus.mjs): ${unmapped.join(', ')}`);
  }
  return out;
}

// The Brands › Usage entries (D2c): one per decision item, the sunset table(s), one per guide step.
// `guide` is brandUsage.mjs::seriesGuide(t) over the English strings.
export function usageEntries(en, lifecycle, guide) {
  const t = translator(en);
  const sectionOf = (id) => {
    const s = USAGE_SECTIONS[id];
    if (!s) {
      throw new Error(`docs corpus: lifecycle.json section "${id}" has no Usage section title`);
    }
    return `Usage › ${s.text || t(s.key)}`;
  };
  const base = { page: 'Brands', route: USAGE_ROUTE };
  const out = [];
  ((lifecycle && lifecycle.items) || []).forEach((it) => {
    out.push({
      ...base, ref: `usage.item.${it.key}`, section: sectionOf(it.section), field: `Item ${it.n}`, text: neutralise(it.text),
    });
  });
  Object.entries((lifecycle && lifecycle.tables) || {}).forEach(([id, tb]) => {
    const rows = (tb.rows || []).map((r) => r.map((v, i) => `${tb.columns[i]}: ${v}`).join('; '));
    out.push({
      ...base,
      ref: `usage.table.${id}`,
      section: sectionOf(id),
      field: 'Table',
      text: neutralise([rows.join('; '), tb.note || ''].filter(Boolean).join(' ')),
    });
  });
  (guide || []).forEach((g) => {
    g.steps.forEach((s) => {
      out.push({
        ...base,
        ref: `usage.guide.${g.family}.${s.days}`,
        section: `Usage › ${t(g.title)}`,
        field: `Day ${s.label}`,
        text: neutralise([s.title, s.quote ? `"${s.quote}"` : '', s.body].filter(Boolean).join(' — ')),
      });
    });
  });
  return out;
}

// The whole corpus, sorted by ref; refs unique (a duplicate throws). Deterministic: no timestamps.
export function buildCorpus({
  en, lifecycle, guide, screens = APP_SCREENS,
}) {
  const entries = [...helpEntries(en, screens), ...usageEntries(en, lifecycle, guide)].sort(byRef);
  for (let i = 1; i < entries.length; i += 1) {
    if (entries[i].ref === entries[i - 1].ref) {
      throw new Error(`docs corpus: duplicate ref ${entries[i].ref}`);
    }
  }
  return { entries };
}

// The file's bytes (compact JSON + newline).
export const serialiseCorpus = (corpus) => `${JSON.stringify(corpus)}\n`;
