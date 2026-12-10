<template>
  <!-- Integrations CAMPAIGN-GROUP-EDIT-SPEC D11 -- the group Edit form: the fields every language of a
       send shares, edited once for the whole set (GET /api/campaigns/:id/set, from the parent). Three
       steps: Edit (each control shows the set's value or Mixed; only changed fields are sent), Review
       (the server's preview, PUT ... preview: true) and Done (the same PUT without preview). Every
       decision -- the set values, the changes, the form's checks, the review rows -- is groupEdit.mjs's;
       which statuses take which field, the hash list and the collision rule are the server's. This
       template only lays them out. -->
  <div class="modal-card group-action-modal" data-cy="group-edit-modal">
    <header class="modal-card-head">
      <p class="modal-card-title">
        {{ $t(step === 'edit' ? 'campaigns.group.editTitle' : 'campaigns.group.editReviewTitle') }}
      </p>
    </header>
    <section class="modal-card-body">
      <p v-if="message" class="has-text-danger" data-cy="group-edit-message">{{ message }}</p>

      <template v-if="step === 'edit'">
        <!-- Name -->
        <b-field :label="$t('globals.fields.name')" label-position="on-border" :message="nameMessage" :type="nameType">
          <b-input v-model="form.name" :placeholder="mixed.name ? $t('campaigns.group.editMixed') : ''"
            :maxlength="nameMax" :disabled="busy" name="name" data-cy="group-edit-name" />
        </b-field>
        <p v-if="utmKept" class="is-size-7 has-text-grey mb-3" data-cy="group-edit-utm-kept">
          {{ $t('campaigns.group.editUtmKept') }}
        </p>

        <!-- Send time -->
        <template v-if="shown.send_at">
          <b-field :label="$t('campaigns.group.editSendAt')" label-position="on-border" grouped>
            <b-datetimepicker v-model="form.sendAt" :disabled="busy || form.noSendTime" editable mobile-native
              position="is-bottom-right" icon="calendar-clock" :timepicker="{ hourFormat: '24' }"
              :placeholder="mixed.send_at ? $t('campaigns.group.editMixed') : $t('campaigns.dateAndTime')"
              horizontal-time-picker data-cy="group-edit-send-at" />
            <b-checkbox v-model="form.noSendTime" :disabled="busy" data-cy="group-edit-no-send-time">
              {{ $t('campaigns.group.editNoSendTime') }}
            </b-checkbox>
          </b-field>
          <p class="is-size-7 has-text-grey">{{ $t('campaigns.group.editSendAtNoSchedule') }}</p>
          <p v-if="scheduled" class="is-size-7 has-text-grey" data-cy="group-edit-send-at-scheduled">
            {{ $t('campaigns.group.editSendAtScheduled') }}
          </p>
          <p v-if="problems.sendAtPast" class="is-size-7 has-text-danger">{{ $t('campaigns.fieldInvalidSendAt') }}</p>
        </template>

        <!-- Tags -->
        <b-field :label="$t('globals.terms.tags')" label-position="on-border" class="mt-4">
          <b-taginput v-model="form.tags" :disabled="busy" ellipsis icon="tag-outline" data-cy="group-edit-tags" />
        </b-field>
        <p v-if="someTags.length" class="is-size-7 has-text-grey" data-cy="group-edit-some-tags">
          {{ $t('campaigns.group.editOnSomeMembers', { tags: someTags.join(', ') }) }}
        </p>

        <!-- Sender -->
        <b-field :label="$t('campaigns.senderName')" label-position="on-border" class="mt-4">
          <b-select v-if="!sender.readOnly" v-model="form.fromEmail" :disabled="busy" expanded data-cy="group-edit-from">
            <option v-for="o in sender.options" :key="o.value" :value="o.value">
              {{ o.label === null ? $t('campaigns.group.editMixedNoChange') : o.label }}
            </option>
          </b-select>
          <b-input v-else :value="fromText" disabled data-cy="group-edit-from-readonly" />
        </b-field>
        <p v-if="sender.readOnly" class="is-size-7 has-text-grey">{{ $t('campaigns.group.editSenderReadOnly') }}</p>

        <!-- Smart Sending -->
        <b-field v-if="shown.smart_sending" :label="$t('campaigns.smartSending')" label-position="on-border" class="mt-4">
          <b-select v-model="form.smartSending" :disabled="busy" expanded data-cy="group-edit-smart-sending">
            <option v-for="o in onOffOptions(mixed.smart_sending)" :key="o.value" :value="o.value">{{ $t(o.labelKey) }}</option>
          </b-select>
        </b-field>

        <!-- Promo code, step, tags -->
        <template v-if="shown.promo_code">
          <b-field :label="$t('campaigns.promoCode')" label-position="on-border" class="mt-4"
            :type="problems.code ? 'is-danger' : null" :message="problems.code ? $t(problems.code, { name: form.promoCode.trim(), max: 30 }) : null">
            <b-input v-model="form.promoCode" :placeholder="mixed.promo_code ? $t('campaigns.group.editMixed') : ''"
              :disabled="busy" data-cy="group-edit-promo-code" />
          </b-field>
          <p v-if="hashed.promo_code" class="is-size-7 has-text-warning-dark" data-cy="group-edit-hashed-promo_code">
            {{ $t('campaigns.group.editHashed') }}
          </p>
          <b-field :label="$t('campaigns.promoStep')" label-position="on-border" class="mt-4">
            <b-select v-model="form.promoStep" :disabled="busy || !followers" expanded data-cy="group-edit-promo-step">
              <option v-for="o in stepOptions" :key="String(o.value)" :value="o.value">
                {{ o.labelKey ? $t(o.labelKey) : '' }}
              </option>
            </b-select>
          </b-field>
          <p class="is-size-7 has-text-grey">{{ $t('campaigns.group.editStepNoSilent') }}</p>
          <p v-if="hashed.promo_step" class="is-size-7 has-text-warning-dark" data-cy="group-edit-hashed-promo_step">
            {{ $t('campaigns.group.editHashed') }}
          </p>
          <b-field :label="$t('campaigns.promoTags')" label-position="on-border" class="mt-4"
            :type="problems.tags ? 'is-danger' : null"
            :message="problems.tags ? $t(`campaigns.promoTagsProblem.${problems.tags}`) : null">
            <b-input v-model="form.promoTagsText" :placeholder="mixed.promo_tags ? $t('campaigns.group.editMixed') : ''"
              :disabled="busy || !followers" data-cy="group-edit-promo-tags" />
          </b-field>
          <p v-if="hashed.promo_tags" class="is-size-7 has-text-warning-dark" data-cy="group-edit-hashed-promo_tags">
            {{ $t('campaigns.group.editHashed') }}
          </p>
        </template>

        <!-- Audience -->
        <template v-if="shown.audience">
          <b-field :label="$t('campaigns.audienceSelect')" label-position="on-border" class="mt-4">
            <b-select v-model="form.audience" :disabled="busy" expanded data-cy="group-edit-audience">
              <option v-for="o in audienceChoices" :key="o.value" :value="o.value">{{ $t(o.labelKey) }}</option>
            </b-select>
          </b-field>
          <p v-if="hashed.audience" class="is-size-7 has-text-warning-dark" data-cy="group-edit-hashed-audience">
            {{ $t('campaigns.group.editHashed') }}
          </p>
        </template>

        <!-- Unengaged 60d -->
        <template v-if="shown.silent_skip">
          <b-field :label="$t('campaigns.silentSkip')" label-position="on-border" class="mt-4">
            <b-select v-model="form.silentSkip" :disabled="busy" expanded data-cy="group-edit-silent-skip">
              <option v-for="o in onOffOptions(mixed.silent_skip)" :key="o.value" :value="o.value">{{ $t(o.labelKey) }}</option>
            </b-select>
          </b-field>
          <p v-if="hashed.silent_skip" class="is-size-7 has-text-warning-dark" data-cy="group-edit-hashed-silent_skip">
            {{ $t('campaigns.group.editHashed') }}
          </p>
        </template>
      </template>

      <!-- Review: the server's preview body, alone. -->
      <template v-else>
        <p v-if="view.collision" class="has-text-danger" data-cy="group-edit-collision">
          {{ $t('campaigns.group.editCollision') }}
        </p>
        <div v-if="view.will.length" data-cy="group-will">
          <h5 class="title is-6">{{ $t('campaigns.group.editWillChange') }}</h5>
          <ul>
            <li v-for="w in view.will" :key="`will-${w.id}`">
              <strong>{{ w.name }}</strong>
              <span class="is-size-7 has-text-grey">{{ detailOf(w) }}</span> —
              <span>{{ fieldsText(w.fields) }}</span>
              <span v-if="w.unschedules" class="has-text-danger" :data-cy="`group-edit-unschedules-${w.id}`">
                · {{ $t('campaigns.group.editUnschedules') }}
              </span>
            </li>
          </ul>
        </div>
        <div v-if="view.blocked.length" data-cy="group-blocked">
          <h5 class="title is-6 has-text-danger">{{ $t('campaigns.group.blocked') }}</h5>
          <ul>
            <li v-for="(b, i) in view.blocked" :key="`blocked-${b.id}-${i}`">
              <strong>{{ b.name }}</strong>
              <span class="is-size-7 has-text-grey">{{ detailOf(b) }}</span> —
              {{ $t(labelOf(b.field)) }}:
              <span class="has-text-danger">{{ $t(b.reasonKey) }}</span>
              <span v-if="b.message" class="has-text-danger"> — {{ b.message }}</span>
            </li>
          </ul>
        </div>
        <div v-if="view.skipped.length" data-cy="group-skipped">
          <h5 class="title is-6">{{ $t('campaigns.group.skipped') }}</h5>
          <ul>
            <li v-for="(s, i) in view.skipped" :key="`skipped-${s.id}-${i}`">
              <strong>{{ s.name }}</strong>
              <span class="is-size-7 has-text-grey">{{ detailOf(s) }}</span> —
              {{ $t(labelOf(s.field)) }}: {{ $t(s.reasonKey) }}
            </li>
          </ul>
        </div>
      </template>
    </section>
    <footer class="modal-card-foot">
      <b-button :disabled="busy" data-cy="group-action-close" @click="$emit('close')">
        {{ $t('globals.buttons.cancel') }}
      </b-button>
      <template v-if="step === 'edit'">
        <b-button type="is-primary" :loading="busy" :disabled="busy || !reviewable" data-cy="group-edit-review"
          @click="onReview">
          {{ $t('campaigns.group.editReview') }}
        </b-button>
      </template>
      <template v-else>
        <b-button :disabled="busy" data-cy="group-edit-back" @click="onBack">
          {{ $t('globals.buttons.back') }}
        </b-button>
        <b-button type="is-primary" :loading="busy" :disabled="busy || !view.canSave" data-cy="group-action-confirm"
          @click="onSave">
          {{ $tc('campaigns.group.editSaveN', view.count, { num: view.count }) }}
        </b-button>
      </template>
    </footer>
  </div>
</template>

<script>
import Vue from 'vue';
import {
  MIXED, anyScheduled, audienceSelect, canReview, changesOf, commonTags, fieldLabelKey, formProblems, hashedIds,
  initialForm, mixedFlags, previewSet, promoFollowersEnabled, reviewModel, saveSet, senderSelect, shownFields, utmKept,
} from '../groupEdit.mjs'; // eslint-disable-line import/extensions
import { langColumnText, nameCounter, nameMessageTypeOf } from '../naming.mjs'; // eslint-disable-line import/extensions

const ON_OFF = [{ value: 'on', labelKey: 'campaigns.group.editOn' }, { value: 'off', labelKey: 'globals.states.off' }];
const STEPS = [
  { value: '', labelKey: '' },
  { value: 1, labelKey: 'campaigns.promoStep1' },
  { value: 2, labelKey: 'campaigns.promoStep2' },
  { value: 3, labelKey: 'campaigns.promoStep3' },
];

export default Vue.extend({
  name: 'GroupEditModal',

  props: {
    // The anchor (the URL's campaign id) and GET /api/campaigns/:id/set's body.
    anchor: { type: Number, required: true },
    members: { type: Array, default: () => [] },
    fields: { type: Array, default: () => [] },
    reviewEnabled: { type: Boolean, default: false },
    // The set brand's GET /api/brands row (the Sender options), null when it cannot be read.
    brandRow: { type: Object, default: null },
    // serverConfig.audiences (the Audience options) and the brands rows (nameWarnings).
    audiences: { type: Array, default: () => [] },
    brands: { type: Array, default: () => [] },
  },

  data() {
    const initial = initialForm(this.members);
    return {
      initial,
      form: { ...initial, tags: [...initial.tags] },
      step: 'edit',
      review: null,
      busy: false,
      message: '',
    };
  },

  // The parent refuses to close the modal while a preview or save is in flight (its outcome would be lost).
  watch: {
    busy(v) {
      this.$emit('busy', v);
    },
  },

  computed: {
    mixed() {
      return mixedFlags(this.members);
    },

    shown() {
      return shownFields(this.members);
    },

    hashed() {
      const out = {};
      hashedIds(this.fields, this.reviewEnabled).forEach((id) => {
        out[id] = true;
      });
      return out;
    },

    someTags() {
      return commonTags(this.members).some;
    },

    utmKept() {
      return utmKept(this.members);
    },

    scheduled() {
      return anyScheduled(this.members);
    },

    sender() {
      return senderSelect(this.brandRow, this.mixed.from_email);
    },

    fromText() {
      return this.form.fromEmail === MIXED ? this.$t('campaigns.group.editMixed') : this.form.fromEmail;
    },

    audienceChoices() {
      return audienceSelect(this.audiences, this.mixed.audience);
    },

    stepOptions() {
      return this.mixed.promo_step ? [{ value: MIXED, labelKey: 'campaigns.group.editMixedNoChange' }, ...STEPS] : STEPS;
    },

    followers() {
      return promoFollowersEnabled(this.form);
    },

    problems() {
      return formProblems(this.form, this.initial, { brands: this.brands });
    },

    nameMessage() {
      const lines = this.problems.name.map((c) => this.$t(`naming.warn.${c}`));
      return lines.length ? lines : this.$t('naming.hint');
    },

    nameType() {
      return nameMessageTypeOf(this.problems.name, false);
    },

    nameMax() {
      return nameCounter('campaign', this.form.name).maxlength || 200;
    },

    reviewable() {
      return canReview(this.form, this.initial, { brands: this.brands });
    },

    view() {
      return reviewModel(this.review);
    },
  },

  methods: {
    onOffOptions(mixed) {
      return mixed ? [{ value: MIXED, labelKey: 'campaigns.group.editMixedNoChange' }, ...ON_OFF] : ON_OFF;
    },

    labelOf(field) {
      return fieldLabelKey(field) || 'globals.fields.name';
    },

    fieldsText(ids) {
      return ids.map((id) => this.$t(this.labelOf(id))).join(', ');
    },

    detailOf(r) {
      const parts = [langColumnText(r.lang), this.$t(`campaigns.status.${r.status}`)];
      return ` · ${parts.filter(Boolean).join(' · ')}`;
    },

    // Step 2: the preview. A refusal shows its message and stays on step 1.
    async onReview() {
      if (this.busy || !this.reviewable) return;
      this.busy = true;
      this.message = '';
      const res = await previewSet(this.$api, this.anchor, this.members, changesOf(this.form, this.initial));
      this.busy = false;
      if (res.review) {
        this.review = res.review;
        this.step = 'review';
      } else {
        this.message = res.message;
        if (res.changed) this.$emit('changed');
      }
    },

    onBack() {
      this.step = 'edit';
      this.message = '';
    },

    // Step 3: the write. 200 -> the parent closes, toasts and refetches; a 409 with a body is shown as
    // step 2 (nothing was written); any other refusal shows its message.
    async onSave() {
      if (this.busy || !this.view.canSave) return;
      this.busy = true;
      this.message = '';
      const res = await saveSet(this.$api, this.anchor, this.members, changesOf(this.form, this.initial));
      this.busy = false;
      if (res.saved) {
        this.$emit('saved', reviewModel(res.review).count);
        return;
      }
      if (res.review) {
        this.review = res.review;
        return;
      }
      this.message = res.message;
      if (res.changed) this.$emit('changed');
    },
  },
});
</script>
