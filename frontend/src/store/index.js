import Vue from 'vue';
import Vuex from 'vuex';
import { models } from '../constants';
import Utils from '../utils';
import {
  ALL, analyticsOnlyBrands, applyLaunch, disabledBrands, groupWaits, groupsAvailable, launchApplies, launchDocsFrom,
  normalizeLaunch, offeredGroups, resolveOnPage, rosterFrom, rosterLists, scopeListIds, selectionLoaded,
} from '../brandScope.mjs'; // eslint-disable-line import/extensions
import { analyticsListEntries } from '../accessPolicy.mjs'; // eslint-disable-line import/extensions
import {
  LANG_PREF, effectiveLang, normalizeLang, subscribersLang,
} from '../langScope.mjs'; // eslint-disable-line import/extensions
import { MODE_PREF, normalizeMode } from '../campaignGroups.mjs'; // eslint-disable-line import/extensions
import {
  TAG_PERMS, TAG_PREF, effectiveTag, normalizeTag,
} from '../tagScope.mjs'; // eslint-disable-line import/extensions

Vue.use(Vuex);

// Fork (global brand, integrations GLOBAL-BRAND-SPEC S7/D1-D3). The selection lives in the pref
// `brand.global` and here, never in the URL. The pref's ONE writer is the selectBrand mutation
// (I9), which only the BrandSelector calls.
const prefs = new Utils();

// Whether the user holds brands:get (the health documents are fetched only then). A call, not a
// getter: $can is no reactive state (set on the prototype before the app mounts, main.js), so a
// cached getter could keep a value read before it was set. Fork (brand groups, integrations
// BRAND-GROUPS-SPEC D2) -- shared by the launch value and the group rules.
function canBrands() {
  return typeof Vue.prototype.$can === 'function' && Vue.prototype.$can('brands:get');
}

// Fork (integrations CAMPAIGN-TAG-FILTER-SPEC D3/D4) -- whether the user holds a campaign read
// permission (the canBrands rule: a call, not reactive state).
function canTags() {
  return typeof Vue.prototype.$can === 'function' && Vue.prototype.$can(...TAG_PERMS);
}

export default new Vuex.Store({
  state: {
    // Data from API responses for different models, eg: lists, campaigns.
    // The API responses are stored in this map as-is. This is invoked by
    // API requests in `http`. This initialises lists: {}, campaigns: {}
    // etc. on state.
    ...Object.keys(models).reduce((obj, cur) => ({ ...obj, [cur]: [] }), {}),

    // Map of loading status (true, false) indicators for different model keys
    // like lists, campaigns etc. loading: {lists: true, campaigns: true ...}.
    // The Axios API global request interceptor marks a model as loading=true
    // and the response interceptor marks it as false. The model keys are being
    // pre-initialised here to fix "reactivity" issues on first loads.
    loading: Object.keys(models).reduce((obj, cur) => ({ ...obj, [cur]: false }), {}),

    // Fork (global brand, D3) -- set by the first minimal lists response App.vue requests. Until
    // then the selection is pending and no Phase 1 page issues its first scoped fetch.
    listsLoaded: false,
    // Fork (global brand, D1) -- the GET /api/brands rows, for the roster's labels and order only.
    brandRows: [],
    // Fork (global brand, S7) -- the user's stored choice; brandScope (below) resolves it.
    brandStored: prefs.getPref('brand.global') || ALL,
    // Fork (launch filter, integrations LAUNCH-FILTER-SPEC D1) -- the navbar launch filter's stored
    // value; the launch getter resolves an unknown one to 'all'. Unset (a fresh browser, or after Reset
    // filters) is Launched (the user, 2026-12-02; was All) -- resetFilters.mjs states the same default.
    launchStored: prefs.getPref('brand.launch') || 'launched',
    // Fork (naming standard, NAMING-STANDARD-SPEC D2) -- the language toggle's stored value
    // (pref `brand.lang`); the langSelection getter resolves an unknown one to 'all'.
    langStored: prefs.getPref(LANG_PREF) || 'all',
    // Fork (integrations CAMPAIGN-TAG-FILTER-SPEC D3/D4) -- the Tag selector's stored value (pref
    // `brand.tag`, '' = All tags) and the GET /api/campaigns/tags options.
    tagStored: prefs.getPref(TAG_PREF) || '',
    tagOptions: [],
    // Fork (campaign mode, integrations CAMPAIGN-MODE-SPEC D1) -- the Campaign mode toggle's stored
    // value (pref `campaigns.mode`); the campaignMode getter resolves an unknown one to 'off'.
    campaignModeStored: prefs.getPref(MODE_PREF) || 'off',
    // Fork (global language, GLOBAL-LANG-SPEC D2) -- the current pane of a paned view the navbar
    // cannot see ('brands:usage', 'analytics:campaign'); '' when none is mounted.
    viewPane: '',
    // Fork (launch filter, D3) -- the GET /api/brands/health documents. Empty (never fetched, or a
    // failed read) means every brand is launched.
    brandHealth: [],
    // Set by the first health response or its failure. A loading gate ONLY while the launch filter
    // narrows (Launched/Waitlist/Pre-send): before the documents, every brand reads as launched, so a
    // stored brand outside that set would resolve to All brands and a page would fetch unscoped,
    // then again scoped -- and the slower unscoped response could land last (2026-10-28, BNKD under
    // Unlaunched showed every brand's campaigns). Under All only a stored group selection waits on
    // it (BRAND-GROUPS-SPEC D3; App.vue dispatches the read under canBrands()).
    brandHealthLoaded: false,
    // Fork (brand roles, integrations BRAND-ROLES-SPEC D8) -- GET /api/brands/launch's rows
    // ([{ brand, stage }], LAUNCH-STAGE-SPEC D9) for a user WITHOUT brands:get (the launch filter's state; its first
    // response or failure also releases brandHealthLoaded).
    brandLaunch: [],
    // Fork (brand roles, D4) -- the current route name (main.js afterEach), for the selector's
    // per-page rule: an analytics-only brand is disabled off the analytics pages.
    routeName: '',
  },

  mutations: {
    // Set data from API responses. `model` is 'lists', 'campaigns' etc.
    setModelResponse(state, { model, data }) {
      state[model] = data;
    },

    // Set the loading status for a model globally. When a request starts,
    // status is set to true which is used by the UI to show loaders and block
    // forms. When a response is received, the status is set to false. This is
    // invoked by API requests in `http`.
    setLoading(state, { model, status }) {
      state.loading[model] = status;
    },

    // Fork (global brand, D3).
    setListsLoaded(state) {
      state.listsLoaded = true;
    },

    setBrandRows(state, rows) {
      state.brandRows = Array.isArray(rows) ? rows : [];
    },

    // Fork (global brand, D4, I9) -- the selector's change: the store and the pref, no reload.
    // The pref's one writer.
    selectBrand(state, selection) {
      state.brandStored = selection;
      prefs.setPref('brand.global', selection);
    },

    // Fork (launch filter, LAUNCH-FILTER-SPEC D1, I7) -- the launch filter's change: the store and
    // the pref, no reload. The `brand.launch` pref's one writer; only LaunchFilter.vue calls it.
    selectLaunch(state, launch) {
      const v = normalizeLaunch(launch);
      state.launchStored = v;
      prefs.setPref('brand.launch', v);
    },

    // Fork (naming standard, NAMING-STANDARD-SPEC D2) -- the language toggle's change: the store and
    // the pref, no reload. The `brand.lang` pref's one writer. Two callers: LanguageToggle.vue and
    // the router guard in main.js (SUBSCRIBERS-FILTERS-SPEC D3.3 -- a Subscribers route arriving
    // with another toggle language sets the selection).
    selectLang(state, lang) {
      const v = normalizeLang(lang);
      state.langStored = v;
      prefs.setPref(LANG_PREF, v);
    },

    // Fork (integrations CAMPAIGN-TAG-FILTER-SPEC D4) -- the Tag selector's change: the store and
    // the pref, no reload. The `brand.tag` pref's one writer; only TagSelector.vue calls it.
    selectTag(state, tag) {
      const v = normalizeTag(tag);
      state.tagStored = v;
      prefs.setPref(TAG_PREF, v);
    },

    setTagOptions(state, tags) {
      state.tagOptions = Array.isArray(tags) ? tags : [];
    },

    // Fork (campaign mode, CAMPAIGN-MODE-SPEC D1, I14) -- the toggle's change: the store and the
    // pref, no reload. The `campaigns.mode` pref's one writer; only CampaignModeToggle.vue calls it.
    // A presentation choice, never a permission input.
    selectCampaignMode(state, mode) {
      const v = normalizeMode(mode);
      state.campaignModeStored = v;
      prefs.setPref(MODE_PREF, v);
    },

    // Fork (global language, GLOBAL-LANG-SPEC D2, S2-5) -- a paned view commits its pane here
    // (value '<view>:<pane>', langScope.mjs::viewPaneValue) and clears it on beforeDestroy; the
    // language toggle reads it to pick the pane's applicability.
    setViewPane(state, value) {
      state.viewPane = typeof value === 'string' ? value : '';
    },

    // Fork (launch filter, D3).
    setBrandHealth(state, rows) {
      state.brandHealth = Array.isArray(rows) ? rows : [];
      state.brandHealthLoaded = true;
    },

    // A failed read keeps any documents already held and releases the gate.
    setBrandHealthLoaded(state) {
      state.brandHealthLoaded = true;
    },

    // Fork (brand roles, D8).
    setBrandLaunch(state, rows) {
      state.brandLaunch = Array.isArray(rows) ? rows : [];
      state.brandHealthLoaded = true;
    },

    // Fork (brand roles, D4).
    setRouteName(state, name) {
      state.routeName = typeof name === 'string' ? name : '';
    },
  },

  actions: {
    // Fork (integrations CAMPAIGN-TAG-FILTER-SPEC D4) -- the tag options (app load and each open of
    // the dropdown); no request for a user without a campaign read permission. A failed read keeps
    // the options already held.
    loadTagOptions({ commit }) {
      if (!canTags()) {
        return Promise.resolve();
      }
      return Vue.prototype.$api.getCampaignTags().then((tags) => {
        commit('setTagOptions', tags);
      }).catch(() => {});
    },

    // Fork (launch filter, LAUNCH-FILTER-SPEC D3) -- the one fetch path of the health documents
    // (App.vue on mount under brands:get, the Brands page on mount and refresh). A failed read
    // commits nothing. $api is set on the prototype before the app mounts (main.js); importing
    // the api module here would be a cycle (it imports this store).
    loadBrandHealth({ commit }) {
      return Vue.prototype.$api.getBrandsHealth().then((rows) => {
        commit('setBrandHealth', rows);
        return rows;
      }).catch(() => commit('setBrandHealthLoaded'));
    },

    // Fork (hourly health, HOURLY-HEALTH-SPEC D4; stage 4 F1) -- the quiet twin for background
    // re-reads (the navbar sync indicator): commits on success, swallows a failure (the stored rows
    // stay as they were) and resolves to the rows or null.
    loadBrandHealthQuiet({ commit }) {
      return Vue.prototype.$api.getBrandsHealthQuiet().then((rows) => {
        commit('setBrandHealth', rows);
        return rows;
      }).catch(() => null);
    },

    // Fork (brand roles, integrations BRAND-ROLES-SPEC D8) -- the launch state for a user without
    // brands:get (App.vue dispatches it exactly when it does not dispatch loadBrandHealth). A failed
    // read releases the gate with no rows (every brand launched).
    loadBrandLaunch({ commit }) {
      return Vue.prototype.$api.getBrandsLaunch().then((rows) => {
        commit('setBrandLaunch', rows);
        return rows;
      }).catch(() => commit('setBrandLaunch', []));
    },
  },

  getters: {
    [models.lists]: (state) => state[models.lists],
    [models.subscribers]: (state) => state[models.subscribers],
    [models.campaigns]: (state) => state[models.campaigns],
    [models.media]: (state) => state[models.media],
    [models.templates]: (state) => state[models.templates],
    [models.users]: (state) => state[models.users],
    [models.profile]: (state) => state[models.profile],
    [models.userRoles]: (state) => state[models.userRoles],
    [models.listRoles]: (state) => state[models.listRoles],
    [models.settings]: (state) => state[models.settings],
    [models.serverConfig]: (state) => state[models.serverConfig],
    [models.logs]: (state) => state[models.logs],

    // Fork (global brand, D1/D2). The roster of the permitted active lists and the resolved
    // selection ({ pending } until listsLoaded). Recomputed when the lists store changes, so a
    // stored brand whose lists all left the store falls back to All brands.
    // Fork (brand roles, integrations BRAND-ROLES-SPEC D4) -- the profile's analytics-level entries
    // ({ id, brand }), a separate getter: they reach the roster and the scope's ids, never the lists
    // store (every writing picker reads only the store). analyticsOnlyBrands are the brands reached
    // only through them; disabledBrands the ones disabled on the current page.
    analyticsLists: (state) => analyticsListEntries(state[models.profile]),
    analyticsOnlyBrands: (state, getters) => analyticsOnlyBrands(state[models.lists], getters.analyticsLists),
    disabledBrands: (state, getters) => disabledBrands(getters.analyticsOnlyBrands, state.routeName),
    brandRoster: (state, getters) => rosterFrom(rosterLists(state[models.lists], getters.analyticsLists), state.brandRows),
    // Fork (launch filter, LAUNCH-FILTER-SPEC D1/D5/D6) -- the resolved launch value, the health
    // documents and the roster the selector offers (the full roster narrowed by the filter).
    // brandScope resolves against the offered roster; hidden/locked stay the full roster's.
    // The launch value is 'all' wherever the control is not on screen (D4: the selector hidden or
    // locked, or no brands:get -- no documents, every brand launched), so a stored value can never
    // narrow anything invisibly. $can is set on the prototype before the app mounts (main.js).
    // Fork (brand roles, BRAND-ROLES-SPEC D8) -- no brands:get condition: a user without it reads the
    // launch state from GET /api/brands/launch (launchDocs), so the filter applies wherever it shows.
    launch: (state, getters) => (launchApplies(getters.brandRoster)
      ? normalizeLaunch(state.launchStored) : 'all'),
    brandHealth: (state) => state.brandHealth,
    // The documents the launch state is read from: the health documents under brands:get, else the
    // launch endpoint's bits as documents (launchDocsFrom).
    launchDocs: (state) => (canBrands() ? state.brandHealth : launchDocsFrom(state.brandLaunch)),
    offeredRoster: (state, getters) => applyLaunch(getters.brandRoster, getters.launch, getters.launchDocs),
    // Fork (brand groups, BRAND-GROUPS-SPEC D1/D2) -- the offered groups ([{ group, slugs }]; [] when
    // unavailable). The selector renders them; brandScope resolves a stored group against them.
    brandGroups: (state, getters) => offeredGroups(
      getters.brandRoster,
      getters.offeredRoster,
      state.brandHealth,
      groupsAvailable(canBrands(), getters.brandRoster, state.brandHealthLoaded),
    ),
    // Pending also while a narrowing launch filter waits for the health documents (brandHealthLoaded),
    // and while a stored group does (BRAND-GROUPS-SPEC D3, groupWaits).
    // Fork (brand roles, BRAND-ROLES-SPEC D4) -- resolveOnPage: a stored analytics-only brand resolves
    // to All on a non-analytics page (the pref is not rewritten).
    brandScope: (state, getters) => resolveOnPage(
      state.brandStored,
      getters.brandRoster,
      selectionLoaded(
        state.listsLoaded,
        getters.launch,
        state.brandHealthLoaded,
        groupWaits(state.brandStored, canBrands(), getters.brandRoster),
      ),
      getters.offeredRoster,
      getters.brandGroups,
      getters.disabledBrands,
    ),

    // The resolved selection (All brands while pending) and its effective list set (D3): null =
    // send no parameter. Fork (brand roles, D4) -- over the roster rows, so an analytics brand
    // selected on an analytics page sends its own list ids (the server intersects them with the
    // analytics scope); a list picker still filters the lists store only (filterByIds).
    brandSelection: (state, getters) => (getters.brandScope.pending ? ALL : getters.brandScope.selection),
    scopeListIds: (state, getters) => scopeListIds(rosterLists(state[models.lists], getters.analyticsLists), getters.brandSelection),
    // A primitive the pages watch: it changes only when the resolved selection does (a lists
    // refresh that leaves the selection as it was does not re-fire a page's fetch).
    brandKey: (state, getters) => (getters.brandScope.pending ? 'pending' : JSON.stringify(getters.brandSelection)),
    // Fork (naming standard, NAMING-STANDARD-SPEC D2) -- one of naming.mjs::LANG_VALUES (the raw
    // toggle value; read only by the toggle itself, SUBSCRIBERS-FILTERS-SPEC I3).
    langSelection: (state) => normalizeLang(state.langStored),
    // Fork (global language, GLOBAL-LANG-SPEC D1) -- the selection the views apply: All while
    // app.lang_enable is off (the toggle is hidden; there are no languages to filter), and All for
    // a subscriber-only language (SUBSCRIBERS-FILTERS D2; the fold lives in effectiveLang).
    langEffective: (state) => effectiveLang(state.langStored, state[models.serverConfig]),
    // Fork (SUBSCRIBERS-FILTERS D2) -- the raw selection the Subscribers page and the router guard
    // apply: the normalised value while the toggle is visible, else All.
    langSubscribers: (state) => subscribersLang(state.langStored, state[models.serverConfig]),
    viewPane: (state) => state.viewPane,
    // Fork (integrations CAMPAIGN-TAG-FILTER-SPEC D4) -- the tag the views apply ('' = All; All for
    // a user without a campaign read permission). Never a permission input.
    tagSelection: (state) => effectiveTag(state.tagStored, canTags()),
    // Fork (campaign mode, CAMPAIGN-MODE-SPEC D1) -- 'off' | 'groups'.
    campaignMode: (state) => normalizeMode(state.campaignModeStored),
  },

  modules: {
  },
});
