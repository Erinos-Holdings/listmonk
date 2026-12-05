<template>
  <!-- Fork (the documentation library in the app; user 2026-11-30) -- a roster page opened from the
       left navigation shows inside the app, so the navbar and its brand/language/tag selections
       stay in place. The page itself is the static file the server serves at /admin/docs/:page
       (cmd/handlers.go AdminDoc), same origin, so the login carries into the frame. A <doc-link>
       elsewhere still opens the bare page in a new tab. -->
  <!-- The contents column (user 2026-12-04): every roster page, then the upstream manual, listed
       beside the page for as long as the library is open -- the left navigation carries one
       Documentation item only. The selected entry takes the page's own paper colour and accent and
       breaks the divider, so it reads as joined to the page on its right (style.scss, "Documentation
       library"). -->
  <!-- integrations DOCS-ASK-SPEC §3.4: three columns -- the contents, the page (flex), and "Ask the
       docs" on the right: the prompt fixed at the top, the answer scrolling in the middle, the
       Sources pinned at the bottom; fades on both scrolling panes. Hidden below 1280px. -->
  <section class="doc-page">
    <nav class="doc-toc" :aria-label="$t('docs.title')" data-cy="doc-toc">
      <p class="doc-toc-title">{{ $t('docs.title') }}</p>
      <ul>
        <template v-for="d in docPages">
          <li :key="d.slug">
            <router-link :to="{ name: 'doc', params: { slug: d.slug } }" :data-cy="`docs-${d.slug}`"
              :class="{ 'is-current': page && page.slug === d.slug, 'is-section': d.slug === analysisHub && onAnalysis }"
              :aria-current="page && page.slug === d.slug ? 'page' : null">
              {{ $t(d.label) }}
            </router-link>
            <!-- The analyses, by brand, under their hub -- open while the hub or one of them shows,
                 so the column stays short as analyses are added. The hub then reads as the section
                 (is-section) and the analysis as the current page. -->
            <ul v-if="d.slug === analysisHub && inAnalysis" class="doc-toc-sub" data-cy="doc-toc-analyses">
              <li v-for="g in analysisGroups" :key="g.brand">
                <p class="doc-toc-brand">{{ g.brand }}</p>
                <ul>
                  <li v-for="a in g.pages" :key="a.slug">
                    <router-link :to="{ name: 'doc', params: { slug: a.slug } }" :data-cy="`docs-${a.slug}`"
                      :class="{ 'is-current': page && page.slug === a.slug }"
                      :aria-current="page && page.slug === a.slug ? 'page' : null">
                      {{ a.title }}
                    </router-link>
                  </li>
                </ul>
              </li>
            </ul>
          </li>
          <!-- DOCS-ASK-SPEC §3.6: Analysis set apart -- the same divider as above the manual. -->
          <li v-if="d.slug === analysisHub" :key="`${d.slug}-rule`" class="doc-toc-rule" aria-hidden="true"
            data-cy="doc-toc-analysis-rule" />
        </template>
        <li class="doc-toc-rule" aria-hidden="true" />
        <li class="doc-toc-external">
          <a :href="externalDocs.href" target="_blank" rel="noopener noreferrer" data-cy="docs-listmonk">
            {{ $t(externalDocs.label) }}
          </a>
        </li>
      </ul>
    </nav>
    <iframe v-if="page" ref="frame" :key="page.slug" :src="src" :title="page.name" class="doc-frame"
      data-cy="doc-frame" @load="onLoad" />
    <aside class="doc-ask" :aria-label="$t('docs.askTitle')" data-cy="doc-ask">
      <form class="doc-ask-prompt" @submit.prevent="ask">
        <p class="doc-toc-title">{{ $t('docs.askTitle') }}</p>
        <b-field :message="$t('docs.askHint')">
          <b-input v-model="question" type="textarea" rows="3" :maxlength="maxQuestion" :has-counter="false"
            :placeholder="$t('docs.askPlaceholder')" :disabled="busy" data-cy="doc-ask-question"
            @keydown.native="onKey" />
        </b-field>
        <b-button native-type="submit" type="is-primary" :loading="busy" :disabled="busy || !question.trim()"
          data-cy="doc-ask-submit">
          {{ $t('docs.askButton') }}
        </b-button>
      </form>

      <div class="doc-ask-pane doc-ask-answer">
        <div ref="answer" class="doc-ask-scroll" data-cy="doc-ask-answer" @scroll="fade('answer')">
          <p v-if="busy" class="doc-ask-line">{{ $t('docs.askWorking') }}</p>
          <p v-else-if="!result" class="doc-ask-line">{{ $t('docs.askIntro') }}</p>
          <p v-else-if="result.kind === 'message'" class="doc-ask-line" data-cy="doc-ask-message">
            {{ $t(result.key) }}
          </p>
          <template v-else>
            <div v-if="result.discrepancies.length" class="doc-ask-disagree" data-cy="doc-ask-disagree">
              <p class="doc-ask-disagree-title">{{ $t('docs.askDisagree') }}</p>
              <div v-for="(d, i) in result.discrepancies" :key="i" class="doc-ask-disagree-item">
                <p>
                  <b>{{ $t('docs.askDocSide') }}</b>
                  <router-link v-if="route(d.doc)" :to="route(d.doc)" @click.native="openSource(d.doc)">
                    {{ docName(d.doc) }}
                  </router-link>
                  <span v-else>{{ docName(d.doc) }}</span>
                </p>
                <blockquote>{{ d.doc.quote }}</blockquote>
                <p><b>{{ $t('docs.askRunbookSide') }}</b> {{ d.runbook.breadcrumb }}</p>
                <blockquote>{{ d.runbook.quote }}</blockquote>
                <p class="doc-ask-note">{{ d.note }}</p>
              </div>
            </div>
            <!-- renderAnswer escapes every character of the model's text first (docsAsk.mjs, I7). -->
            <div class="doc-ask-text" data-cy="doc-ask-text" v-html="result.html" />
          </template>
        </div>
        <div class="matrix-fade doc-ask-fade-top" :class="{ 'is-on': fades.answer.top }" />
        <div class="matrix-fade doc-ask-fade-bottom" :class="{ 'is-on': fades.answer.bottom }" />
      </div>

      <div v-if="result && result.kind === 'ok'" class="doc-ask-pane doc-ask-sources" data-cy="doc-ask-sources">
        <div ref="sources" class="doc-ask-scroll" @scroll="fade('sources')">
          <p class="doc-toc-title">{{ $t('docs.askSources') }}</p>
          <p v-if="!result.sources.length" class="doc-ask-line">{{ $t('docs.askNoSource') }}</p>
          <ul v-else>
            <li v-for="(s, i) in result.sources" :key="i">
              <blockquote>{{ s.quote }}</blockquote>
              <template v-if="s.kind === 'doc'">
                <router-link v-if="route(s)" :to="route(s)" @click.native="openSource(s)">
                  {{ docName(s) }}
                </router-link>
                <span v-else>{{ docName(s) }}</span>
              </template>
              <span v-else>{{ $t('docs.askRunbookSource', { breadcrumb: s.breadcrumb }) }}</span>
            </li>
          </ul>
          <p v-if="result.runbookAsOf" class="doc-ask-asof">
            {{ $t('docs.askRunbookAsOf', { date: asOf(result.runbookAsOf) }) }}
          </p>
        </div>
        <div class="matrix-fade doc-ask-fade-top" :class="{ 'is-on': fades.sources.top }" />
        <div class="matrix-fade doc-ask-fade-bottom" :class="{ 'is-on': fades.sources.bottom }" />
      </div>
    </aside>
  </section>
</template>

<script>
import Vue from 'vue';
import {
  ANALYSIS_HUB, DOC_PAGES, EXTERNAL_DOCS, analysisGroups, analysisPage, docHref, docPage,
} from '../docsLibrary.mjs'; // eslint-disable-line import/extensions
import { docLinkAction } from '../docFrame.mjs'; // eslint-disable-line import/extensions
import {
  MAX_QUESTION, askOutcome, isCurrentSource, isSubmitKey, scrollFade, sourceRoute,
} from '../docsAsk.mjs'; // eslint-disable-line import/extensions
import { formatMountain } from '../mountainTime.mjs'; // eslint-disable-line import/extensions
import { askDocs } from '../api';

const LANG_RE = /^[a-z]{2}(-[A-Za-z]{2})?$/;

export default Vue.extend({
  data() {
    return {
      question: '',
      busy: false,
      // One question, one answer: the last outcome only (askOutcome), never a history.
      result: null,
      fades: { answer: { top: false, bottom: false }, sources: { top: false, bottom: false } },
      maxQuestion: MAX_QUESTION,
      seq: 0,
    };
  },

  computed: {
    // The contents column's entries (docsLibrary.mjs): the roster, then the upstream manual.
    docPages() {
      return DOC_PAGES;
    },

    externalDocs() {
      return EXTERNAL_DOCS;
    },

    analysisGroups() {
      return analysisGroups();
    },

    analysisHub() {
      return ANALYSIS_HUB;
    },

    // The page the address names -- a roster page or an analysis -- as { slug, name }, or null.
    page() {
      const { slug } = this.$route.params;
      const d = docPage(slug);
      if (d) {
        return { slug, name: this.$t(d.label) };
      }
      const a = analysisPage(slug);
      return a ? { slug, name: `${a.brand}: ${a.title}` } : null;
    },

    // An analysis is open (its hub is then the section, not the current page).
    onAnalysis() {
      return !!this.page && !!analysisPage(this.page.slug);
    },

    // The hub or an analysis is open: the analyses show under the hub.
    inAnalysis() {
      return this.onAnalysis || (!!this.page && this.page.slug === ANALYSIS_HUB);
    },

    // DOCS-ASK-SPEC §3.4 deep links: the route's hash (a section id) goes into the frame.
    src() {
      const { hash } = this.$route;
      return docHref(this.page.slug) + (/^#[A-Za-z0-9_-]+$/.test(hash || '') ? hash : '');
    },
  },

  watch: {
    page: {
      immediate: true,
      handler(p) {
        if (!p) {
          this.$router.replace({ name: '404_page' });
        }
      },
    },

    result() {
      this.$nextTick(() => {
        if (this.$refs.answer) {
          this.$refs.answer.scrollTop = 0;
        }
        this.fade('answer');
        this.fade('sources');
      });
    },
  },

  mounted() {
    window.addEventListener('resize', this.fadeAll);
  },

  beforeDestroy() {
    window.removeEventListener('resize', this.fadeAll);
  },

  methods: {
    // One question → one answer; a new question replaces the previous answer.
    async ask() {
      const q = this.question.trim();
      if (!q || this.busy) {
        return;
      }
      this.busy = true;
      this.result = null;
      this.seq += 1;
      const { seq } = this;
      const locale = (this.$i18n && this.$i18n.locale) || 'en';
      let data = null;
      let err = null;
      try {
        data = await askDocs(q, LANG_RE.test(locale) ? locale : 'en');
      } catch (e) {
        err = e;
      }
      if (seq !== this.seq) {
        return;
      }
      this.busy = false;
      this.result = askOutcome(data, err);
    },

    onKey(e) {
      if (isSubmitKey(e)) {
        e.preventDefault();
        this.ask();
      }
    },

    route(s) {
      return sourceRoute(s.slug, s.id);
    },

    // A source whose location is the one shown: the router ignores the click and the frame's src
    // does not change, so scroll the frame to the section (or its top) in place (R9).
    openSource(s) {
      const to = this.route(s);
      if (!isCurrentSource(to, this.$route)) {
        return;
      }
      try {
        const doc = this.$refs.frame.contentDocument;
        const el = to.hash ? doc.getElementById(to.hash.slice(1)) : null;
        if (el) {
          el.scrollIntoView();
        } else {
          doc.defaultView.scrollTo(0, 0);
        }
      } catch (e) {
        // The frame is not loaded (or not same-origin): nothing to scroll.
      }
    },

    // A doc source's name: the page's label (or the analysis' title), then the section heading.
    docName(s) {
      const d = docPage(s.slug);
      const a = analysisPage(s.slug);
      let name = s.slug;
      if (d) {
        name = this.$t(d.label);
      } else if (a) {
        name = a.title;
      }
      return s.heading && s.heading !== name ? `${name} — ${s.heading}` : name;
    },

    asOf(iso) {
      return formatMountain(iso);
    },

    fade(pane) {
      const { [pane]: el } = this.$refs;
      this.fades[pane] = el ? scrollFade(el) : { top: false, bottom: false };
    },

    fadeAll() {
      this.fade('answer');
      this.fade('sources');
    },

    // The frame's own links: another roster page or an admin screen goes through the router (the
    // address bar follows, and a screen never loads inside the frame); an outside link opens a new
    // tab; an in-page anchor is left to the frame.
    onLoad() {
      let doc;
      try {
        doc = this.$refs.frame.contentDocument;
      } catch (e) {
        return;
      }
      if (!doc) {
        return;
      }
      doc.addEventListener('click', (e) => {
        if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) {
          return;
        }
        const a = e.target.closest ? e.target.closest('a[href]') : null;
        if (!a) {
          return;
        }
        const act = docLinkAction(a.href, window.location.origin, a.getAttribute('href'), this.page && this.page.slug);
        if (act.kind === 'frame') {
          return;
        }
        e.preventDefault();
        if (act.kind === 'route') {
          this.$router.push(act.to);
        } else {
          window.open(act.href, '_blank', 'noopener');
        }
      });
    },
  },
});
</script>

<style scoped>
/* The page draws its own margins and background, so the library fills .main edge to edge (.main's
   30px padding; its slim bottom padding too) and the frame scrolls inside itself below the 4.5rem
   navbar. The contents and ask columns' look is style.scss's "Documentation library" block. */
.doc-page {
  display: flex;
  margin: -30px -30px -0.5rem;
  height: calc(100vh - 4.5rem);
}

.doc-frame {
  display: block;
  flex: 1 1 auto;
  min-width: 0;
  height: 100%;
  border: 0;
}
</style>
