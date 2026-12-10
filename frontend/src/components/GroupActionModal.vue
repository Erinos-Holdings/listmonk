<template>
  <!-- Integrations CAMPAIGN-GROUP-ACTIONS-SPEC D4/D5, CAMPAIGN-GROUP-MANAGE-SPEC D2a/D3/D4 -- the group
       Start / Pause / Cancel / Delete confirm, one component for all four (CAMPAIGN-GROUP-RENAME-SPEC D7:
       and Schedule). Built from the refetched list
       (the parent); the state (groupActionState) is the snapshot taken when it opened, and the confirm
       sends exactly its eligible ids. Its title, section heading, button, dismiss and outcome words
       come only from the action plan (campaignGroups.mjs::groupActionPlan) -- never an action name.
       Every decision is campaignGroups.mjs's; this template only lays it out. -->
  <div class="modal-card group-action-modal" data-cy="group-action-modal">
    <header class="modal-card-head">
      <p class="modal-card-title">
        {{ $t(plan.title) }}
      </p>
    </header>
    <section class="modal-card-body">
      <p v-if="filterOn" class="has-text-grey" data-cy="group-filter-on">
        {{ $t('campaigns.group.filterOn') }}
      </p>
      <p v-if="plan.final" class="has-text-danger" data-cy="group-final">
        {{ $t(plan.final) }}
      </p>
      <p v-if="backlog" class="has-text-danger" data-cy="group-resume-backlog">
        {{ $t('campaigns.group.resumeBacklog') }}
      </p>
      <p v-for="(d, i) in duplicates" :key="`dup-${i}`" class="has-text-danger" data-cy="group-duplicate-lang">
        {{ $t('campaigns.group.duplicateLang', {
          a: d.a.name, b: d.b.name, lang: langText(d.lang), list: d.list.name,
        }) }}
      </p>
      <!-- CAMPAIGN-GROUP-RENAME-SPEC D7 -- the plan's showSendAt: the members' send times differ. -->
      <p v-if="timesDiffer" class="has-text-warning-dark" data-cy="group-send-times-differ">
        {{ $t('campaigns.group.sendTimesDiffer') }}
      </p>

      <!-- The result list, once confirmed (D4/D5). -->
      <div v-if="results" data-cy="group-results">
        <h5 class="title is-6">{{ $t('campaigns.group.results') }}</h5>
        <!-- CAMPAIGN-GROUP-RENAME-SPEC D7 (S6) -- the plan's partial line when a member failed. -->
        <p v-if="partialNote" class="has-text-danger" data-cy="group-result-partial">
          {{ $t(partialNote) }}
        </p>
        <ul>
          <li v-for="r in results" :key="`r-${r.id}`" :data-cy="`group-result-${r.id}`">
            <strong>{{ nameOf(r.id) }}</strong> —
            <span v-if="r.ok" class="has-text-success">{{ $t(`campaigns.group.result.${outcomeOf(r)}`) }}</span>
            <span v-else class="has-text-danger">{{ r.message }}</span>
            <ul v-if="warningsOf(r).length" class="is-size-7 has-text-grey">
              <li v-for="(w, i) in warningsOf(r)" :key="`w-${r.id}-${i}`">{{ w }}</li>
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
            {{ $t(plan.will) }}
          </h5>
          <ul>
            <li v-for="c in sections.will" :key="`will-${c.id}`">
              <strong>{{ c.name }}</strong>
              <span class="is-size-7 has-text-grey">{{ detailOf(c) }}</span>
              <!-- CAMPAIGN-GROUP-RENAME-SPEC D7 -- the plan's showSendAt: the send time, as the list row shows it. -->
              <span v-if="plan.showSendAt && c.sendAt" class="is-size-7" :data-cy="`group-send-at-${c.id}`">
                · {{ $utils.niceDate(c.sendAt, true) }}
              </span>
              <!-- CAMPAIGN-GROUP-MANAGE-SPEC D4 (M8) -- a member with send history reads differently. -->
              <b-tag v-if="sentMarked(c)" type="is-warning" class="is-small" :data-cy="`group-has-sent-${c.id}`">
                {{ $t('campaigns.group.hasSent', { num: $utils.formatNumber(c.sent) }) }}
              </b-tag>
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
              <span :class="{ 'has-text-danger': danger(s.reason) }">{{ $t(reasonKey(s.reason)) }}</span>
            </li>
          </ul>
        </div>
      </template>
    </section>
    <footer class="modal-card-foot">
      <b-button :disabled="busy" data-cy="group-action-close" @click="$emit('close')">
        {{ $t(results ? 'globals.buttons.close' : plan.dismiss) }}
      </b-button>
      <b-button v-if="!results" :type="plan.danger ? 'is-danger' : 'is-primary'" :loading="busy" :disabled="busy || !canConfirm"
        data-cy="group-action-confirm" @click="$emit('confirm')">
        {{ $tc(plan.button, count, { num: count }) }}
      </b-button>
    </footer>
  </div>
</template>

<script>
import Vue from 'vue';
import {
  confirmable, hasSent, memberToSend, modalSections, reasonDanger, reasonKey, resultNote, resultWarnings, reviewLinkAttrs,
  sendTimesDiffer,
} from '../campaignGroups.mjs'; // eslint-disable-line import/extensions
import { langColumnText } from '../naming.mjs'; // eslint-disable-line import/extensions

export default Vue.extend({
  name: 'GroupActionModal',

  props: {
    // campaignGroups.mjs::groupActionPlan(action) -- start, pause, schedule, cancel or delete.
    plan: { type: Object, required: true },
    // The group's members from the refetched list, in member order.
    members: { type: Array, default: () => [] },
    // groupActionState(action, members, ctx), snapshotted when the modal opened.
    state: { type: Object, required: true },
    // Each member's status when the modal opened (id -> status): started vs resumed.
    prevStatus: { type: Object, default: () => ({}) },
    filterOn: { type: Boolean, default: false },
    duplicates: { type: Array, default: () => [] },
    backlog: { type: Boolean, default: false },
    // The plan's runner results (runGroupStatus / runGroupDelete) once confirmed, else null.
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

    // CAMPAIGN-GROUP-RENAME-SPEC D7 -- the eligible members' send times are not all one instant.
    timesDiffer() {
      return this.plan.showSendAt && sendTimesDiffer(this.sections.will);
    },

    // D7 (S6) -- the plan's partial line, iff a result failed.
    partialNote() {
      return resultNote(this.results, this.plan.partial);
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

    // D2a (M13) -- a successful result's word, from the plan only.
    outcomeOf(r) {
      return this.plan.outcome(this.prevStatus[r.id]);
    },

    warningsOf(r) {
      return resultWarnings(r);
    },

    // CAMPAIGN-GROUP-MANAGE-SPEC D4 (M8) -- the plan's has-sent marker on a member with sent > 0.
    sentMarked(c) {
      return this.plan.markSent && hasSent(c);
    },

    danger(reason) {
      return reasonDanger(reason);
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
