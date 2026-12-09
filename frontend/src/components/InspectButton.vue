<template>
  <!-- Integrations CAMPAIGN-INSPECT-ROW-SPEC D2 -- one inspection control: coloured, marked and
       labelled from campaignGlyph.mjs's INSPECT_STATES (the label is the hover and the aria-label).
       Enabled, it is a link (the checklist window, `attrs`) and emits `activate` with the click
       event; the parent decides (D5). Disabled, it keeps its hover and prevents the click. -->
  <a v-if="!disabled" :href="linkAttrs.href" :target="linkAttrs.target" :rel="linkAttrs.rel" class="inspect-btn" :aria-label="label" :data-cy="cy"
    :data-state="spec.state" @click="$emit('activate', $event)">
    <b-tooltip :label="label" type="is-dark">
      <b-tag :type="spec.type" class="inspect-tag">
        <b-icon v-if="icon" :icon="$props.icon" size="is-small" />
        <span v-if="text" class="inspect-text">{{ text }}</span>
        <span v-if="spec.spinner" class="inspect-spinner" aria-hidden="true" />
        <span v-else class="inspect-mark" aria-hidden="true">{{ spec.mark }}</span>
      </b-tag>
    </b-tooltip>
  </a>
  <a v-else href="#" class="inspect-btn is-disabled" aria-disabled="true" :aria-label="label" :data-cy="cy"
    :data-state="spec.state" @click.prevent>
    <b-tooltip :label="label" type="is-dark">
      <b-tag :type="spec.type" class="inspect-tag">
        <b-icon v-if="icon" :icon="$props.icon" size="is-small" />
        <span v-if="text" class="inspect-text">{{ text }}</span>
        <span v-if="spec.spinner" class="inspect-spinner" aria-hidden="true" />
        <span v-else class="inspect-mark" aria-hidden="true">{{ spec.mark }}</span>
      </b-tag>
    </b-tooltip>
  </a>
</template>

<script>
import {
  INSPECT_ACTION_LABELS, INSPECT_STATES, inspectStateOf,
} from '../campaignGlyph.mjs'; // eslint-disable-line import/extensions

export default {
  name: 'InspectButton',

  props: {
    // The displayed state (D3) and, for blocked, the blocker count.
    state: { type: String, default: 'none' },
    blockers: { type: Number, default: 0 },
    // D5's decision: 'open' | 'start' | 'disabled'.
    decision: { type: String, default: 'disabled' },
    // The link attributes (campaignGlyph.mjs::inspectLinkAttrs) or null.
    attrs: { type: Object, default: null },
    // A hover that replaces the action words (the group AI glyph's groupActionState tip, translated).
    tip: { type: String, default: '' },
    // Leads the hover (a language button names its campaign).
    prefix: { type: String, default: '' },
    icon: { type: String, default: '' },
    text: { type: String, default: '' },
    cy: { type: String, default: '' },
  },

  computed: {
    spec() {
      const state = inspectStateOf(this.state);
      return { state, ...INSPECT_STATES[state] };
    },

    disabled() {
      return this.decision === 'disabled';
    },

    linkAttrs() {
      return this.attrs || { href: '#' };
    },

    label() {
      const lead = this.prefix ? `${this.prefix}: ` : '';
      if (this.disabled && !this.tip) {
        return `${lead}${this.$t(INSPECT_ACTION_LABELS.disabled)}`;
      }
      const words = this.tip ? `— ${this.tip}` : this.$t(INSPECT_ACTION_LABELS[this.decision] || INSPECT_ACTION_LABELS.open);
      return `${lead}${this.$t(this.spec.label, { n: this.blockers })} ${words}`;
    },
  },
};
</script>
