<template>
  <!-- Integrations CAMPAIGN-GROUP-MANAGE-SPEC D5 -- a Campaign mode group's preview: one card per member
       (the ?ids= the Preview glyph built from member order, campaignGroups.mjs::parsePreviewIds), side
       by side across the full width, wrapping, each in the journey preview's format -- a `LANG · status`
       heading over the shared card (components/PreviewCard.vue: subject — preheader, visual direction,
       name + ID, the rendered email). One quiet id-filtered read (api getCampaignAudiences with no
       audience: no body, no store, no loading model, no toast); an id it does not return (permission,
       deleted) is a card saying so, never dropped. Read-only: no actions. -->
  <section class="group-preview" data-cy="group-preview">
    <page-head>
      <template #title>
        <router-link :to="{ name: 'campaigns' }" data-cy="group-preview-back">{{ $t('globals.terms.campaigns') }}</router-link>
        <template v-if="name"> / {{ name }}</template>
      </template>
      <!-- Light / Dark (Gmail-style) / Dark (Outlook-style) for every card (PreviewScheme.vue), at
           the right of the title row. -->
      <template #end>
        <preview-scheme v-if="cards.length" v-model="scheme" />
      </template>
    </page-head>

    <b-loading v-if="loading" active :is-full-page="false" />

    <div v-if="!loading" class="gp-cards" data-cy="group-preview-cards">
      <div v-for="card in cards" :key="card.id" class="gp-card" :data-cy="`group-preview-${card.id}`">
        <template v-if="card.campaign">
          <h5 class="title is-6 gp-card-head">{{ headOf(card.campaign) }}</h5>
          <preview-card :campaign="card.campaign" :scale="scale" :scheme="scheme" />
        </template>
        <p v-else class="gp-unavailable has-text-grey" data-cy="group-preview-unavailable">
          {{ $t('campaigns.group.previewUnavailable', { id: card.id }) }}
        </p>
      </div>
    </div>
  </section>
</template>

<script>
import Vue from 'vue';
import PreviewCard from '../components/PreviewCard.vue';
import PreviewScheme from '../components/PreviewScheme.vue';
import { parsePreviewIds, previewCards } from '../campaignGroups.mjs'; // eslint-disable-line import/extensions
import { PREVIEW_SCHEME_PREF, frameScale, schemeOf } from '../journeyPreview.mjs'; // eslint-disable-line import/extensions
import { langColumnText } from '../naming.mjs'; // eslint-disable-line import/extensions

export default Vue.extend({
  components: { PreviewCard, PreviewScheme },

  data() {
    return {
      loading: false,
      results: [],
      columnWidth: 0,
      // The cards' colour scheme: the stored choice (the switch stores a change).
      scheme: schemeOf(this.$utils.getPref(PREVIEW_SCHEME_PREF)),
    };
  },

  computed: {
    ids() {
      return parsePreviewIds(this.$route.query.ids);
    },

    preview() {
      return previewCards(this.ids, this.results);
    },

    name() {
      return this.preview.name;
    },

    cards() {
      return this.preview.cards;
    },

    scale() {
      return frameScale(this.columnWidth);
    },
  },

  methods: {
    // A card's heading: `LANG · status`.
    headOf(c) {
      return `${langColumnText(c.attribs ? c.attribs.lang : '')} · ${this.$t(`campaigns.status.${c.status}`)}`;
    },

    fetch() {
      if (!this.ids.length) {
        this.results = [];
        return;
      }
      this.loading = true;
      this.$api.getCampaignAudiences(this.ids, { audience: false }).then((data) => {
        this.results = data && Array.isArray(data.results) ? data.results : [];
      }, () => {
        // A failed read shows every card unavailable (no toast -- the request is quiet).
        this.results = [];
      }).finally(() => {
        this.loading = false;
        this.queueMeasure();
      });
    },

    // Every card has the same width (the grid's equal columns): measure the first rendering box.
    measure() {
      const box = this.$el && this.$el.querySelector && this.$el.querySelector('.jp-render-box');
      this.columnWidth = box ? box.clientWidth : 0;
    },

    queueMeasure() {
      this.$nextTick(() => this.measure());
    },
  },

  watch: {
    '$route.query.ids': 'fetch',
  },

  mounted() {
    this.fetch();
    if (typeof ResizeObserver !== 'undefined') {
      this.observer = new ResizeObserver(() => this.queueMeasure());
      this.observer.observe(this.$el);
    } else {
      window.addEventListener('resize', this.queueMeasure);
    }
  },

  beforeDestroy() {
    if (this.observer) {
      this.observer.disconnect();
    }
    window.removeEventListener('resize', this.queueMeasure);
  },
});
</script>
