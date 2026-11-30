<template>
  <b-menu-list>
    <b-menu-item :to="{ name: 'dashboard' }" tag="router-link" :active="activeItem.dashboard"
      icon="view-dashboard-variant-outline" :label="$t('menu.dashboard')" /><!-- dashboard -->

    <!-- Fork (brand health, BRAND-HEALTH-SPEC D10/D12; directly under
    Dashboard since BRANDS-UX-SPEC D1). Gated on brands:get; the Lists chip
    needs no permission beyond the list's own. The icon is from the fontello subset. -->
    <b-menu-item v-if="$can('brands:get')" :to="{ name: 'brands' }" tag="router-link"
      :active="activeItem.brands || activeItem.brand" data-cy="brands" icon="speedometer"
      :label="$t('brands.title')" /><!-- brands -->

    <b-menu-item :expanded="activeGroup.lists" :active="activeGroup.lists" data-cy="lists"
      @update:active="(state) => toggleGroup('lists', state)" icon="format-list-bulleted-square"
      :label="$t('globals.terms.lists')">
      <b-menu-item :to="{ name: 'lists' }" tag="router-link" :active="activeItem.lists" data-cy="all-lists"
        icon="format-list-bulleted-square" :label="$t('menu.allLists')" />
      <b-menu-item v-if="!analyticsOnly" :to="{ name: 'forms' }" tag="router-link" :active="activeItem.forms" class="forms"
        icon="newspaper-variant-outline" :label="$t('menu.forms')" />
    </b-menu-item><!-- lists -->

    <b-menu-item v-if="$can('subscribers:*')" :expanded="activeGroup.subscribers" :active="activeGroup.subscribers"
      data-cy="subscribers" @update:active="(state) => toggleGroup('subscribers', state)" icon="account-multiple"
      :label="$t('globals.terms.subscribers')">
      <b-menu-item v-if="$can('subscribers:get_all', 'subscribers:get')" :to="{ name: 'subscribers' }" tag="router-link"
        :active="activeItem.subscribers" data-cy="all-subscribers" icon="account-multiple"
        :label="$t('menu.allSubscribers')" />
      <b-menu-item v-if="$can('subscribers:import')" :to="{ name: 'import' }" tag="router-link"
        :active="activeItem.import" data-cy="import" icon="file-upload-outline" :label="$t('menu.import')" />
      <b-menu-item v-if="$can('bounces:get')" :to="{ name: 'bounces' }" tag="router-link" :active="activeItem.bounces"
        data-cy="bounces" icon="email-bounce" :label="$t('globals.terms.bounces')" />
    </b-menu-item><!-- subscribers -->

    <b-menu-item v-if="$can('campaigns:*') && !analyticsOnly" :expanded="activeGroup.campaigns" :active="activeGroup.campaigns"
      data-cy="campaigns" @update:active="(state) => toggleGroup('campaigns', state)" icon="rocket-launch-outline"
      :label="$t('globals.terms.campaigns')">
      <b-menu-item v-if="$can('campaigns:get')" :to="{ name: 'campaigns' }" tag="router-link"
        :active="activeItem.campaigns" data-cy="all-campaigns" icon="rocket-launch-outline"
        :label="$t('menu.allCampaigns')" />
      <!-- Fork (integrations EDITOR-DEFAULTS-SPEC D1) -- the same rule as the Campaigns page's New
           (canCreateCampaign): disabled, with the hover, unless one brand is selected. -->
      <b-menu-item v-if="$can('campaigns:manage') && canNew" :to="{ name: 'campaign', params: { id: 'new' } }" tag="router-link"
        :active="activeItem.campaign" data-cy="new-campaign" icon="plus" :label="$t('menu.newCampaign')" />
      <b-menu-item v-else-if="$can('campaigns:manage')" disabled tag="a" data-cy="new-campaign" icon="plus"
        :title="$t('campaigns.needBrand')" :label="$t('menu.newCampaign')" />
      <b-menu-item v-if="$can('media:*')" :to="{ name: 'media' }" tag="router-link" :active="activeItem.media"
        data-cy="media" icon="image-outline" :label="$t('menu.media')" />
      <b-menu-item v-if="$can('templates:get')" :to="{ name: 'templates' }" tag="router-link"
        :active="activeItem.templates" data-cy="templates" icon="file-image-outline"
        :label="$t('globals.terms.templates')" />
    </b-menu-item><!-- campaigns -->

    <!-- Fork (integrations MATRIX-VIEWS-SPEC D1) -- Analytics is ONE root item for everyone holding
    campaigns:get_analytics, outside the Campaigns group (the analytics-only user's separate root
    item, BRAND-ANALYTICS-SPEC D8, merged into it; their Campaigns group, Forms and Documentation stay
    hidden). Polish 2026-11-14 (the user): placed between Campaigns and Users. -->
    <b-menu-item v-if="$can('campaigns:get_analytics')" :to="{ name: 'campaignAnalytics' }" tag="router-link"
      :active="activeItem.campaignAnalytics" data-cy="analytics" icon="chart-bar"
      :label="$t('globals.terms.analytics')" /><!-- analytics -->

    <!-- Fork (SMS Admin, integrations SMS-LINKS-ADMIN-SPEC D1/D2) -- short links and SMS promo
    codes; sms:manage only. The icon is from the fontello subset. -->
    <b-menu-item v-if="$can('sms:manage')" :to="{ name: 'smsAdmin' }" tag="router-link"
      :active="activeItem.smsAdmin" data-cy="sms-admin" icon="link-variant"
      :label="$t('sms.title')" /><!-- sms admin -->

    <b-menu-item v-if="$can('users:*', 'roles:*')" :expanded="activeGroup.users" :active="activeGroup.users"
      data-cy="users" @update:active="(state) => toggleGroup('users', state)" icon="account-multiple"
      :label="$t('globals.terms.users')">
      <b-menu-item v-if="$can('users:get')" :to="{ name: 'users' }" tag="router-link" :active="activeItem.users"
        data-cy="users" icon="account-multiple" :label="$t('globals.terms.users')" />
      <b-menu-item v-if="$can('roles:get')" :to="{ name: 'userRoles' }" tag="router-link" :active="activeItem.userRoles"
        data-cy="userRoles" icon="newspaper-variant-outline" :label="$t('users.userRoles')" />
      <b-menu-item v-if="$can('roles:get')" :to="{ name: 'listRoles' }" tag="router-link" :active="activeItem.listRoles"
        data-cy="listRoles" icon="format-list-bulleted-square" :label="$t('users.listRoles')" />
    </b-menu-item><!-- users -->

    <b-menu-item v-if="$can('settings:*')" :expanded="activeGroup.settings" :active="activeGroup.settings"
      data-cy="settings" @update:active="(state) => toggleGroup('settings', state)" icon="cog-outline"
      :label="$t('menu.settings')">
      <b-menu-item v-if="$can('settings:get')" :to="{ name: 'settings' }" tag="router-link"
        :active="activeItem.settings" data-cy="all-settings" icon="cog-outline" :label="$t('menu.settings')" />
      <b-menu-item v-if="$can('settings:maintain')" :to="{ name: 'maintenance' }" tag="router-link"
        :active="activeItem.maintenance" data-cy="maintenance" icon="wrench-outline" :label="$t('menu.maintenance')" />
      <b-menu-item v-if="$can('settings:get')" :to="{ name: 'logs' }" tag="router-link" :active="activeItem.logs"
        data-cy="logs" icon="format-list-bulleted-square" :label="$t('menu.logs')" />
    </b-menu-item><!-- settings -->

    <!-- Upstream links to the docs contextually from individual screens, but never
         from the menu. Marketing users do not know which screen owns which topic.
         The icon must come from listmonk's fontello build, which is a 45-glyph subset
         of only the icons upstream uses — any other mdi name renders as an empty box,
         and the subset contains no help/question/book glyph at all. -->
    <!-- Fork (the documentation library; user 2026-11-29) -- Documentation is a group: our own
         requirements and decision pages (docsLibrary.mjs, served by /admin/docs/:page), then the
         upstream manual last. The header only expands (it does not go through toggleGroup's
         first-child click). Since 2026-11-30 (user) a roster page opens INSIDE the app (route
         `doc`, views/DocPage.vue) so the navbar selections stay; the manual still opens a new tab.
         Hidden from an analytics-only user, as the single link was. -->
    <b-menu-item v-if="!analyticsOnly" :expanded="activeGroup.docs" :active="activeGroup.docs" data-cy="docs"
      @update:active="(state) => $emit('toggleGroup', 'docs', state)" icon="file-multiple-outline"
      :label="$t('docs.title')">
      <b-menu-item v-for="d in docPages" :key="d.slug" tag="router-link" :to="{ name: 'doc', params: { slug: d.slug } }"
        :active="!!activeItem.doc && $route.params.slug === d.slug"
        :data-cy="`docs-${d.slug}`" icon="file-multiple-outline" :label="$t(d.label)" />
      <b-menu-item tag="a" :href="externalDocs.href" target="_blank" rel="noopener noreferrer"
        data-cy="docs-listmonk" icon="file-multiple-outline" :label="$t(externalDocs.label)" />
    </b-menu-item><!-- docs -->
  </b-menu-list>
</template>

<script>
import { mapGetters, mapState } from 'vuex';
import { isAnalyticsOnly } from '../accessPolicy.mjs'; // eslint-disable-line import/extensions
import { canCreateCampaign } from '../brandScope.mjs'; // eslint-disable-line import/extensions
import { DOC_PAGES, EXTERNAL_DOCS } from '../docsLibrary.mjs'; // eslint-disable-line import/extensions

export default {
  name: 'Navigation',

  props: {
    activeItem: { type: Object, default: () => { } },
    activeGroup: { type: Object, default: () => { } },
    isMobile: Boolean,
  },

  methods: {
    toggleGroup(group, state) {
      this.$emit('toggleGroup', group, state);

      // Clicking a group header lands on its first permitted child in one
      // click instead of merely expanding the group. Buefy emits
      // update:active=true on every header click and an active group never
      // collapses from its own header, so this is the only thing the click
      // could usefully do. A route already inside the group is left alone so
      // the header acts as a section label while the user is on a sibling.
      // The template already orders the children and hides the ones the user
      // may not open, so the first rendered link is the target by construction.
      // Clicking the anchor (rather than router.push) also fires the mobile
      // burger-close hook in mounted(). It is a router-link, so the page's
      // beforeRouteLeave discard prompt (Campaign, Settings) still applies —
      // never replace this with a full-page navigation.
      if (!state || this.$route.meta.group === group) {
        return;
      }

      this.$nextTick(() => {
        // Buefy binds $attrs (data-cy) onto the header <a>, not the <li>, and the
        // children <ul> is the anchor's sibling — so climb to the <li> first.
        const header = this.$el.querySelector(`[data-cy="${group}"]`);
        const item = header ? header.closest('li') : null;
        const first = item ? item.querySelector('ul a[href]') : null;
        if (first) {
          first.click();
        }
      });
    },

    doLogout() {
      this.$emit('doLogout');
    },
  },

  computed: {
    ...mapState(['profile']),
    ...mapGetters(['brandSelection']),

    // Fork (the documentation library) -- the group's entries (docsLibrary.mjs).
    docPages() {
      return DOC_PAGES;
    },

    externalDocs() {
      return EXTERNAL_DOCS;
    },

    // Fork (integrations EDITOR-DEFAULTS-SPEC D1) -- the one predicate, shared with Campaigns.vue.
    canNew() {
      return canCreateCampaign(this.brandSelection);
    },

    // Fork (brand analytics, D8) -- derived from grants (accessPolicy.mjs), never a role id.
    analyticsOnly() {
      return isAnalyticsOnly(this.profile);
    },
  },

  mounted() {
    // A hack to close the open accordion burger menu items on click.
    // Buefy does not have a way to do this.
    if (this.isMobile) {
      document.querySelectorAll('.navbar li a[href]').forEach((e) => {
        e.onclick = () => {
          document.querySelector('.navbar-burger').click();
        };
      });
    }
  },
};

</script>
