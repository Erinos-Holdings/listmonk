// Fork (global campaign Tags filter, integrations listmonk/CAMPAIGN-TAG-FILTER-SPEC D3-D7). The
// navbar Tag selector `All tags | <tag>` beside the brand selector and language toggle: a
// PRESENTATION filter, never a permission input -- the server only ever narrows with it. Its value
// is the store's tagStored ('' = All tags), persisted in the pref `brand.tag` (the `brand.lang`
// pattern) by the store's selectTag mutation, whose one caller is TagSelector.vue.
// TAG_APPLICABILITY below is the ONE home of how far the selection applies on each route: `all`
// (blue), `partial` (orange) or `none` (grey), each with a short description i18n key. Exhaustive
// over router/index.js's named routes (tagScope.test.mjs reads the router file). The request
// parameters of every filtered read are built here.
import { paneOf } from './langScope.mjs'; // eslint-disable-line import/extensions

export const TAG_PREF = 'brand.tag';

// D3/D4: holding any one of these is what makes the selector exist for a user.
export const TAG_PERMS = Object.freeze(['campaigns:get', 'campaigns:get_all', 'campaigns:get_analytics']);

export function normalizeTag(v) {
  return typeof v === 'string' ? v : '';
}

// D4: the selection the views apply -- All for a user who holds none of TAG_PERMS (no selector).
export function effectiveTag(selection, canTags) {
  return canTags === true ? normalizeTag(selection) : '';
}

// D4: the dropdown's tags -- the offered ones, plus the selection when it is no longer offered (a
// selection never changes under the user).
export function tagValues(options, selection) {
  const out = Array.isArray(options) ? options.filter((t) => typeof t === 'string' && t !== '') : [];
  const sel = normalizeTag(selection);
  if (sel && !out.includes(sel)) {
    out.push(sel);
    out.sort();
  }
  return out;
}

// D4: hidden without permission, and when there are no tags and the selection is All.
export function tagSelectorVisible(canTags, options, selection) {
  return canTags === true && tagValues(options, selection).length > 0;
}

// D5: "tagged" means the row's tags contain the selected tag, exactly; All keeps every row.
export function tagMatches(rowTags, selection) {
  const sel = normalizeTag(selection);
  return sel === '' || (Array.isArray(rowTags) && rowTags.includes(sel));
}

// The GET /api/dashboard/* params (counts, charts, clients, countries, brand-matrix): the brand
// scope's list ids, the language parameter ('' = none) and the tag -- each absent under All.
export function dashboardParams(scopeListIds, lang, tag) {
  const p = scopeListIds ? { list_id: scopeListIds } : {};
  if (lang) p.lang = lang;
  if (tag) p.tag = tag;
  return p;
}

// The Campaign Analytics picker's search params (GET /api/analytics/campaigns). The ?id= prefill
// builds its own and carries no tag.
export function pickerParams({
  query = '', scopeListIds = null, tag = '', grouped = false,
} = {}) {
  const p = { query };
  if (scopeListIds) p.list_id = scopeListIds;
  if (tag) p.tag = tag;
  if (grouped) p.grouped = true;
  return p;
}

const entry = (state, desc) => Object.freeze({ state, desc });
const NONE = entry('none', 'tags.app.none');
const RECORD = entry('none', 'tags.app.oneCampaign');

// D5. Route name -> { state, desc } | { panes: { <pane>: {state, desc} }, view, defaultPane }; the
// paned views commit '<view>:<pane>' (langScope.mjs::viewPaneValue).
export const TAG_APPLICABILITY = Object.freeze({
  '404_page': NONE,
  doc: NONE, // the documentation library framed in the app (user 2026-11-30)
  dashboard: entry('partial', 'tags.app.dashboard'),
  lists: NONE,
  list: NONE,
  forms: NONE,
  brands: Object.freeze({
    view: 'brands',
    defaultPane: 'matrix',
    panes: Object.freeze({
      matrix: entry('partial', 'tags.app.brandsMatrix'),
      usage: NONE,
      health: NONE,
    }),
  }),
  journeyPreview: NONE,
  brand: NONE,
  subscribers: NONE,
  subscribers_list: NONE,
  subscriber: NONE,
  import: NONE,
  bounces: NONE,
  campaigns: entry('all', 'tags.app.campaigns'),
  media: NONE,
  templates: NONE,
  campaignAnalytics: Object.freeze({
    view: 'analytics',
    defaultPane: 'matrix',
    panes: Object.freeze({
      matrix: entry('all', 'tags.app.campaigns'),
      campaign: entry('partial', 'tags.app.picker'),
    }),
  }),
  campaignReview: RECORD,
  // Integrations CAMPAIGN-GROUP-MANAGE-SPEC D5 -- the group preview shows exactly its ids.
  campaignGroupPreview: NONE,
  campaign: RECORD,
  userProfile: NONE,
  settings: NONE,
  logs: NONE,
  users: NONE,
  userRoles: NONE,
  listRoles: NONE,
  maintenance: NONE,
  smsAdmin: NONE,
});

// { state, desc } for a route. An unknown route is none.
export function tagApplicability(routeName, { pane } = {}) {
  const def = Object.prototype.hasOwnProperty.call(TAG_APPLICABILITY, routeName) ? TAG_APPLICABILITY[routeName] : NONE;
  const e = def.panes ? def.panes[paneOf(def, pane)] : def;
  return { state: e.state, desc: e.desc };
}

// D4: the visible text note -- off All only, else null; { key, tag } for the component to translate.
export function tagNote(selection, applicability) {
  const tag = normalizeTag(selection);
  if (!applicability || !tag) {
    return null;
  }
  return { key: applicability.desc, tag };
}
