<template>
  <!-- Fork (global campaign Tags filter, integrations CAMPAIGN-TAG-FILTER-SPEC D4). The navbar
       "Tag" dropdown beside the brand selector and language toggle: All tags | one campaign tag.
       A presentation filter, never a permission input. Its border wears the view's applicability
       (tagScope.mjs::TAG_APPLICABILITY): blue applies, orange partly applies, grey not
       applicable; off All a text note beside it names the tag (colour is never the only signal).
       Hidden without a campaign read permission, and with no tags under All. -->
  <div v-if="shown" class="tag-selector" :class="`tag-app-${applicability.state}`" data-cy="tag-selector"
    :title="noteText || $t('tags.selector')">
    <b-select :value="tagSelection" size="is-small" :aria-label="$t('tags.selector')" @input="onInput"
      @focus="loadOptions">
      <option value="">{{ $t('tags.all') }}</option>
      <option v-for="t in values" :key="t" :value="t">{{ t }}</option>
    </b-select>
    <span v-if="noteText" class="tag-note is-size-7 has-text-grey" data-cy="tag-note">{{ noteText }}</span>
  </div>
</template>

<script>
import Vue from 'vue';
import { mapGetters, mapState } from 'vuex';
import {
  TAG_PERMS, tagApplicability, tagNote, tagSelectorVisible, tagValues,
} from '../tagScope.mjs'; // eslint-disable-line import/extensions

export default Vue.extend({
  name: 'TagSelector',

  computed: {
    ...mapGetters(['tagSelection', 'viewPane']),
    ...mapState(['tagOptions']),

    shown() {
      return tagSelectorVisible(this.$can(...TAG_PERMS), this.tagOptions, this.tagSelection);
    },

    values() {
      return tagValues(this.tagOptions, this.tagSelection);
    },

    applicability() {
      return tagApplicability((this.$route || {}).name, { pane: this.viewPane });
    },

    noteText() {
      const n = tagNote(this.tagSelection, this.applicability);
      return n ? this.$t(n.key, { tag: n.tag }) : '';
    },
  },

  methods: {
    // D4: the options are read at app load and when the dropdown opens.
    loadOptions() {
      this.$store.dispatch('loadTagOptions');
    },

    onInput(v) {
      this.$store.commit('selectTag', v);
    },
  },

  created() {
    this.loadOptions();
  },
});
</script>

<style lang="scss">
.tag-selector {
  display: inline-flex;
  align-items: center;
  .tag-note {
    margin-left: 0.5rem;
    max-width: 18rem;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
}
</style>
