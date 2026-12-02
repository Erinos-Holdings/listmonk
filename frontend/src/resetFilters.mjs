// Fork (page model, the user 2026-12-02) -- the navbar's "Reset filters" button. The ONE list of
// what counts as a filter, a search, a sort or a mode display, and the one rule for "is anything
// not at its default". Reset puts every one of them back to a fresh session's default: the five
// global selections (brand, language, tag, launch, Campaign mode), every page's kept state
// (page.<name>), the matrices' and Dashboard tables' session state, and the page-filter prefs.
// Panes (Matrix | Usage | Health, Overview | SES, ...), settings tabs and layout prefs are NOT
// filters and are kept. Each stored value is compared with what its OWN module's normalizer or
// save function makes of an empty input, so a page's default lives in one place (its module).
// A new kept filter is added HERE, or the button neither lights for it nor resets it
// (resetFilters.test.mjs pins every storage writer's key). No Vue.
import { ALL } from './brandScope.mjs'; // eslint-disable-line import/extensions
import { LANG_PREF } from './langScope.mjs'; // eslint-disable-line import/extensions
import { TAG_PREF } from './tagScope.mjs'; // eslint-disable-line import/extensions
import { MODE_PREF, normalizeMode } from './campaignGroups.mjs'; // eslint-disable-line import/extensions
import { PAGE_STATE_PREFIX } from './pageState.mjs'; // eslint-disable-line import/extensions
import {
  CAMPAIGNS_PAGE, LEGACY_SCOPE_PREF, SCOPE_KIND_PREF, saveCampaignsPage, scopeKindPref,
} from './campaignsRouteQuery.mjs'; // eslint-disable-line import/extensions
import { SUBSCRIBERS_PAGE, saveSubscribersPage } from './subscriberFilters.mjs'; // eslint-disable-line import/extensions
import {
  LISTS_PAGE, SHOW_SYSTEM_PREF, saveListsPage, showSystemLists,
} from './listsPage.mjs'; // eslint-disable-line import/extensions
import { MEDIA_PAGE, saveMediaPage } from './mediaPage.mjs'; // eslint-disable-line import/extensions
import { BOUNCES_PAGE, saveBouncesPage } from './bouncesPage.mjs'; // eslint-disable-line import/extensions
import { USERS_PAGE, saveUsersPage } from './usersPage.mjs'; // eslint-disable-line import/extensions
import { ANALYTICS_PAGE, saveAnalyticsPage } from './analyticsPage.mjs'; // eslint-disable-line import/extensions
import { TEMPLATE_KIND_PREF, normalizeTemplateKind } from './templatesPage.mjs'; // eslint-disable-line import/extensions
import { STORAGE_KEY as BRAND_MATRIX_KEY, normalizeState as brandMatrixState } from './brandMatrix.mjs'; // eslint-disable-line import/extensions
import { STORAGE_KEY as CAMPAIGN_MATRIX_KEY, normalizeState as campaignMatrixState } from './campaignMatrix.mjs'; // eslint-disable-line import/extensions
import { STORAGE_KEY as BRAND_USAGE_KEY, normalizeState as brandUsageState } from './brandUsage.mjs'; // eslint-disable-line import/extensions
import { OVERVIEW_STORAGE_KEY, normalizeOverviewState } from './dashboardSubs.mjs'; // eslint-disable-line import/extensions
import { CONV_STORAGE_KEY, normalizeConvState } from './clicksConversionsChart.mjs'; // eslint-disable-line import/extensions

const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);

// localStorage prefs (utils getPref/setPref): key -> the value's normalized form (null = unset).
// The five global selections first (store/index.js reads them), then the page filters.
export const FILTER_PREFS = Object.freeze({
  'brand.global': (v) => (v === null || v === undefined ? ALL : v),
  'brand.launch': (v) => v || 'launched', // the store's unset default (store/index.js launchStored)
  [LANG_PREF]: (v) => v || 'all',
  [TAG_PREF]: (v) => v || '',
  [MODE_PREF]: (v) => normalizeMode(v || 'off'),
  [SCOPE_KIND_PREF]: (v) => v, // read with the legacy pref below (scopeKindPref)
  [LEGACY_SCOPE_PREF]: (v) => v,
  [SHOW_SYSTEM_PREF]: (v) => showSystemLists(v),
  [TEMPLATE_KIND_PREF]: (v) => normalizeTemplateKind(v),
  'analytics.shopLinksView': (v) => (v === 'rate' ? 'rate' : 'counts'),
  'analytics.shopLinksHideNone': (v) => v === 'true',
});

// Page state (sessionStorage page.<name>): name -> its save function. The page number and the
// stored context are not compared (paging is not a filter; a reset still lands on page 1).
export const PAGE_SAVERS = Object.freeze({
  [CAMPAIGNS_PAGE]: saveCampaignsPage,
  [SUBSCRIBERS_PAGE]: saveSubscribersPage,
  [LISTS_PAGE]: saveListsPage,
  [MEDIA_PAGE]: saveMediaPage,
  [BOUNCES_PAGE]: saveBouncesPage,
  [USERS_PAGE]: saveUsersPage,
  [ANALYTICS_PAGE]: saveAnalyticsPage,
});
const PAGE_IGNORED = ['page', 'ctx', 'brandKey'];

// Other sessionStorage state: key -> its normalizer.
export const SESSION_STATES = Object.freeze({
  [BRAND_MATRIX_KEY]: brandMatrixState,
  [CAMPAIGN_MATRIX_KEY]: campaignMatrixState,
  [BRAND_USAGE_KEY]: brandUsageState,
  [OVERVIEW_STORAGE_KEY]: normalizeOverviewState,
  [CONV_STORAGE_KEY]: normalizeConvState,
});

const parse = (raw) => {
  try {
    return typeof raw === 'string' ? JSON.parse(raw) : null;
  } catch {
    return null;
  }
};

const stripped = (o) => {
  if (!o || typeof o !== 'object') {
    return o;
  }
  const c = { ...o };
  PAGE_IGNORED.forEach((k) => delete c[k]);
  return c;
};

// The keys holding something other than their default -- what Reset would change. `getPref` is
// utils.getPref (null = unset), `session` window.sessionStorage (or null), `query` the route query.
// Never throws.
export function changedFilters(getPref, session, query) {
  const out = [];
  const pref = (k) => {
    try {
      return getPref(k);
    } catch {
      return null;
    }
  };
  Object.entries(FILTER_PREFS).forEach(([k, norm]) => {
    if (k === SCOPE_KIND_PREF || k === LEGACY_SCOPE_PREF) {
      return;
    }
    if (!same(norm(pref(k)), norm(null))) {
      out.push(k);
    }
  });
  if (scopeKindPref(pref(SCOPE_KIND_PREF), pref(LEGACY_SCOPE_PREF)) !== scopeKindPref(null, null)) {
    out.push(SCOPE_KIND_PREF);
  }
  const get = (k) => {
    try {
      return session ? session.getItem(k) : null;
    } catch {
      return null;
    }
  };
  Object.entries(PAGE_SAVERS).forEach(([name, save]) => {
    const v = parse(get(PAGE_STATE_PREFIX + name));
    if (v && !same(stripped(save(v)), stripped(save({})))) {
      out.push(PAGE_STATE_PREFIX + name);
    }
  });
  Object.entries(SESSION_STATES).forEach(([k, norm]) => {
    const v = parse(get(k));
    if (v && !same(norm(v), norm(null))) {
      out.push(k);
    }
  });
  // A link's scope (?list_id=, ?id=, ...) narrows the page too.
  if (query && typeof query === 'object' && Object.keys(query).length > 0) {
    out.push('route');
  }
  return out;
}

// Reset: unset every filter pref (setPref(k, undefined) drops the key from the blob) and remove
// every page-state and session-state key. The caller then reloads the route without its query, so
// every page and the store start from the defaults. Never throws.
// The pane (tab) choices Reset puts back to their defaults -- the Brands and Analytics pages open on
// Matrix again (the user, 2026-12-02). A pane is NOT a filter: being on another tab never lights the
// button (changedFilters does not read these).
export const RESET_PANES = Object.freeze(['brands.pane', 'analytics.pane']);

export function resetFilterStorage(setPref, session) {
  Object.keys(FILTER_PREFS).forEach((k) => {
    try {
      setPref(k, undefined);
    } catch {
      // Ignore.
    }
  });
  if (!session) {
    return;
  }
  try {
    const keys = [];
    for (let i = 0; i < session.length; i += 1) {
      keys.push(session.key(i));
    }
    keys.forEach((k) => {
      if (typeof k === 'string' && (k.startsWith(PAGE_STATE_PREFIX) || k in SESSION_STATES || RESET_PANES.includes(k))) {
        session.removeItem(k);
      }
    });
  } catch {
    // Ignore.
  }
}
