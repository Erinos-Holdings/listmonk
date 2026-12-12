<template>
  <!-- Fork (dark-mode readiness) -- THE preview colour-scheme switch: Light, Dark (Gmail-style), Dark
       (Outlook-style). One component for the campaign preview modal (components/CampaignPreview.vue)
       and both pages of preview cards (views/JourneyPreview.vue, views/CampaignGroupPreview.vue), so
       the three cannot drift. v-model is the scheme (journeyPreview.mjs::PREVIEW_SCHEMES); a change is
       stored as the user's preference here, in one place. What a scheme does to an email is
       email-builder/src/darkSim.js. -->
  <b-field class="segmented preview-scheme-switch" data-cy="preview-scheme">
    <b-radio-button v-for="s in schemes" :key="s.value" :value="value" :native-value="s.value" size="is-small"
      :data-cy="`scheme-${s.value}`" @input="pick">
      {{ $t(s.label) }}
    </b-radio-button>
  </b-field>
</template>

<script>
import Vue from 'vue';
import { PREVIEW_SCHEME_PREF } from '../journeyPreview.mjs'; // eslint-disable-line import/extensions

const SCHEMES = Object.freeze([
  { value: 'light', label: 'campaigns.previewSchemeLight' },
  { value: 'partial', label: 'campaigns.previewSchemePartial' },
  { value: 'full', label: 'campaigns.previewSchemeFull' },
]);

export default Vue.extend({
  name: 'PreviewScheme',

  props: {
    value: { type: String, default: 'light' },
  },

  data() {
    return { schemes: SCHEMES };
  },

  methods: {
    pick(v) {
      if (v === this.value) {
        return;
      }
      this.$utils.setPref(PREVIEW_SCHEME_PREF, v);
      this.$emit('input', v);
    },
  },
});
</script>
