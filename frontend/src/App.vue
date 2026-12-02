<template>
  <div id="app">
    <!-- Fork (campaign review, D11) -- a bare route renders its view alone. -->
    <router-view v-if="$root.isLoaded && isBare" :key="$route.fullPath" />

    <b-navbar :fixed-top="true" v-if="$root.isLoaded && !isBare">
      <template #brand>
        <div class="logo">
          <router-link :to="{ name: 'dashboard' }">
            <img class="full" src="@/assets/curated-ecm-logo.png" alt="" />
            <img class="favicon" src="@/assets/favicon.png" alt="" />
          </router-link>
        </div>
        <!-- Fork (global brand, integrations GLOBAL-BRAND-SPEC D4) -- immediately right of the logo,
             its left edge on the main column's content edge (measured: alignSelector). -->
        <!-- Fork (launch filter, integrations LAUNCH-FILTER-SPEC D4/D10) -- the launch filter in natural
             flow immediately right of the selector. Both sit in one wrapper so the measured offset
             (alignSelector, unchanged) still puts the SELECTOR's left edge on the content edge on
             desktop, where it is absolutely positioned. -->
        <!-- Polish 2026-11-14 (the user): the launch filter sits RIGHT of the language toggle
             (selector, language, launch); the selector's left edge lands on the content edge. -->
        <div v-if="!brandScope.hidden" class="navbar-item brand-context" :style="selectorStyle">
          <brand-selector />
          <!-- Fork (naming standard, NAMING-STANDARD-SPEC D2; GLOBAL-LANG-SPEC D1) -- the language
               toggle, beside the selector, on every navbar route (hidden with app.lang_enable off). -->
          <language-toggle />
          <!-- Fork (integrations CAMPAIGN-TAG-FILTER-SPEC D4) -- the campaign Tag selector, beside
               the language toggle (hidden with no tags under All, or no campaign read permission). -->
          <tag-selector />
          <launch-filter />
          <!-- Fork (campaign mode, integrations CAMPAIGN-MODE-SPEC D1) -- the "Campaign mode" switch,
               right of the launch filter. -->
          <campaign-mode-toggle />
        </div>
        <div v-else class="navbar-item brand-context">
          <language-toggle />
          <tag-selector />
          <campaign-mode-toggle />
        </div>
      </template>
      <template #end>
        <navigation v-if="isMobile" :is-mobile="isMobile" :active-item="activeItem" :active-group="activeGroup"
          @toggleGroup="toggleGroup" @doLogout="doLogout" />

        <!-- Fork (hourly health, integrations HOURLY-HEALTH-SPEC D4) -- the brand-health sync
             indicator, left of Refresh, for a user who can read brand health. -->
        <!-- Fork (page model, 2026-12-02) -- Reset filters, left of the sync indicator. -->
        <reset-filters />
        <health-sync v-if="$can('brands:get')" />

        <b-navbar-item tag="a" href="#" @click.prevent="emitPageRefresh" data-cy="btn-refresh"
          :aria-label="$t('globals.buttons.refresh')">
          <b-tooltip :label="$t('globals.buttons.refresh')" type="is-dark" position="is-bottom">
            <b-icon icon="refresh" /> <span class="is-hidden-tablet">{{ $t('globals.buttons.refresh') }}</span>
          </b-tooltip>
        </b-navbar-item>

        <b-navbar-dropdown class="user" tag="div" right>
          <template v-if="profile.username" #label>
            <span class="user-avatar">
              <img v-if="profile.avatar" :src="profile.avatar" alt="" />
              <span v-else>{{ profile.username[0].toUpperCase() }}</span>
            </span>
          </template>

          <b-navbar-item class="user-name" tag="router-link" to="/user/profile">
            <strong>{{ profile.username }}</strong>
            <div class="is-size-7">{{ profile.name }}</div>
          </b-navbar-item>

          <b-navbar-item href="#">
            <router-link to="/user/profile">
              <b-icon icon="account-outline" /> {{ $t('users.profile') }}
            </router-link>
          </b-navbar-item>
          <b-navbar-item href="#">
            <a href="#" @click.prevent="doLogout"><b-icon icon="logout-variant" /> {{ $t('users.logout') }}</a>
          </b-navbar-item>
        </b-navbar-dropdown>
      </template>
    </b-navbar>

    <div class="wrapper" v-if="$root.isLoaded && !isBare">
      <section class="sidebar">
        <b-sidebar position="static" mobile="hide" :fullheight="true" :open="true" :can-cancel="false">
          <div>
            <b-menu :accordion="false">
              <navigation v-if="!isMobile" :is-mobile="isMobile" :active-item="activeItem" :active-group="activeGroup"
                @toggleGroup="toggleGroup" />
            </b-menu>
          </div>
        </b-sidebar>
      </section>
      <!-- sidebar-->

      <!-- body //-->
      <div class="main">
        <div class="global-notices" v-if="isGlobalNotices">
          <div v-if="serverConfig.needs_restart" class="notification is-danger">
            {{ $t('settings.needsRestart') }}
            &mdash;
            <b-button class="is-primary" size="is-small"
              @click="$utils.confirm($t('settings.confirmRestart'), reloadApp)">
              {{ $t('settings.restart') }}
            </b-button>
          </div>

          <template v-if="serverConfig.update">
            <div v-if="serverConfig.update.update.is_new" class="notification is-success">
              {{ $t('settings.updateAvailable', {
                version: `${serverConfig.update.update.release_version}
              (${$utils.getDate(serverConfig.update.update.release_date).format('DD MMM YY')})`,
              }) }}
              <a :href="serverConfig.update.update.url" target="_blank" rel="noopener noreferer">View</a>
            </div>

            <template v-if="serverConfig.update.messages && serverConfig.update.messages.length > 0">
              <div v-for="m in serverConfig.update.messages" class="notification"
                :class="{ [m.priority === 'high' ? 'is-danger' : 'is-info']: true }" :key="m.title">
                <h3 class="is-size-5" v-if="m.title"><strong>{{ m.title }}</strong></h3>
                <p v-if="m.description">{{ m.description }}</p>
                <a v-if="m.url" :href="m.url" target="_blank" rel="noopener noreferer">View</a>
              </div>
            </template>
          </template>

          <div v-if="serverConfig.has_legacy_user" class="notification is-danger">
            <b-icon icon="warning-empty" />
            Remove the <code>admin_username</code> and <code>admin_password</code> fields from the TOML
            configuration file or environment variables. If you are using APIs, create and use new API credentials
            before removing them. Visit
            <router-link :to="{ name: 'users' }">
              Admin -> Settings -> Users
            </router-link> dashboard. <a href="https://listmonk.app/docs/upgrade/#upgrading-to-v4xx" target="_blank"
              rel="noopener noreferer">Learn more.</a>
          </div>
        </div>

        <router-view :key="$route.fullPath" />
      </div>
    </div>

    <b-loading v-if="!$root.isLoaded" active />
  </div>
</template>

<script>
import Vue from 'vue';
import { mapGetters, mapState } from 'vuex';
import { NavigationFailureType, isNavigationFailure } from 'vue-router';
import {
  RESULT_TIMEOUT_MS, acceptSelect, ackMessage, campaignLocation, isFinalResult, pushFailureResult, receiverRoute, sameRef,
} from './reviewNavigate.mjs'; // eslint-disable-line import/extensions
import { clearAllDrafts } from './drafts';
import { uris } from './constants';
import stepUp, { stepUpError } from './stepUp';

import Navigation from './components/Navigation.vue';
import BrandSelector from './components/BrandSelector.vue';
import LaunchFilter from './components/LaunchFilter.vue';
import LanguageToggle from './components/LanguageToggle.vue';
import TagSelector from './components/TagSelector.vue';
import CampaignModeToggle from './components/CampaignModeToggle.vue';
import HealthSync from './components/HealthSync.vue';
import ResetFilters from './components/ResetFilters.vue';
import { fitTables } from './matrixFit.mjs'; // eslint-disable-line import/extensions

export default Vue.extend({
  name: 'App',

  components: {
    Navigation,
    BrandSelector,
    LaunchFilter,
    LanguageToggle,
    TagSelector,
    CampaignModeToggle,
    HealthSync,
    ResetFilters,
  },

  data() {
    return {
      // Fork (global brand, D4) -- the selector's left offset inside the navbar brand, so its
      // left edge sits on the .main column's content edge; null = natural flow (mobile).
      selectorLeft: null,
      // Fork (session expiry): throttle for checkSessionOnFocus.
      lastSessionCheck: 0,
      activeItem: {},
      activeGroup: {},
      windowWidth: window.innerWidth,
    };
  },

  watch: {
    // Fork (global brand, D4) -- the navbar and .main render only once the app has loaded and on
    // a non-bare route, so measure again whenever that changes.
    isBare() {
      this.alignSelector();
    },

    $route(to) {
      // Set the current route name to true for active+expanded keys in the
      // menu to pick up.
      this.activeItem = { [to.name]: true };
      if (to.meta.group) {
        this.activeGroup = { [to.meta.group]: true };
      } else {
        // Reset activeGroup to collapse menu items on navigating
        // to non group items from sidebar
        this.activeGroup = {};
      }
    },
  },

  methods: {
    // Fork (global brand, D4) -- the selector's left edge on the main column's content edge (the
    // .main left edge plus its padding), measured because the sidebar's width is Buefy's.
    alignSelector() {
      this.$nextTick(() => {
        const main = document.querySelector('#app .main');
        const brand = document.querySelector('#app .navbar-brand');
        if (!main || !brand || this.isMobile) {
          this.selectorLeft = null;
          return;
        }
        const pad = parseFloat(window.getComputedStyle(main).paddingLeft) || 0;
        const left = main.getBoundingClientRect().left + pad - brand.getBoundingClientRect().left;
        this.selectorLeft = left > 0 ? left : null;
      });
    },

    toggleGroup(group, state) {
      this.activeGroup = state ? { [group]: true } : {};
    },

    emitPageRefresh() {
      this.$root.$emit('page.refresh');
    },

    // Fork (integrations STEPUP-ADMIN-SPEC D4) -- the reload steps up first.
    reloadApp() {
      stepUp(this).then(() => this.$api.reloadApp()).then(() => {
        this.$utils.toast('Reloading app ...');

        // Poll until there's a 200 response, waiting for the app
        // to restart and come back up.
        const pollId = setInterval(() => {
          this.$api.getHealth().then(() => {
            clearInterval(pollId);
            document.location.reload();
          });
        }, 500);
      }).catch(stepUpError(this));
    },

    doLogout() {
      // Fork (session expiry): a stashed draft must not survive into the next login on
      // a shared browser. The restore path also checks userId for a logout that never ran.
      clearAllDrafts();
      this.$api.logout().then(() => {
        document.location.href = uris.root;
      });
    },

    // Fork (session expiry): explain before leaving. This listener is registered at app
    // mount, BEFORE any view's, so it runs first in the synchronous dispatch — the dialog is
    // therefore deferred one tick, by which time the campaign editor's stash listener has
    // run and settled detail.stashed. The dialog cannot be dismissed any other way — Esc or
    // click-outside would strand the admin on a page whose every request will fail.
    onSessionExpired(e) {
      const d = e.detail;
      if (!d) {
        return;
      }
      d.handled = true;
      setTimeout(() => {
        let msgKey = 'users.sessionExpiredPlain';
        if (d.stashed) {
          msgKey = 'users.sessionExpiredStashed';
        } else if (d.skipped) {
          msgKey = 'users.sessionExpiredSkipped';
        }
        this.$buefy.dialog.alert({
          title: this.$t('users.sessionExpiredTitle'),
          message: this.$t(msgKey),
          confirmText: this.$t('users.sessionExpiredSignIn'),
          type: 'is-primary',
          hasIcon: true,
          icon: 'clock-alert-outline',
          canCancel: false,
          scroll: 'keep',
          onConfirm: () => d.proceed(),
        });
      }, 0);
    },

    // Fork (session expiry): a tab returning to the foreground checks its session before
    // the admin starts typing. A dead session fails through the api interceptor, which
    // stashes and redirects; success is a no-op and doubles as the keep-alive touch.
    checkSessionOnFocus() {
      if (document.visibilityState !== 'visible') {
        return;
      }
      const now = Date.now();
      if (now - this.lastSessionCheck < 60000) {
        return;
      }
      this.lastSessionCheck = now;
      this.$api.pingSession().catch(() => {});
    },

    // Fork (review navigation) -- integrations REVIEW-NAVIGATION-SPEC §4.5: the receiver for the
    // Inspect window's block references. App.vue survives route changes, so it holds the ONE
    // pending request; the campaign page does the selecting and answers via `review.select-result`.
    // Acts only on what reviewNavigate.mjs `acceptSelect` accepts (our origin, a top-level other
    // window, the type, valid ids, not the Inspect window itself); anything else gets no reply.
    onReviewMessage(ev) {
      const { origin } = window.location;
      const req = acceptSelect({
        origin: ev.origin, ourOrigin: origin, source: ev.source, self: window, data: ev.data, routeName: this.$route.name,
      });
      if (!req) {
        return;
      }
      try {
        ev.source.postMessage(ackMessage(req.token, 'received'), origin);
      } catch (e) {
        return;
      }
      // A new request replaces the pending one; the replaced one gets no second reply.
      if (this.reviewPending) {
        clearTimeout(this.reviewPending.timer);
      }
      // integrations REVIEW-LOCATIONS-SPEC D6: a block id OR a field/tab target, exactly one.
      const pending = {
        source: ev.source, token: req.token, campaignId: req.campaignId, blockId: req.blockId, target: req.target, startedAt: Date.now(), timer: null,
      };
      pending.timer = setTimeout(() => this.replyReview(pending, 'unknown'), RESULT_TIMEOUT_MS);
      this.reviewPending = pending;

      if (receiverRoute({ routeName: this.$route.name, routeId: this.$route.params.id, campaignId: req.campaignId }) === 'emit') {
        this.$events.$emit('review.select', { campaignId: req.campaignId, blockId: req.blockId, target: req.target });
        return;
      }
      // Another route: navigate. The campaign page's leave guard may decline (Cancel settles the
      // navigation with next(false), so the push rejects); a resolved push mounts a campaign page
      // that selects from the query and emits the result.
      this.$router.push(campaignLocation(req.campaignId, req.blockId, req.target)).catch((err) => {
        this.replyReview(pending, pushFailureResult(err, (e) => isNavigationFailure(e, NavigationFailureType.aborted)));
      });
    },

    onReviewSelectResult(r) {
      const p = this.reviewPending;
      if (!p || !sameRef(r, p) || (r.campaignId !== undefined && r.campaignId !== p.campaignId)) {
        return;
      }
      if (isFinalResult(r.result)) {
        this.replyReview(p, r.result);
      }
    },

    // The second (and last) reply to a pending request, once.
    replyReview(p, result) {
      if (this.reviewPending !== p) {
        return;
      }
      clearTimeout(p.timer);
      this.reviewPending = null;
      try {
        p.source.postMessage(ackMessage(p.token, result), window.location.origin);
      } catch (e) {
        // The Inspect window is gone; nothing to tell.
      }
      if (result === 'selected') {
        // The raise is the browser's decision.
        window.focus();
      }
    },

    listenEvents() {
      const reMatchLog = /(.+?)\.go:\d+:(.+?)$/im;
      const evtSource = new EventSource(uris.errorEvents, { withCredentials: true });
      let numEv = 0;
      evtSource.onmessage = (e) => {
        if (numEv > 50) {
          return;
        }
        numEv += 1;

        const d = JSON.parse(e.data);
        if (d && d.type === 'error') {
          const msg = reMatchLog.exec(d.message.trim());
          this.$utils.toast(msg[2], 'is-danger', null, true);
        }
      };
    },
  },

  computed: {
    ...mapState(['serverConfig', 'profile']),
    // Fork (launch filter, LAUNCH-FILTER-SPEC D4) -- the brand-context wrapper renders with the selector.
    ...mapGetters(['brandScope']),

    // Fork (campaign review, D11): routes with meta.bare render without the sidebar and navbar.
    isBare() {
      return !!(this.$route.meta && this.$route.meta.bare);
    },

    isGlobalNotices() {
      return (this.serverConfig.needs_restart
        || this.serverConfig.has_legacy_user
        || (this.serverConfig.update
          && this.serverConfig.update.messages
          && this.serverConfig.update.messages.length > 0));
    },

    version() {
      return import.meta.env.VUE_APP_VERSION;
    },

    isMobile() {
      return this.windowWidth <= 768;
    },

    selectorStyle() {
      if (this.selectorLeft === null) {
        return {};
      }
      return {
        position: 'absolute', left: `${this.selectorLeft}px`, top: 0, bottom: 0,
      };
    },
  },

  mounted() {
    // Lists is required across different views. On app load, fetch the lists
    // and have them in the store.
    // Fork (global brand, D3) -- the first response sets listsLoaded, which releases the brand
    // resolution and every Phase 1 page's first scoped fetch. A failed read releases them too: an
    // empty store is an empty roster (All brands, control hidden), never a page that never loads.
    this.$api.getLists({ minimal: true, per_page: 'all', status: 'active' })
      .catch(() => {})
      .finally(() => this.$store.commit('setListsLoaded'));

    // Fork (global brand, D1) -- the roster's labels and order; a failure leaves slug labels.
    this.$api.getBrands(true).then((rows) => {
      this.$store.commit('setBrandRows', rows);
    }).catch(() => {});

    // Fork (launch filter, LAUNCH-FILTER-SPEC D3, I9) -- the health documents for the launch filter,
    // only for a user who holds brands:get (a Brand Analytics creator never issues the request).
    // A stored group selection WAITS on it under every launch value (BRAND-GROUPS-SPEC D3), so
    // this condition must stay equal to the store's canBrands(): fetched lazily or under another
    // condition, a user with a stored group would sit on a pending selector forever.
    if (this.$can('brands:get')) {
      this.$store.dispatch('loadBrandHealth');
    } else {
      // Fork (brand roles, integrations BRAND-ROLES-SPEC D8) -- without brands:get the launch filter
      // reads its one bit per brand from GET /api/brands/launch (releasing the same gate).
      this.$store.dispatch('loadBrandLaunch');
    }

    window.addEventListener('resize', () => {
      this.windowWidth = window.innerWidth;
      this.alignSelector();
    });
    this.$watch(() => this.$root.isLoaded, () => this.alignSelector(), { immediate: true });

    this.listenEvents();

    this.lastSessionCheck = Date.now();
    document.addEventListener('visibilitychange', this.checkSessionOnFocus);
    window.addEventListener('listmonk:session-expired', this.onSessionExpired);

    // Fork (review navigation): the Inspect window's block references (§4.5). The pending request
    // holds another window, so it is kept off the reactive data.
    this.reviewPending = null;
    window.addEventListener('message', this.onReviewMessage);
    this.$events.$on('review.select-result', this.onReviewSelectResult);

    // Fork (page model 2, the user 2026-12-02) -- every table's scroll box ends at the window's
    // bottom (matrixFit.mjs fitTables), so the page never scrolls its header and filters away. Run
    // after any change under .main (a route, rows arriving, a toggle) and on resize, debounced.
    let fitTimer = null;
    const fitSoon = () => {
      clearTimeout(fitTimer);
      fitTimer = setTimeout(() => window.requestAnimationFrame(() => fitTables()), 50);
    };
    window.addEventListener('resize', fitSoon);
    // childList only: fitting writes a style attribute, which must not re-trigger the observer.
    if (window.MutationObserver) {
      new MutationObserver(fitSoon).observe(this.$el, { childList: true, subtree: true });
    }
    fitSoon();
  },
});
</script>

<style lang="scss">
@import "assets/style.scss";
@import "assets/icons/fontello.css";
</style>
