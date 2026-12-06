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
  <!-- integrations DOCS-ASK-SPEC §3.4, DOCS-ASK-V2-SPEC §3.4: three columns -- the contents, the page,
       and "Ask the docs" on the right at 60% of the page's width (5:3, the user 2026-12-06):
       the prompt pinned at the top; below it the answer and then its Sources, scrolling as one. The
       article and the answer each carry ~70px fades and the browser's own scrollbar, shown only
       when the pane overflows (the user 2026-12-06). Hidden below 1280px. -->
  <section class="doc-page">
    <nav class="doc-toc" :aria-label="$t('docs.title')" data-cy="doc-toc">
      <p class="doc-toc-title">{{ $t('docs.title') }}</p>
      <ul>
        <template v-for="d in docPages">
          <li :key="d.slug">
            <router-link :to="{ name: 'doc', params: { slug: d.slug } }" :data-cy="`docs-${d.slug}`"
              :data-label="$t(d.label)"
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
    <!-- The article scrolls inside its same-origin frame with the browser's own scrollbar: its fades
         are drawn over the frame, short of the bar, from the frame window's scroll/resize (onLoad). -->
    <div class="doc-frame-wrap">
      <iframe v-if="page" ref="frame" :key="page.slug" :src="src" :title="page.name" class="doc-frame"
        data-cy="doc-frame" @load="onLoad" />
      <div class="matrix-fade doc-fade-top" :class="{ 'is-on': scroll.article.fade.top }"
        :style="{ right: `${scroll.article.gutter}px` }" />
      <div class="matrix-fade doc-fade-bottom" :class="{ 'is-on': scroll.article.fade.bottom }"
        :style="{ right: `${scroll.article.gutter}px` }" />
    </div>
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
        <div ref="answer" class="doc-ask-scroll" data-cy="doc-ask-answer" @scroll="measure('answer')">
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
                <p>
                  <router-link v-if="appRoute(d.app.route)" :to="appRoute(d.app.route)">
                    {{ $t('docs.askAppSource', { where: appWhere(d.app) }) }}
                  </router-link>
                  <span v-else>{{ $t('docs.askAppSource', { where: appWhere(d.app) }) }}</span>
                </p>
                <blockquote>{{ d.app.quote }}</blockquote>
                <p class="doc-ask-note">{{ d.note }}</p>
              </div>
            </div>
            <!-- renderAnswer escapes every character of the model's text first (docsAsk.mjs, I7). -->
            <div class="doc-ask-text" data-cy="doc-ask-text" v-html="result.html" />
            <!-- The user 2026-12-06: the Sources follow the answer and scroll with it (only the
                 prompt stays pinned). -->
            <div class="doc-ask-sources" data-cy="doc-ask-sources">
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
                  <template v-else-if="s.kind === 'app'">
                    <router-link v-if="appRoute(s.route)" :to="appRoute(s.route)">
                      {{ $t('docs.askAppSource', { where: appWhere(s) }) }}
                    </router-link>
                    <span v-else>{{ $t('docs.askAppSource', { where: appWhere(s) }) }}</span>
                  </template>
                </li>
              </ul>
            </div>
          </template>
        </div>
        <div class="matrix-fade doc-fade-top" :class="{ 'is-on': scroll.answer.fade.top }"
          :style="{ right: `${scroll.answer.gutter}px` }" />
        <div class="matrix-fade doc-fade-bottom" :class="{ 'is-on': scroll.answer.fade.bottom }"
          :style="{ right: `${scroll.answer.gutter}px` }" />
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
  MAX_QUESTION, appRoute, appWhere, askOutcome, isCurrentSource, isSubmitKey, scrollFade, scrollGutter, sourceRoute,
} from '../docsAsk.mjs'; // eslint-disable-line import/extensions
import { askDocs } from '../api';

const LANG_RE = /^[a-z]{2}(-[A-Za-z]{2})?$/;

// A pane with nothing measured: no fades, no scrollbar.
const UNSCROLLED = () => ({ fade: { top: false, bottom: false }, gutter: 0 });

export default Vue.extend({
  data() {
    return {
      question: '',
      busy: false,
      // One question, one answer: the last outcome only (askOutcome), never a history.
      result: null,
      scroll: { article: UNSCROLLED(), answer: UNSCROLLED() },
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
        // A new frame: nothing measured until it loads.
        this.scroll.article = UNSCROLLED();
      },
    },

    result() {
      this.$nextTick(() => {
        if (this.$refs.answer) {
          this.$refs.answer.scrollTop = 0;
        }
        this.measure('answer');
      });
    },
  },

  mounted() {
    window.addEventListener('resize', this.measureAll);
  },

  beforeDestroy() {
    window.removeEventListener('resize', this.measureAll);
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

    // V2 D6: an in-app source's screen (an in-app path only, else null -- plain text).
    appRoute(r) {
      return appRoute(r);
    },

    appWhere(s) {
      return appWhere(s);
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

    // The scroll box of a pane: the answer and Sources scroll themselves; the article scrolls inside
    // its frame's document (same origin).
    scrollBox(pane) {
      if (pane !== 'article') {
        return this.$refs[pane] || null;
      }
      try {
        const doc = this.$refs.frame && this.$refs.frame.contentDocument;
        return doc ? (doc.scrollingElement || doc.documentElement) : null;
      } catch (e) {
        return null;
      }
    },

    // One measurement → the pane's fades, and the native scrollbar's width they stop short of.
    measure(pane) {
      const el = this.scrollBox(pane);
      if (!el) {
        this.scroll[pane] = UNSCROLLED();
        return;
      }
      const outer = pane === 'article' ? this.$refs.frame && this.$refs.frame.clientWidth : el.offsetWidth;
      this.scroll[pane] = { fade: scrollFade(el), gutter: scrollGutter(outer, el.clientWidth) };
    },

    // The article's eyebrow level with the side columns' titles (the user 2026-12-06): every library
    // page opens with <header><p class="eyebrow">, at the column titles' size, under its own 48px
    // header padding. The frame's header padding is set so the two text lines start at the same
    // height -- measured, line-height included -- and only inside the frame (a page opened on its own
    // keeps its padding).
    alignHeader(doc) {
      const header = doc.querySelector('header');
      const eyebrow = header && header.querySelector('.eyebrow');
      const title = this.$el.querySelector('.doc-toc .doc-toc-title');
      const { frame } = this.$refs;
      if (!eyebrow || !title || !frame) {
        return;
      }
      const textTop = (el, win) => {
        const cs = win.getComputedStyle(el);
        const lead = (parseFloat(cs.lineHeight) - parseFloat(cs.fontSize)) / 2;
        return el.getBoundingClientRect().top + (Number.isFinite(lead) ? lead : 0);
      };
      const want = textTop(title, window) - frame.getBoundingClientRect().top;
      const have = textTop(eyebrow, doc.defaultView) + (doc.scrollingElement ? doc.scrollingElement.scrollTop : 0);
      const pad = parseFloat(doc.defaultView.getComputedStyle(header).paddingTop) + (want - have);
      if (Number.isFinite(pad) && pad >= 0) {
        header.style.paddingTop = `${Math.round(pad)}px`;
      }
    },

    measureAll() {
      this.measure('article');
      this.measure('answer');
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
      this.alignHeader(doc);
      const win = doc.defaultView;
      if (win) {
        const onScroll = () => this.measure('article');
        win.addEventListener('scroll', onScroll, { passive: true });
        win.addEventListener('resize', onScroll);
      }
      this.measure('article');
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
   navbar. The columns' look (the 5:3 frame:ask ratio, the side columns' shared text offset, the
   fades and thumbs) is style.scss's "Documentation library" block. */
.doc-page {
  display: flex;
  margin: -30px -30px -0.5rem;
  height: calc(100vh - 4.5rem);
}

.doc-frame {
  display: block;
  width: 100%;
  height: 100%;
  border: 0;
}
</style>
