<template>
  <form @submit.prevent="onSubmit">
    <section class="settings">
      <b-loading :is-full-page="true" v-if="loading.settings || isLoading" active />
      <!-- Fork (page model 2, the user 2026-12-02) -- THE page header (components/PageHead.vue). Save
           stays the solid primary: it commits the form, not a page action. -->
      <page-head>
        <template #title>
          {{ $t('settings.title') }}
          <span class="has-text-grey-light">({{ serverConfig.version }})</span>
        </template>
        <template v-if="$can('settings:manage')" #end>
          <b-button :disabled="!hasFormChanged" type="is-primary" icon-left="content-save-outline"
            native-type="submit" class="isSaveEnabled" data-cy="btn-save">
            {{ $t('globals.buttons.save') }}
          </b-button>
        </template>
      </page-head>
      <hr />

      <section class="wrap settings-wrap" v-if="form">
        <b-tabs class="settings-tabs" vertical :animated="false" v-model="tab">
          <b-tab-item :label="$t('settings.general.name')">
            <general-settings :form="form" :key="key" />
          </b-tab-item><!-- general -->

          <b-tab-item :label="$t('settings.performance.name')">
            <performance-settings :form="form" :key="key" />
          </b-tab-item><!-- performance -->

          <b-tab-item :label="$t('settings.privacy.name')">
            <privacy-settings :form="form" :key="key" />
          </b-tab-item><!-- privacy -->

          <b-tab-item :label="$t('settings.security.name')">
            <security-settings :form="form" :key="key" />
          </b-tab-item><!-- security -->

          <b-tab-item :label="$t('settings.media.title')">
            <media-settings :form="form" :key="key" />
          </b-tab-item><!-- media -->

          <b-tab-item :label="$t('settings.smtp.name')">
            <smtp-settings :form="form" :key="key" />
          </b-tab-item><!-- mail servers -->

          <b-tab-item :label="$t('settings.bounces.name')">
            <bounce-settings :form="form" :key="key" />
          </b-tab-item><!-- bounces -->

          <b-tab-item :label="$t('settings.messengers.name')">
            <messenger-settings :form="form" :key="key" />
          </b-tab-item><!-- messengers -->

          <b-tab-item :label="$t('settings.appearance.name')">
            <appearance-settings :form="form" :key="key" />
          </b-tab-item><!-- appearance -->
        </b-tabs>
      </section>
    </section>
  </form>
</template>

<script>
import Vue from 'vue';
import { mapState } from 'vuex';
import AppearanceSettings from './settings/appearance.vue';
import BounceSettings from './settings/bounces.vue';
import GeneralSettings from './settings/general.vue';
import MediaSettings from './settings/media.vue';
import MessengerSettings from './settings/messengers.vue';
import PerformanceSettings from './settings/performance.vue';
import PrivacySettings from './settings/privacy.vue';
import SecuritySettings from './settings/security.vue';
import SmtpSettings from './settings/smtp.vue';
import stepUp, { stepUpError } from '../stepUp';
import { settingsTabIndex } from '../paneState.mjs'; // eslint-disable-line import/extensions

export default Vue.extend({
  components: {
    GeneralSettings,
    PerformanceSettings,
    PrivacySettings,
    SecuritySettings,
    MediaSettings,
    SmtpSettings,
    BounceSettings,
    MessengerSettings,
    AppearanceSettings,
  },

  data() {
    return {
      // :key="key" is a ack to re-render child components every time settings
      // is pulled. Otherwise, props don't react.
      key: 0,

      isLoading: false,

      // formCopy is a stringified copy of the original settings against which
      // form is compared to detect changes.
      formCopy: '',
      form: null,
      tab: 0,
    };
  },

  methods: {
    async onSubmit() {
      const form = JSON.parse(JSON.stringify(this.form));

      // SMTP boxes.
      let hasDummy = '';
      for (let i = 0; i < form.smtp.length; i += 1) {
        // trim the host before saving
        form.smtp[i].host = form.smtp[i].host?.trim();

        // If it's the dummy UI password placeholder, ignore it.
        if (this.isDummy(form.smtp[i].password)) {
          form.smtp[i].password = '';
        } else if (this.hasDummy(form.smtp[i].password)) {
          hasDummy = `smtp #${i + 1}`;
        }

        if (form.smtp[i].strEmailHeaders && form.smtp[i].strEmailHeaders !== '[]') {
          form.smtp[i].email_headers = JSON.parse(form.smtp[i].strEmailHeaders);
        } else {
          form.smtp[i].email_headers = [];
        }
      }

      // Bounces boxes.
      for (let i = 0; i < form['bounce.mailboxes'].length; i += 1) {
        // trim the host before saving
        form['bounce.mailboxes'][i].host = form['bounce.mailboxes'][i].host?.trim();

        // If it's the dummy UI password placeholder, ignore it.
        if (this.isDummy(form['bounce.mailboxes'][i].password)) {
          form['bounce.mailboxes'][i].password = '';
        } else if (this.hasDummy(form['bounce.mailboxes'][i].password)) {
          hasDummy = `bounce #${i + 1}`;
        }
      }

      if (this.isDummy(form['upload.s3.aws_secret_access_key'])) {
        form['upload.s3.aws_secret_access_key'] = '';
      } else if (this.hasDummy(form['upload.s3.aws_secret_access_key'])) {
        hasDummy = 's3';
      }

      // Fork (campaign review, D2): the review HMAC secret is masked on GET like the others.
      if (this.isDummy(form['app.review_hmac_secret'])) {
        form['app.review_hmac_secret'] = '';
      } else if (this.hasDummy(form['app.review_hmac_secret'])) {
        hasDummy = 'review signing secret';
      }

      // Fork (BRANDHEALTH-REFRESH-SPEC D1): the brand-health refresh secret, the same treatment.
      if (this.isDummy(form['app.health_refresh_hmac_secret'])) {
        form['app.health_refresh_hmac_secret'] = '';
      } else if (this.hasDummy(form['app.health_refresh_hmac_secret'])) {
        hasDummy = 'brand health refresh signing secret';
      }

      if (this.isDummy(form['bounce.sendgrid_key'])) {
        form['bounce.sendgrid_key'] = '';
      } else if (this.hasDummy(form['bounce.sendgrid_key'])) {
        hasDummy = 'sendgrid';
      }

      if (this.isDummy(form['bounce.azure'].shared_secret)) {
        form['bounce.azure'].shared_secret = '';
      } else if (this.hasDummy(form['bounce.azure'].shared_secret)) {
        hasDummy = 'azure shared secret';
      }

      if (this.isDummy(form['security.captcha'].hcaptcha.secret)) {
        form['security.captcha'].hcaptcha.secret = '';
      } else if (this.hasDummy(form['security.captcha'].hcaptcha.secret)) {
        hasDummy = 'captcha';
      }

      if (this.isDummy(form['security.oidc'].client_secret)) {
        form['security.oidc'].client_secret = '';
      } else if (this.hasDummy(form['security.oidc'].client_secret)) {
        hasDummy = 'oidc';
      }

      if (this.isDummy(form['bounce.postmark'].password)) {
        form['bounce.postmark'].password = '';
      } else if (this.hasDummy(form['bounce.postmark'].password)) {
        hasDummy = 'postmark';
      }

      if (this.isDummy(form['bounce.forwardemail'].key)) {
        form['bounce.forwardemail'].key = '';
      } else if (this.hasDummy(form['bounce.forwardemail'].key)) {
        hasDummy = 'forwardemail';
      }

      if (this.isDummy(form['bounce.lettermint'].key)) {
        form['bounce.lettermint'].key = '';
      } else if (this.hasDummy(form['bounce.lettermint'].key)) {
        hasDummy = 'lettermint';
      }

      for (let i = 0; i < form.messengers.length; i += 1) {
        // If it's the dummy UI password placeholder, ignore it.
        if (this.isDummy(form.messengers[i].password)) {
          form.messengers[i].password = '';
        } else if (this.hasDummy(form.messengers[i].password)) {
          hasDummy = `messenger #${i + 1}`;
        }
      }

      if (hasDummy) {
        this.$utils.toast(this.$t('globals.messages.passwordChangeFull', { name: hasDummy }), 'is-danger');
        return false;
      }

      // Domain blocklist array from multi-line strings.
      form['privacy.domain_blocklist'] = form['privacy.domain_blocklist'].split('\n').map((v) => v.trim().toLowerCase()).filter((v) => v !== '');
      form['privacy.domain_allowlist'] = form['privacy.domain_allowlist'].split('\n').map((v) => v.trim().toLowerCase()).filter((v) => v !== '');

      // Fork (click tracking) -- UTM parameter map from "name=value" lines.
      if (typeof form['app.utm_params'] === 'string') {
        const params = {};
        form['app.utm_params'].split('\n').forEach((line) => {
          const l = line.trim();
          if (!l) return;
          const eq = l.indexOf('=');
          const k = (eq === -1 ? l : l.slice(0, eq)).trim();
          if (k) params[k] = eq === -1 ? '' : l.slice(eq + 1).trim();
        });
        form['app.utm_params'] = params;
      }
      if (!Array.isArray(form['app.utm_hosts'])) {
        form['app.utm_hosts'] = [];
      }

      // Fork (integrations STEPUP-ADMIN-SPEC D4) -- every settings save needs a step-up first
      // (the server refuses it without one). Before the loading flag; a cancel sends nothing.
      try {
        await stepUp(this);
      } catch (e) {
        stepUpError(this)(e);
        return false;
      }

      this.isLoading = true;
      try {
        const data = await this.$api.updateSettings(form);
        // Fork -- the save has landed, so the form is clean from here on. Two windows
        // follow in which formCopy would otherwise still be the pre-save baseline and
        // leaving the page would prompt "Discard changes?" for edits already saved:
        // the awaitRestart poll (reachable only via browser Back / the address bar,
        // as the full-page loading overlay covers the sidebar) and the getSettings()
        // fetch after it (click-reachable if that fetch is not awaited, because the
        // finally below drops the overlay). Re-baseline before both; await the reload.
        this.formCopy = JSON.stringify(this.form);
        await this.$root.awaitRestart(data);
        await this.getSettings();
      } finally {
        this.isLoading = false;
      }

      return false;
    },

    getSettings() {
      this.isLoading = true;
      return this.$api.getSettings().then((data) => {
        let d = {};
        try {
          // Create a deep-copy of the settings hierarchy.
          d = JSON.parse(JSON.stringify(data));
        } catch (err) {
          return;
        }

        // Serialize the `email_headers` array map to display on the form.
        for (let i = 0; i < d.smtp.length; i += 1) {
          d.smtp[i].strEmailHeaders = JSON.stringify(d.smtp[i].email_headers, null, 4);
        }

        // Domain blocklist array to multi-line string.
        d['privacy.domain_blocklist'] = d['privacy.domain_blocklist'].join('\n');
        d['privacy.domain_allowlist'] = d['privacy.domain_allowlist'].join('\n');

        // Fork (click tracking) -- UTM parameter map to "name=value" lines; hosts as a list.
        const utm = d['app.utm_params'] && typeof d['app.utm_params'] === 'object' ? d['app.utm_params'] : {};
        d['app.utm_params'] = Object.keys(utm).map((k) => `${k}=${utm[k]}`).join('\n');
        if (!Array.isArray(d['app.utm_hosts'])) {
          d['app.utm_hosts'] = [];
        }

        this.key += 1;
        this.form = d;
        this.formCopy = JSON.stringify(d);

        this.$nextTick(() => {
          this.isLoading = false;
        });
      });
    },

    isDummy(pwd) {
      return !pwd || (pwd.match(/•/g) || []).length === pwd.length;
    },

    hasDummy(pwd) {
      return pwd.includes('•');
    },
  },

  computed: {
    ...mapState(['serverConfig', 'loading']),

    hasFormChanged() {
      if (!this.formCopy) {
        return false;
      }
      return JSON.stringify(this.form) !== this.formCopy;
    },
  },

  beforeRouteLeave(to, from, next) {
    if (this.hasFormChanged) {
      this.$utils.confirm(this.$t('globals.messages.confirmDiscard'), () => next(true));
      return;
    }
    next(true);
  },

  mounted() {
    // DOCS-ASK-V2 R1: ?tab=<name> on entry wins over the stored tab; an unknown name is ignored.
    // Re-review F3/F4: the link is consumed like a click -- the tab stored, the query removed.
    const q = settingsTabIndex(this.$route.query.tab);
    if (q >= 0) {
      this.$utils.setPref('settings.tab', q);
    }
    if (this.$route.query.tab !== undefined) {
      const { tab, ...query } = this.$route.query; // eslint-disable-line no-unused-vars
      this.$router.replace({ query });
    }
    this.tab = q >= 0 ? q : (this.$utils.getPref('settings.tab') || 0);
    this.getSettings();
  },

  watch: {
    tab(t) {
      this.$utils.setPref('settings.tab', t);
    },
  },
});
</script>
