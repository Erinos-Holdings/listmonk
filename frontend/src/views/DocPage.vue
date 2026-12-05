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
  <section class="doc-page">
    <nav class="doc-toc" :aria-label="$t('docs.title')" data-cy="doc-toc">
      <p class="doc-toc-title">{{ $t('docs.title') }}</p>
      <ul>
        <li v-for="d in docPages" :key="d.slug">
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
        <li class="doc-toc-external">
          <a :href="externalDocs.href" target="_blank" rel="noopener noreferrer" data-cy="docs-listmonk">
            {{ $t(externalDocs.label) }}
          </a>
        </li>
      </ul>
    </nav>
    <iframe v-if="page" ref="frame" :key="page.slug" :src="src" :title="page.name" class="doc-frame"
      data-cy="doc-frame" @load="onLoad" />
  </section>
</template>

<script>
import Vue from 'vue';
import {
  ANALYSIS_HUB, DOC_PAGES, EXTERNAL_DOCS, analysisGroups, analysisPage, docHref, docPage,
} from '../docsLibrary.mjs'; // eslint-disable-line import/extensions
import { docLinkAction } from '../docFrame.mjs'; // eslint-disable-line import/extensions

export default Vue.extend({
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

    src() {
      return docHref(this.page.slug);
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
  },

  methods: {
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
   navbar. The contents column's look is style.scss's "Documentation library" block. */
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
