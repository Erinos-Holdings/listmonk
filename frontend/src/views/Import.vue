<template>
  <section class="import">
    <!-- Fork (page model 2, the user 2026-12-02) -- THE page header (components/PageHead.vue). -->
    <page-head>
      <template #title>
        {{ $t('import.title') }}
      </template>
      <!-- Fork (integrations IMPORT-SHEET-SPEC D7, D11) -- the template the form reads. -->
      <template #end>
        <b-button tag="a" href="/api/import/subscribers/sheet/template" download class="page-action"
          icon-left="download" data-cy="btn-sheet-template">
          {{ $t('import.sheet.downloadTemplate') }}
        </b-button>
      </template>
    </page-head>
    <b-loading :active="isLoading" />

    <!-- Fork (import presets) -- disposable at v7 (SPA rewrite). One button per preset from
         /api/config; a panel with only a file drop and Preview; the preview summary and a
         Confirm. Everything else about the import is fixed server-side by the preset. -->
    <section v-if="isFree() && !brandScoped && serverConfig.import_presets && serverConfig.import_presets.length" class="wrap">
      <div class="box import-preset" data-cy="import-presets">
        <template v-if="!preset.active">
          <div class="buttons">
            <b-button v-for="p in serverConfig.import_presets" :key="p.key" type="is-primary" outlined
              icon-left="file-upload-outline" :data-cy="`import-preset-${p.key}`" @click="openPreset(p)">
              {{ p.name }}
            </b-button>
          </div>
        </template>

        <template v-else>
          <h4 class="title is-5">{{ preset.active.name }}</h4>

          <template v-if="!preset.preview">
            <p>{{ $t('import.preset.headersHelp') }}</p>
            <br />
            <blockquote class="csv-example">
              <code class="csv-headers">
                <span v-for="(h, i) in preset.active.headers" :key="h">{{ h }}{{ i < preset.active.headers.length - 1 ? ',' : '' }}</span>
              </code>
            </blockquote>
            <br />
            <b-field>
              <b-upload v-model="preset.file" drag-drop expanded accept=".csv">
                <div class="has-text-centered section">
                  <p><b-icon icon="file-upload-outline" size="is-large" /></p>
                  <p>{{ $t('import.preset.fileHelp') }}</p>
                </div>
              </b-upload>
            </b-field>
            <div class="tags" v-if="preset.file">
              <b-tag size="is-medium" closable @close="preset.file = null">{{ preset.file.name }}</b-tag>
            </div>
            <div class="buttons">
              <b-button type="is-primary" :disabled="!preset.file" :loading="isProcessing" @click="previewPreset">
                {{ $t('import.preset.preview') }}
              </b-button>
              <b-button @click="closePreset">{{ $t('import.preset.cancel') }}</b-button>
            </div>
          </template>

          <template v-else>
            <!-- Fork (global brand, GLOBAL-BRAND-PHASE2-SPEC D3) -- the preview's list outside the
                 selected brand gets the S4 notice; the preset buttons and Confirm are never touched. -->
            <brand-context-notice :record-brand="presetListBrand" :kind="$t('brand.context.kindImportList')" />
            <table class="table is-fullwidth is-narrow preset-preview">
              <tbody>
                <tr>
                  <th>{{ $t('import.preset.list') }}</th>
                  <td>
                    <strong>{{ preset.preview.list.name }}</strong>
                    <b-tag v-if="preset.preview.list.exists" type="is-light">
                      {{ $t('import.preset.listExists', { id: preset.preview.list.id, count: preset.preview.list.subscriber_count || 0 }) }}
                    </b-tag>
                    <b-tag v-else type="is-success is-light">{{ $t('import.preset.listCreate') }}</b-tag>
                    <span v-if="!preset.preview.list.exists && preset.preview.list.tags && preset.preview.list.tags.length"
                      class="preset-list-tags">
                      {{ $t('import.preset.listCreateTags', { tags: preset.preview.list.tags.join(', ') }) }}
                    </span>
                    <!-- BRAND-PICKER-SPEC D5: an existing untagged list is tagged as the preset's brand on confirm. -->
                    <b-tag v-if="preset.preview.list.exists && preset.preview.list.will_tag" type="is-warning is-light"
                      class="preset-list-tag">
                      {{ $t('import.preset.listTag', { brand: preset.preview.list.brand, from: preset.preview.list.from }) }}
                    </b-tag>
                  </td>
                </tr>
                <tr>
                  <th>{{ $t('import.preset.encoding') }}</th>
                  <td>
                    <b-tag :type="preset.preview.encoding === 'utf-8' ? 'is-light' : 'is-warning is-light'">
                      {{ preset.preview.encoding }}
                    </b-tag>
                    <details v-if="preset.preview.non_ascii_names.length" class="preset-details">
                      <summary>{{ $t('import.preset.nonAsciiNames') }} ({{ preset.preview.non_ascii_names.length }})</summary>
                      <ul><li v-for="n in preset.preview.non_ascii_names" :key="n">{{ n }}</li></ul>
                    </details>
                  </td>
                </tr>
                <tr>
                  <th>{{ $t('import.preset.rows') }}</th>
                  <td>{{ preset.preview.rows }}</td>
                </tr>
                <tr>
                  <th>{{ $t('import.preset.subscribers') }}</th>
                  <td>
                    <strong>{{ preset.preview.subscribers }}</strong>
                    &nbsp;({{ $t('import.preset.new') }}: {{ preset.preview.new }},
                    {{ $t('import.preset.existing') }}: {{ preset.preview.existing }})
                  </td>
                </tr>
                <tr>
                  <th>{{ $t('import.preset.willFillName') }}</th>
                  <td>
                    {{ preset.preview.will_fill_name.length }}
                    <details v-if="preset.preview.will_fill_name.length" class="preset-details">
                      <summary>&hellip;</summary>
                      <ul>
<li v-for="f in preset.preview.will_fill_name" :key="f.email">
                        {{ f.email }}: <em>{{ f.from || '(empty)' }}</em> &rarr; <strong>{{ f.to }}</strong>
                      </li>
</ul>
                    </details>
                  </td>
                </tr>
                <tr>
                  <th>{{ $t('import.preset.willFillLang') }}</th>
                  <td>
                    {{ preset.preview.will_fill_lang.length }}
                    <details v-if="preset.preview.will_fill_lang.length" class="preset-details">
                      <summary>&hellip;</summary>
                      <ul><li v-for="f in preset.preview.will_fill_lang" :key="f.email">{{ f.email }}: {{ f.lang }}</li></ul>
                    </details>
                  </td>
                </tr>
                <tr>
                  <th>{{ $t('import.preset.langLess') }}</th>
                  <td>
                    {{ preset.preview.lang_less }}
                    <details v-if="preset.preview.unmapped_locales.length" class="preset-details">
                      <summary>{{ $t('import.preset.unmappedLocales') }} ({{ preset.preview.unmapped_locales.length }})</summary>
                      <ul><li v-for="u in preset.preview.unmapped_locales" :key="u.email">{{ u.email }}: {{ u.locale }}</li></ul>
                    </details>
                  </td>
                </tr>
                <tr>
                  <th>{{ $t('import.preset.duplicates') }}</th>
                  <td>
                    {{ preset.preview.duplicates.length }}
                    <details v-if="preset.preview.duplicates.length" class="preset-details">
                      <summary>&hellip;</summary>
                      <ul><li v-for="d in preset.preview.duplicates" :key="d.email">{{ d.email }} (rows {{ d.rows.join(', ') }})</li></ul>
                    </details>
                  </td>
                </tr>
                <tr>
                  <th>{{ $t('import.preset.skipped') }}</th>
                  <td>
                    {{ preset.preview.skipped.length }}
                    <details v-if="preset.preview.skipped.length" class="preset-details">
                      <summary>&hellip;</summary>
                      <ul><li v-for="s in preset.preview.skipped" :key="s.row">row {{ s.row }}: {{ s.email }} &mdash; {{ s.reason }}</li></ul>
                    </details>
                  </td>
                </tr>
                <tr v-if="preset.preview.warnings.length">
                  <th>{{ $t('import.preset.warnings') }}</th>
                  <td class="has-text-danger">
                    <ul><li v-for="w in preset.preview.warnings" :key="w">{{ w }}</li></ul>
                  </td>
                </tr>
              </tbody>
            </table>
            <div class="buttons">
              <b-button type="is-primary" :disabled="preset.preview.subscribers === 0" :loading="isProcessing"
                data-cy="import-preset-confirm" @click="confirmPreset">
                {{ $t('import.preset.confirm') }}
              </b-button>
              <b-button @click="closePreset">{{ $t('import.preset.cancel') }}</b-button>
            </div>
          </template>
        </template>
      </div>
    </section>

    <!-- Fork (integrations IMPORT-SHEET-SPEC D11) -- the plain-column sheet import: options, a file,
         Preview (writes nothing), then Confirm. The decisions live in importSheet.mjs. -->
    <section v-if="isFree()" class="wrap">
      <!-- D13 -- the standing one-off notice: every user, both modes, not dismissible. -->
      <b-message type="is-warning" :closable="false" class="mb-4" data-cy="one-off-banner">
        {{ $t('import.oneOffBanner') }}
      </b-message>

      <form @submit.prevent="onPreview" class="box">
        <div>
          <div class="columns">
            <div class="column">
              <b-field :label="$t('import.mode')" :addons="false">
                <div>
                  <b-radio v-model="form.mode" name="mode" native-value="subscribe" data-cy="check-subscribe">
                    {{ $t('import.subscribe') }}
                  </b-radio>
                  <p class="help">{{ $t('import.sheet.modeSubscribeHelp') }}</p>
                  <!-- Fork (brand opt-out guard, D10) -- a brand manager imports in subscribe mode only. -->
                  <template v-if="!brandScoped">
                    <b-radio v-model="form.mode" name="mode" native-value="blocklist" data-cy="check-blocklist">
                      {{ $t('import.blocklist') }}
                    </b-radio>
                    <p class="help">{{ $t('import.sheet.modeBlocklistHelp') }}</p>
                  </template>
                </div>
              </b-field>
            </div>
            <!-- Status: subscribe mode only (blocklist mode has one value). Confirmed is the default. -->
            <div class="column" v-if="form.mode === 'subscribe'">
              <b-field :label="$t('globals.fields.status')" :addons="false" :message="$t('import.sheet.statusHelp')">
                <div>
                  <b-radio v-model="form.subStatus" name="subStatus" native-value="confirmed" data-cy="check-confirmed">
                    {{ $t('subscribers.status.confirmed') }}
                  </b-radio>
                  <p class="help">{{ $t('import.sheet.statusConfirmedHelp') }}</p>
                  <b-radio v-model="form.subStatus" name="subStatus" native-value="unconfirmed"
                    data-cy="check-unconfirmed">
                    {{ $t('subscribers.status.unconfirmed') }}
                  </b-radio>
                  <p class="help">{{ $t('import.sheet.statusUnconfirmedHelp') }}</p>
                </div>
              </b-field>
            </div>
          </div>

          <!-- Fork (brand opt-out guard, D10) -- a brand manager's import fills and changes nothing on
               existing people (the stock statement, server-enforced). -->
          <b-message v-if="brandScoped" type="is-info" class="mb-4" data-cy="brand-scope-help">
            {{ $t('import.brandScopeHelp') }}
          </b-message>

          <!-- Fork (evergreen) -- imported people are not new; keep automatic campaigns off them. -->
          <div class="columns" v-if="form.mode === 'subscribe'">
            <div class="column">
              <b-field :label="$t('subscribers.backfill')" :message="$t('subscribers.backfillHelp')">
                <div>
                  <b-switch v-model="form.backfill" name="backfill" data-cy="backfill" />
                </div>
              </b-field>
            </div>
          </div>

          <list-selector v-if="form.mode === 'subscribe'" :label="$t('globals.terms.lists')"
            :placeholder="$t('import.listSubHelp')" :message="$t('import.listSubHelp')" v-model="form.lists"
            :selected="form.lists" :all="targetLists" />
          <hr />

          <b-field :label="$t('import.sheet.fileLabel')" label-position="on-border">
            <b-upload v-model="form.file" drag-drop expanded accept=".csv">
              <div class="has-text-centered section">
                <p>
                  <b-icon icon="file-upload-outline" size="is-large" />
                </p>
                <p>{{ $t('import.sheet.fileHelp') }}</p>
              </div>
            </b-upload>
          </b-field>
          <div class="tags" v-if="form.file">
            <b-tag size="is-medium" closable @close="clearFile">
              {{ form.file.name }}
            </b-tag>
          </div>

          <div v-if="!shownPreview" class="buttons">
            <b-button native-type="submit" type="is-primary" :disabled="!previewAllowed" :loading="isProcessing"
              data-cy="btn-sheet-preview">
              {{ $t('import.preset.preview') }}
            </b-button>
          </div>

          <!-- The preview (D8): counts, the selected lists, the warnings, then Confirm or Cancel. -->
          <div v-else class="sheet-preview" data-cy="sheet-preview">
            <table class="table is-fullwidth is-narrow preset-preview">
              <tbody>
                <tr v-for="r in previewSummary" :key="r.key">
                  <th>{{ $t(r.key) }}</th>
                  <td :class="{ 'has-text-danger': r.warn }">{{ r.value }}</td>
                </tr>
                <tr v-for="l in previewLists" :key="`list-${l.id}`">
                  <th>{{ l.name }}</th>
                  <td>
                    {{ $t('import.sheet.listCounts', { already: l.already, add: l.willAdd, optout: l.skippedOptout }) }}
                  </td>
                </tr>
              </tbody>
            </table>
            <b-message v-for="w in previewWarnings" :key="w.key + (w.params.list || '')" type="is-warning"
              :closable="false" class="mb-3" data-cy="sheet-warning">
              {{ $t(w.key, w.params) }}
              <ul v-if="w.items.length" class="sheet-warning-items">
                <li v-for="(it, i) in w.items" :key="i">{{ it }}</li>
              </ul>
            </b-message>
            <div class="buttons">
              <b-button type="is-primary" :disabled="!confirmAllowed" :loading="isProcessing"
                data-cy="btn-sheet-confirm" @click="onConfirm">
                {{ $t('import.preset.confirm') }}
              </b-button>
              <b-button @click="discardPreview">{{ $t('import.preset.cancel') }}</b-button>
            </div>
          </div>
        </div>
      </form>
      <br /><br />

      <div class="import-help">
        <h5 class="title is-size-6">
          {{ $t('import.instructions') }}
        </h5>
        <p>{{ $t('import.sheet.instructionsHelp') }}</p>
        <br />
        <blockquote class="csv-example">
          <code class="csv-headers">
            <span v-for="(h, i) in sheetHeaders" :key="h">{{ h }}{{ i < sheetHeaders.length - 1 ? ',' : '' }}</span>
          </code>
        </blockquote>
        <br />
        <p>{{ $t('import.sheet.columnsHelp') }}</p>
        <p>{{ $t('import.sheet.langHelp', { codes: langCodes }) }}</p>
        <p>{{ $t('import.sheet.existingHelp') }}</p>

        <hr />

        <h5 class="title is-size-6">
          {{ $t('import.csvExample') }}
        </h5>

        <pre class="csv-example" v-text="example" />
        <p>
          <router-link :to="{ name: 'doc', params: { slug: 'sending-a-campaign' }, hash: '#send-to-a-sheet' }"
            data-cy="sheet-guide-link">
            {{ $t('import.sheet.guideLink') }}
          </router-link>
        </p>
      </div>
    </section><!-- upload //-->

    <section v-if="isRunning() || isDone()" class="wrap status box has-text-centered">
      <b-progress :value="progress" show-value type="is-success" />
      <br />
      <p
        :class="['is-size-5', 'is-capitalized', { 'has-text-success': status.status === 'finished' }, { 'has-text-danger': (status.status === 'failed' || status.status === 'stopped') }]">
        {{ status.status }}
      </p>

      <p>{{ $t('import.recordsCount', { num: status.imported, total: status.total }) }}</p>
      <!-- Fork (brand opt-out guard, integrations BRAND-OPTOUT-GUARD-SPEC D6) -- a subset of the
           imported count: people who unsubscribed from the brand are not added to its lists. -->
      <p v-if="status.skippedOptout > 0" class="has-text-weight-semibold" data-cy="skipped-optout">
        {{ $t('import.skippedOptout', { num: status.skippedOptout }) }}
      </p>
      <p v-if="status.skippedOptout > 0" class="is-size-7 has-text-grey">
        {{ $t('import.skippedOptoutHelp') }}
      </p>
      <!-- Fork (LIST-GRID-SPEC D13) -- rows imported with their unrecognised language dropped. -->
      <b-message v-if="status.langDropped > 0" type="is-warning" class="has-text-left mt-3" data-cy="lang-dropped">
        {{ $t('import.langDropped', { num: status.langDropped }) }}
      </b-message>
      <br />

      <p>
        <b-button @click="stopImport" :loading="isProcessing" icon-left="file-upload-outline" type="is-primary">
          {{ isDone() ? $t('import.importDone') : $t('import.stopImport') }}
        </b-button>
      </p>
      <br />

      <div class="import-logs">
        <log-view :lines="logs" :loading="false" />
      </div>
    </section>
  </section>
</template>

<script>
import Vue from 'vue';
import { mapState } from 'vuex';
import ListSelector from '../components/ListSelector.vue';
import LogView from '../components/LogView.vue';
import BrandContextNotice from '../components/BrandContextNotice.vue';
import brandScopeMixin from '../brandScopeMixin';
import { filterByIds, presetNoticeBrand, scopeUnion } from '../brandScope.mjs'; // eslint-disable-line import/extensions
import { addableLists } from '../campaignListUx.mjs'; // eslint-disable-line import/extensions
import { isBrandScopedImporter } from '../accessPolicy.mjs'; // eslint-disable-line import/extensions
import {
  canConfirm, canPreview, defaultStatus, freshForm, isPreviewStale, listRows, previewKey, sheetParams,
  summaryRows, warnings,
} from '../importSheet.mjs'; // eslint-disable-line import/extensions
import { CAMPAIGN_LANGS } from '../langs';

export default Vue.extend({
  components: {
    ListSelector,
    LogView,
    BrandContextNotice,
  },

  // Fork (global brand, integrations GLOBAL-BRAND-PHASE2-SPEC D3) -- computes from the store only.
  mixins: [brandScopeMixin],

  props: {
    data: { type: Object, default: () => { } },
    isEditing: { type: Boolean, default: false },
  },

  data() {
    return {
      // Fork (IMPORT-SHEET-SPEC D11) -- importSheet.mjs::freshForm (Confirmed is the default).
      form: freshForm(),
      example: '',

      // The shown sheet preview and the form key it was made for (null until Preview).
      sheet: { preview: null, key: null },

      // Fork (import presets) -- the active preset panel: which preset, the dropped file,
      // and the server's preview (null until Preview is clicked).
      preset: { active: null, file: null, preview: null },

      // Initial page load still has to wait for the status API to return
      // to either show the form or the status box.
      isLoading: true,

      isProcessing: false,
      status: { status: '' },
      logs: [],
      pollID: null,
    };
  },

  watch: {
    'form.mode': function formMode() {
      // Select the mode's default status whenever mode changes (Confirmed on return to Subscribe).
      this.form.subStatus = defaultStatus(this.form.mode);
    },

    // Changing the mode, status, lists, the not-new switch or the file discards a shown preview.
    formKey() {
      if (this.sheet.preview && isPreviewStale(this.sheet, this.form)) {
        this.discardPreview();
      }
    },
  },

  methods: {
    clearFile() {
      this.form.file = null;
    },

    discardPreview() {
      this.sheet = { preview: null, key: null };
    },

    // The multipart body for the sheet routes: the file and the params (importSheet.mjs).
    sheetBody(hash) {
      const body = new FormData();
      body.set('params', JSON.stringify(sheetParams(this.form)));
      body.set('file', this.form.file, this.form.file.name);
      if (hash) {
        body.set('content_hash', hash);
      }
      return body;
    },

    onPreview() {
      if (!this.previewAllowed) {
        return;
      }
      this.isProcessing = true;
      const key = previewKey(this.form);
      this.$api.previewImportSheet(this.sheetBody()).then((data) => {
        this.isProcessing = false;
        this.sheet = { preview: data, key };
      }, () => {
        this.isProcessing = false;
      });
    },

    onConfirm() {
      if (!this.confirmAllowed) {
        return;
      }
      this.isProcessing = true;
      this.$api.importSheet(this.sheetBody(this.sheet.preview.content_hash)).then(() => {
        this.$utils.toast(this.$t('import.importStarted'));
        this.discardPreview();
        this.pollStatus();
      }, () => {
        this.isProcessing = false;
      });
    },

    // Fork (import presets).
    openPreset(p) {
      this.preset = { active: p, file: null, preview: null };
    },

    closePreset() {
      this.preset = { active: null, file: null, preview: null };
      this.isProcessing = false;
    },

    previewPreset() {
      this.isProcessing = true;
      const params = new FormData();
      params.set('file', this.preset.file, this.preset.file.name);
      this.$api.previewImportPreset(this.preset.active.key, params).then((data) => {
        this.isProcessing = false;
        this.preset.preview = data;
      }, () => {
        this.isProcessing = false;
      });
    },

    confirmPreset() {
      this.isProcessing = true;
      const params = new FormData();
      params.set('file', this.preset.file, this.preset.file.name);
      params.set('content_hash', this.preset.preview.content_hash);
      this.$api.importPreset(this.preset.active.key, params).then(() => {
        this.$utils.toast(this.$t('import.importStarted'));
        this.closePreset();
        this.pollStatus();
      }, () => {
        this.isProcessing = false;
      });
    },

    // Returns true if we're free to do an upload.
    isFree() {
      if (this.status.status === 'none') {
        return true;
      }
      return false;
    },

    // Returns true if an import is running.
    isRunning() {
      if (this.status.status === 'importing'
        || this.status.status === 'stopping') {
        return true;
      }
      return false;
    },

    isSuccessful() {
      return this.status.status === 'finished';
    },

    isFailed() {
      return (
        this.status.status === 'stopped'
        || this.status.status === 'failed'
      );
    },

    // Returns true if an import has finished (failed or successful).
    isDone() {
      if (this.status.status === 'finished'
        || this.status.status === 'stopped'
        || this.status.status === 'failed'
      ) {
        return true;
      }
      return false;
    },

    pollStatus() {
      // Clear any running status polls.
      clearInterval(this.pollID);

      // Poll for the status as long as the import is running.
      this.pollID = setInterval(() => {
        this.$api.getImportStatus().then((data) => {
          this.isProcessing = false;
          this.isLoading = false;
          this.status = data;
          this.getLogs();

          if (!this.isRunning()) {
            clearInterval(this.pollID);
          }
        }, () => {
          this.isProcessing = false;
          this.isLoading = false;
          this.status = { status: 'none' };
          clearInterval(this.pollID);
        });
        return true;
      }, 250);
    },

    getLogs() {
      this.$api.getImportLogs().then((data) => {
        this.logs = data.split('\n').map((line) => line.replace(/\s+importer\.go:\d+:\s*/, ' *: '));
        Vue.nextTick(() => {
          // vue.$refs doesn't work as the logs textarea is rendered dynamically.
          const ref = document.getElementById('import-log');
          if (ref) {
            ref.scrollTop = ref.scrollHeight;
          }
        });
      });
    },

    // Cancel a running import or clears a finished import.
    stopImport() {
      this.isProcessing = true;
      this.$api.stopImport().then(() => {
        this.pollStatus();
        this.resetForm();
      });
    },

    // A plain example: no JSON anywhere (D11).
    renderExample() {
      this.example = 'email,name,lang\n'
        + 'ana@example.com,Ana Lopez,es\n'
        + 'sam@example.com,Sam Lee,\n'
        + 'claire@example.com,,fr';
    },

    // Back to the defaults (Confirmed), with no preview shown.
    resetForm() {
      this.form = freshForm();
      this.discardPreview();
    },
  },

  computed: {
    ...mapState(['lists', 'serverConfig', 'profile']),

    // Fork (brand opt-out guard, integrations BRAND-OPTOUT-GUARD-SPEC D10) -- a brand manager
    // without subscribers:import: subscribe mode only, nothing filled on existing people, no presets.
    brandScoped() {
      return isBrandScopedImporter(this.profile);
    },

    // Fork (global brand, D3) -- the free-form target picker offers scope ∪ the lists already
    // chosen (Phase 1 D10's union rule): a ?list_id= prefill outside the scope stays selected,
    // addable and removable, and a selection change drops nothing. Under All every list.
    // Fork (integrations JOURNEY-UX-SPEC A1.2) -- never a no_purchase step list: an import naming
    // one is refused at start, in any mode (the server is the control).
    targetLists() {
      const ids = scopeUnion(this.scopeListIds, [this.form.lists]);
      return addableLists(filterByIds(this.lists, ids));
    },

    // Fork (IMPORT-SHEET-SPEC D11) -- the sheet form's derived state (importSheet.mjs).
    formKey() {
      return previewKey(this.form);
    },

    shownPreview() {
      return isPreviewStale(this.sheet, this.form) ? null : this.sheet.preview;
    },

    previewAllowed() {
      return canPreview(this.form);
    },

    confirmAllowed() {
      return canConfirm(this.sheet, this.form);
    },

    previewSummary() {
      return this.shownPreview ? summaryRows(this.shownPreview) : [];
    },

    previewLists() {
      return this.shownPreview ? listRows(this.shownPreview) : [];
    },

    previewWarnings() {
      return this.shownPreview ? warnings(this.shownPreview) : [];
    },

    // The columns: the parser's own set from /api/config (email,name,lang today).
    sheetHeaders() {
      const s = this.serverConfig.import_sheet;
      return s && s.headers && s.headers.length ? s.headers : ['email', 'name', 'lang'];
    },

    langCodes() {
      return CAMPAIGN_LANGS.map((l) => l.code).join(', ');
    },

    // Fork (global brand, D3) -- the preset preview's list brand for the notice.
    presetListBrand() {
      return presetNoticeBrand(this.preset.preview && this.preset.preview.list, this.lists);
    },

    // Import progress bar value.
    progress() {
      if (!this.status || !this.status.total > 0) {
        return 0;
      }
      return Math.ceil((this.status.imported / this.status.total) * 100);
    },
  },

  mounted() {
    this.renderExample();
    this.pollStatus();

    const ids = this.$utils.parseQueryIDs(this.$route.query.list_id);
    if (ids.length > 0 && this.lists.results) {
      this.$nextTick(() => {
        this.form.lists = addableLists(this.lists.results.filter((l) => ids.indexOf(l.id) > -1));
      });
    }
  },
});
</script>

<style lang="scss" scoped>
/* Fork (import presets) */
.preset-preview th {
  white-space: nowrap;
  width: 1%;
}
/* Fork (IMPORT-SHEET-SPEC D11) */
.sheet-warning-items {
  margin: 0.25rem 0 0 1rem;
  list-style: disc;
}
.preset-details {
  margin-top: 0.25rem;
  summary {
    cursor: pointer;
  }
  ul {
    margin: 0.25rem 0 0.5rem 1rem;
    list-style: disc;
  }
}
</style>
