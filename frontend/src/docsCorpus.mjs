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

import { BRANDS_PANES, SETTINGS_TABS } from './paneState.mjs'; // eslint-disable-line import/extensions

// A key is help-type when its LAST segment ends in one of these (optionally followed by a variant,
// "rateHelpTotal"), or is exactly note / hint / help (review R5). The suffix and any variant are
// stripped to find the label key; a whole-segment note/hint/help pairs with its parent key.
export const HELP_SUFFIX = /(Help|Hint|Desc|Tooltip|Info|Note)([A-Z]\w*)?$/;
// The plain suffix is stripped first (re-review F1: `overwriteUserInfoHelp` is the label
// `overwriteUserInfo` + Help, never `overwriteUser` + Info + a variant).
const PLAIN_SUFFIX = /(Help|Hint|Desc|Tooltip|Info|Note)$/;
// A whole note / hint / help segment, optionally with a variant ("noteListmonk", re-review F2).
const HELP_SEGMENT = /^(note|hint|help)([A-Z]\w*)?$/i;

export const isHelpKey = (key) => {
  const last = key.split('.').pop();
  return HELP_SUFFIX.test(last) || HELP_SEGMENT.test(last);
};

export const labelKeyOf = (key) => {
  const parts = key.split('.');
  if (HELP_SEGMENT.test(parts[parts.length - 1])) {
    return parts.slice(0, -1).join('.');
  }
  return PLAIN_SUFFIX.test(key) ? key.replace(PLAIN_SUFFIX, '') : key.replace(HELP_SUFFIX, '');
};

// Help-type keys that are not on-screen help (review R3, R5): unused strings, a server validation
// error, a label caught by the suffix rule, the pre-login two-factor pages; re-review F2: a caption,
// an as-of stamp and the decision note's placeholder and validation messages; the Call-outs note's
// server validation messages (DOC-CALLOUTS-SPEC).
export const EXCLUDED_KEYS = Object.freeze(new Set([
  'callouts.noteRequired',
  'callouts.noteTooLong',
  'campaigns.contentHelp',
  'campaigns.smartSendingHelp',
  'dashboard.matrix.noteListmonkShort',
  'dashboard.usage.noteAsOf',
  'decisions.acceptNote',
  'decisions.notePlaceholder',
  'decisions.noteRequired',
  'decisions.noteTooLong',
  'import.overwriteUserInfo',
  'media.embedHelp',
  'settings.bounces.folderHelp',
  'settings.media.upload.extensionsHelp',
  'settings.messengers.skipTLSHelp',
  'users.totpCodeHelp',
  'users.twoFAEnrollHelp',
]));

// An in-app path that opens a screen: no scheme, no host, no hash.
export const APP_ROUTE_RE = /^\/[A-Za-z0-9/_-]*(\?[A-Za-z0-9=&_-]*)?$/;

// The query values the views accept (review R1): Brands.vue reads ?pane= (paneState.mjs
// BRANDS_PANES), Settings.vue ?tab= (paneState.mjs SETTINGS_TABS), both on entry.
export const ROUTE_QUERY_VALUES = Object.freeze({
  '/brands': { pane: BRANDS_PANES },
  '/settings': { tab: SETTINGS_TABS },
});

const brandsPane = (p) => `/brands?pane=${p}`;
const settingsTab = (t) => `/settings?tab=${t}`;

// Brands › Usage.
export const USAGE_ROUTE = brandsPane('usage');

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
  screen('analytics.conversions.hint', 'Analytics', 'Campaign › Conversions', '/analytics'),
  screen('brands', 'Brands', 'Health', brandsPane('health')),
  // Shown on a brand's own page, opened from the Health pane.
  screen('composition', 'Brands', 'Blocklist composition', brandsPane('health')),
  screen('dashboard', 'Dashboard', 'Overview', '/'),
  screen('dashboard.matrix', 'Brands', 'Matrix', brandsPane('matrix')),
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
  screen('naming', 'Campaigns', 'Name', '/campaigns'),
  screen('settings.appearance', 'Settings', 'Appearance', settingsTab('appearance')),
  screen('settings.bounces', 'Settings', 'Bounces', settingsTab('bounces')),
  screen('settings.general', 'Settings', 'General', settingsTab('general')),
  screen('settings.mailserver', 'Settings', 'SMTP', settingsTab('smtp')),
  screen('settings.media', 'Settings', 'Media', settingsTab('media')),
  screen('settings.messengers', 'Settings', 'Messengers', settingsTab('messengers')),
  screen('settings.performance', 'Settings', 'Performance', settingsTab('performance')),
  screen('settings.privacy', 'Settings', 'Privacy', settingsTab('privacy')),
  screen('settings.security', 'Settings', 'Security', settingsTab('security')),
  screen('settings.smtp', 'Settings', 'SMTP', settingsTab('smtp')),
  screen('sms', 'SMS Admin', 'Short links and promo codes', '/sms'),
  screen('subscribers', 'Subscribers', 'Subscriber', '/subscribers'),
  screen('subscribers.backfillHelp', 'Subscribers', 'Import', '/subscribers/import'),
  screen('import', 'Subscribers', 'Import', '/subscribers/import'),
  screen('templates', 'Campaigns', 'Templates', '/campaigns/templates'),
  screen('users', 'Users', 'User', '/users'),
  screen('users.brandsHelp', 'Users', 'List roles', '/users/roles/lists'),
  screen('users.twoFAEnabledDesc', 'My profile', 'Two-factor authentication', '/user/profile'),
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

// The field name from a label (review R4): the first plural form of a "a | b" label, trailing
// punctuation, ellipses and whitespace trimmed; the humanised key segment for a label carrying a
// placeholder (it reads wrongly with its values gone: "Sent of", "only") or when nothing is left.
export function fieldOf(label, fallbackSeg) {
  const s = String(label == null ? '' : label).split(' | ')[0];
  if (/[{}]/.test(s)) {
    return humanise(fallbackSeg);
  }
  const t = s.replace(/\s+/g, ' ').replace(/[\s.,:;!?…]+$/u, '').trim();
  return t || humanise(fallbackSeg);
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
    if (!isHelpKey(key) || EXCLUDED_KEYS.has(key)) {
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
    const labelKey = labelKeyOf(key);
    const seg = labelKey.split('.').pop();
    const label = Object.prototype.hasOwnProperty.call(en, labelKey) && typeof en[labelKey] === 'string'
      ? fieldOf(en[labelKey], seg) : humanise(seg);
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
