<template>
  <!-- Integrations LANGUAGE-CLONE-BUTTON-SPEC B8 -- the Clone dialog: Standard clone (today's name
       prompt, the page's untouched promptClone) or Language clone (text-free images, a free pairing
       check, a trial, then Create drafts). Every decision is langClone.mjs's or the Lambda's; every
       string from the check and the report is rendered as text. The only state kept beyond the
       open dialog is the "no text on this image" ticks, per campaign, in this browser. -->
  <div class="modal-card lang-clone-dialog" data-cy="lang-clone-dialog">
    <header class="modal-card-head">
      <p class="modal-card-title">
        {{ $t('globals.buttons.clone') }} — {{ campaign.name }}
      </p>
    </header>

    <section class="modal-card-body">
      <!-- The two choices. -->
      <div v-if="!choice" data-cy="lang-clone-choices">
        <div class="field">
          <b-radio v-model="pick" native-value="standard" data-cy="lang-clone-standard">
            <strong>{{ $t('campaigns.langClone.standard') }}</strong>
          </b-radio>
          <p class="is-size-7 has-text-grey choice-line">{{ $t('campaigns.langClone.standardLine') }}</p>
        </div>
        <div class="field">
          <b-radio v-model="pick" native-value="language" data-cy="lang-clone-language">
            <strong>{{ $t('campaigns.langClone.language') }}</strong>
          </b-radio>
          <p class="is-size-7 has-text-grey choice-line">{{ $t('campaigns.langClone.languageLine') }}</p>
        </div>
      </div>

      <template v-else>
        <p v-if="error" class="has-text-danger" data-cy="lang-clone-error">{{ error }}</p>
        <div v-if="loading" data-cy="lang-clone-loading">
          <p class="has-text-grey"><span class="loader inline-spinner" /> {{ $t('campaigns.langClone.loading') }}</p>
        </div>

        <!-- Step 1 -- text-free images and languages. -->
        <div v-if="step === 'choose' && check" class="lang-clone-step" data-cy="lang-clone-step1"
          @dragover.prevent="onDragOver" @drop.prevent="onDrop($event, null)">
          <b-loading :is-full-page="false" :active="checking && !uploading" />
          <h5 class="title is-6">{{ $t('campaigns.langClone.step1') }}</h5>
          <p class="is-size-7">{{ $t('campaigns.langClone.dropAnywhere') }}</p>
          <p>
            <label class="button is-small">
              {{ $t('campaigns.langClone.chooseFiles') }}
              <input type="file" class="is-hidden" multiple accept=".jpg,.jpeg,.png,image/jpeg,image/png"
                data-cy="lang-clone-file-input" @change="onPick">
            </label>
          </p>
          <p v-if="dropNote" class="has-text-danger" data-cy="lang-clone-drop-note">{{ dropNote }}</p>

          <div v-if="uploading" class="upload-progress" data-cy="lang-clone-upload-progress">
            <template v-if="!uploadChecking">
              <p class="is-size-7">
                {{ $t('campaigns.langClone.uploadProgress', { n: Math.min(uploadDone + 1, uploadTotal), total: uploadTotal }) }}
              </p>
              <b-progress size="is-small" type="is-primary" :value="uploadDone" :max="uploadTotal" />
            </template>
            <p v-else class="is-size-7">
              <span class="loader inline-spinner" /> {{ $t('campaigns.langClone.checkingMatches') }}
            </p>
          </div>

          <ul v-if="tracker.problems.length" class="has-text-danger" data-cy="lang-clone-problems">
            <li v-for="(p, i) in tracker.problems" :key="`p-${i}`">{{ p }}</li>
          </ul>

          <p class="matched-count" data-cy="lang-clone-matched">
            {{ $t('campaigns.langClone.matchedCount', { n: tracker.matched, total: tracker.images }) }}
          </p>

          <!-- The two-column tracker: the English images numbered on the left, a slot per image on
               the right. Text / Heading / Button blocks are thin grey rows. -->
          <div class="tracker" data-cy="lang-clone-tracker">
            <template v-for="row in tracker.rows">
              <div v-if="row.live" :key="`live-${row.blockId}`" class="tracker-live has-text-grey is-size-7"
                :data-cy="`lang-clone-live-${row.blockId}`">
                {{ row.kind }} — {{ $t('campaigns.langClone.liveRow') }}
              </div>
              <div v-else :key="`img-${row.blockId}`" class="columns is-mobile tracker-row"
                :data-cy="`lang-clone-row-${row.n}`">
                <div class="column is-half">
                  <span class="tracker-n">{{ row.n }}</span>
                  <img :src="row.url" alt="" class="tracker-img" loading="lazy">
                  <p class="is-size-7 has-text-grey">{{ row.w }}×{{ row.h }} px</p>
                </div>
                <div class="column is-half tracker-slot" :class="{ 'is-blocking': row.blocks, 'is-empty': row.state === 'empty' }"
                  :data-cy="`lang-clone-slot-${row.n}`" @dragover.prevent="onDragOver"
                  @drop.prevent.stop="onDrop($event, row.blockId)">
                  <img v-if="slotThumb(row)" :src="slotThumb(row)" alt="" class="tracker-img">
                  <div v-else class="slot-outline" />
                  <p :class="stateClass(row)" :data-cy="`lang-clone-state-${row.n}`">
                    <strong>{{ $t(row.stateKey) }}</strong>
                  </p>
                  <p v-if="row.file" class="is-size-7">
                    {{ row.file.name }}
                    <span v-if="row.state === 'matched'" class="has-text-grey"> — {{ $t('campaigns.langClone.saved') }}</span>
                  </p>
                  <b-checkbox v-if="tickable(row)" v-model="noText" :native-value="row.blockId" size="is-small"
                    :data-cy="`lang-clone-notext-${row.n}`" @input="saveNoText">
                    {{ $t('campaigns.langClone.noText') }}
                  </b-checkbox>
                  <p v-if="row.files && row.files.length" class="is-size-7">{{ row.files.join(', ') }}</p>
                  <p v-if="row.detail" class="is-size-7">{{ row.detail }}</p>
                  <p v-if="pendingFor(row.blockId)" class="is-size-7 has-text-grey">
                    {{ pendingFor(row.blockId).error || $t('campaigns.langClone.checking') }}
                  </p>
                </div>
              </div>
            </template>
          </div>

          <div v-if="pendingLoose.length" data-cy="lang-clone-pending">
            <p class="is-size-7 has-text-grey">{{ $t('campaigns.langClone.adding') }}</p>
            <div v-for="p in pendingLoose" :key="p.key" class="pending-file">
              <img :src="p.url" alt="" class="tracker-thumb">
              <span class="is-size-7">{{ p.name }}</span>
              <span v-if="p.error" class="is-size-7 has-text-danger"> — {{ p.error }}</span>
            </div>
          </div>

          <div v-if="tracker.unmatched.length" data-cy="lang-clone-unmatched">
            <p class="is-size-7 has-text-grey">{{ $t('campaigns.langClone.unmatched') }}</p>
            <ul class="is-size-7">
              <li v-for="f in tracker.unmatched" :key="`u-${f.fileId}`">{{ f.name }} ({{ f.w }}×{{ f.h }} px)</li>
            </ul>
          </div>

          <div v-if="tracker.files.length" data-cy="lang-clone-files">
            <h6 class="title is-7">{{ $t('campaigns.langClone.stored') }}</h6>
            <ul class="is-size-7">
              <li v-for="f in tracker.files" :key="`f-${f.fileId}`" :data-cy="`lang-clone-file-${f.fileId}`">
                {{ f.name }} ({{ f.w }}×{{ f.h }} px)
                <button type="button" class="button is-small is-text remove-file"
                  :class="{ 'is-loading': removing === f.fileId }" :disabled="busy || uploading"
                  @click.prevent="removeFile(f)">
                  {{ $t('campaigns.langClone.remove') }}
                </button>
              </li>
            </ul>
            <!-- Integrations LANGUAGE-CLONE-CLEANUP-SPEC D4. -->
            <p class="is-size-7 has-text-grey" data-cy="lang-clone-stored-deleted">{{ $t('campaigns.langClone.storedDeleted') }}</p>
          </div>

          <h6 class="title is-7 langs-title">{{ $t('campaigns.langClone.languages') }}</h6>
          <div class="field" data-cy="lang-clone-langs">
            <b-checkbox v-for="l in langRows" :key="`l-${l.lang}`" v-model="ticked" :native-value="l.lang"
              :disabled="!l.tickable" :data-cy="`lang-clone-lang-${l.lang}`">
              {{ l.lang.toUpperCase() }}<span v-if="l.exists" class="has-text-grey"> — {{ $t('campaigns.langClone.exists') }}</span>
            </b-checkbox>
          </div>
          <p class="is-size-7">{{ $t('campaigns.langClone.trialFirst') }}</p>
          <p v-if="open.length" class="is-size-7 has-text-warning-dark" data-cy="lang-clone-open-slots">
            {{ $t('campaigns.langClone.needAll', { slots: open.join(', ') }) }}
          </p>
        </div>

        <!-- Step 2 -- the trial running. -->
        <div v-if="step === 'trial'" data-cy="lang-clone-running">
          <h5 class="title is-6">{{ $t('campaigns.langClone.step2') }}</h5>
          <p>{{ $t('campaigns.langClone.running') }}</p>
          <b-progress v-if="trialStep" size="is-medium" type="is-primary" :value="trialStep.pct" :max="100"
            show-value format="percent" :precision="0" />
          <p class="has-text-grey is-size-7" data-cy="lang-clone-trial-progress">
            <span v-if="!trialStep" class="loader inline-spinner" />
            <span v-if="status && status.progress">{{ status.progress }}</span>
          </p>
        </div>

        <!-- A failed job. -->
        <div v-if="step === 'failed'" data-cy="lang-clone-failed">
          <p class="has-text-danger">{{ $t('campaigns.langClone.failed') }}</p>
          <p v-if="status && status.error" class="is-size-7">{{ status.error }}</p>
        </div>

        <!-- Steps 2 and 3 -- the report and Create drafts. -->
        <div v-if="step === 'report' && report" data-cy="lang-clone-report">
          <h5 class="title is-6">{{ $t('campaigns.langClone.step2Report') }}</h5>
          <p v-if="status.by" class="is-size-7 has-text-grey">
            {{ $t('campaigns.langClone.trialBy', { by: status.by, at: $utils.niceDate(status.startedAt, true) }) }}
          </p>

          <div v-if="report.usage && report.usage.length || report.refusals && report.refusals.length"
            data-cy="lang-clone-refused">
            <p class="has-text-danger"><strong>{{ $t('campaigns.langClone.refused') }}</strong></p>
            <ul class="has-text-danger is-size-7">
              <li v-for="(u, i) in [...(report.usage || []), ...(report.refusals || [])]" :key="`r-${i}`">{{ u }}</li>
            </ul>
          </div>

          <div v-if="report.pairings && report.pairings.length" data-cy="lang-clone-pairings">
            <h6 class="title is-7">{{ $t('campaigns.langClone.pairings') }}</h6>
            <ul class="is-size-7">
              <li v-for="p in report.pairings" :key="`pr-${p.blockId}`">{{ p.english }} ← {{ p.blank }}</li>
            </ul>
          </div>

          <div v-if="report.englishAsRead && report.englishAsRead.length" data-cy="lang-clone-english">
            <h6 class="title is-7">{{ $t('campaigns.langClone.englishAsRead') }}</h6>
            <ul class="is-size-7">
              <li v-for="b in report.englishAsRead" :key="`en-${b.blockId}`">{{ b.lines.join(' / ') }}</li>
            </ul>
          </div>

          <div v-if="report.unboxed && report.unboxed.length" data-cy="lang-clone-unboxed">
            <h6 class="title is-7">{{ $t('campaigns.langClone.leftInEnglish') }}</h6>
            <ul class="is-size-7">
              <li v-for="(u, i) in report.unboxed" :key="`ub-${i}`">{{ u.image }}: {{ u.text.join(' / ') }}</li>
            </ul>
          </div>

          <div v-if="languages.length" class="buttons has-addons lang-tabs" data-cy="lang-clone-tabs">
            <b-button v-for="l in languages" :key="`t-${l.lang}`" size="is-small"
              :type="activeLang === l.lang ? 'is-primary' : ''" :data-cy="`lang-clone-tab-${l.lang}`"
              @click="activeLang = l.lang">
              {{ l.lang.toUpperCase() }} · {{ l.status }}
            </b-button>
          </div>

          <div v-if="active" class="lang-panel" :data-cy="`lang-clone-panel-${active.lang}`">
            <p v-if="active.reason" :class="active.status === 'built' || active.status === 'created' ? '' : 'has-text-danger'">
              {{ active.reason }}
            </p>
            <img v-if="previewName(active.lang)" :src="imageUrl(previewName(active.lang))" alt=""
              class="lang-preview" :data-cy="`lang-clone-preview-${active.lang}`">
            <p v-if="active.reduced" class="is-size-7">{{ $t('campaigns.langClone.reduced', { n: active.reduced }) }}</p>
            <div v-for="s in active.strings || []" :key="`s-${s.id}`" class="columns is-mobile string-row is-size-7">
              <div class="column is-half has-text-grey">{{ s.english }}</div>
              <div class="column is-half">{{ s.text }}</div>
            </div>
            <div v-if="active.shortened && active.shortened.length">
              <h6 class="title is-7">{{ $t('campaigns.langClone.shortened') }}</h6>
              <div v-for="s in active.shortened" :key="`sh-${s.blockId}`" class="columns is-mobile string-row is-size-7">
                <div class="column is-half has-text-grey">{{ s.before }}</div>
                <div class="column is-half">{{ s.after }}</div>
              </div>
            </div>
            <ul v-if="active.notes && active.notes.length" class="is-size-7">
              <li v-for="(n, i) in active.notes" :key="`n-${i}`">{{ n }}</li>
            </ul>
            <p v-if="active.candidates && active.candidates.length" class="is-size-7">
              {{ $t('campaigns.langClone.keptTerms') }}
              {{ active.candidates.map((c) => `${c.term} (${c.reason})`).join(', ') }}
            </p>
          </div>

          <!-- Step 3 -- Create drafts. -->
          <div class="confirm-step" data-cy="lang-clone-step3">
            <h5 class="title is-6">{{ $t('campaigns.langClone.step3') }}</h5>
            <div v-for="c in confirmRows" :key="`c-${c.lang}`" class="field" :data-cy="`lang-clone-confirm-${c.lang}`">
              <b-checkbox v-if="c.confirmable" v-model="confirmTicked" :native-value="c.lang" :disabled="creating">
                {{ c.lang.toUpperCase() }}
              </b-checkbox>
              <span v-else>
                <strong>{{ c.lang.toUpperCase() }}</strong> —
                <router-link v-if="c.campaignId" :to="{ name: 'campaign', params: { id: String(c.campaignId) } }"
                  class="has-text-success">
                  {{ $t('campaigns.langClone.created', { id: c.campaignId }) }}
                </router-link>
                <span v-else-if="c.error" class="has-text-danger">{{ c.error }}</span>
                <span v-else class="has-text-grey">{{ c.reason || c.status }}</span>
              </span>
            </div>
            <div v-if="creating">
              <p class="has-text-grey">
                <span v-if="!createStep" class="loader inline-spinner" />
                {{ $t('campaigns.langClone.creating') }}
                <span v-if="createStep">{{ $t('campaigns.langClone.createdCount', createStep) }}</span>
              </p>
              <b-progress v-if="createStep" size="is-small" type="is-primary" :value="createStep.n" :max="createStep.total" />
            </div>
            <p class="is-size-7">{{ $t('campaigns.langClone.closingLine') }}</p>
          </div>
        </div>

        <p v-if="status && step !== 'choose' && !polling">
          <a href="#" data-cy="lang-clone-back" @click.prevent="backToStep1">{{ $t('campaigns.langClone.back') }}</a>
        </p>
      </template>
    </section>

    <footer class="modal-card-foot">
      <b-button data-cy="lang-clone-close" @click="$emit('close')">{{ $t('globals.buttons.close') }}</b-button>
      <!-- Integrations LANGUAGE-CLONE-CLEANUP-SPEC D6 -- the page opens and starts Inspect for this
           trial's drafts in the same click, then closes the dialog as Close does. -->
      <b-button v-if="closeInspectShown" data-cy="lang-clone-close-inspect" @click="$emit('inspect', draftIds)">
        {{ $t('campaigns.langClone.closeInspect') }}
      </b-button>
      <b-button v-if="!choice" type="is-primary" :disabled="!pick" data-cy="lang-clone-continue" @click="onContinue">
        {{ $t('globals.buttons.continue') }}
      </b-button>
      <b-button v-if="step === 'choose' && check" type="is-primary" :disabled="!canRun" :loading="busy"
        data-cy="lang-clone-run" @click="runTrial">
        {{ $t('campaigns.langClone.runTrial') }}
      </b-button>
      <b-button v-if="step === 'report' && report" type="is-primary" :disabled="!confirmTicked.length || creating || busy"
        :loading="busy" data-cy="lang-clone-create" @click="createDrafts">
        {{ $t('campaigns.langClone.createDrafts') }}
      </b-button>
    </footer>
  </div>
</template>

<script>
import Vue from 'vue';
import { uris } from '../constants';
import {
  CLONE_LANGS, confirmLangs, createProgress, createdDraftIds, dialogState, dragHasFiles, errorText, jobImageUrl, noTextTickable,
  openSlots, previewOf, showCloseInspect, thumbUrl, tickableLangs, trackerView, trialProgress,
} from '../langClone.mjs'; // eslint-disable-line import/extensions

const POLL_MS = 3000;

export default Vue.extend({
  name: 'LangCloneDialog',

  props: {
    // The campaign row whose Clone glyph opened the dialog.
    campaign: { type: Object, required: true },
    // AI-Inspect is on (the page's groupCtx.reviewEnabled): "Close & Inspect drafts" may show (D6).
    reviewEnabled: { type: Boolean, default: false },
  },

  data() {
    return {
      pick: null,
      choice: null,
      step: 'choose',
      check: null,
      status: null,
      error: '',
      loading: false,
      busy: false,
      // Dropped files not yet answered by the check: { key, name, url (object URL), slot, error }.
      pending: [],
      queue: [],
      uploading: false,
      uploadDone: 0,
      uploadTotal: 0,
      // The uploads are done and the check that follows them is being read.
      uploadChecking: false,
      // The pairing check is being read.
      checking: false,
      // The stored file being removed (its id), for the row's spinner.
      removing: null,
      // A drop that carried no file (a link dragged from a web page).
      dropNote: '',
      // Block ids ticked "no text on this image" (kept per campaign in this browser).
      noText: [],
      // The languages of the trial started from this open dialog (for the progress bar).
      trialLangs: [],
      ticked: [],
      confirmTicked: [],
      activeLang: null,
      pollID: null,
      seq: 0,
      // The draft ids the job already held when this opening first read it (stage 4 S4-1):
      // "Close & Inspect drafts" offers only the drafts created since.
      seenDraftIds: [],
    };
  },

  computed: {
    tracker() {
      return trackerView(this.check);
    },

    langRows() {
      return tickableLangs(this.check, CLONE_LANGS);
    },

    canRun() {
      return !this.busy && !this.uploading && !this.checking && !this.tracker.blocks && !this.open.length
        && this.ticked.length > 0;
    },

    // Image slots neither matched nor ticked "no text": Run trial waits for none.
    open() {
      return openSlots(this.tracker, this.noText);
    },

    // The status answer names the trial's languages; a trial started here knows them at once.
    trialStep() {
      const s = this.status || {};
      return trialProgress(s.progress, Array.isArray(s.langs) && s.langs.length ? s.langs : this.trialLangs);
    },

    createStep() {
      return createProgress(this.status && this.status.progress);
    },

    report() {
      return this.status && this.status.report ? this.status.report : null;
    },

    languages() {
      return (this.report && Array.isArray(this.report.languages)) ? this.report.languages : [];
    },

    active() {
      return this.languages.find((l) => l.lang === this.activeLang) || this.languages[0] || null;
    },

    confirmRows() {
      return confirmLangs(this.status);
    },

    creating() {
      return !!this.status && this.status.state === 'creating';
    },

    // Integrations LANGUAGE-CLONE-CLEANUP-SPEC D6 -- this trial's created drafts, and the button's rule.
    draftIds() {
      return createdDraftIds(this.confirmRows, this.seenDraftIds);
    },

    closeInspectShown() {
      return showCloseInspect({
        step: this.report ? this.step : null, reviewEnabled: this.reviewEnabled, creating: this.creating, draftIds: this.draftIds,
      });
    },

    polling() {
      return dialogState(this.status).polling;
    },

    pendingLoose() {
      return this.pending.filter((p) => !p.slot);
    },
  },

  beforeDestroy() {
    this.stopPoll();
    this.pending.forEach((p) => URL.revokeObjectURL(p.url));
  },

  methods: {
    onContinue() {
      if (this.pick === 'standard') {
        // Standard clone: today's name prompt, as it is (the page's promptClone).
        this.$emit('standard');
        return;
      }
      this.choice = 'language';
      this.loadNoText();
      this.openLanguage();
    },

    noTextKey() {
      return `listmonk.langClone.noText.c${this.campaign.id}`;
    },

    loadNoText() {
      try {
        const v = JSON.parse(window.localStorage.getItem(this.noTextKey()) || '[]');
        this.noText = Array.isArray(v) ? v.map(String) : [];
      } catch (e) {
        this.noText = [];
      }
    },

    saveNoText() {
      try {
        window.localStorage.setItem(this.noTextKey(), JSON.stringify(this.noText));
      } catch (e) {
        // A browser that refuses storage keeps the ticks for the open dialog only.
      }
    },

    tickable(row) {
      return noTextTickable(row);
    },

    // The drop cursor shows only for a drag that carries files.
    // A drag without files (a link from the Box website) gets no drop at all, so it is told here.
    onDragOver(ev) {
      const files = dragHasFiles(ev);
      if (ev.dataTransfer) {
        // eslint-disable-next-line no-param-reassign
        ev.dataTransfer.dropEffect = files ? 'copy' : 'none';
      }
      this.dropNote = files ? '' : this.$t('campaigns.langClone.notFiles');
    },

    // Reopening the dialog shows the campaign's latest job; with none, step 1.
    async openLanguage() {
      this.loading = true;
      this.error = '';
      try {
        this.status = await this.$api.getLangCloneStatus(this.campaign.id);
      } catch (e) {
        this.status = null;
        if (!e.response || e.response.status !== 404) {
          this.error = errorText(e);
        }
      }
      this.applyStatus();
      this.seenDraftIds = createdDraftIds(this.confirmRows);
      if (this.step === 'choose') {
        await this.readCheck();
      }
      this.loading = false;
    },

    applyStatus() {
      const s = dialogState(this.status);
      this.step = s.step;
      if (s.polling) {
        this.startPoll();
      } else {
        this.stopPoll();
      }
      if (!this.activeLang && this.languages.length) {
        this.activeLang = this.languages[0].lang;
      }
      this.confirmTicked = this.confirmTicked.filter((l) => this.confirmRows.some((c) => c.lang === l && c.confirmable));
    },

    async readCheck() {
      this.seq += 1;
      const { seq } = this;
      this.checking = true;
      try {
        const check = await this.$api.getLangCloneCheck(this.campaign.id);
        if (seq !== this.seq) {
          return;
        }
        this.checking = false;
        this.check = check;
        this.error = '';
        // A slot that is now matched loses its "no text" tick: removing the file asks again.
        const matched = new Set(this.tracker.rows.filter((r) => r.state === 'matched').map((r) => String(r.blockId)));
        if (this.noText.some((b) => matched.has(b))) {
          this.noText = this.noText.filter((b) => !matched.has(b));
          this.saveNoText();
        }
        const tickable = this.langRows.filter((l) => l.tickable).map((l) => l.lang);
        this.ticked = this.ticked.length ? this.ticked.filter((l) => tickable.includes(l)) : tickable;
      } catch (e) {
        this.error = errorText(e);
      }
      if (seq === this.seq) {
        this.checking = false;
      }
      // The check has answered: the dropped files' own thumbnails give way to the stored ones,
      // except a file whose upload was refused (its reason stays shown).
      // A file still waiting to upload (dropped while the check ran) keeps its row.
      const waiting = new Set(this.queue.map((q) => q.key));
      const keep = (p) => p.error || waiting.has(p.key);
      this.pending.filter((p) => !keep(p)).forEach((p) => URL.revokeObjectURL(p.url));
      this.pending = this.pending.filter(keep);
    },

    backToStep1() {
      this.stopPoll();
      this.status = null;
      this.step = 'choose';
      this.readCheck();
    },

    onPick(ev) {
      const files = Array.from((ev.target && ev.target.files) || []);
      this.dropNote = '';
      this.enqueue(files, null);
      // eslint-disable-next-line no-param-reassign
      ev.target.value = '';
    },

    onDrop(ev, slot) {
      const files = Array.from((ev.dataTransfer && ev.dataTransfer.files) || []);
      // A link dragged from a web page (the Box website) carries no file: say so.
      this.dropNote = files.length ? '' : this.$t('campaigns.langClone.notFiles');
      // A file dropped onto a slot is assigned there: one file per slot.
      this.enqueue(slot ? files.slice(0, 1) : files, slot);
    },

    enqueue(files, slot) {
      if (this.step !== 'choose' || !files.length) {
        return;
      }
      files.forEach((f) => {
        const key = `${Date.now()}-${Math.random().toString(36).slice(2)}`;
        this.pending.push({
          key, name: f.name, url: URL.createObjectURL(f), slot, error: '',
        });
        this.queue.push({ key, file: f, slot });
      });
      // Files dropped while the post-upload check runs are counted when their own round starts.
      if (!this.uploadChecking) {
        this.uploadTotal += files.length;
      }
      this.drain();
    },

    // One request at a time, in drop order; then the check is read once.
    async drain() {
      if (this.uploading) {
        return;
      }
      this.uploading = true;
      while (this.queue.length) {
        const job = this.queue.shift();
        try {
          // eslint-disable-next-line no-await-in-loop
          await this.$api.uploadLangCloneBlank(this.campaign.id, job.file, job.slot);
        } catch (e) {
          const p = this.pending.find((x) => x.key === job.key);
          if (p) {
            p.error = errorText(e);
          }
        }
        this.uploadDone += 1;
      }
      // The bar stays (as "checking the matches") until the check has answered.
      this.uploadChecking = true;
      await this.readCheck();
      this.uploadChecking = false;
      this.uploading = false;
      this.uploadDone = 0;
      this.uploadTotal = 0;
      if (this.queue.length) {
        this.uploadTotal = this.queue.length;
        this.drain();
      }
    },

    pendingFor(blockId) {
      return this.pending.find((p) => p.slot === blockId) || null;
    },

    slotThumb(row) {
      const p = this.pendingFor(row.blockId);
      if (p && !p.error) {
        return p.url;
      }
      if (row.file && row.file.fileId) {
        return thumbUrl(uris.root, this.campaign.id, row.file.fileId);
      }
      return null;
    },

    stateClass(row) {
      if (row.state === 'matched') {
        return 'has-text-success';
      }
      if (row.blocks) {
        return 'has-text-danger';
      }
      return row.state === 'empty' ? 'has-text-warning-dark' : 'has-text-grey-dark';
    },

    async removeFile(f) {
      if (this.busy) {
        return;
      }
      this.busy = true;
      this.removing = f.fileId;
      try {
        await this.$api.deleteLangCloneBlank(this.campaign.id, f.fileId);
      } catch (e) {
        this.error = errorText(e);
      }
      // The row's spinner stays until the check has answered without the file.
      await this.readCheck();
      this.removing = null;
      this.busy = false;
    },

    async runTrial() {
      this.busy = true;
      this.error = '';
      try {
        const res = await this.$api.startLangClone(this.campaign.id, this.ticked);
        this.trialLangs = this.ticked.slice();
        this.status = { jobId: res.jobId, state: 'running', progress: 'starting' };
        this.applyStatus();
      } catch (e) {
        this.error = errorText(e);
      }
      this.busy = false;
    },

    async createDrafts() {
      if (!this.status || !this.confirmTicked.length) {
        return;
      }
      this.busy = true;
      this.error = '';
      try {
        await this.$api.confirmLangClone(this.campaign.id, this.status.jobId, this.confirmTicked);
        this.confirmTicked = [];
        // The page refreshes its list when the dialog closes after drafts were asked for.
        this.$emit('drafts');
        this.status = { ...this.status, state: 'creating', progress: '' };
        this.applyStatus();
      } catch (e) {
        this.error = errorText(e);
      }
      this.busy = false;
    },

    startPoll() {
      if (this.pollID) {
        return;
      }
      this.pollID = setInterval(() => this.poll(), POLL_MS);
    },

    stopPoll() {
      if (this.pollID) {
        clearInterval(this.pollID);
        this.pollID = null;
      }
    },

    async poll() {
      if (!this.status || !this.status.jobId) {
        this.stopPoll();
        return;
      }
      try {
        this.status = await this.$api.getLangCloneStatus(this.campaign.id, this.status.jobId);
        this.applyStatus();
      } catch (e) {
        this.error = errorText(e);
        this.stopPoll();
      }
    },

    previewName(lang) {
      return previewOf(this.status, lang);
    },

    imageUrl(name) {
      return jobImageUrl(uris.root, this.campaign.id, this.status.jobId, name);
    },
  },
});
</script>

<style lang="scss" scoped>
.choice-line {
  margin-left: 1.75rem;
}
.tracker-row {
  border-bottom: 1px solid rgba(0, 0, 0, 0.1);
  margin-bottom: 0;
}
.tracker-live {
  border-bottom: 1px solid rgba(0, 0, 0, 0.1);
  padding: 0.25rem 0.75rem;
}
.tracker-n {
  display: inline-block;
  min-width: 1.5rem;
  font-weight: 600;
  vertical-align: top;
}
.tracker-img {
  max-width: 12rem;
  width: 100%;
}
.tracker-thumb {
  max-width: 4rem;
  vertical-align: middle;
  margin-right: 0.5rem;
}
.slot-outline {
  border: 1px dashed rgba(0, 0, 0, 0.3);
  width: 12rem;
  padding-top: 6rem;
}
.tracker-slot.is-blocking {
  background: rgba(0, 0, 0, 0.04);
}
.tracker-slot.is-empty strong {
  text-decoration: underline;
}
.lang-clone-step {
  position: relative;
}
.inline-spinner {
  display: inline-block;
  vertical-align: middle;
  margin-right: 0.35rem;
}
.upload-progress {
  margin: 0.5rem 0;
}
.remove-file {
  vertical-align: baseline;
  height: auto;
  padding: 0 0.25rem;
}
.matched-count {
  font-weight: 600;
  margin: 0.5rem 0;
}
.langs-title {
  margin-top: 1rem;
}
.lang-tabs {
  margin-top: 1rem;
}
.lang-preview {
  max-width: 100%;
  border: 1px solid rgba(0, 0, 0, 0.1);
}
.string-row {
  border-bottom: 1px solid rgba(0, 0, 0, 0.05);
  margin-bottom: 0;
}
.confirm-step {
  margin-top: 1.5rem;
}
</style>
