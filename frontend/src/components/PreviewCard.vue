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
        <!-- Light is the frame's own src, lazily loaded as ever. A dark scheme is the same preview
             fetched once and shown through srcdoc (the sandbox stays without allow-same-origin, so
             the page cannot restyle a loaded frame -- CampaignPreview.vue's reason). -->
        <iframe :src="src" :srcdoc="srcdoc" :title="campaign.name" sandbox="allow-scripts" loading="lazy"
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
// The dark simulation, by relative path for CampaignPreview.vue's reason (a sibling workspace).
// eslint-disable-next-line import/no-relative-packages
import { applyScheme } from '../../email-builder/src/darkSim';

// A card starts its dark-scheme read when it comes within this distance of the viewport.
const NEAR_MARGIN = '800px';

export default Vue.extend({
  name: 'PreviewCard',

  props: {
    // The campaign row (camelCased list row: id, name, subject, attribs).
    campaign: { type: Object, required: true },
    // journeyPreview.mjs::frameScale of the page's measured column.
    scale: { type: Number, default: 1 },
    // The page's colour scheme (components/PreviewScheme.vue): light, partial or full.
    scheme: { type: String, default: 'light' },
  },

  data() {
    return {
      frameWidth: FRAME_WIDTH,
      frameHeight: FRAME_HEIGHT,
      // The preview HTML, read once for a dark scheme; `failed` keeps the card on its light src.
      html: null,
      failed: false,
      reading: false,
      // Near the viewport (a page can hold dozens of cards; only those in reach are read).
      near: false,
    };
  },

  watch: {
    scheme: 'readForScheme',
    near: 'readForScheme',
    // Another campaign in the same card (a status or language change): its own document.
    src() {
      this.html = null;
      this.failed = false;
      this.readForScheme();
    },
  },

  mounted() {
    if (typeof IntersectionObserver === 'undefined') {
      this.near = true;
      return;
    }
    this.nearObserver = new IntersectionObserver((entries) => {
      if (entries.some((e) => e.isIntersecting)) {
        this.near = true;
        this.nearObserver.disconnect();
      }
    }, { rootMargin: NEAR_MARGIN });
    this.nearObserver.observe(this.$el);
  },

  beforeDestroy() {
    if (this.nearObserver) {
      this.nearObserver.disconnect();
    }
  },

  methods: {
    // The same GET the frame's src makes, read as text so a dark scheme can be applied. A failed
    // read leaves the card showing its light render, never a blank frame.
    readForScheme() {
      if (this.scheme === 'light' || !this.near || this.html !== null || this.failed || this.reading) {
        return;
      }
      const { src } = this;
      this.reading = true;
      fetch(src, { credentials: 'same-origin' }).then((resp) => {
        if (!resp.ok) {
          throw new Error(`${resp.status}`);
        }
        return resp.text();
      }).then((html) => {
        if (src === this.src) {
          this.html = html;
        }
      }).catch(() => {
        if (src === this.src) {
          this.failed = true;
        }
      })
        .finally(() => {
          this.reading = false;
          // The campaign changed while this read was out: read the new one.
          if (src !== this.src) {
            this.readForScheme();
          }
        });
    },
  },

  computed: {
    // The dark document, or null for the frame's own src (Light, and until the read lands).
    srcdoc() {
      return (this.scheme !== 'light' && this.html !== null) ? applyScheme(this.html, this.scheme) : null;
    },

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
