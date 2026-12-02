<template>
  <!-- Fork (page model 2, the user 2026-12-02) -- THE page header, used by every page so pages cannot
       drift in spacing or layout (the look is style.scss .page-head / .page-toolbar):
         row 1: the title (prop `title`, or the #title slot for a count or a crumb), the page's tabs
                right of it (prop `tabs`, v-model the pane), and the #end slot at the far right (the
                page's documentation link, its + New button);
         row 2: the default slot -- the page's own filters, left-aligned (.page-toolbar).
       A pane component that draws its own toolbar (the matrices) renders a .page-toolbar itself. -->
  <header class="page-head" :data-cy="dataCy">
    <div class="page-head-row">
      <h1 class="title is-4">
        <slot name="title">{{ title }}</slot>
      </h1>
      <div v-if="tabs.length" class="tabs is-boxed page-head-tabs">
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
      <div v-if="filled('end')" class="page-head-end">
        <slot name="end" />
      </div>
    </div>
    <div v-if="filled('default')" class="page-toolbar">
      <slot />
    </div>
  </header>
</template>

<script>
import Vue from 'vue';

export default Vue.extend({
  name: 'PageHead',

  props: {
    title: { type: String, default: '' },
    value: { type: String, default: '' },
    tabs: { type: Array, default: () => [] },
    dataCy: { type: String, default: null },
  },

  methods: {
    // A slot whose content is only v-if'd-out comments renders no row.
    filled(name) {
      return (this.$slots[name] || []).some((n) => n.tag || (n.text && n.text.trim()));
    },

    select(v) {
      if (v !== this.value) {
        this.$emit('input', v);
      }
    },
  },
});
</script>
