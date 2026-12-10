<template>
  <!-- Fork (the documentation library; user 2026-11-29). A documentation glyph + the page's title,
       opening one internal documentation page in a new tab. Placed sparingly, where a page's
       requirements or decisions are the natural question (docsLibrary.mjs is the roster). An
       unknown slug renders nothing. The icon is from the fontello subset (the Documentation
       menu's own). -->
  <a v-if="page" class="doc-link" :href="href" target="_blank" rel="noopener" :title="$t('docs.linkTitle')"
    :data-cy="`doc-link-${slug}`">
    <b-icon icon="file-multiple-outline" size="is-small" /><span>{{ $t(page.label) }}</span>
  </a>
</template>

<script>
import Vue from 'vue';
import { docHref, docPage } from '../docsLibrary.mjs'; // eslint-disable-line import/extensions

export default Vue.extend({
  name: 'DocLink',

  props: {
    slug: { type: String, required: true },
    // Optional section id on the page (an <h2 id>): the link opens the page with that section open.
    anchor: { type: String, default: '' },
  },

  computed: {
    page() {
      return docPage(this.slug);
    },

    href() {
      return docHref(this.slug) + (/^[A-Za-z0-9_-]+$/.test(this.anchor) ? `#${this.anchor}` : '');
    },
  },
});
</script>

<style lang="scss">
.doc-link {
  display: inline-flex;
  align-items: center;
  gap: 0.2rem;
  font-size: 0.8rem;
  font-weight: 400;
  white-space: nowrap;
  .icon { height: 1rem; width: 1rem; }
}
</style>
