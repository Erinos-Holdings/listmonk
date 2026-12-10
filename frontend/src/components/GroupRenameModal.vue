<template>
  <!-- Integrations CAMPAIGN-GROUP-RENAME-SPEC D4 -- the group Rename confirm: one name for every member
       of the set. Built from the refetched list (the parent); the state (groupActionState('rename'))
       is the snapshot taken when it opened. The name's checks are the campaign form's (naming.mjs),
       the merge warning, the link-tag line, the primary's enablement and the split line are
       campaignGroups.mjs's; this template only lays them out. The parent runs the confirm
       (runGroupRename) with the name this modal emits. -->
  <div class="modal-card group-action-modal" data-cy="group-rename-modal">
    <header class="modal-card-head">
      <p class="modal-card-title">
        {{ $t('campaigns.group.renameTitle') }}
      </p>
    </header>
    <section class="modal-card-body">
      <template v-if="!results">
        <b-field :label="$t('globals.fields.name')" label-position="on-border" :message="nameMessage" :type="nameType">
          <b-input v-model="name" :maxlength="counter.maxlength || 200" :disabled="busy" name="name"
            data-cy="group-rename-name" />
        </b-field>
        <p v-if="merges" class="has-text-warning-dark" data-cy="group-rename-merges">
          {{ $t('campaigns.group.renameMerges') }}
        </p>
        <p v-if="utmKept" class="has-text-grey" data-cy="group-rename-utm-kept">
          {{ $t('campaigns.group.renameUtmKept') }}
        </p>

        <div v-if="sections.will.length" data-cy="group-will">
          <h5 class="title is-6">{{ $t('campaigns.group.willRename') }}</h5>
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
              <span class="has-text-danger">{{ $t(reasonKey(b.reason)) }}</span>
            </li>
          </ul>
        </div>
      </template>

      <!-- The result list, once confirmed. -->
      <div v-else data-cy="group-results">
        <h5 class="title is-6">{{ $t('campaigns.group.results') }}</h5>
        <p v-if="splitNote" class="has-text-danger" data-cy="group-rename-split">
          {{ $t(splitNote) }}
        </p>
        <ul>
          <li v-for="r in results" :key="`r-${r.id}`" :data-cy="`group-result-${r.id}`">
            <strong>{{ nameOf(r.id) }}</strong> —
            <span v-if="r.ok" class="has-text-success">{{ $t('campaigns.group.result.renamed') }}</span>
            <span v-else class="has-text-danger">{{ r.message }}</span>
          </li>
        </ul>
      </div>
    </section>
    <footer class="modal-card-foot">
      <b-button :disabled="busy" data-cy="group-action-close" @click="$emit('close')">
        {{ $t(results ? 'globals.buttons.close' : 'globals.buttons.cancel') }}
      </b-button>
      <b-button v-if="!results" type="is-primary" :loading="busy" :disabled="busy || !canConfirm"
        data-cy="group-action-confirm" @click="$emit('confirm', name)">
        {{ $tc('campaigns.group.renameN', count, { num: count }) }}
      </b-button>
    </footer>
  </div>
</template>

<script>
import Vue from 'vue';
import {
  anyFrozen, eligibleMembers, modalSections, reasonKey, renameConfirmable, renameMerges, renameTargets, resultNote,
} from '../campaignGroups.mjs'; // eslint-disable-line import/extensions
import {
  langColumnText, nameCounter, nameMessageTypeOf, nameWarnings,
} from '../naming.mjs'; // eslint-disable-line import/extensions

export default Vue.extend({
  name: 'GroupRenameModal',

  props: {
    // The group's members from the refetched list, in member order.
    members: { type: Array, default: () => [] },
    // groupActionState('rename', members, ctx), snapshotted when the modal opened.
    state: { type: Object, required: true },
    // The prefill (campaignGroups.mjs::newestName).
    initialName: { type: String, default: '' },
    // The page's loaded campaign rows (the merge warning's candidates) and list id -> brand slug.
    rows: { type: Array, default: () => [] },
    listBrands: { type: Object, default: () => ({}) },
    // The brands rows (nameWarnings' brandFirst check).
    brands: { type: Array, default: () => [] },
    // runGroupRename's results once confirmed, else null.
    results: { type: Array, default: null },
    busy: { type: Boolean, default: false },
  },

  data() {
    return { name: this.initialName };
  },

  computed: {
    sections() {
      return modalSections(this.members, this.state);
    },

    // The campaign form's live checks, reused (dateNotSend is not evaluated -- members can send on
    // different days).
    codes() {
      return nameWarnings('campaign', this.name, { brands: this.brands });
    },

    counter() {
      return nameCounter('campaign', this.name);
    },

    // As the campaign form: the warnings (one per line, code order), else the hint.
    nameMessage() {
      const lines = this.codes.map((c) => this.$t(`naming.warn.${c}`));
      return lines.length ? lines : this.$t('naming.hint');
    },

    // Red when an exact check fails, amber for the merge warning (naming.mjs::nameMessageTypeOf).
    nameType() {
      return nameMessageTypeOf(this.codes, this.merges);
    },

    merges() {
      return renameMerges(this.name, this.members, this.rows, this.listBrands);
    },

    utmKept() {
      return anyFrozen(this.members);
    },

    canConfirm() {
      return renameConfirmable(this.state, this.name, this.members, { brands: this.brands });
    },

    count() {
      return renameTargets(eligibleMembers(this.members, this.state), this.name).length;
    },

    splitNote() {
      return resultNote(this.results, 'campaigns.group.renameSplit');
    },
  },

  methods: {
    reasonKey(r) {
      return reasonKey(r);
    },

    nameOf(id) {
      const c = this.members.find((m) => m.id === id);
      return c ? c.name : `#${id}`;
    },

    // A member's line: LANG and status (D4).
    detailOf(c) {
      const parts = [
        langColumnText(c.attribs ? c.attribs.lang : ''),
        this.$t(`campaigns.status.${c.status}`),
      ];
      return ` · ${parts.filter(Boolean).join(' · ')}`;
    },
  },
});
</script>
