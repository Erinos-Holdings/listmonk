<template>
  <!-- Integrations CAMPAIGN-GROUP-ACTIONS-SPEC D4/D5 -- the group Start / Pause confirm, one component
       for both. Built from the refetched list (the parent); the state (groupActionState) is the
       snapshot taken when it opened, and the confirm sends exactly its eligible ids. Every decision is
       campaignGroups.mjs's; this template only lays it out. -->
  <div class="modal-card group-action-modal" data-cy="group-action-modal">
    <header class="modal-card-head">
      <p class="modal-card-title">
        {{ $t(action === 'pause' ? 'campaigns.group.pauseTitle' : 'campaigns.group.startTitle') }}
      </p>
    </header>
    <section class="modal-card-body">
      <p v-if="filterOn" class="has-text-grey" data-cy="group-filter-on">
        {{ $t('campaigns.group.filterOn') }}
      </p>
      <template v-if="action === 'start'">
        <p v-if="backlog" class="has-text-danger" data-cy="group-resume-backlog">
          {{ $t('campaigns.group.resumeBacklog') }}
        </p>
        <p v-for="(d, i) in duplicates" :key="`dup-${i}`" class="has-text-danger" data-cy="group-duplicate-lang">
          {{ $t('campaigns.group.duplicateLang', {
            a: d.a.name, b: d.b.name, lang: langText(d.lang), list: d.list.name,
          }) }}
        </p>
      </template>

      <!-- The result list, once confirmed (D4/D5). -->
      <div v-if="results" data-cy="group-results">
        <h5 class="title is-6">{{ $t('campaigns.group.results') }}</h5>
        <ul>
          <li v-for="r in results" :key="`r-${r.id}`" :data-cy="`group-result-${r.id}`">
            <strong>{{ nameOf(r.id) }}</strong> —
            <span v-if="r.ok" class="has-text-success">{{ $t(`campaigns.group.result.${outcomeOf(r)}`) }}</span>
            <span v-else class="has-text-danger">{{ r.message }}</span>
            <ul v-if="r.warnings.length" class="is-size-7 has-text-grey">
              <li v-for="(w, i) in r.warnings" :key="`w-${r.id}-${i}`">{{ w }}</li>
            </ul>
          </li>
        </ul>
      </div>

      <template v-else>
        <p v-if="!sections.will.length && !sections.blocked.length" data-cy="group-nothing">
          {{ $t('campaigns.group.nothingToDo') }}
        </p>
        <div v-if="sections.will.length" data-cy="group-will">
          <h5 class="title is-6">
            {{ $t(action === 'pause' ? 'campaigns.group.willPause' : 'campaigns.group.willStart') }}
          </h5>
          <ul>
            <li v-for="c in sections.will" :key="`will-${c.id}`">
              <strong>{{ c.name }}</strong>
              <span class="is-size-7 has-text-grey">{{ detailOf(c) }}</span>
            </li>
          </ul>
        </div>
        <div v-if="sections.blocked.length" data-cy="group-blocked">
          <h5 class="title is-6 has-text-danger">{{ $t('campaigns.group.blocked') }}</h5>
          <ul>
            <li v-for="b in sections.blocked" :key="`blocked-${b.member.id}`">
              <strong>{{ b.member.name }}</strong>
              <span class="is-size-7 has-text-grey">{{ detailOf(b.member) }}</span> —
              <a v-if="b.reason === 'notAccepted'" v-bind="linkOf(b.member.id)" class="has-text-danger">
                {{ $t(reasonKey(b.reason)) }}
              </a>
              <span v-else class="has-text-danger">{{ $t(reasonKey(b.reason)) }}</span>
            </li>
          </ul>
        </div>
        <div v-if="sections.skipped.length" data-cy="group-skipped">
          <h5 class="title is-6">{{ $t('campaigns.group.skipped') }}</h5>
          <ul>
            <li v-for="s in sections.skipped" :key="`skipped-${s.member.id}`">
              <strong>{{ s.member.name }}</strong>
              <span class="is-size-7 has-text-grey">{{ detailOf(s.member) }}</span> —
              {{ $t(reasonKey(s.reason)) }}
            </li>
          </ul>
        </div>
      </template>
    </section>
    <footer class="modal-card-foot">
      <b-button :disabled="busy" data-cy="group-action-close" @click="$emit('close')">
        {{ $t(results ? 'globals.buttons.close' : 'globals.buttons.cancel') }}
      </b-button>
      <b-button v-if="!results" type="is-primary" :loading="busy" :disabled="busy || !canConfirm"
        data-cy="group-action-confirm" @click="$emit('confirm')">
        {{ $tc(action === 'pause' ? 'campaigns.group.pauseN' : 'campaigns.group.startN', count, { num: count }) }}
      </b-button>
    </footer>
  </div>
</template>

<script>
import Vue from 'vue';
import {
  confirmable, memberToSend, modalSections, outcomeKey, reasonKey, reviewLinkAttrs,
} from '../campaignGroups.mjs'; // eslint-disable-line import/extensions
import { langColumnText } from '../naming.mjs'; // eslint-disable-line import/extensions

export default Vue.extend({
  name: 'GroupActionModal',

  props: {
    // 'start' | 'pause'.
    action: { type: String, required: true },
    // The group's members from the refetched list, in member order.
    members: { type: Array, default: () => [] },
    // groupActionState(action, members, ctx), snapshotted when the modal opened.
    state: { type: Object, required: true },
    // Each member's status when the modal opened (id -> status): started vs resumed.
    prevStatus: { type: Object, default: () => ({}) },
    filterOn: { type: Boolean, default: false },
    duplicates: { type: Array, default: () => [] },
    backlog: { type: Boolean, default: false },
    // runGroupStatus's results once confirmed, else null.
    results: { type: Array, default: null },
    busy: { type: Boolean, default: false },
  },

  computed: {
    sections() {
      return modalSections(this.members, this.state);
    },

    canConfirm() {
      return confirmable(this.state);
    },

    count() {
      return this.state.eligible.length;
    },
  },

  methods: {
    reasonKey(r) {
      return reasonKey(r);
    },

    linkOf(id) {
      return reviewLinkAttrs(id, this.$router);
    },

    langText(lang) {
      return langColumnText(lang);
    },

    nameOf(id) {
      const c = this.members.find((m) => m.id === id);
      return c ? c.name : `#${id}`;
    },

    outcomeOf(r) {
      return outcomeKey(this.prevStatus[r.id], this.action === 'pause' ? 'paused' : 'running');
    },

    // D4 (review S7) -- a member's line: LANG, status, kind, its list names and, for a broadcast,
    // the To send figure the row carries.
    detailOf(c) {
      const parts = [
        langColumnText(c.attribs ? c.attribs.lang : ''),
        this.$t(`campaigns.status.${c.status}`),
        this.$t(c.evergreen ? 'campaigns.evergreen' : 'lists.campaignTypeBroadcast'),
        (Array.isArray(c.lists) ? c.lists : []).map((l) => l.name).join(', '),
      ];
      const ts = memberToSend(c);
      if (ts) {
        let n = '—';
        if (ts.state === 'pending') {
          n = '…';
        } else if (ts.state !== 'unknown') {
          n = this.$utils.formatNumber(ts.count);
        }
        parts.push(`${this.$t('campaigns.toSend')} ${n}`);
      }
      return ` · ${parts.filter(Boolean).join(' · ')}`;
    },
  },
});
</script>
