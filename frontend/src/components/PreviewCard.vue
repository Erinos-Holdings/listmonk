<template>
  <!-- Integrations CAMPAIGN-GROUP-MANAGE-SPEC D5 -- THE preview card, one component for the journey
       preview (views/JourneyPreview.vue, each step's campaign) and the Campaign mode group preview
       (views/CampaignGroupPreview.vue, each member): subject — preheader, the visual-direction line
       (JOURNEY-DRAFTS-SPEC D9), the campaign name linking to the campaign with its ID, and the email
       rendered at the 600 px canvas in a sandboxed iframe, scaled by the page (the page measures its
       first .jp-render-box; every card of a page has the same width). The helpers are
       journeyPreview.mjs's; the page's own extras stay in the page. Read-only. -->
  <div class="preview-card" data-cy="preview-card">
    <p class="jp-subject">
      <strong>{{ campaign.subject }}</strong>
      <template v-if="preheader"> — {{ preheader }}</template>
    </p>
    <p v-if="visual" class="jp-meta" data-cy="journey-visual">
      {{ $t('journeyPreview.visual', { visual }) }}
    </p>
    <p class="jp-meta">
      <router-link :to="{ name: 'campaign', params: { id: campaign.id } }" :title="$t('journeyPreview.open')">
        {{ campaign.name }}
      </router-link>
      <span class="pc-id has-text-grey" data-cy="preview-card-id">{{ $t('globals.fields.id') }} {{ campaign.id }}</span>
    </p>
    <slot />
    <div class="jp-render-box">
      <div class="jp-render" :style="boxStyle">
        <iframe :src="src" :title="campaign.name" sandbox="allow-scripts" loading="lazy"
          :width="frameWidth" :height="frameHeight" :style="transform" />
      </div>
    </div>
  </div>
</template>

<script>
import Vue from 'vue';
import {
  FRAME_HEIGHT, FRAME_WIDTH, frameStyle, preheaderOf, previewSrc, renderBoxStyle, visualOf,
} from '../journeyPreview.mjs'; // eslint-disable-line import/extensions
import { uris } from '../constants';

export default Vue.extend({
  name: 'PreviewCard',

  props: {
    // The campaign row (camelCased list row: id, name, subject, attribs).
    campaign: { type: Object, required: true },
    // journeyPreview.mjs::frameScale of the page's measured column.
    scale: { type: Number, default: 1 },
  },

  data() {
    return { frameWidth: FRAME_WIDTH, frameHeight: FRAME_HEIGHT };
  },

  computed: {
    preheader() {
      return preheaderOf(this.campaign);
    },

    visual() {
      return visualOf(this.campaign);
    },

    src() {
      return previewSrc(uris.previewCampaign, this.campaign.id);
    },

    boxStyle() {
      return renderBoxStyle(this.scale);
    },

    transform() {
      return frameStyle(this.scale);
    },
  },
});
</script>
