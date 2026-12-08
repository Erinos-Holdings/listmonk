<template>
  <!-- Fork (integrations listmonk/DOC-CALLOUTS-SPEC D8, D11, D12) -- the Documentation page's Call-outs tab:
       the middle pane of DocPage's three columns, where the article frame sits on the other tabs
       (the groups are DocPage's contents column; the Ask column stays). The scope line, the View
       filter with its counts, Publish approvals (deciders only), then the entries grouped; the root
       is the pane's scroll box (DocPage draws its fades and tracks the current group). Every rule
       is docCallouts.mjs; every state is the server's (GET /api/docs/callouts). -->
  <div class="doc-callouts" :class="{ 'has-end-room': shownGroups.length > 1 }" data-cy="doc-callouts">
    <!-- The scope line, the View filter and Publish stay pinned at the pane's top while the
         call-outs scroll under them (the user 2026-12-07); DocPage offsets its group scrolling,
         current group and top fade by this head's height. A direct child of the scroll box, so it
         stays pinned through the end room too. -->
    <div class="doc-callouts-head" data-cy="callouts-head">
      <p class="doc-callouts-scope" data-cy="callouts-scope">
        {{ $t('callouts.scope', scope) }}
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
    </div>
    <div class="doc-callouts-inner">

      <p v-if="!shown.length" class="doc-callouts-empty">{{ $t('callouts.empty') }}</p>

      <section v-for="g in shownGroups" :id="`group-${g.key}`" :key="g.key" class="doc-callouts-group"
        :data-cy="`callouts-group-${g.key}`">
        <h3>{{ g.title }}</h3>
        <!-- Each card numbered within its group in the current view (the user 2026-12-07), for
             context while scrolling. -->
        <article v-for="(e, i) in entriesOf(g)" :key="e.key" class="doc-callout" :data-cy="`callout-${e.key}`">
          <p class="doc-callout-pos" :data-cy="`callout-pos-${e.key}`">
            {{ $t('callouts.position', { n: i + 1, total: entriesOf(g).length }) }}
          </p>
          <h4>{{ e.title }}</h4>
          <p class="doc-callout-where">
            <router-link v-if="route(e)" :to="route(e)" :data-cy="`callout-link-${e.key}`">
              {{ whereOf(e) }}
            </router-link>
            <span v-else>{{ whereOf(e) }}</span>
          </p>
          <p class="doc-callout-context">{{ e.context }}</p>
          <blockquote :class="['doc-callout-quote', { 'is-red': e.red && !isPublishedView }]">{{ e.quote }}</blockquote>
          <p class="doc-callout-accept">
            <b>{{ $t(isPublishedView ? 'callouts.acceptMeant' : 'callouts.acceptMeans') }}</b> {{ e.accept }}
          </p>

          <!-- D12: a published entry is read-only for everyone -- who published it and when, no pill,
               no controls. -->
          <p v-if="isPublishedView" class="doc-callout-state is-published" :data-cy="`callout-published-${e.key}`">
            {{ $t('callouts.publishedBy', { name: e.by, date: when(e.at) }) }}
          </p>
          <p v-else :class="['doc-callout-state', `is-${e.state}`]" :data-cy="`callout-state-${e.key}`">
            <span v-if="e.state === 'accepted'">{{ $t('callouts.acceptedBy', { name: e.state_by }) }}</span>
            <span v-else>{{ $t(stateLabels[e.state]) }}</span>
          </p>

          <div v-if="controls" class="bu-decision-controls doc-callout-controls">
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
  NOTE_MAX, PUBLISHED_VIEW, VIEWS, entryControls, filterEntries, historyLines, initialView, noteReady, pageName,
  publishDisabled, publishItems, queued, scopeCounts, showControls, viewCounts,
} from '../docCallouts.mjs'; // eslint-disable-line import/extensions
import { formatMountain } from '../mountainTime.mjs'; // eslint-disable-line import/extensions
import { docPage } from '../docsLibrary.mjs'; // eslint-disable-line import/extensions
import { sourceRoute } from '../docsAsk.mjs'; // eslint-disable-line import/extensions

export default Vue.extend({
  props: {
    // The GET /api/docs/callouts body.
    data: { type: Object, required: true },
    // The View filter's choice: DocPage owns it (its contents column greys by it) and keeps it in the
    // browser tab; a press here emits `view`.
    view: { type: String, required: true },
  },

  data() {
    return {
      views: VIEWS,
      viewLabels: {
        needs: 'callouts.viewNeeds',
        accepted: 'callouts.viewAccepted',
        modify: 'callouts.viewModify',
        all: 'callouts.viewAll',
        published: 'callouts.viewPublished',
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

    // D12: an entry's controls -- a decider's, never in the Published view.
    controls() {
      return entryControls(this.data, this.view);
    },

    isPublishedView() {
      return this.view === PUBLISHED_VIEW;
    },

    counts() {
      return viewCounts(this.data.counts);
    },

    scope() {
      return scopeCounts(this.data.counts);
    },

    publishOff() {
      return publishDisabled(this.data.counts);
    },

    shown() {
      return filterEntries(this.data.entries, this.view, this.data.published);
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
      this.$emit('view', initialView(v));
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

    // A publish time, US Mountain.
    when(at) {
      return formatMountain(at);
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
