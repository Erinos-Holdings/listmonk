<template>
  <!-- Fork (journey preview, integrations listmonk/JOURNEY-PREVIEW-SPEC D3; source and language rule
       USAGE-PREVIEW-LANG-SPEC D3/D4). Each brand's journey step previews (every brand of the global
       brand selection, stacked -- the page has no brand picker of its own) in the journey guide's
       layout (the Usage pane's guide: the three series in GUIDE_SERIES order, their titles/subtitles,
       each step's Day bubble and title), each step's campaign rendered at the email's 600 px canvas --
       scaled down to the column when narrower -- across the full width of the page. A step's
       previews are exactly the automations the Brands > Usage circles count: the stored `counted`
       entries of the brand's usage doc (GET /api/dashboard/brand-matrix), their campaigns read once
       by id; the grouping, the status filter and the language pick are journeyPreview.mjs.
       Read-only: no server change; the reads apply the user's list permissions as everywhere else. -->
  <section class="journey-preview" data-cy="journey-preview">
    <!-- Fork (page model 2, the user 2026-12-02) -- THE page header (components/PageHead.vue). -->
    <page-head>
      <template #title>
        <router-link :to="{ name: 'brands' }">{{ $t('brands.title') }}</router-link>
        /
        <!-- Under a glyph's brand, the title is the way back to the global selection. -->
        <router-link v-if="$route.query.brand" :to="{ name: 'journeyPreview' }" data-cy="journey-all">
          {{ $t('journeyPreview.title') }}
        </router-link>
        <template v-else>{{ $t('journeyPreview.title') }}</template>
        <span v-if="sections.length === 1"> / {{ sections[0].label }}</span>
      </template>
      <!-- At the right of the title row: the Status filter (as wide as its longest option,
           v-option-width), then Light / Dark (Gmail-style) / Dark (Outlook-style) for every card
           (PreviewScheme.vue). -->
      <template #end>
        <div v-if="sections.length" class="page-toolbar">
          <b-field :label="$t('journeyPreview.status')" label-position="on-border">
            <b-select v-option-width v-model="status" data-cy="journey-status">
              <option v-for="f in statusFilters" :key="f.value" :value="f.value">{{ $t(f.label) }}</option>
            </b-select>
          </b-field>
        </div>
        <preview-scheme v-if="sections.length" v-model="scheme" />
      </template>
    </page-head>

    <b-loading v-if="loading" active :is-full-page="false" />

    <p v-if="!loading && !sections.length" class="has-text-grey" data-cy="journey-empty">{{ $t('journeyPreview.empty') }}</p>

    <!-- Every brand of the global brand selection (and the navbar launch filter), stacked; the
         Usage glyph links to a brand's section by its anchor. -->
    <section v-for="b in sections" :id="`journey-brand-${b.slug}`" :key="b.slug" class="jp-brand"
      :data-cy="`journey-brand-${b.slug}`">
    <h2 v-if="sections.length > 1" class="title is-5 jp-brand-title">{{ b.label }}</h2>
    <div class="jp-columns" :class="{ 'jp-split': split }" data-cy="journey-columns">
      <div v-for="g in b.columns" :key="g.family" :class="['jp-series', `jp-${g.family}`]"
        :data-cy="`journey-${g.family}`">
        <div class="bu-guide-head">
          <h4 class="bu-guide-title">{{ $t(g.title) }}</h4>
          <p class="bu-guide-subtitle">{{ $t(g.subtitle) }}</p>
        </div>
        <ol class="jp-steps">
          <li v-for="s in g.steps" :key="s.days" class="jp-step" :data-cy="`journey-${g.family}-${s.days}`">
            <div class="jp-step-head">
              <span class="bu-guide-day" :aria-label="`${$t('dashboard.usage.guideDay')} ${s.label}`" :title="s.hover || null">
                <small>{{ $t('dashboard.usage.guideDay') }}</small>{{ s.label }}
              </span>
              <p class="bu-guide-step-title">{{ s.primary }}<span v-if="s.secondary" class="bu-guide-step-sub">{{ s.secondary }}</span></p>
            </div>
            <!-- Integrations CAMPAIGN-GROUP-MANAGE-SPEC D5 -- the shared card (subject — preheader,
                 visual direction, name + ID, the rendered email); this page's extras in its slot. -->
            <preview-card v-if="s.preview && s.preview.campaign" :campaign="s.preview.campaign" :scale="scale"
              :scheme="scheme">
              <!-- USAGE-PREVIEW-LANG-SPEC D4: under All, the step's other languages. -->
              <p v-if="s.preview.otherLangs" class="jp-meta" data-cy="journey-other-langs">
                {{ $t('journeyPreview.otherLangs', { n: s.preview.otherLangs }) }}
              </p>
              <p v-if="s.preview.others" class="jp-meta has-text-warning-dark">
                {{ $t('journeyPreview.others', { n: s.preview.others }) }}
              </p>
            </preview-card>
            <!-- No campaign: the guide's own description, so the page still reads as the guide.
                 D4: under a language with entries but none covering it, "None in this language"
                 above it -- never an English fallback. -->
            <div v-else class="jp-placeholder" :title="$t('journeyPreview.noCampaign')">
              <p v-if="s.preview && s.preview.noneInLang" class="jp-meta has-text-weight-semibold"
                data-cy="journey-none-in-lang">
                {{ $t('journeyPreview.noneInLang') }}
              </p>
              <p v-if="s.quote" class="bu-guide-quote">“{{ s.quote }}”</p>
              <p class="bu-guide-body">{{ s.body }}</p>
            </div>
          </li>
        </ol>
      </div>
    </div>
    </section>
  </section>
</template>

<script>
import Vue from 'vue';
import { mapGetters } from 'vuex';
import { brandLabelOf, filterBrandRows, filterRowsByLaunch } from '../brandScope.mjs'; // eslint-disable-line import/extensions
import { guideColumnsFit } from '../brandUsage.mjs'; // eslint-disable-line import/extensions
import {
  PREVIEW_SCHEME_PREF, STATUS_FILTERS, frameScale, journeyColumns, previewIds, schemeOf, usageBrands,
} from '../journeyPreview.mjs'; // eslint-disable-line import/extensions
import PreviewCard from '../components/PreviewCard.vue';
import PreviewScheme from '../components/PreviewScheme.vue';

export default Vue.extend({
  components: { PreviewCard, PreviewScheme },

  data() {
    return {
      loading: false,
      // GET /api/dashboard/brand-matrix rows (the user's permitted brands) and every brand's
      // counted campaigns by id (read once, so a brand-selector change needs no re-read).
      rows: [],
      campaignsById: new Map(),
      // USAGE-PREVIEW-LANG D3: the status dropdown -- local state, default All, not in the query.
      status: 'all',
      statusFilters: STATUS_FILTERS,
      // The cards' colour scheme: the stored choice (the switch stores a change).
      scheme: schemeOf(this.$utils.getPref(PREVIEW_SCHEME_PREF)),
      // The three series side by side (guideColumnsFit) or stacked; the measured column width.
      split: true,
      columnWidth: 0,
    };
  },

  computed: {
    ...mapGetters(['langEffective', 'brandSelection', 'launch', 'brandHealth']),

    // The brands shown: the Usage glyph's ?brand= (that brand alone -- the glyph is the brand
    // filter); else those with a usage doc narrowed by the global brand selection and the launch
    // filter exactly as the Brands page's tables are; sorted by label.
    sections() {
      const labels = this.$store.state.brandRows;
      const withUsage = new Set(usageBrands(this.rows));
      const rows = this.rows.filter((r) => r && withUsage.has(r.brand));
      const picked = rows.filter((r) => r.brand === this.$route.query.brand);
      const scoped = picked.length ? picked
        : filterRowsByLaunch(filterBrandRows(rows, this.brandSelection), this.launch, (r) => r.brand, this.brandHealth);
      return scoped
        .map((r) => ({ slug: r.brand, label: brandLabelOf(r.brand, labels), usage: r.usage }))
        .sort((x, y) => x.label.localeCompare(y.label, 'en', { sensitivity: 'base' }) || x.slug.localeCompare(y.slug))
        .map((x) => ({
          ...x,
          columns: journeyColumns(x.usage, this.campaignsById, { lang: this.langEffective, status: this.status }, (k, p) => this.$t(k, p)),
        }));
    },

    // The card's scale (PreviewCard.vue takes the scaled box from it).
    scale() {
      return frameScale(this.columnWidth);
    },
  },

  methods: {
    // D3: the usage docs, then every brand's counted campaigns in one read (subject, attribs,
    // tags, updated_at, name). An id the read does not return is dropped by stepCell.
    fetchAll() {
      this.loading = true;
      this.$api.getDashboardBrandMatrix({}).then((data) => {
        this.rows = data && Array.isArray(data.rows) ? data.rows : [];
        const ids = [...new Set(this.rows.flatMap((r) => (r && r.usage ? previewIds(r.usage) : [])))];
        if (!ids.length) {
          return null;
        }
        return this.$api.getCampaigns({ id: ids, per_page: 'all', no_body: true }).then((camps) => {
          const results = camps && Array.isArray(camps.results) ? camps.results : [];
          this.campaignsById = new Map(results.filter((c) => c && c.id != null).map((c) => [c.id, c]));
        });
      }).finally(() => {
        this.loading = false;
        this.queueMeasure();
      });
    },

    // A global brand or launch change while a glyph's ?brand= is in force drops it, so the page
    // follows the selector again (never stuck on the clicked brand).
    dropPickedBrand() {
      if (this.$route.query.brand) {
        this.$router.replace({ name: 'journeyPreview' });
      }
    },

    // The layout from the page's width (stacked under GUIDE_MIN_COLUMN x 3), then the column's
    // content width from the first rendering box (every column has the same width).
    measure() {
      if (!this.$el || !this.$el.clientWidth) {
        return;
      }
      this.split = guideColumnsFit(this.$el.clientWidth);
      this.$nextTick(() => {
        const box = this.$el && this.$el.querySelector('.jp-render-box');
        this.columnWidth = box ? box.clientWidth : 0;
      });
    },

    queueMeasure() {
      this.$nextTick(() => this.measure());
    },
  },

  watch: {
    // A filter, language or brand change shows other campaigns: re-measure their boxes.
    sections() {
      this.queueMeasure();
    },
    // The user's own picks only (the stored values), never the resolved getters, which also move
    // while the store loads and would drop the glyph's brand on a cold load.
    '$store.state.brandStored': 'dropPickedBrand',
    '$store.state.launchStored': 'dropPickedBrand',
  },

  mounted() {
    this.fetchAll();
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
