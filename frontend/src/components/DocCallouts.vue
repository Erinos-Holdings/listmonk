<template>
  <!-- Fork (integrations listmonk/DOC-CALLOUTS-SPEC D8) -- the Documentation page's Call-outs tab: ONE
       column (no contents column, no Ask column). The scope line, the View filter with its counts,
       Publish approvals (deciders only), the contents by group, then the entries grouped. Every rule
       is docCallouts.mjs; every state is the server's (GET /api/docs/callouts). -->
  <div class="doc-callouts" data-cy="doc-callouts">
    <div class="doc-callouts-inner">
      <p class="doc-callouts-scope" data-cy="callouts-scope">
        {{ $t('callouts.scope', {
          total: data.counts.total,
needs: data.counts.needs_attention,
accepted: data.counts.accepted,
          modify: data.counts.modify,
published: data.counts.published,
        }) }}
      </p>

      <div class="doc-callouts-bar">
        <b-field class="segmented" :label="$t('callouts.view')" horizontal data-cy="callouts-view">
          <b-radio-button v-for="v in views" :key="v" :value="view" :native-value="v" name="callouts-view"
            size="is-small" type="is-primary" :data-cy="`callouts-view-${v}`" @input="setView">
            {{ $t(viewLabels[v], { n: counts[v] }) }}
          </b-radio-button>
        </b-field>
        <b-button v-if="canDecide" type="is-primary" size="is-small" :disabled="publishOff || busy"
          data-cy="callouts-publish" @click="confirming = true">
          {{ $t('callouts.publish', { n: counts.accepted }) }}
        </b-button>
      </div>

      <nav class="doc-callouts-contents" :aria-label="$t('callouts.contents')" data-cy="callouts-contents">
        <p class="doc-toc-title">{{ $t('callouts.contents') }}</p>
        <ul>
          <li v-for="g in contents" :key="g.key" :class="{ 'is-grey': !g.shown }">
            <a v-if="g.shown" :href="`#${g.anchor}`" :data-cy="`callouts-toc-${g.key}`"
              @click.prevent="scrollTo(g.anchor)">{{ g.title }}</a>
            <span v-else :data-cy="`callouts-toc-${g.key}`">{{ g.title }}</span>
            <span class="doc-callouts-count">{{ $t('callouts.groupCount', { n: g.needs, total: g.total }) }}</span>
          </li>
        </ul>
      </nav>

      <p v-if="!shown.length" class="doc-callouts-empty">{{ $t('callouts.empty') }}</p>

      <section v-for="g in shownGroups" :id="`group-${g.key}`" :key="g.key" class="doc-callouts-group"
        :data-cy="`callouts-group-${g.key}`">
        <h3>{{ g.title }}</h3>
        <article v-for="e in entriesOf(g)" :key="e.key" class="doc-callout" :data-cy="`callout-${e.key}`">
          <h4>{{ e.title }}</h4>
          <p class="doc-callout-where">
            <router-link v-if="route(e)" :to="route(e)" :data-cy="`callout-link-${e.key}`">
              {{ whereOf(e) }}
            </router-link>
            <span v-else>{{ whereOf(e) }}</span>
          </p>
          <p class="doc-callout-context">{{ e.context }}</p>
          <blockquote :class="['doc-callout-quote', { 'is-red': e.red }]">{{ e.quote }}</blockquote>
          <p class="doc-callout-accept"><b>{{ $t('callouts.acceptMeans') }}</b> {{ e.accept }}</p>
          <p v-if="e.gates.length" class="doc-callout-gates">
            {{ $t('callouts.gates', { gates: e.gates.join(', ') }) }}
          </p>

          <p :class="['doc-callout-state', `is-${e.state}`]" :data-cy="`callout-state-${e.key}`">
            <span v-if="e.state === 'accepted'">{{ $t('callouts.acceptedBy', { name: e.state_by }) }}</span>
            <span v-else>{{ $t(stateLabels[e.state]) }}</span>
          </p>

          <div v-if="canDecide" class="bu-decision-controls doc-callout-controls">
            <template v-if="e.state === 'accepted'">
              <b-button size="is-small" :disabled="busy" :data-cy="`callout-undo-${e.key}`"
                @click="act(e, 'unaccept')">
                {{ $t('callouts.undo') }}
              </b-button>
            </template>
            <b-field v-else :key="`${e.key}-${rev}`" class="segmented bu-decision-toggle"
              :data-cy="`callout-toggle-${e.key}`">
              <b-radio-button :value="pressed(e)" native-value="accept" :name="`callout-${e.key}`"
                size="is-small" type="is-primary" :disabled="busy" :data-cy="`callout-accept-${e.key}`"
                @input="act(e, 'accept')">
                {{ $t('callouts.accept') }}
              </b-radio-button>
              <b-radio-button :value="pressed(e)" native-value="modify" :name="`callout-${e.key}`"
                size="is-small" type="is-primary" :disabled="busy" :data-cy="`callout-modify-${e.key}`"
                @input="openNote(e, 'modify')">
                {{ $t('callouts.modify') }}
              </b-radio-button>
            </b-field>
            <b-button v-if="!(editing && editing.key === e.key)" size="is-small" type="is-text"
              :disabled="busy" :data-cy="`callout-comment-${e.key}`" @click="openNote(e, 'comment')">
              {{ $t('callouts.addComment') }}
            </b-button>
            <template v-if="editing && editing.key === e.key">
              <b-input v-model="note" type="textarea" :maxlength="noteMax" rows="3"
                :placeholder="$t(editing.action === 'modify' ? 'callouts.modifyPlaceholder' : 'callouts.commentPlaceholder')"
                :data-cy="`callout-note-${e.key}`" />
              <div class="buttons mt-1">
                <b-button size="is-small" type="is-primary" :loading="busy" :disabled="!ready || busy"
                  :data-cy="`callout-save-${e.key}`" @click="act(e, editing.action)">
                  {{ $t('callouts.save') }}
                </b-button>
                <b-button size="is-small" :disabled="busy" @click="closeNote">{{ $t('callouts.cancel') }}</b-button>
              </div>
            </template>
          </div>

          <details class="bu-decision-history" :data-cy="`callout-history-${e.key}`">
            <summary>{{ $t('callouts.history', { n: e.history.length }) }}</summary>
            <ol>
              <li v-for="(h, hi) in history(e)" :key="hi" :class="{ 'bu-decision-voided': h.earlier }">
                {{ h.key ? $t(h.key, h.params) : h.line }} · {{ h.date }}
                <span v-if="h.earlier"> {{ $t('callouts.earlier') }}</span>
              </li>
            </ol>
          </details>
        </article>
      </section>
    </div>

    <b-modal scroll="keep" :aria-modal="true" :active.sync="confirming" :width="700">
      <div class="modal-card doc-callouts-confirm" data-cy="callouts-confirm">
        <header class="modal-card-head">
          <p class="modal-card-title">{{ $t('callouts.publishTitle') }}</p>
        </header>
        <section class="modal-card-body">
          <p>{{ $t('callouts.publishIntro') }}</p>
          <ul>
            <li v-for="e in queuedEntries" :key="e.key">
              <b>{{ e.title }}</b>
              <p>{{ e.accept }}</p>
            </li>
          </ul>
        </section>
        <footer class="modal-card-foot">
          <b-button @click="confirming = false">{{ $t('callouts.cancel') }}</b-button>
          <b-button type="is-primary" :loading="busy" :disabled="busy || !queuedEntries.length"
            data-cy="callouts-publish-confirm" @click="publish">
            {{ $t('callouts.publishConfirm') }}
          </b-button>
        </footer>
      </div>
    </b-modal>
  </div>
</template>

<script>
import Vue from 'vue';
import {
  NOTE_MAX, VIEWS, VIEW_PREF, filterEntries, groupContents, historyLines, initialView, noteReady, pageName,
  publishDisabled, publishItems, queued, showControls, viewCounts,
} from '../docCallouts.mjs'; // eslint-disable-line import/extensions
import { docPage } from '../docsLibrary.mjs'; // eslint-disable-line import/extensions
import { sourceRoute } from '../docsAsk.mjs'; // eslint-disable-line import/extensions
import { readPane, writePane } from '../paneState.mjs'; // eslint-disable-line import/extensions
import { sessionStore } from '../brandMatrix.mjs'; // eslint-disable-line import/extensions

export default Vue.extend({
  props: {
    // The GET /api/docs/callouts body.
    data: { type: Object, required: true },
  },

  data() {
    return {
      view: initialView(readPane(sessionStore(window), VIEW_PREF)),
      views: VIEWS,
      viewLabels: {
        needs: 'callouts.viewNeeds', accepted: 'callouts.viewAccepted', modify: 'callouts.viewModify', all: 'callouts.viewAll',
      },
      stateLabels: {
        'needs-attention': 'callouts.stateNeeds', accepted: 'callouts.stateAccepted', modify: 'callouts.stateModify',
      },
      busy: false,
      editing: null,
      note: '',
      noteMax: NOTE_MAX,
      confirming: false,
      // Redraws the toggles from the stored state after a press (a refused press never stays blue).
      rev: 0,
    };
  },

  computed: {
    canDecide() {
      return showControls(this.data);
    },

    counts() {
      return viewCounts(this.data.counts);
    },

    publishOff() {
      return publishDisabled(this.data.counts);
    },

    contents() {
      return groupContents(this.data.groups, this.data.entries, this.view);
    },

    shown() {
      return filterEntries(this.data.entries, this.view);
    },

    shownGroups() {
      return (this.data.groups || []).filter((g) => this.shown.some((e) => e.group === g.key));
    },

    queuedEntries() {
      return queued(this.data.entries);
    },

    ready() {
      return noteReady(this.note);
    },
  },

  methods: {
    setView(v) {
      this.view = initialView(v);
      writePane(sessionStore(window), VIEW_PREF, this.view);
    },

    entriesOf(g) {
      return this.shown.filter((e) => e.group === g.key);
    },

    // The article opened at the call-out inside the app (the owning tab; the frame scrolls to it).
    route(e) {
      return sourceRoute(e.page, `callout-${e.key}`);
    },

    whereOf(e) {
      const d = docPage(e.page);
      const name = pageName(e, d ? this.$t(d.label) : '');
      return e.section ? `${name} › ${e.section}` : name;
    },

    // The toggle shows Modify pressed while the call-out is awaiting us; nothing otherwise.
    pressed(e) {
      if (this.editing && this.editing.key === e.key && this.editing.action === 'modify') {
        return 'modify';
      }
      return e.state === 'modify' ? 'modify' : null;
    },

    history(e) {
      return historyLines(e.history);
    },

    scrollTo(anchor) {
      const el = this.$el.querySelector(`#${anchor}`);
      if (el) {
        el.scrollIntoView();
      }
    },

    openNote(e, action) {
      this.editing = { key: e.key, action };
      this.note = '';
    },

    closeNote() {
      this.editing = null;
      this.note = '';
      this.rev += 1;
    },

    // One action. The POST returns the GET body; a 409 (the call-out changed, or its state did)
    // reloads the GET and says why.
    act(e, action) {
      if (this.busy) {
        return;
      }
      const withNote = action === 'modify' || action === 'comment';
      if (withNote && !this.ready) {
        return;
      }
      this.busy = true;
      const body = { hash: e.hash, action };
      if (withNote) {
        body.note = this.note.trim();
      }
      this.$api.postDocCallout(e.key, body).then((v) => {
        this.$emit('update', v);
        this.closeNote();
      }).catch((err) => this.refused(err)).finally(() => {
        this.busy = false;
        this.rev += 1;
      });
    },

    publish() {
      if (this.busy) {
        return;
      }
      this.busy = true;
      this.$api.publishDocCallouts(publishItems(this.data.entries)).then((v) => {
        this.confirming = false;
        this.$utils.toast(this.$t('callouts.publishedToast'));
        this.$emit('update', v);
      }).catch((err) => {
        this.confirming = false;
        this.refused(err);
      }).finally(() => {
        this.busy = false;
      });
    },

    refused(err) {
      const res = err && err.response;
      const msg = res && res.data && res.data.message;
      if (res && res.status === 409) {
        this.$utils.toast(msg || this.$t('callouts.changed'), 'is-danger');
        this.closeNote();
        this.$emit('reload');
        return;
      }
      this.$utils.toast(msg || String(err), 'is-danger');
    },
  },
});
</script>
