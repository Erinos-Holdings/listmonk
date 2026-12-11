<template>
  <!-- Fork (the documentation library in the app; user 2026-11-30) -- a roster page opened from the
       left navigation shows inside the app, so the navbar and its brand/language/tag selections
       stay in place. The page itself is the static file the server serves at /admin/docs/:page
       (cmd/handlers.go AdminDoc), same origin, so the login carries into the frame. A <doc-link>
       elsewhere still opens the bare page in a new tab. -->
  <!-- The contents column (user 2026-12-04): the current tab's pages (DOCS-TABS-SPEC D3), listed
       beside the page for as long as the library is open -- the left navigation carries one
       Documentation item only. The selected entry takes the page's own paper colour and accent and
       breaks the divider, so it reads as joined to the page on its right (style.scss, "Documentation
       library"). -->
  <!-- integrations DOCS-ASK-SPEC §3.4, DOCS-ASK-V2-SPEC §3.4: three columns -- the contents, the page,
       and "Ask the docs" on the right at half the page's width (2:1, the user 2026-12-06):
       the prompt pinned at the top; below it the answer and then its Sources, scrolling as one. The
       article and the answer each carry ~70px fades and the browser's own scrollbar, shown only
       when the pane overflows (the user 2026-12-06). Hidden below 1280px. -->
  <!-- integrations DOCS-TABS-SPEC D1-D3: the shared page header (title "Documentation", tabs Guides |
       Analysis) above the three columns. The tab comes from the address only (docTab) -- never stored
       -- so Back, reload and a shared link land on the right tab. -->
  <section class="doc-library">
    <page-head :title="$t('docs.title')" :value="tab" :tabs="tabs" data-cy="docs-head" @input="selectTab" />
    <!-- integrations listmonk/DOC-CALLOUTS-SPEC D11: the Call-outs tab (/documentation/callouts) uses the
         same three columns -- its groups in the contents column, its entries in the middle pane where
         the frame sits, and the same Ask column. Nothing renders until the GET says the tab shows. -->
    <div v-if="!onCallouts || calloutsShown" class="doc-page">
      <nav class="doc-toc" :aria-label="$t('docs.title')" data-cy="doc-toc">
        <!-- Guides: the guides A-Z, the divider, then the upstream manual (Guides only). -->
        <ul v-if="tab === 'guides'">
          <li v-for="d in guidePages" :key="d.slug">
            <router-link :to="{ name: 'doc', params: { slug: d.slug } }" :data-cy="`docs-${d.slug}`"
              :data-label="$t(d.label)"
              :class="{ 'is-current': page && page.slug === d.slug }"
              :aria-current="page && page.slug === d.slug ? 'page' : null">
              {{ $t(d.label) }}
            </router-link>
          </li>
          <li class="doc-toc-rule" aria-hidden="true" />
          <li class="doc-toc-external">
            <a :href="externalDocs.href" target="_blank" rel="noopener noreferrer" data-cy="docs-listmonk">
              {{ $t(externalDocs.label) }}
            </a>
          </li>
        </ul>
        <!-- Call-outs (DOC-CALLOUTS-SPEC D11): one entry per group, registry order, with `<needing
             attention> of <in group>`; a group with no entry in the current view is grey; the group whose
             heading last passed the pane's top is current (docCallouts.mjs::currentGroup). The entries
             wrap, so the column keeps the guides' reserved width (doc-toc-groups). -->
        <ul v-else-if="onCallouts" class="doc-toc-groups" data-cy="doc-toc-callouts">
          <li v-for="g in calloutsContents" :key="g.key">
            <a :href="`#${g.anchor}`" :data-cy="`callouts-toc-${g.key}`"
              :class="{ 'is-current': g.key === calloutsCurrent, 'is-grey': !g.shown }"
              :aria-current="g.key === calloutsCurrent ? 'location' : null"
              :aria-disabled="g.shown ? null : 'true'" @click.prevent="scrollToGroup(g)">
              {{ g.title }}
              <span class="doc-toc-count">{{ $t('callouts.groupCount', { n: g.needs, total: g.total }) }}</span>
            </a>
          </li>
        </ul>
        <!-- Analysis: the hub, then its analyses by brand, always expanded (the tab is the section).
             While an analysis is open the hub reads as the section (is-section). -->
        <ul v-else>
          <li>
            <router-link :to="{ name: 'doc', params: { slug: analysisHub } }" :data-cy="`docs-${analysisHub}`"
              :data-label="$t(hubPage.label)"
              :class="{ 'is-current': page && page.slug === analysisHub, 'is-section': onAnalysis }"
              :aria-current="page && page.slug === analysisHub ? 'page' : null">
              {{ $t(hubPage.label) }}
            </router-link>
            <ul class="doc-toc-sub" data-cy="doc-toc-analyses">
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
        </ul>
        <!-- One column width on every tab: the guides' labels, reserved (style.scss .doc-toc-reserve). -->
        <div v-for="d in guidePages" :key="`reserve-${d.slug}`" class="doc-toc-reserve" aria-hidden="true">
          {{ $t(d.label) }}
        </div>
      </nav>
    <!-- The article scrolls inside its same-origin frame with the browser's own scrollbar: its fades
         are drawn over the frame, short of the bar, from the frame window's scroll/resize (onLoad). -->
    <div class="doc-frame-wrap">
      <!-- D11: on Call-outs the pane is DocCallouts, scrolling itself under the same fades. -->
      <doc-callouts v-if="onCallouts" ref="callouts" :data="callouts" :view="calloutsView"
        @update="callouts = $event" @reload="loadCallouts" @view="setCalloutsView"
        @scroll.native="onCalloutsScrolled" />
      <iframe v-else-if="page" ref="frame" :key="page.slug" :src="src" :title="page.name" class="doc-frame"
        data-cy="doc-frame" @load="onLoad" />
      <!-- On Call-outs the top fade starts under the pinned head, never over it. -->
      <div class="matrix-fade doc-fade-top" :class="{ 'is-on': scroll.article.fade.top }"
        :style="{ right: `${scroll.article.gutter}px`, top: `${calloutsHead}px` }" />
      <div class="matrix-fade doc-fade-bottom" :class="{ 'is-on': scroll.article.fade.bottom }"
        :style="{ right: `${scroll.article.gutter}px` }" />
    </div>
    <aside class="doc-ask" :aria-label="$t('docs.askTitle')" data-cy="doc-ask">
      <form class="doc-ask-prompt" @submit.prevent="ask">
        <div class="doc-ask-head">
          <p class="doc-toc-title">{{ $t('docs.askTitle') }}</p>
          <button type="button" class="doc-ask-reset" :disabled="!question && !result && !busy"
            data-cy="doc-ask-reset" @click="resetAsk">
            {{ $t('docs.askReset') }}
          </button>
        </div>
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
          <!-- A message in place of an answer (not covered, unavailable, too long…) is red (the user
               2026-12-07); the intro and the working line are not. -->
          <p v-else-if="result.kind === 'message'" class="doc-ask-line is-alert" data-cy="doc-ask-message">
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
              <!-- DOCS-ASK-GROUNDING-SPEC D1: an ok outcome always has a source (askOutcome). -->
              <ul>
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
    </div>
  </section>
</template>

<script>
import Vue from 'vue';
import {
  ANALYSIS_HUB, EXTERNAL_DOCS, LAST_GUIDE_PREF, analysisGroups, analysisPage, docHref, docPage, docTab, guidePagesFor,
  guideTarget,
} from '../docsLibrary.mjs'; // eslint-disable-line import/extensions
import { readPane, writePane } from '../paneState.mjs'; // eslint-disable-line import/extensions
import { sessionStore } from '../brandMatrix.mjs'; // eslint-disable-line import/extensions
import { docLinkAction } from '../docFrame.mjs'; // eslint-disable-line import/extensions
import {
  MAX_QUESTION, appRoute, appWhere, askOutcome, clearAsk, isCurrentSource, isSubmitKey, loadAsk, saveAsk, scrollFade,
  scrollGutter, sourceRoute,
} from '../docsAsk.mjs'; // eslint-disable-line import/extensions
import {
  CALLOUTS_SLUG, VIEW_PREF, currentGroup, groupContents, initialView, tabShown,
} from '../docCallouts.mjs'; // eslint-disable-line import/extensions
import { loadPageState, savePageState } from '../pageState.mjs'; // eslint-disable-line import/extensions
import {
  DOCS_STATE, articleRestore, calloutsTop, isSectionHash, withArticle, withCalloutsTop, withLast,
} from '../docState.mjs'; // eslint-disable-line import/extensions
import { askDocs, getDocCallouts } from '../api';
import DocCallouts from '../components/DocCallouts.vue';

const LANG_RE = /^[a-z]{2}(-[A-Za-z]{2})?$/;

// A pane with nothing measured: no fades, no scrollbar.
const UNSCROLLED = () => ({ fade: { top: false, bottom: false }, gutter: 0 });

export default Vue.extend({
  components: { DocCallouts },

  data() {
    // The last question and answer of this browser tab (docsAsk.mjs::loadAsk): the view is rebuilt on
    // every source link, and the answer stays until the next question replaces it.
    const kept = loadAsk(sessionStore(window));
    return {
      question: kept ? kept.question : '',
      busy: false,
      // One question, one answer: the last outcome only (askOutcome), never a history.
      result: kept ? askOutcome(kept.data, null) : null,
      scroll: { article: UNSCROLLED(), answer: UNSCROLLED() },
      maxQuestion: MAX_QUESTION,
      seq: 0,
      // DOC-CALLOUTS-SPEC D8: GET /api/docs/callouts, loaded once with the page (null until it
      // answers; a failed read leaves the tab hidden).
      callouts: null,
      calloutsLoaded: false,
      // D8 View filter (kept in the browser tab); D11: owned here, since the contents column greys
      // the groups the view leaves empty.
      calloutsView: initialView(readPane(sessionStore(window), VIEW_PREF)),
      // D11: the contents column's current group (its key), from the pane's scroll.
      calloutsCurrent: null,
      // The pinned head's height on Call-outs (0 elsewhere): the top fade starts below it.
      calloutsHead: 0,
      // DOCS-PAGE-STATE-SPEC D5: the Call-outs pane's stored position is applied once, after the first
      // render of the loaded entries; its scroll is recorded only after that (never a 0 over it).
      calloutsRestored: false,
    };
  },

  computed: {
    // DOCS-TABS-SPEC D2: the tab the address names (never stored) -- 'guides' | 'analysis'.
    tab() {
      if (this.onCallouts) {
        return 'callouts';
      }
      return this.page ? docTab(this.page.slug) : null;
    },

    // DOC-CALLOUTS-SPEC D8: the Call-outs tab's address is /documentation/callouts (a reserved slug).
    onCallouts() {
      return this.$route.params.slug === CALLOUTS_SLUG;
    },

    // The tab shows only while something is left to adjudicate.
    calloutsShown() {
      return !!this.callouts && tabShown(this.callouts.counts);
    },

    // D11: the contents column's groups (D8's per-group counts and greying, unchanged).
    calloutsContents() {
      // D12: counts stay active-only; in the Published view a group with no published entry is grey.
      return this.callouts
        ? groupContents(this.callouts.groups, this.callouts.entries, this.calloutsView, this.callouts.published)
        : [];
    },

    tabs() {
      const out = [
        {
          value: 'guides', label: this.$t('docs.guides'), icon: 'book-open-outline', cy: 'docs-tab-guides',
        },
        {
          value: 'analysis', label: this.$t('docs.analysis'), icon: 'chart-line', cy: 'docs-tab-analysis',
        },
      ];
      if (this.calloutsShown) {
        out.push({
          value: 'callouts', label: this.$t('docs.callouts'), icon: 'message-alert-outline', cy: 'docs-tab-callouts',
        });
      }
      return out;
    },

    // The Guides tab's entries (docsLibrary.mjs): the roster minus the hub, A-Z.
    // A page marked `only` is listed for that username alone (the server refuses it to others).
    guidePages() {
      return guidePagesFor((this.$store.state.profile || {}).username);
    },

    hubPage() {
      return docPage(ANALYSIS_HUB);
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

    // DOCS-ASK-SPEC §3.4 deep links: the route's hash (a section id) goes into the frame.
    src() {
      const { hash } = this.$route;
      return docHref(this.page.slug) + (isSectionHash(hash) ? hash : '');
    },

    // DOCS-PAGE-STATE-SPEC D3: the Documentation location shown -- a guide, the hub, an analysis, or the
    // Call-outs tab once it shows -- or null (nothing shown yet, or about to leave).
    location() {
      if (this.onCallouts) {
        return this.calloutsShown ? CALLOUTS_SLUG : null;
      }
      return this.page ? this.page.slug : null;
    },
  },

  watch: {
    page: {
      immediate: true,
      handler(p) {
        if (this.onCallouts) {
          this.leaveEmptyCallouts();
        } else if (!p) {
          this.$router.replace({ name: '404_page' });
        } else if (docTab(p.slug) === 'guides') {
          // DOCS-TABS-SPEC D2: the Guides tab's target for the rest of this browser session.
          writePane(sessionStore(window), LAST_GUIDE_PREF, p.slug);
        }
        // A new frame: nothing measured until it loads.
        this.scroll.article = UNSCROLLED();
      },
    },

    // DOCS-PAGE-STATE-SPEC D3: every location shown is the one /documentation returns to.
    location: {
      immediate: true,
      handler(slug) {
        if (slug) {
          this.saveDocs(withLast(this.loadDocs(), slug));
        }
      },
    },

    // DOC-CALLOUTS-SPEC D8: a Publish that leaves nothing hides the tab and lands on Guides.
    calloutsShown() {
      this.leaveEmptyCallouts();
    },

    // D11: new entries or a new view re-measure the pane (its fades and current group).
    callouts() {
      this.afterCalloutsRender();
    },

    calloutsView() {
      this.afterCalloutsRender();
    },

    onCallouts() {
      this.afterCalloutsRender();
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

  created() {
    this.loadCallouts();
  },

  mounted() {
    window.addEventListener('resize', this.measureAll);
  },

  beforeDestroy() {
    window.removeEventListener('resize', this.measureAll);
  },

  methods: {
    // DOCS-TABS-SPEC D2: Guides opens the last guide viewed this session (guideTarget: else the first
    // guide), Analysis the hub, Call-outs its reserved slug (DOC-CALLOUTS-SPEC D8) -- the address
    // carries the tab.
    selectTab(t) {
      if (t === 'callouts') {
        this.$router.push({ name: 'doc', params: { slug: CALLOUTS_SLUG } });
        return;
      }
      const slug = t === 'analysis' ? ANALYSIS_HUB : guideTarget(readPane(sessionStore(window), LAST_GUIDE_PREF));
      this.$router.push({ name: 'doc', params: { slug } });
    },

    // DOC-CALLOUTS-SPEC D5/D8: the GET, once with the page (and again after a 409). A failed read
    // leaves the tab hidden.
    loadCallouts() {
      getDocCallouts().then((v) => {
        this.callouts = v;
      }).catch(() => {
        this.callouts = null;
      }).finally(() => {
        this.calloutsLoaded = true;
        this.leaveEmptyCallouts();
      });
    },

    setCalloutsView(v) {
      this.calloutsView = initialView(v);
      writePane(sessionStore(window), VIEW_PREF, this.calloutsView);
    },

    // D11: the Call-outs pane's scroll box (DocCallouts' root), or null off the tab.
    calloutsPane() {
      const c = this.onCallouts && this.$refs.callouts;
      return c ? c.$el : null;
    },

    // The pinned head's height (scope line, View filter, Publish): the pane's visible top is below it.
    calloutsHeadHeight(pane) {
      const head = pane && pane.querySelector('.doc-callouts-head');
      return head ? head.offsetHeight : 0;
    },

    // The shown groups' heading offsets inside the pane's scroll, in order, with their keys.
    groupTops(pane) {
      const base = pane.getBoundingClientRect().top - pane.scrollTop;
      return [...pane.querySelectorAll('[id^="group-"]')].map((el) => ({
        key: el.id.slice('group-'.length),
        top: Math.round(el.getBoundingClientRect().top - base),
      }));
    },

    // D11: the current group -- the last whose heading has passed the pane's top, else the first
    // (docCallouts.mjs::currentGroup). The pane's top is given a pixel's slack: a group scrolled to
    // from the contents lands exactly there, give or take a subpixel.
    trackCurrentGroup() {
      const pane = this.calloutsPane();
      if (!pane) {
        this.calloutsCurrent = null;
        return;
      }
      const tops = this.groupTops(pane);
      const i = currentGroup(tops.map((t) => t.top), pane.scrollTop + this.calloutsHeadHeight(pane) + 1);
      this.calloutsCurrent = i < 0 ? null : tops[i].key;
    },

    onCalloutsScroll() {
      this.measure('article');
      this.trackCurrentGroup();
    },

    // DOCS-PAGE-STATE-SPEC D5: the user's scroll of the pane is recorded -- only once the stored
    // position has been applied, so the first render can never record 0 over it.
    onCalloutsScrolled() {
      const pane = this.calloutsPane();
      if (pane && this.calloutsRestored) {
        this.saveDocs(withCalloutsTop(this.loadDocs(), pane.scrollTop));
      }
      this.onCalloutsScroll();
    },

    afterCalloutsRender() {
      this.$nextTick(() => {
        this.restoreCalloutsTop();
        this.onCalloutsScroll();
      });
    },

    // D5: once, after the first render of the loaded entries, the pane returns to its stored position
    // (calloutsTop: validated, else 0; the browser clamps one past the end).
    restoreCalloutsTop() {
      const pane = this.calloutsPane();
      if (this.calloutsRestored || !this.calloutsShown || !pane) {
        return;
      }
      this.calloutsRestored = true;
      pane.scrollTop = calloutsTop(this.loadDocs());
    },

    // DOCS-PAGE-STATE-SPEC D1: page.docs, read and written only through pageState.mjs.
    loadDocs() {
      return loadPageState(sessionStore(window), DOCS_STATE);
    },

    saveDocs(state) {
      savePageState(sessionStore(window), DOCS_STATE, state);
    },

    // D4: a framed article's sections as the kit built them (cmd/docs_sections.go): each
    // details.sec, identified by its <h2 id>.
    articleSections(doc) {
      return [...doc.querySelectorAll('details.sec')].map((d) => {
        const h2 = d.querySelector(':scope > summary > h2');
        return { d, id: h2 && h2.id ? h2.id : null };
      }).filter((s) => s.id);
    },

    // D4: what the article shows -- its open sections' ids and the frame's scroll position -- recorded
    // over this article's entry only (withArticle keeps every other one, last and Call-outs, I4).
    recordArticle(doc, slug) {
      const box = doc.scrollingElement || doc.documentElement;
      const open = this.articleSections(doc).filter((s) => s.d.open).map((s) => s.id);
      this.saveDocs(withArticle(this.loadDocs(), slug, { open, top: box ? box.scrollTop : 0 }));
    },

    // D6/D7/D8: without a #id link, open the stored sections that still exist, then set the stored
    // scroll position (articleRestore validates both; null -- a link, or nothing stored -- applies nothing).
    restoreArticle(doc, slug) {
      const sections = this.articleSections(doc);
      const r = articleRestore(this.loadDocs(), slug, sections.map((s) => s.id), this.$route.hash);
      if (!r) {
        return;
      }
      sections.forEach((s) => {
        if (r.open.includes(s.id)) {
          // eslint-disable-next-line no-param-reassign
          s.d.open = true;
        }
      });
      const box = doc.scrollingElement || doc.documentElement;
      if (box) {
        box.scrollTop = r.top;
      }
    },

    // D11: a group in the contents scrolls the pane to its heading (#group-<key>); a grey group has
    // no heading in the current view, so nothing moves.
    scrollToGroup(g) {
      const pane = this.calloutsPane();
      const t = pane && this.groupTops(pane).find((x) => x.key === g.key);
      if (t) {
        pane.scrollTop = t.top - this.calloutsHeadHeight(pane);
      }
    },

    // D8: the Call-outs address with nothing left to adjudicate lands on Guides.
    leaveEmptyCallouts() {
      if (this.onCallouts && this.calloutsLoaded && !this.calloutsShown) {
        this.$router.replace({ name: 'doc', params: { slug: guideTarget(readPane(sessionStore(window), LAST_GUIDE_PREF)) } });
      }
    },

    // One question → one answer; a new question replaces the previous answer.
    async ask() {
      const q = this.question.trim();
      if (!q || this.busy) {
        return;
      }
      this.busy = true;
      this.result = null;
      clearAsk(sessionStore(window));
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
      if (!err && data) {
        saveAsk(sessionStore(window), q, data);
      }
    },

    // Clears the question and the answer (and the saved copy a reload would restore). Bumping seq
    // drops an answer still in flight, so it cannot land after the reset.
    resetAsk() {
      this.seq += 1;
      this.busy = false;
      this.question = '';
      this.result = null;
      clearAsk(sessionStore(window));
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
          // Sections are collapsed by default (cmd/docs_sections.go): open the one holding the target.
          const sec = el.closest('details.sec');
          if (sec) {
            sec.open = true;
          }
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
    // its frame's document (same origin); on Call-outs the middle pane is DocCallouts' root (D11).
    scrollBox(pane) {
      if (pane !== 'article') {
        return this.$refs[pane] || null;
      }
      if (this.onCallouts) {
        return this.calloutsPane();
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
      const framed = pane === 'article' && !this.onCallouts;
      if (pane === 'article') {
        this.calloutsHead = framed ? 0 : this.calloutsHeadHeight(el);
      }
      const outer = framed ? this.$refs.frame && this.$refs.frame.clientWidth : el.offsetWidth;
      this.scroll[pane] = { fade: scrollFade(el), gutter: scrollGutter(outer, el.clientWidth) };
    },

    // The article's eyebrow level with the side columns' titles (the user 2026-12-06): every library
    // page opens with <header><p class="eyebrow">, at the column titles' size, under its own 48px
    // header padding. The frame's header padding is set so the two text lines start at the same
    // height -- measured, line-height included -- and only inside the frame (a page opened on its own
    // keeps its padding). The contents column has no title since the page header names the page
    // (DOCS-TABS-SPEC D1), so the reference is the Ask column's title, at the same column top; while
    // the Ask column is hidden (under 1280px) nothing is measured and the page keeps its padding.
    alignHeader(doc) {
      const header = doc.querySelector('header');
      const eyebrow = header && header.querySelector('.eyebrow');
      const title = this.$el.querySelector('.doc-ask .doc-toc-title');
      const { frame } = this.$refs;
      if (!eyebrow || !title || !title.offsetParent || !frame) {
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
      if (this.onCallouts) {
        this.trackCurrentGroup();
      }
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
      // DOCS-PAGE-STATE-SPEC D8, in order: align the header, restore (no #id: the stored sections,
      // then the scroll position), then listen -- so restoring re-records the same state and can never
      // record an empty one over it. A toggle (one section, or Expand all / Collapse all) and a scroll
      // record what the page shows (D4). `toggle` does not bubble, so it is caught on the way down.
      this.alignHeader(doc);
      const { slug } = this.page;
      this.restoreArticle(doc, slug);
      const record = () => this.recordArticle(doc, slug);
      doc.addEventListener('toggle', record, true);
      const win = doc.defaultView;
      if (win) {
        const onScroll = () => this.measure('article');
        win.addEventListener('scroll', onScroll, { passive: true });
        win.addEventListener('scroll', record, { passive: true });
        win.addEventListener('resize', onScroll);
      }
      // D6 (stage 4 R1): a #id link's result -- its section open, scrolled to -- is recorded here,
      // once, so it never depends on whether the kit's own scroll event lands before or after load.
      if (isSectionHash(this.$route.hash)) {
        record();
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
/* The page header sits in .main's padding like every page's (DOCS-TABS-SPEC D1); below it the
   columns draw their own margins and background, so they fill .main edge to edge (its 30px side
   padding; its slim bottom padding too) and the frame scrolls inside itself down to the window's
   edge (the 4.5rem navbar and .main's 30px top padding above). The columns' look (the 2:1 frame:ask
   ratio, the side columns' shared text offset, the fades and thumbs) is style.scss's
   "Documentation library" block. */
.doc-library {
  display: flex;
  flex-direction: column;
  margin-bottom: -0.5rem;
  height: calc(100vh - 4.5rem - 30px);
}

.doc-page {
  display: flex;
  flex: 1 1 auto;
  min-height: 0;
  margin: 0 -30px;
}

.doc-frame {
  display: block;
  width: 100%;
  height: 100%;
  border: 0;
}
</style>
