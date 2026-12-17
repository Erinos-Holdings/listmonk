import Vue from 'vue';
import VueRouter from 'vue-router';
import { DOCS_STATE, entrySlug } from '../docState.mjs'; // eslint-disable-line import/extensions
import { loadPageState, sessionStore } from '../pageState.mjs'; // eslint-disable-line import/extensions

Vue.use(VueRouter);

// The meta.group param is used in App.vue to expand menu group by name.
const routes = [
  {
    path: '/404',
    name: '404_page',
    meta: { title: '404' },
    component: () => import('../views/404.vue'),
  },
  {
    path: '/',
    name: 'dashboard',
    meta: { title: '' },
    component: () => import('../views/Dashboard.vue'),
  },
  {
    path: '/lists',
    name: 'lists',
    meta: { title: 'globals.terms.lists', group: 'lists' },
    component: () => import('../views/Lists.vue'),
  },
  {
    path: '/lists/forms',
    name: 'forms',
    meta: { title: 'forms.title', group: 'lists' },
    component: () => import('../views/Forms.vue'),
  },
  {
    path: '/lists/:id',
    name: 'list',
    meta: { title: 'globals.terms.lists', group: 'lists' },
    component: () => import('../views/Lists.vue'),
  },
  // Fork (brand health, BRAND-HEALTH-SPEC D12). One view; :brand opens the detail.
  {
    path: '/brands',
    name: 'brands',
    meta: { title: 'brands.title' },
    component: () => import('../views/Brands.vue'),
  },
  // Fork (journey preview, integrations JOURNEY-PREVIEW-SPEC D3) -- before /brands/:brand, which
  // would otherwise take "journeys" as a brand slug.
  {
    path: '/brands/journeys',
    name: 'journeyPreview',
    meta: { title: 'journeyPreview.title' },
    component: () => import('../views/JourneyPreview.vue'),
  },
  {
    path: '/brands/:brand',
    name: 'brand',
    meta: { title: 'brands.title' },
    component: () => import('../views/Brands.vue'),
  },
  // Fork (SMS Admin, integrations SMS-LINKS-ADMIN-SPEC D1) -- short links and SMS promo codes;
  // sms:get or sms:manage opens the page and its two reads; every write is sms:manage (integrations
  // SMS-READ-SPEC D2/D3).
  {
    path: '/sms',
    name: 'smsAdmin',
    meta: { title: 'sms.title' },
    component: () => import('../views/SmsAdmin.vue'),
  },
  // Fork (the documentation library in the app; user 2026-11-30) -- a roster page (docsLibrary.mjs)
  // framed inside the app. Not /docs/:slug: /admin/docs/:page is the server's bare-page route, so a
  // reload there would leave the app. The navigation's one Documentation item opens /documentation,
  // which returns to the last Documentation location of this browser session when it is still valid,
  // else the first guide (integrations DOCS-PAGE-STATE-SPEC D3, docState.mjs::entrySlug); the page's
  // own contents column lists the rest (user 2026-12-04). The redirect is unnamed: it is never a
  // page, so the per-route tables skip it.
  {
    path: '/documentation',
    redirect: () => ({ name: 'doc', params: { slug: entrySlug(loadPageState(sessionStore(window), DOCS_STATE)) } }),
  },
  {
    path: '/documentation/:slug',
    name: 'doc',
    meta: { title: 'docs.title' },
    component: () => import('../views/DocPage.vue'),
  },
  {
    path: '/subscribers',
    name: 'subscribers',
    meta: { title: 'globals.terms.subscribers', group: 'subscribers' },
    component: () => import('../views/Subscribers.vue'),
  },
  {
    path: '/subscribers/import',
    name: 'import',
    meta: { title: 'import.title', group: 'subscribers' },
    component: () => import('../views/Import.vue'),
  },
  {
    path: '/subscribers/bounces',
    name: 'bounces',
    meta: { title: 'globals.terms.bounces', group: 'subscribers' },
    component: () => import('../views/Bounces.vue'),
  },
  {
    path: '/subscribers/lists/:listID',
    name: 'subscribers_list',
    meta: { title: 'globals.terms.subscribers', group: 'subscribers' },
    component: () => import('../views/Subscribers.vue'),
  },
  {
    path: '/subscribers/:id',
    name: 'subscriber',
    meta: { title: 'globals.terms.subscribers', group: 'subscribers' },
    component: () => import('../views/Subscribers.vue'),
  },
  {
    path: '/campaigns',
    name: 'campaigns',
    meta: { title: 'globals.terms.campaigns', group: 'campaigns' },
    component: () => import('../views/Campaigns.vue'),
  },
  {
    path: '/campaigns/media',
    name: 'media',
    meta: { title: 'globals.terms.media', group: 'campaigns' },
    component: () => import('../views/Media.vue'),
  },
  {
    path: '/campaigns/templates',
    name: 'templates',
    meta: { title: 'globals.terms.templates', group: 'campaigns' },
    component: () => import('../views/Templates.vue'),
  },
  // Fork (integrations MATRIX-VIEWS-SPEC D1) -- Analytics is a root page (/analytics, no group); the
  // old path redirects to it keeping the query, so ?id= deep links and bookmarks still land. It stays
  // before /campaigns/:id so 'analytics' is never read as a campaign id.
  {
    path: '/campaigns/analytics',
    redirect: (to) => ({ name: 'campaignAnalytics', query: to.query, hash: to.hash }),
  },
  {
    path: '/analytics',
    name: 'campaignAnalytics',
    meta: { title: 'analytics.title' },
    component: () => import('../views/CampaignAnalytics.vue'),
  },
  // Fork (integrations CAMPAIGN-GROUP-MANAGE-SPEC D5, Stage 2 S7) -- a Campaign mode group's
  // preview, one card per member (?ids=<id>,<id>…). Before /campaigns/:id (first match wins), so
  // 'group-preview' is never read as a campaign id.
  {
    path: '/campaigns/group-preview',
    name: 'campaignGroupPreview',
    meta: { title: 'campaigns.preview', group: 'campaigns' },
    component: () => import('../views/CampaignGroupPreview.vue'),
  },
  // Fork (campaign review, CAMPAIGN-INSPECT-SPEC D11) -- the checklist window: a bare route (no
  // sidebar, no navbar) opened with window.open from the Inspect button, so it can live on a
  // second monitor.
  {
    path: '/campaigns/:id/review',
    name: 'campaignReview',
    meta: { title: 'campaigns.review.title', group: 'campaigns', bare: true },
    component: () => import('../views/CampaignReview.vue'),
  },
  {
    path: '/campaigns/:id',
    name: 'campaign',
    meta: { title: 'globals.terms.campaign', group: 'campaigns' },
    component: () => import('../views/Campaign.vue'),
  },
  {
    path: '/user/profile',
    name: 'userProfile',
    meta: { title: 'users.profile', group: 'settings' },
    component: () => import('../views/UserProfile.vue'),
  },
  {
    path: '/settings',
    name: 'settings',
    meta: { title: 'globals.terms.settings', group: 'settings' },
    component: () => import('../views/Settings.vue'),
  },
  {
    path: '/settings/logs',
    name: 'logs',
    meta: { title: 'logs.title', group: 'settings' },
    component: () => import('../views/Logs.vue'),
  },
  {
    path: '/users',
    name: 'users',
    meta: { title: 'globals.terms.users', group: 'users' },
    component: () => import('../views/Users.vue'),
  },
  {
    path: '/users/roles/users',
    name: 'userRoles',
    meta: { title: 'users.userRoles', group: 'users' },
    component: () => import('../views/Roles.vue'),
  },
  {
    path: '/users/roles/lists',
    name: 'listRoles',
    meta: { title: 'users.listRoles', group: 'users' },
    component: () => import('../views/Roles.vue'),
  },
  {
    path: '/settings/maintenance',
    name: 'maintenance',
    meta: { title: 'maintenance.title', group: 'settings' },
    component: () => import('../views/Maintenance.vue'),
  },
];

const router = new VueRouter({
  mode: 'history',
  base: import.meta.env.BASE_URL,
  routes,

  scrollBehavior(to) {
    if (to.hash) {
      return { selector: to.hash };
    }
    return { x: 0, y: 0 };
  },
});

export default router;
