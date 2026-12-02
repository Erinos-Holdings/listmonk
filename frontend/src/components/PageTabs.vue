<template>
  <!-- Fork (page model, the user 2026-12-02) -- THE page tab strip: a page's panes as boxed tabs on
       the left, the pane's own filters and actions on the right of the same row (the default slot),
       the content directly beneath. Every paned page uses this one component, so pages cannot drift
       in styling (the look is style.scss .page-tabs). v-model is the pane value; the page keeps its
       own persistence (paneState.mjs and friends). -->
  <div class="page-tabs" :data-cy="dataCy">
    <div class="tabs is-boxed">
      <ul role="tablist">
        <li v-for="t in tabs" :key="t.value" :class="{ 'is-active': t.value === value }" role="presentation">
          <a href="#" role="tab" :aria-selected="t.value === value ? 'true' : 'false'"
            :data-cy="t.cy || null" @click.prevent="select(t.value)">
            <b-icon v-if="t.icon" :icon="t.icon" size="is-small" />
            <span>{{ t.label }}</span>
          </a>
        </li>
      </ul>
    </div>
    <div v-if="$slots.default" class="page-tabs-end">
      <slot />
    </div>
  </div>
</template>

<script>
import Vue from 'vue';

export default Vue.extend({
  name: 'PageTabs',

  props: {
    value: { type: String, default: '' },
    // [{ value, label, icon?, cy? }]
    tabs: { type: Array, required: true },
    dataCy: { type: String, default: null },
  },

  methods: {
    select(v) {
      if (v !== this.value) {
        this.$emit('input', v);
      }
    },
  },
});
</script>
