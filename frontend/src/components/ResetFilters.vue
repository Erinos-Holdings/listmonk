<template>
  <!-- Fork (page model, the user 2026-12-02) -- the navbar's Reset filters button, left of the
       brand-health sync indicator. Grey while every filter, search, sort and mode is at its default;
       blue (the page-control colour) when anything is not. A click puts all of them back to a fresh
       session's defaults on every page (resetFilters.mjs is the one list and the one rule) and
       reloads the current page without its link scope. Panes and layout prefs are kept. -->
  <b-navbar-item tag="div" class="reset-filters is-hidden-mobile">
    <b-tooltip :label="$t('globals.resetFilters.help')" type="is-dark" position="is-bottom" multilined>
      <button type="button" class="button is-small page-action" :class="{ 'is-idle': !active }"
        :disabled="!active" data-cy="btn-reset-filters" @click="reset">
        <b-icon icon="filter-remove-outline" size="is-small" />
        <span>{{ $t('globals.resetFilters.label') }}</span>
      </button>
    </b-tooltip>
  </b-navbar-item>
</template>

<script>
import Vue from 'vue';
import { changedFilters, resetFilterStorage } from '../resetFilters.mjs'; // eslint-disable-line import/extensions

const session = () => {
  try {
    return window.sessionStorage || null;
  } catch {
    return null;
  }
};

export default Vue.extend({
  name: 'ResetFilters',

  data() {
    return { active: false, timer: null };
  },

  methods: {
    check() {
      this.active = changedFilters(this.$utils.getPref, session(), this.$route.query).length > 0;
    },

    // Page state is written after a page's own fetch, so re-check shortly after any interaction.
    soon() {
      clearTimeout(this.timer);
      this.timer = setTimeout(this.check, 400);
    },

    reset() {
      resetFilterStorage(this.$utils.setPref, session());
      // A full load of the route without its query: the store reads the global prefs and every page
      // its defaults, exactly as a fresh session does.
      window.location.assign(this.$router.resolve({ path: this.$route.path }).href);
    },
  },

  watch: {
    $route() {
      this.soon();
    },
  },

  mounted() {
    this.check();
    this.unsubscribe = this.$store.subscribe(() => this.soon());
    ['click', 'input', 'change', 'keyup'].forEach((e) => document.addEventListener(e, this.soon, true));
  },

  beforeDestroy() {
    clearTimeout(this.timer);
    if (this.unsubscribe) {
      this.unsubscribe();
    }
    ['click', 'input', 'change', 'keyup'].forEach((e) => document.removeEventListener(e, this.soon, true));
  },
});
</script>
