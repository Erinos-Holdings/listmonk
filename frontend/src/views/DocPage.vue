<template>
  <!-- Fork (the documentation library in the app; user 2026-11-30) -- a roster page opened from the
       left navigation shows inside the app, so the navbar and its brand/language/tag selections
       stay in place. The page itself is the static file the server serves at /admin/docs/:page
       (cmd/handlers.go AdminDoc), same origin, so the login carries into the frame. A <doc-link>
       elsewhere still opens the bare page in a new tab. -->
  <section class="doc-page">
    <iframe v-if="page" ref="frame" :key="page.slug" :src="src" :title="$t(page.label)" class="doc-frame"
      data-cy="doc-frame" @load="onLoad" />
  </section>
</template>

<script>
import Vue from 'vue';
import { docHref, docPage } from '../docsLibrary.mjs'; // eslint-disable-line import/extensions
import { docLinkAction } from '../docFrame.mjs'; // eslint-disable-line import/extensions

export default Vue.extend({
  computed: {
    page() {
      return docPage(this.$route.params.slug);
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
/* The page draws its own margins and background, so the frame fills .main edge to edge (.main's
   30px padding) and scrolls inside itself below the 4.5rem navbar. */
.doc-page {
  margin: -30px -30px -30px;
}

.doc-frame {
  display: block;
  width: 100%;
  height: calc(100vh - 4.5rem);
  border: 0;
}
</style>
