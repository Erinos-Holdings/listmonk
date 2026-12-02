<template>
  <section class="logs content relative">
    <!-- Fork (page model 2, the user 2026-12-02) -- THE page header (components/PageHead.vue). -->
    <page-head>
      <template #title>
        {{ $t('logs.title') }}
      </template>
    </page-head>
    <log-view :loading="loading.logs" :lines="lines" />
  </section>
</template>

<script>
import Vue from 'vue';
import { mapState } from 'vuex';
import LogView from '../components/LogView.vue';

export default Vue.extend({
  components: {
    LogView,
  },

  data() {
    return {
      lines: [],
      pollId: null,
    };
  },

  methods: {
    getLogs() {
      this.$api.getLogs().then((data) => {
        this.lines = data;
      });
    },
  },

  computed: {
    ...mapState(['logs', 'loading']),
  },

  mounted() {
    this.getLogs();

    // Update the logs every 10 seconds.
    this.pollId = setInterval(() => this.getLogs(), 10000);
  },

  destroyed() {
    clearInterval(this.pollId);
  },
});
</script>
