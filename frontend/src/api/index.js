import { NotificationProgrammatic as Notification } from 'buefy';
import axios from 'axios';
import qs from 'qs';
import store from '../store';
import { models } from '../constants';
import Utils from '../utils';
import { campaignCamel } from '../campaignKeys.mjs'; // eslint-disable-line import/extensions

const http = axios.create({
  baseURL: import.meta.env.VUE_APP_ROOT_URL || '/',
  withCredentials: false,
  responseType: 'json',

  // Override the default serializer to switch params from becoming []id=a&[]id=b ...
  // in GET and DELETE requests to id=a&id=b.
  paramsSerializer: (params) => qs.stringify(params, { arrayFormat: 'repeat' }),
});

const utils = new Utils();

// Fork (session expiry). The backend's only cookie-auth failure on API routes is this exact
// 403 body (internal/auth/auth.go Middleware). Every other 403 is a permissions error and
// must stay a toast. On match, one DOM event carries the whole hand-off (a DOM event rather
// than the Vue $events bus: that bus is the root app instance, which this module cannot
// import without a cycle):
//   - the campaign editor stashes its work synchronously and sets detail.stashed (or
//     detail.skipped when another tab already holds a newer stash for the campaign);
//   - App.vue sets detail.handled and shows a blocking dialog whose only exit calls
//     detail.proceed(), which drops the page's own beforeunload guard (so the navigation
//     cannot be cancelled into a dead page) and goes through the real login with next=.
// With no listener (nothing mounted yet), proceed() runs immediately.
const INVALID_SESSION = 'invalid session';
let redirectingToLogin = false;

function isInvalidSession(err) {
  return err.response && err.response.status === 403
    && err.response.data && err.response.data.message === INVALID_SESSION;
}

function goToLogin() {
  window.onbeforeunload = null;
  const next = encodeURIComponent(window.location.pathname);
  // Trailing slashes stripped: a ROOT_URL of '/' would otherwise yield '//admin/login',
  // which browsers resolve as protocol-relative to a host named 'admin'.
  const root = (import.meta.env.VUE_APP_ROOT_URL || '').replace(/\/+$/, '');
  window.location.href = `${root}/admin/login?next=${next}`;
}

function redirectToLogin() {
  if (redirectingToLogin) {
    return;
  }
  redirectingToLogin = true;

  const detail = {
    stashed: false, skipped: false, handled: false, proceed: goToLogin,
  };
  window.dispatchEvent(new CustomEvent('listmonk:session-expired', { detail }));
  if (!detail.handled) {
    goToLogin();
  }
}

// Intercept requests to set the 'loading' state of a model.
http.interceptors.request.use((config) => {
  if ('loading' in config) {
    store.commit('setLoading', { model: config.loading, status: true });
  }
  return config;
}, (error) => Promise.reject(error));

// Intercept responses to set them to store.
http.interceptors.response.use((resp) => {
  // Clear the loading state for a model.
  if ('loading' in resp.config) {
    store.commit('setLoading', { model: resp.config.loading, status: false });
  }

  let data = {};
  if (typeof resp.data.data === 'object') {
    if (resp.data.data.constructor === Object) {
      data = { ...resp.data.data };
    } else {
      data = [...resp.data.data];
    }

    // Transform keys to camelCase.
    switch (typeof resp.config.camelCase) {
      case 'function':
        data = utils.camelKeys(data, resp.config.camelCase);
        break;
      case 'boolean':
        if (resp.config.camelCase) {
          data = utils.camelKeys(data);
        }
        break;
      default:
        data = utils.camelKeys(data);
        break;
    }
  } else {
    data = resp.data.data;
  }

  // Store the API response for a model. Fork (global language, GLOBAL-LANG-SPEC D4, S2-1) -- a
  // request may carry `accept`, checked before the commit: a stale response (not the mounted
  // page's latest query) is never stored.
  if ('store' in resp.config && (typeof resp.config.accept !== 'function' || resp.config.accept())) {
    store.commit('setModelResponse', { model: resp.config.store, data });
  }

  return data;
}, (err) => {
  // Clear the loading state for a model.
  if ('loading' in err.config) {
    store.commit('setLoading', { model: err.config.loading, status: false });
  }

  let msg = '';
  if (err.response && err.response.data && err.response.data.message) {
    msg = err.response.data.message;
  } else {
    msg = err.toString();
  }

  if (isInvalidSession(err)) {
    redirectToLogin();
    return Promise.reject(err);
  }

  if (!err.config.disableToast) {
    // Fork: a sticky, closable notice, like every notice from $utils.toast (utils.js).
    Notification.open({
      // ESCAPE. Buefy's toast body is `<div v-html="message" />`, so anything angle-bracketed in
      // an error is parsed as an unknown HTML tag and silently dropped -- the admin UI truncating
      // its own errors. A From-mismatch error naming `Curated <hello@curatedfor.you>` rendered as
      // "Curated ", which reads like a bug in the validation rather than the message it is.
      // $utils.toast escapes everywhere else; this interceptor was the one path that did not.
      message: utils.escapeHTML(msg),
      type: 'is-danger',
      queue: false,
      indefinite: true,
      closable: true,
      position: 'is-top',
    });
  }

  return Promise.reject(err);
});

// API calls accept the following config keys.
// loading: modelName (set's the loading status in the global store: eg: store.loading.lists = true)
// store: modelName (set's the API response in the global store. eg: store.lists: { ... } )

// Health check endpoint that does not throw a toast.
export const getHealth = () => http.get(
  '/api/health',
  { disableToast: true },
);

export const reloadApp = () => http.post('/api/admin/reload');

// Dashboard
// Fork (global brand, GLOBAL-BRAND-SPEC D5) -- params.list_id (repeatable) is the global brand's
// effective list set; absent = today's Dashboard.
export const getDashboardCounts = (params) => http.get(
  '/api/dashboard/counts',
  { params, loading: models.dashboard },
);

export const getDashboardCharts = (params) => http.get(
  '/api/dashboard/charts',
  { params, loading: models.dashboard },
);

// Fork (client stats, CLIENT-STATS-SPEC D7; global brand D5) -- the Dashboard's client panel:
// {scoped, clients: [{client, views, clicks}]}; params.list_id as the counts.
export const getDashboardClients = (params) => http.get(
  '/api/dashboard/clients',
  { params, loading: models.dashboard },
);

// Fork (dashboard counts, integrations DASHBOARD-COUNTS-SPEC R4) -- the Location panel.
export const getDashboardCountries = (params) => http.get(
  '/api/dashboard/countries',
  { params, loading: models.dashboard },
);

// Fork (brand matrix, integrations BRAND-MATRIX-SPEC D7) -- the Brand Matrix pane: {rows, scoped},
// params.list_id as the counts. Returned verbatim (camelCase: false) so brandMatrix.mjs reads the
// API's keys (hard_bounces, spam_rate).
export const getDashboardBrandMatrix = (params) => http.get(
  '/api/dashboard/brand-matrix',
  { params, loading: models.dashboard, camelCase: false },
);

// Lists.
export const getLists = (params) => http.get(
  '/api/lists',
  {
    params: (!params ? { per_page: 'all' } : params),
    loading: models.lists,
    store: models.lists,
  },
);

export const queryLists = (params) => http.get(
  '/api/lists',
  {
    params: (!params ? { per_page: 'all' } : params),
    loading: models.listsFull,
  },
);

// Fork (list collapse, LIST-COLLAPSE-SPEC C10). The Pending-column probe: does any list the
// caller may see, under the given status, have a Pending subscriber? Its own function, WITHOUT
// loading: models.listsFull -- going through queryLists would flash the table spinner a second
// time on every load. Read the response as results[0].subscriberGrid.all.pending: pending_count
// is `json:"-"` and never reaches the client.
export const probeListsPending = (params) => http.get(
  '/api/lists',
  {
    params: {
      ...params, order_by: 'pending_count', order: 'desc', per_page: 1,
    },
    // Column visibility is cosmetic: a failed probe shows the column, it does not toast.
    disableToast: true,
  },
);

// Fork (brand health, integrations BRAND-HEALTH-SPEC D2/D12). The documents are returned
// verbatim (camelCase: false) -- the Lambda already writes camelCase keys, and a key rewrite
// would be the page computing something.
// Fork (brand roles, integrations BRAND-ROLES-SPEC D8). The launch filter's stage per roster brand
// ([{ brand, stage }], integrations LAUNCH-STAGE-SPEC D9) for a user without brands:get; any authenticated user. Quiet: a failure
// leaves every brand launched and must not toast.
export const getBrandsLaunch = async () => http.get(
  '/api/brands/launch',
  { camelCase: false, disableToast: true },
);

export const getBrandsHealth = async () => http.get(
  '/api/brands/health',
  { loading: models.brands, camelCase: false },
);

// Fork (hourly health, integrations HOURLY-HEALTH-SPEC D4; stage 4 F1) -- the same read, quiet: no
// loading flag and no toast, for the navbar sync indicator's hourly re-read and recompute poll (the
// getSystemHealthQuiet precedent) -- a background read must not flicker the Brands page or toast.
export const getBrandsHealthQuiet = async () => http.get(
  '/api/brands/health',
  { camelCase: false, disableToast: true },
);

// Fork (integrations SYNC-ALL-SPEC D3/D4) -- the stored conversions doc's meta only ({as_of,
// tracked_floor, matched_floor, tracked_stale}, {} when none), quiet like the read above: the navbar
// sync indicator's second stamp. campaigns:get_analytics.
export const getConversionsMetaQuiet = async () => http.get(
  '/api/campaigns/conversions',
  { camelCase: false, disableToast: true },
);

export const getBrandHealthHistory = async (brand, days) => http.get(
  `/api/brands/health/${encodeURIComponent(brand)}`,
  { params: { days }, camelCase: false },
);

// Fork (system health, integrations SES-HEALTH-SPEC D6/D7). One kind's documents, newest first,
// returned verbatim (camelCase: false) -- same reasoning as the brand-health reads.
export const getSystemHealth = async (kind, days) => http.get(
  `/api/system/health/${encodeURIComponent(kind)}`,
  { params: { days }, loading: models.systemHealth, camelCase: false },
);

// Fork (on-demand brand-health refresh, integrations BRANDHEALTH-REFRESH-SPEC D2/D3) -- asks the
// BrandHealth Lambda to recompute now. {started: true} or {started: false, busy: true}; a 400
// (not configured) or 502 (not accepted) toasts the server's message.
export const refreshSystemHealth = async () => http.post('/api/system/health/refresh', {}, {});

// Fork (campaign send series, integrations CAMPAIGN-SEND-SERIES-SPEC D9) -- the ses documents for
// the Campaigns page's tier thresholds: quiet (no toast, no loading flag) because a failed or
// forbidden read (brands:get) is fail-dark -- the columns simply stay uncolored.
export const getSystemHealthQuiet = async (kind, days) => http.get(
  `/api/system/health/${encodeURIComponent(kind)}`,
  { params: { days }, camelCase: false, disableToast: true },
);

export const getList = async (id) => http.get(
  `/api/lists/${id}`,
  { loading: models.list },
);

export const createList = (data) => http.post(
  '/api/lists',
  data,
  { loading: models.lists },
);

export const updateList = (data) => http.put(
  `/api/lists/${data.id}`,
  data,
  { loading: models.lists },
);

// Fork (journey lists, integrations JOURNEY-LISTS-SPEC D2) -- the list's Active switch.
export const putListActive = (id, active) => http.put(
  `/api/lists/${id}/active`,
  { active },
  { loading: models.lists },
);

// Fork (SKU journey live count, integrations SKU-LIVE-COUNT-SPEC D5/D6) -- the on-demand count for a
// Replenish / First purchase of SKUs trigger. Raw keys (the D1 snake_case shape skuCount.mjs reads)
// and quiet: the form shows the 400 text or "Count unavailable" in place, never a toast.
export const postListSkuCount = (data) => http.post(
  '/api/lists/sku-count',
  data,
  { camelCase: false, disableToast: true },
);

export const deleteList = (id) => http.delete(
  `/api/lists/${id}`,
  { loading: models.lists },
);

export const deleteLists = (params) => http.delete(
  '/api/lists',
  { params, loading: models.lists },
);

// Fork (brand picker, integrations BRAND-PICKER-SPEC D1/D3). The brands rows
// [{slug, from_email, site, display_name}], sorted by slug; readable by every logged-in user.
// Returned verbatim (camelCase: false) so the list form and the Brands page read the API's keys.
// Fork (global brand, GLOBAL-BRAND-SPEC D1) -- quiet: the navbar roster's label read; a failure
// leaves the roster slug-labelled and must not toast.
export const getBrands = async (quiet = false) => http.get(
  '/api/brands',
  quiet ? { camelCase: false, disableToast: true } : { camelCase: false },
);

// Fork (persona From, integrations PERSONA-FROM-SPEC D4). A brand's approved sender display
// names; both need lists:manage_all. The GET returns [{name, campaigns: [{id, name, status}]}]
// -- the campaigns that block each persona's removal -- and only greys the delete control, so a
// failed read never toasts (the PUT's 409 is the control). The PUT replaces the whole set and
// returns the brand row; its 400/409 message is toasted verbatim by the interceptor.
export const getBrandPersonas = (slug) => http.get(
  `/api/brands/${encodeURIComponent(slug)}/personas`,
  { camelCase: false, disableToast: true },
);

export const putBrandPersonas = (slug, personas) => http.put(
  `/api/brands/${encodeURIComponent(slug)}/personas`,
  { personas },
  { camelCase: false },
);

// Fork (approved brand logos, integrations LOGO-APPROVAL-SPEC D5). One logo action on a brand's
// approved / rejected lists (brands:logos): action approve | reject | remove. Returns the whole brand
// row (snake_case kept: logoApproval.mjs reads logos_approved / logos_rejected). disableToast: the
// caller shows the server's message itself and keeps its card.
export const postBrandLogo = (slug, url, action) => http.post(
  `/api/brands/${encodeURIComponent(slug)}/logos`,
  { url, action },
  { camelCase: false, disableToast: true },
);

// Fork (usage decisions, integrations USAGE-DECISIONS-SPEC D4/D5) -- the lifecycle decision record
// under Brands > Usage. The GET never toasts (a reader without the section simply sees none); the
// POST passes disableToast, so the pane toasts every refusal itself (one toast), and on a 409
// (stale text) it also reloads. snake_case kept (camelCase:
// false) -- usageDecisions.mjs reads can_decide / user_name / created_at.
export const getUsageDecisions = () => http.get(
  '/api/usage/decisions',
  { camelCase: false, disableToast: true },
);

export const postUsageDecision = (key, body) => http.post(
  `/api/usage/decisions/${encodeURIComponent(key)}`,
  body,
  { camelCase: false, disableToast: true },
);

// Brand theme (visual editor swatches). The swatch row is a convenience, so a failed fetch
// must never surface as an editor error toast.
export const getBrandTheme = (slug) => http.get(
  `/api/brands/${encodeURIComponent(slug)}/theme`,
  { disableToast: true },
);

// Subscribers.
// Fork (global language, GLOBAL-LANG-SPEC D4) -- opts.accept: () => boolean, the page's stale-
// response check (langScope.mjs::subscriberResponseCurrent), run before the store commit.
export const getSubscribers = async (params, opts = {}) => http.get(
  '/api/subscribers',
  {
    params,
    loading: models.subscribers,
    store: models.subscribers,
    accept: opts.accept,
    camelCase: (keyPath) => !keyPath.startsWith('.results.*.attribs'),
  },
);

export const getSubscriber = async (id) => http.get(
  `/api/subscribers/${id}`,
  { loading: models.subscribers },
);

export const getSubscriberActivity = async (id) => http.get(
  `/api/subscribers/${id}/activity`,
  { loading: models.subscribers },
);

export const getSubscriberBounces = async (id) => http.get(
  `/api/subscribers/${id}/bounces`,
  { loading: models.bounces },
);

export const deleteSubscriberBounces = async (id) => http.delete(
  `/api/subscribers/${id}/bounces`,
  { loading: models.bounces },
);

export const deleteBounce = async (id) => http.delete(
  `/api/bounces/${id}`,
  { loading: models.bounces },
);

export const deleteBounces = async (params) => http.delete(
  '/api/bounces',
  { params, loading: models.bounces },
);

export const blocklistBouncedSubscribers = async () => http.put(
  '/api/bounces/blocklist',
  { loading: models.bounces },
);

export const createSubscriber = (data) => http.post(
  '/api/subscribers',
  data,
  { loading: models.subscribers },
);

export const updateSubscriber = (data) => http.put(
  `/api/subscribers/${data.id}`,
  data,
  { loading: models.subscribers },
);

export const sendSubscriberOptin = (id) => http.post(
  `/api/subscribers/${id}/optin`,
  {},
  { loading: models.subscribers },
);

export const deleteSubscriber = (id) => http.delete(
  `/api/subscribers/${id}`,
  { loading: models.subscribers },
);

export const addSubscribersToLists = (data) => http.put(
  '/api/subscribers/lists',
  data,
  { loading: models.subscribers },
);

export const addSubscribersToListsByQuery = (data) => http.put(
  '/api/subscribers/query/lists',
  data,

  { loading: models.subscribers },
);

export const blocklistSubscribers = (data) => http.put(
  '/api/subscribers/blocklist',
  data,
  { loading: models.subscribers },
);

export const blocklistSubscribersByQuery = (data) => http.put(
  '/api/subscribers/query/blocklist',
  data,
  { loading: models.subscribers },
);

export const deleteSubscribers = (params) => http.delete(
  '/api/subscribers',
  { params, loading: models.subscribers },
);

export const deleteSubscribersByQuery = (data) => http.post(
  '/api/subscribers/query/delete',
  data,
  { loading: models.subscribers },
);

// Subscriber import.
export const importSubscribers = (data) => http.post('/api/import/subscribers', data);

export const getImportStatus = () => http.get('/api/import/subscribers');

export const getImportLogs = async () => http.get(
  '/api/import/subscribers/logs',
  { camelCase: false },
);

export const stopImport = () => http.delete('/api/import/subscribers');

// Fork (integrations IMPORT-SHEET-SPEC D4) -- the plain-column sheet import the Import page's form
// uses: a preview that writes nothing, then the confirm with the preview's content_hash. Responses
// keep their snake_case keys (importSheet.mjs reads them as the server sends them).
export const previewImportSheet = (data) => http.post(
  '/api/import/subscribers/sheet/preview',
  data,
  { camelCase: false },
);

export const importSheet = (data) => http.post(
  '/api/import/subscribers/sheet',
  data,
  { camelCase: false },
);

// Fork (import presets). Responses keep their snake_case keys (they are shown, not bound).
export const previewImportPreset = (key, data) => http.post(
  `/api/import/subscribers/preset/${encodeURIComponent(key)}/preview`,
  data,
  { camelCase: false },
);

export const importPreset = (key, data) => http.post(
  `/api/import/subscribers/preset/${encodeURIComponent(key)}`,
  data,
  { camelCase: false },
);

// Bounces.
export const getBounces = async (params) => http.get(
  '/api/bounces',
  { params, loading: models.bounces },
);

// Campaigns.
// Fork (integrations ATTRIBS-CASE-SPEC D2) -- every campaign read/write keeps `headers` and the keys
// under `attribs` / `archive_meta` verbatim (campaignKeys.mjs); the list read too, since the
// Campaigns page's clone copies `c.attribs` / `c.archiveMeta` into a create payload.
export const getCampaigns = async (params) => http.get('/api/campaigns', {
  params,
  loading: models.campaigns,
  store: models.campaigns,
  camelCase: campaignCamel('.results.*'),
});

// Fork (campaign mode, integrations CAMPAIGN-MODE-SPEC D5) -- the grouped list (grouped=true): the
// results are top-level rows whose `campaigns` are the member rows, so the same key rule applies one
// level down. Same loading model and store as getCampaigns (the Campaigns page's one table).
export const getCampaignGroups = async (params) => http.get('/api/campaigns', {
  params: { ...params, grouped: true },
  loading: models.campaigns,
  store: models.campaigns,
  camelCase: campaignCamel('.results.*.campaigns.*'),
});

// Fork (integrations CAMPAIGN-STATUS-FILTER-SPEC D5/D6) -- the Status header dropdown's counts,
// [{status, count}], for the list's filter params minus status (campaignStatusFilter.mjs::
// statusCountParams). No loading model and no store: the page keeps its own loading flag, so an
// open never blanks the table; quiet, because a failure falls back to the uncounted statuses.
export const getCampaignStatuses = async (params) => http.get('/api/campaigns/statuses', {
  params, camelCase: false, disableToast: true,
});

// Fork (integrations CAMPAIGN-TAG-FILTER-SPEC D3) -- the navbar Tag selector's options.
export const getCampaignTags = async () => http.get('/api/campaigns/tags', {
  camelCase: false, disableToast: true,
});

export const getCampaign = async (id) => http.get(`/api/campaigns/${id}`, {
  loading: models.campaigns,
  camelCase: campaignCamel(''),
});

// Fork (integrations listmonk/CAMPAIGN-ACTION-LOG-SPEC D7/D8) -- who started, paused, cancelled...
// the campaign, newest first (camelCased rows). Quiet: no loading model and no toast -- the campaign
// page simply shows no line when the read fails.
export const getCampaignActions = async (id) => http.get(`/api/campaigns/${id}/actions`, {
  disableToast: true,
});

// Fork (integrations LIST-AUDIENCE-SPEED-SPEC D3/D4, stage-4 R1) -- the Campaigns page's deferred
// To send: ONE list request for the pending ids (repeatable `id`, ANDed with the list's permission
// scope; no other filter, so every id the user may see comes back), with the audience count (no
// no_audience). per_page=all -- the id filter bounds the result (stage-4b S1). No loading model and
// no store (the table's data and loading state are untouched), no toast (a failed request shows
// "—", audienceFill.mjs). Integrations CAMPAIGN-GROUP-MANAGE-SPEC D5 (Stage 2 S4): the group preview
// page's one quiet read of its ids is this request with { audience: false } (no_audience -- the page
// shows no counts).
export const getCampaignAudiences = async (ids, { audience = true } = {}) => http.get('/api/campaigns', {
  params: {
    id: ids,
    no_body: true,
    per_page: 'all',
    ...(audience ? {} : { no_audience: true }),
  },
  camelCase: campaignCamel('.results.*'),
  disableToast: true,
});

// Fork (integrations EDITOR-SYNC-SPEC D1 "The read", S1) -- the campaign page's pre-save and
// on-focus read of the server's copy: the full campaign as getCampaign reads it, with no loading
// overlay and no toast. A failed read never blocks a save (the caller proceeds), so it must not
// toast either. Stage 4 R2: every save waits on this read, so it is bounded -- a read that hangs
// (a half-open connection) times out, rejects, and the save proceeds as for any failed read.
export const getCampaignSync = async (id) => http.get(`/api/campaigns/${id}`, {
  camelCase: campaignCamel(''),
  disableToast: true,
  timeout: 8000,
});

// Fork (campaign-page audience box): the same read without the page-wide loading overlay,
// for the background refetch when a running broadcast finishes.
// Fork (brand roles, integrations BRAND-ROLES-SPEC review R2) -- noToast: a refusal is expected
// (Campaign Analytics' prefill of a campaign reached only through an analytics-level list) and
// handled by the caller, so it must not open a sticky error notice.
export const getCampaignQuiet = async (id, noToast = false) => http.get(`/api/campaigns/${id}`, {
  params: { no_body: true },
  camelCase: campaignCamel(''),
  disableToast: noToast,
});

// Fork (60-day opens, integrations SIXTY-DAY-OPENS-SPEC D4) -- the switch's live preview,
// {skipped, gmail, yahoo}: the audience members the toggle would skip with it on (stored value
// ignored), Smart Sending skips excluded. Quiet: no overlay, no toast (the box keeps its count).
// Audience select (integrations AUDIENCE-SELECT-SPEC D4) -- `params` carries the form's audience /
// language overrides ({audience, lang}) while they differ from the save; {} = the stored values.
export const getCampaignSilentAudience = async (id, params) => http.get(`/api/campaigns/${id}/silent-audience`, {
  params: params || {}, camelCase: false, disableToast: true,
});

// Fork (audience select, integrations AUDIENCE-SELECT-SPEC D4) -- the Send display's figures for the
// form's audience and language ({audience, lang}, each optional): {total, no_lang, audience_key,
// audience_excluded, skipped, smart_skipped, purchased_skipped, silent_skipped, to_send}. Quiet, raw
// keys.
export const getCampaignAudiencePreview = async (id, params) => http.get(`/api/campaigns/${id}/audience-preview`, {
  params: params || {}, camelCase: false, disableToast: true,
});

// Fork (promo series, integrations PROMO-SERIES-SPEC D5) -- the Promo series group's live preview,
// {orders, skipped, stale, last_received_at}, for the form's code / step / tags (promoSeries.mjs
// previewQuery). Quiet, raw keys.
export const getCampaignPromoAudience = async (id, params) => http.get(`/api/campaigns/${id}/promo-audience`, {
  params, camelCase: false, disableToast: true,
});

// Fork (SMS Admin, integrations SMS-LINKS-ADMIN-SPEC D6/D9/D10) -- the two reads are sms:get or
// sms:manage, every write sms:manage (SMS-READ-SPEC D2). Raw keys throughout
// (the admin API's field names; the report's snake_case). The link list and the report are quiet
// (the page shows the not-configured / unavailable notice in place); the link writes are quiet too:
// the page keys its message on the HTTP status (smsAdmin.mjs linkErrorMessage). The promo marking
// writes toast the server's message.
export const getSmsLinks = async () => http.get('/api/sms/links', { camelCase: false, disableToast: true });
export const createSmsLink = async (data) => http.post('/api/sms/links', data, { camelCase: false, disableToast: true });
export const updateSmsLink = async (slug, data) => http.put(`/api/sms/links/${encodeURIComponent(slug)}`, data, {
  camelCase: false, disableToast: true,
});
export const deleteSmsLink = async (slug) => http.delete(`/api/sms/links/${encodeURIComponent(slug)}`, {
  camelCase: false, disableToast: true,
});
export const getSmsPromoCodes = async () => http.get('/api/sms/promo-codes', { camelCase: false });
export const createSmsPromoCode = async (data) => http.post('/api/sms/promo-codes', data, { camelCase: false });
export const deleteSmsPromoCode = async (id) => http.delete(`/api/sms/promo-codes/${id}`, { camelCase: false });

// Fork (official footer) -- OFFICIAL-FOOTER-SPEC D11. Raw (snake_case, NOT camelCased) reads for
// the re-save sweep: its PUT payloads are built from these rows verbatim, and camelCasing would
// rewrite nested keys (archive_meta, attribs) the full-replace PUT then stores.
// Fork (naming standard, integrations NAMING-STANDARD-SPEC D8) -- the campaign form's duplicate-name
// lookup: one quiet search, never the campaigns store (the Campaigns page owns it), raw keys.
export const findCampaignsByName = async (name) => http.get('/api/campaigns', {
  params: { query: name, no_body: true, per_page: 50 },
  camelCase: false,
  disableToast: true,
});

export const getCampaignsRaw = async () => http.get('/api/campaigns', {
  params: { per_page: 'all' },
  camelCase: false,
});

export const getCampaignRaw = async (id) => http.get(`/api/campaigns/${id}`, { camelCase: false });

export const getCampaignStats = async () => http.get('/api/campaigns/running/stats', {});

// Fork (campaign review, integrations CAMPAIGN-INSPECT-SPEC §3.2). Documents verbatim
// (camelCase: false) -- the report is the Lambda's document and the window renders it as written,
// the brand-health precedent. Polls pass `quiet` to skip the loading overlay and the error toast.
// Integrations CAMPAIGN-GROUP-ACTIONS-SPEC D2 (review S3) -- `quiet` (the Campaigns page's group
// Inspect) adds disableToast: the group's strip shows every outcome instead.
export const startCampaignReview = async (id, { quiet = false } = {}) => http.post(
  `/api/campaigns/${id}/reviews`,
  {},
  { loading: models.reviews, camelCase: false, disableToast: quiet },
);

// integrations ALT-AUTOGEN-SPEC D2: the signed alt generation through the fork (the review Lambda's
// `{mode: "alts"}`); the Lambda's JSON verbatim. Quiet: a failure is the window's "could not be
// generated" row, never a toast, and never stops the inspection.
export const generateAlts = async (id) => http.post(
  `/api/campaigns/${id}/alts`,
  {},
  { camelCase: false, disableToast: true },
);

// integrations ALT-ON-INSERT-SPEC D4: the in-editor alt generation over the page's UNSAVED visual
// campaign (POST /api/campaigns/alts, the review Lambda's `{mode: "alts", snapshot}`); the Lambda's
// JSON verbatim. Silent: a failure shows nothing (altInsert.mjs).
export const generateAltsDraft = async (snapshot) => http.post(
  '/api/campaigns/alts',
  { snapshot },
  { camelCase: false, disableToast: true },
);

// integrations LANGUAGE-CLONE-BUTTON-SPEC B2/B8: the Clone dialog's Language clone, relayed by the
// fork to the review Lambda (campaigns:lang_clone + manage access to the campaign). The Lambda's
// JSON verbatim (camelCase: false); quiet -- the dialog shows every refusal as text
// (langClone.mjs::errorText), never a toast.
export const getLangCloneCheck = async (id) => http.get(
  `/api/campaigns/${id}/lang-clone/check`,
  { camelCase: false, disableToast: true },
);

export const uploadLangCloneBlank = async (id, file, slot) => {
  const data = new FormData();
  data.append('file', file);
  if (slot) {
    data.append('slot', slot);
  }
  return http.post(`/api/campaigns/${id}/lang-clone/blanks`, data, { camelCase: false, disableToast: true });
};

export const deleteLangCloneBlank = async (id, fileId) => http.delete(
  `/api/campaigns/${id}/lang-clone/blanks/${encodeURIComponent(fileId)}`,
  { camelCase: false, disableToast: true },
);

export const startLangClone = async (id, langs) => http.post(
  `/api/campaigns/${id}/lang-clone`,
  { langs },
  { camelCase: false, disableToast: true },
);

export const getLangCloneStatus = async (id, jobId) => http.get(
  `/api/campaigns/${id}/lang-clone`,
  { params: jobId ? { job: jobId } : {}, camelCase: false, disableToast: true },
);

export const confirmLangClone = async (id, jobId, langs) => http.post(
  `/api/campaigns/${id}/lang-clone/${encodeURIComponent(jobId)}/confirm`,
  { langs },
  { camelCase: false, disableToast: true },
);

// integrations DOCS-ASK-SPEC §3.4: the Documentation page's "Ask the docs" -- one question, one
// answer (POST /api/docs/ask, the review Lambda's `{mode: "docs"}`); the Lambda's JSON verbatim.
// Quiet: a failure is the column's own line, never a toast. The per-call timeout (30 s) is above the
// fork's 28 s client (cmd/docs_ask_test.go reads this line).
// Fork (integrations listmonk/DOC-CALLOUTS-SPEC D5) -- the Documentation page's Call-outs tab. The
// page shows its own messages (a 409 stale hash reloads), so no toasts here.
export const getDocCallouts = () => http.get(
  '/api/docs/callouts',
  { camelCase: false, disableToast: true },
);

export const postDocCallout = (key, body) => http.post(
  `/api/docs/callouts/${encodeURIComponent(key)}`,
  body,
  { camelCase: false, disableToast: true },
);

export const publishDocCallouts = (items) => http.post(
  '/api/docs/callouts/publish',
  { items },
  { camelCase: false, disableToast: true },
);

export const askDocs = async (question, lang) => http.post(
  '/api/docs/ask',
  { question, lang },
  { camelCase: false, disableToast: true, timeout: 30000 },
);

export const getCampaignReview = async (id, quiet = false) => http.get(
  `/api/campaigns/${id}/reviews/latest`,
  quiet ? { camelCase: false, disableToast: true } : { loading: models.reviews, camelCase: false },
);

// Fork (campaign review): `jobId` is the job of the report the window shows -- the server validates
// the keys against that review (integrations REVIEW-TRIM-2 post-release fix, 2026-11-05).
export const postReviewDispositions = async (id, items, jobId) => http.post(
  `/api/campaigns/${id}/reviews/dispositions`,
  { items, ...(jobId ? { job_id: jobId } : {}) },
  { loading: models.reviews, camelCase: false },
);

export const getReviewStats = async () => http.get('/api/campaigns/reviews/stats', { camelCase: false });

// Fork: the create/update responses carry the campaign's headers too; camelCasing them
// (X-SES-MESSAGE-TAGS -> xSESMESSAGETAGS) made the post-save campaign differ from the form
// and armed the "Discard changes?" guard after every Save. Same exemption as getCampaign.
export const createCampaign = async (data) => http.post(
  '/api/campaigns',
  data,
  { loading: models.campaigns, camelCase: campaignCamel('') },
);

// Fork (brand analytics, integrations BRAND-ANALYTICS-SPEC D3/D4) -- the Campaign Analytics picker:
// [{id, name, status, evergreen, startedAt, createdAt}], list-scoped, behind campaigns:get_analytics.
// params: { query, per_page } to search, or { id: [...] } for the ?id= prefill (the permitted subset).
// Fork (campaign mode, CAMPAIGN-MODE-SPEC D6) -- { query, grouped: true } returns top-level rows
// ({ kind, brand, code, step, name, ids, count, sets, campaigns: [picker rows] }).
export const getAnalyticsCampaigns = async (params) => http.get(
  '/api/analytics/campaigns',
  { params },
);

// Fork (campaign matrix, integrations CAMPAIGN-MATRIX-SPEC D10) -- the Campaign Matrix pane:
// { window, gp, conversions, rows: [...] } (campaignMatrix.mjs reads it). params: { kind, list_id }.
// camelCase: false -- campaignMatrix.mjs reads the snake_case keys (hard_bounces, shop_founder, ...)
// and gp_thresholds is a stored object passed through verbatim, never to be re-cased.
export const getCampaignMatrix = async (params) => http.get(
  '/api/analytics/campaigns/matrix',
  { params, camelCase: false },
);

export const getCampaignViewCounts = async (params) => http.get(
  '/api/campaigns/analytics/views',
  { params, loading: models.campaigns },
);

export const getCampaignClickCounts = async (params) => http.get(
  '/api/campaigns/analytics/clicks',
  { params, loading: models.campaigns },
);

export const getCampaignBounceCounts = async (params) => http.get(
  '/api/campaigns/analytics/bounces',
  { params, loading: models.campaigns },
);

// Fork (campaign send series, integrations CAMPAIGN-SEND-SERIES-SPEC D5/D6) -- the sends per bucket
// and the three bounce-type series, [{campaignId, count, timestamp}] with the timestamp a naive
// Mountain wall-clock string (shown verbatim, never converted).
export const getCampaignSendCounts = async (params) => http.get(
  '/api/campaigns/analytics/sends',
  { params, loading: models.campaigns },
);

export const getCampaignHardBounceCounts = async (params) => http.get(
  '/api/campaigns/analytics/hard_bounces',
  { params, loading: models.campaigns },
);

export const getCampaignSoftBounceCounts = async (params) => http.get(
  '/api/campaigns/analytics/soft_bounces',
  { params, loading: models.campaigns },
);

export const getCampaignComplaintCounts = async (params) => http.get(
  '/api/campaigns/analytics/complaints',
  { params, loading: models.campaigns },
);

export const getCampaignLinkCounts = async (params) => http.get(
  '/api/campaigns/analytics/links',
  { params, loading: models.campaigns },
);

// Fork (shop-link attribution, integrations SHOP-LINK-ATTRIBUTION-SPEC D4) -- shop-link clicks per
// stored kind: [{kind, count}], kind "none" = no stored link, "unknown" = no subscriber.
export const getCampaignShopLinkCounts = async (params) => http.get(
  '/api/campaigns/analytics/shop_links',
  { params, loading: models.campaigns },
);

// Fork (location stats) -- views and clicks per country: [{country, views, clicks}], country "" = unknown.
export const getCampaignCountryCounts = async (params) => http.get(
  '/api/campaigns/analytics/countries',
  { params, loading: models.campaigns },
);

// Fork (client stats) -- views and clicks per email client: [{client, views, clicks}], client "" = unknown.
export const getCampaignClientCounts = async (params) => http.get(
  '/api/campaigns/analytics/clients',
  { params, loading: models.campaigns },
);

// Fork (integrations GMAIL-GAP-SPEC D5) -- per campaign the Gmail and Yahoo/AOL recipients and proxy
// openers ({ rows: [{campaign_id, gmail, gmail_proxy, yahoo, yahoo_proxy}], gap_thresholds }).
export const getCampaignGmailGap = async (params) => http.get(
  '/api/campaigns/analytics/gmail_gap',
  { params, loading: models.campaigns, camelCase: false },
);

// The Matrix's second request (GMAIL-GAP-SPEC D2): the same read with no loading flag and no
// toast (the getSystemHealthQuiet precedent) -- the rendered table must not flicker or alert while
// the gap cells fill in; a failure is the cells' own '—' state.
export const getCampaignGmailGapQuiet = async (params) => http.get(
  '/api/campaigns/analytics/gmail_gap',
  { params, camelCase: false, disableToast: true },
);

// Fork (campaign conversions, integrations CAMPAIGN-CONVERSIONS-SPEC D7) -- per campaign, the stored
// Tracked and Matched orders and sales (null = not covered), with the doc's as_of and floors.
export const getCampaignConversions = async (params) => http.get(
  '/api/campaigns/analytics/conversions',
  { params, loading: models.campaigns, camelCase: false },
);

// Fork (campaign conversions, 2026-10-29) -- the orders behind the Conversions card (its drill-down).
export const getCampaignConversionOrders = async (params) => http.get(
  '/api/campaigns/analytics/conversion_orders',
  { params, loading: models.campaigns, camelCase: false },
);

export const convertCampaignContent = async (data) => http.post(
  `/api/campaigns/${data.id}/content`,
  data,
  { loading: models.campaigns },
);

export const testCampaign = async (data) => http.post(
  `/api/campaigns/${data.id}/test`,
  data,
  { loading: models.campaigns },
);

export const updateCampaign = async (id, data) => http.put(
  `/api/campaigns/${id}`,
  data,
  { loading: models.campaigns, camelCase: campaignCamel('') },
);

// Integrations CAMPAIGN-GROUP-ACTIONS-SPEC D2 (review S3) -- `quiet` (the group Start / Pause)
// adds disableToast: the modal's result list shows every refusal instead.
export const changeCampaignStatus = async (id, status, { quiet = false } = {}) => http.put(
  `/api/campaigns/${id}/status`,
  { status },

  // Fork: the editor assigns this response to its campaign (unschedule), so headers must
  // keep their names here too -- see createCampaign.
  { loading: models.campaigns, camelCase: campaignCamel(''), disableToast: quiet },
);

// Integrations CAMPAIGN-GROUP-EDIT-SPEC D2/D11 -- the group Edit: the anchor's set (the members are
// campaign rows, camelCased as every campaign read) and its preview / write. A refused GET toasts the
// server's message (the form then opens nothing); the PUT is quiet -- the form shows every refusal.
export const getCampaignSet = async (id) => http.get(
  `/api/campaigns/${id}/set`,
  { camelCase: campaignCamel('.members.*') },
);

export const putCampaignSet = async (id, body) => http.put(
  `/api/campaigns/${id}/set`,
  body,
  { disableToast: true },
);

export const updateCampaignArchive = async (id, data) => http.put(
  `/api/campaigns/${id}/archive`,
  data,
  { loading: models.campaigns },
);

// Integrations CAMPAIGN-GROUP-MANAGE-SPEC D4 -- `quiet` (the group Delete runner) adds disableToast,
// as changeCampaignStatus's does; every other caller still toasts.
export const deleteCampaign = async (id, { quiet = false } = {}) => http.delete(
  `/api/campaigns/${id}`,
  { loading: models.campaigns, disableToast: quiet },
);

export const deleteCampaigns = (params) => http.delete(
  '/api/campaigns',
  { params, loading: models.campaigns },
);

// Media.
export const getMedia = async (params) => http.get(
  '/api/media',
  { params, loading: models.media, store: models.media },
);

// Fork (media tags) -- MEDIA-TAGS-SPEC 3.4. `tags` (optional array) rides on the FormData as
// the comma-separated `tags` field; the server normalizes strictly.
export const uploadMedia = (data, tags) => {
  if (tags && tags.length > 0 && data instanceof FormData) {
    data.set('tags', tags.join(','));
  }
  return http.post('/api/media', data, { loading: models.media });
};

// Distinct media tags with counts, [{tag, count}] -- the tag autocomplete source (D8).
// No store/loading: it must not clobber the media model the grid renders from.
export const getMediaTags = async () => http.get('/api/media/tags');

// Replace one media item's tag set; returns the row (url/thumb_url filled).
export const updateMediaTags = async (id, tags) => http.put(
  `/api/media/${id}/tags`,
  { tags },
);

export const deleteMedia = (id) => http.delete(
  `/api/media/${id}`,
  { loading: models.media },
);

// Templates.
export const createTemplate = async (data) => http.post(
  '/api/templates',
  data,
  { loading: models.templates },
);

export const getTemplates = async () => http.get(
  '/api/templates',
  { loading: models.templates, store: models.templates },
);

// Fork (official footer) -- raw template reads for the sweep (see getCampaignsRaw).
export const getTemplatesRaw = async () => http.get('/api/templates', { camelCase: false });

export const getTemplateRaw = async (id) => http.get(`/api/templates/${id}`, { camelCase: false });

export const getTemplate = async (id) => http.get(
  `/api/templates/${id}`,
  { loading: models.templates },
);

export const updateTemplate = async (data) => http.put(
  `/api/templates/${data.id}`,
  data,
  { loading: models.templates },
);

export const makeTemplateDefault = async (id) => http.put(
  `/api/templates/${id}/default`,
  {},
  { loading: models.templates },
);

export const deleteTemplate = async (id) => http.delete(
  `/api/templates/${id}`,
  { loading: models.templates },
);

// Settings.
export const getServerConfig = async () => http.get(
  '/api/config',
  { loading: models.serverConfig, store: models.serverConfig, camelCase: false },
);

// Fork (session expiry): the focus-time session check. No store/loading keys (it must not
// touch Vuex state) and no toast — a dead session is handled by the interceptor's redirect,
// and any other failure (offline, VPN reconnect) is nothing to page the admin about.
export const pingSession = async () => http.get('/api/config', { disableToast: true });

export const getSettings = async () => http.get(
  '/api/settings',
  { loading: models.settings, store: models.settings, camelCase: false },
);

export const updateSettings = async (data) => http.put(
  '/api/settings',
  data,
  { loading: models.settings },
);

export const updateSettingsByKey = async (key, data) => http.put(
  `/api/settings/${key}`,
  data,
  { loading: models.settings },
);

export const testSMTP = async (data) => http.post(
  '/api/settings/smtp/test',
  data,
  { loading: models.settings, disableToast: true },
);

export const getLogs = async () => http.get(
  '/api/logs',
  { loading: models.logs, camelCase: false },
);

export const getLang = async (lang) => http.get(
  `/api/lang/${lang}`,
  { loading: models.lang, camelCase: false },
);

export const logout = async () => http.post('/api/logout');

export const deleteGCCampaignAnalytics = async (typ, beforeDate) => http.delete(
  `/api/maintenance/analytics/${typ}`,
  { loading: models.maintenance, params: { before_date: beforeDate } },
);

export const deleteGCSubscribers = async (typ) => http.delete(
  `/api/maintenance/subscribers/${typ}`,
  { loading: models.maintenance },
);

export const deleteGCSubscriptions = async (beforeDate) => http.delete(
  '/api/maintenance/subscriptions/unconfirmed',
  { loading: models.maintenance, params: { before_date: beforeDate } },
);

// Users.
export const getUsers = () => http.get(
  '/api/users',
  {
    loading: models.users,
    store: models.users,
  },
);

export const queryUsers = () => http.get(
  '/api/users',
  {
    loading: models.users,
    store: models.users,
  },
);

export const getUser = async (id) => http.get(
  `/api/users/${id}`,
  { loading: models.users },
);

export const createUser = (data) => http.post(
  '/api/users',
  data,
  { loading: models.users },
);

export const updateUser = (data) => http.put(
  `/api/users/${data.id}`,
  data,
  { loading: models.users },
);

export const deleteUser = (id) => http.delete(
  `/api/users/${id}`,
  { loading: models.users },
);

export const getUserProfile = () => http.get(
  '/api/profile',
  { loading: models.users, store: models.profile },
);

export const updateUserProfile = (data) => http.put(
  '/api/profile',
  data,
  { loading: models.users, store: models.profile },
);

export const getUserRoles = async () => http.get(
  '/api/roles/users',
  { loading: models.userRoles, store: models.userRoles },
);

export const getListRoles = async () => http.get(
  '/api/roles/lists',
  { loading: models.listRoles, store: models.listRoles },
);

export const createUserRole = (data) => http.post(
  '/api/roles/users',
  data,
  { loading: models.userRoles },
);

export const createListRole = (data) => http.post(
  '/api/roles/lists',
  data,
  { loading: models.listRoles },
);

export const updateUserRole = (data) => http.put(
  `/api/roles/users/${data.id}`,
  data,
  { loading: models.userRoles },
);

export const updateListRole = (data) => http.put(
  `/api/roles/lists/${data.id}`,
  data,
  { loading: models.userRoles },
);

export const deleteRole = (id) => http.delete(
  `/api/roles/${id}`,
  { loading: models.userRoles },
);

// TOTP 2FA APIs
export const getTOTPQR = (id) => http.get(
  `/api/users/${id}/twofa/totp`,
  { camelCase: true },
);

export const enableTOTP = (id, data) => http.put(
  `/api/users/${id}/twofa`,
  data,
);

export const disableTOTP = (id, data) => http.delete(
  `/api/users/${id}/twofa`,
  { data },
);

// Fork (two-factor, integrations PASSKEY-2FA-SPEC D6/D8). WebAuthn options travel as the server
// marshals them (camelCase: false), straight into static/public/static/webauthn.js.
export const getProfileTwofa = () => http.get('/api/profile/twofa');

export const stepUp = (data) => http.post('/api/profile/twofa/stepup', data);

export const stepUpPasskeyBegin = () => http.post(
  '/api/profile/twofa/stepup/passkey/begin',
  {},
  { camelCase: false },
);

export const stepUpPasskeyFinish = (credential) => http.post(
  '/api/profile/twofa/stepup/passkey/finish',
  { credential },
);

export const addPasskeyBegin = () => http.post('/api/profile/passkeys/begin', {}, { camelCase: false });

export const addPasskeyFinish = (name, credential) => http.post(
  '/api/profile/passkeys/finish',
  { name, credential },
);

export const deletePasskey = (id) => http.delete(`/api/profile/passkeys/${id}`);

export const resetUserTwofa = (id) => http.delete(`/api/users/${id}/factors`, { loading: models.users });
