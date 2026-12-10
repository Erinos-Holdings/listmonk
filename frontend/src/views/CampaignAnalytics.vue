<template>
  <section class="analytics content relative">
    <!-- Fork (page model 2, the user 2026-12-02) -- the page header: Analytics, then Matrix | Campaign
         as tabs right of the title (CAMPAIGN-MATRIX-SPEC D3, MATRIX-POLISH-SPEC D2: a URL carrying ?id=
         always opens Campaign; Matrix by default, kept per browser session). Each pane's filters sit
         under it, left-aligned. -->
    <page-head :title="$t('analytics.title')" :value="pane" :tabs="paneTabs" data-cy="analytics-head" @input="selectPane">
      <template v-if="pane === 'matrix'" #end>
        <doc-link slug="matrices" />
      </template>
    </page-head>
    <div v-if="serverConfig.privacy.disable_tracking || !serverConfig.privacy.individual_tracking"
      class="notification is-info">
      <template v-if="serverConfig.privacy.disable_tracking">
        {{ $t('analytics.trackingDisabled') }}
      </template>
      <template v-else-if="!serverConfig.privacy.individual_tracking">
        {{ $t('analytics.nonIndividualTracking') }}
      </template>
    </div>

    <campaign-matrix v-if="pane === 'matrix'" />

    <template v-else>
    <!-- Fork (global brand, integrations GLOBAL-BRAND-SPEC D9/D11, S4) -- a prefilled campaign
         outside the selected brand stays selected, with the notice (one line per such brand). -->
    <brand-context-notice v-for="b in noticeBrands" :key="`notice-${b}`" :record-brand="b"
      :kind="$tc('globals.terms.campaign', 1).toLowerCase()" />

    <!-- Page model 2: the fields' on-border labels need room below the header rule. -->
    <form class="analytics-form" @submit.prevent="onSubmit">
      <div class="columns">
        <div class="column is-6">
          <b-field :label="$t('globals.terms.campaigns')" label-position="on-border">
            <b-taginput v-model="form.campaigns" :data="queriedCampaigns" name="campaigns" ellipsis icon="tag-outline"
              :placeholder="$t('globals.terms.campaigns')" autocomplete :allow-new="false" :open-on-focus="true"
              :before-adding="isCampaignSelected" @typing="queryCampaigns" @focus="queryCampaigns" field="name"
              :loading="isSearchLoading" @add="applyDefaultDates" @remove="applyDefaultDates" />
          </b-field>
        </div>

        <div class="column is-5">
          <div class="columns">
            <div class="column is-6">
              <b-field data-cy="from" :label="$t('analytics.fromDate')" label-position="on-border">
                <b-datetimepicker v-model="form.from" icon="calendar-clock" :timepicker="{ hourFormat: '24' }"
                  :datetime-formatter="formatDateTime" @input="onFromDateChange" />
              </b-field>
            </div>
            <div class="column is-6">
              <b-field data-cy="to" :label="$t('analytics.toDate')" label-position="on-border">
                <b-datetimepicker v-model="form.to" icon="calendar-clock" :timepicker="{ hourFormat: '24' }"
                  :datetime-formatter="formatDateTime" @input="onToDateChange" />
              </b-field>
            </div>
          </div><!-- columns -->
          <!-- Fork (brand analytics, BRAND-ANALYTICS-SPEC D11) -->
          <p class="is-size-7 has-text-grey date-hint" data-cy="date-hint">{{ $t('analytics.dateRangeHint') }}</p>
          <!-- Fork (campaign rates, CAMPAIGN-RATES-SPEC follow-up); integrations CONFIRMED-OPENS-SPEC D4
               -- the ceiling note appended. -->
          <p class="is-size-7 has-text-grey date-hint" data-cy="rate-hint">{{ $t('analytics.rateHint') }} {{ $t('analytics.viewsCeiling') }}</p>
        </div><!-- columns -->

        <div class="column is-1">
          <b-button native-type="submit" type="is-primary" icon-left="magnify" :disabled="form.campaigns.length === 0"
            data-cy="btn-search" />
        </div>
      </div><!-- columns -->
    </form>

    <!-- Fork (campaign conversions, integrations CAMPAIGN-CONVERSIONS-SPEC D11) -- the Tracked and
         Matched header cells over the selected campaigns and date range (by purchase time), summed
         over the covered campaigns; '—' when none is covered (or no conversions doc exists). Sales
         (whole dollars) in bold, the order count beneath at the same size, not bold (2026-10-29); the
         definitions are in the hover. -->
    <section v-if="conversions.fetched" class="conversions conversions-card mt-5 relative" data-cy="conversions">
      <b-loading v-if="conversions.loading" active :is-full-page="false" />
      <h4>{{ $t('analytics.conversions.title') }}</h4>
      <div class="conv-measures">
        <div v-for="m in conversionHeaderCells" :key="m.key" class="conv-measure" :title="m.tip"
          :data-cy="`conversions-${m.key}`">
          <p class="heading">{{ $t(`analytics.conversions.${m.key}`) }}</p>
          <!-- Not covered: sales is '' and orders is the dash -- the dash goes on top, nothing below. -->
          <p class="title is-4 mb-2 conv-sales">{{ m.cell.sales || m.cell.orders }}</p>
          <p v-if="m.cell.sales" class="title is-4 has-text-weight-normal conv-orders">
            {{ m.cell.orders }} {{ $tc('analytics.conversions.orders', m.cell.orders === '1' ? 1 : 2) }}
          </p>
          <!-- Fork (matrix polish, MATRIX-POLISH-SPEC D8.2) -- the AOV line (sales / orders, two
               decimals); none at 0 orders or when not covered. -->
          <p v-if="m.cell.aov" class="is-size-7 has-text-grey-dark conv-aov" :data-cy="`conversions-${m.key}-aov`">
            {{ $t('analytics.conversions.aov', { aov: m.cell.aov }) }}
          </p>
        </div>
        <!-- Orders by day after send (2026-10-29): beside Matched, after its own divider, in a white
             box -- read with the totals, so it shows without expanding anything. Only when there are
             dated orders (an evergreen-only selection has none to bucket). -->
        <div v-if="conversionArrivals.max" class="conv-measure" data-cy="conversions-arrivals">
          <div class="conv-arrivals-box">
            <p class="heading mb-1">{{ $t('analytics.conversions.arrivals') }}</p>
            <div class="conv-arrivals">
              <div v-for="b in conversionArrivals.buckets" :key="b.label" class="conv-arrival"
                :title="`${b.label}: ${b.orders} · ${usd(b.sales)}`">
                <span class="conv-arrival-count">{{ b.orders }}</span>
                <span class="conv-arrival-bar"
                  :style="{ height: `${Math.max(2, (b.orders / conversionArrivals.max) * 48)}px` }" />
                <span class="conv-arrival-label">{{ b.label }}</span>
              </div>
            </div>
          </div>
          <p v-if="conversionArrivals.undated" class="is-size-7 conv-hint mt-1">
            {{ $t('analytics.conversions.undated', { n: conversionArrivals.undated }) }}
          </p>
        </div>
      </div>
      <p class="is-size-7 conv-hint" data-cy="conversions-hint">{{ $t('analytics.conversions.hint') }}</p>

      <!-- The drill-down (2026-10-29): the stored orders behind the totals, sortable, and a CSV of
           every row (conversionOrders.mjs). Collapsed by default; the rows are read with the totals
           (the arrivals chart above needs them). No subscriber data is stored, so none is shown. -->
      <b-button size="is-small" class="conv-toggle mt-3" :icon-left="conversions.open ? 'arrow-up' : 'arrow-down'"
        data-cy="conversions-orders-toggle" @click="toggleConversionOrders">
        {{ $t(conversions.open ? 'analytics.conversions.hideOrders' : 'analytics.conversions.showOrders') }}
      </b-button>
      <div v-if="conversions.open" class="conv-orders-panel mt-4 relative" data-cy="conversions-orders">
        <b-loading v-if="conversions.ordersLoading" active :is-full-page="false" />
        <template v-if="conversions.orders && conversions.orders.length">
          <div class="is-flex is-justify-content-flex-end mb-3">
            <b-button size="is-small" icon-left="cloud-download-outline" data-cy="conversions-orders-csv"
              @click="downloadConversionOrders">
              {{ $t('analytics.conversions.downloadCsv') }}
            </b-button>
          </div>
          <b-table :data="conversionOrderRows" narrowed hoverable paginated :per-page="25"
            backend-sorting :default-sort="[conversions.ordersSort.field, conversions.ordersSort.order]"
            @sort="onConversionOrdersSort" class="conv-orders-table">
            <b-table-column v-slot="props" field="purchased_at" :label="$t('analytics.conversions.purchased')" sortable>
              {{ formatDateTime(props.row.purchased_at) }}
            </b-table-column>
            <b-table-column v-slot="props" field="order_id" :label="$t('analytics.conversions.order')">
              <code>{{ props.row.order_id }}</code>
            </b-table-column>
            <b-table-column v-slot="props" field="campaign_name" :label="$tc('globals.terms.campaign')" sortable>
              {{ props.row.campaign_name }}
            </b-table-column>
            <b-table-column v-slot="props" field="day" :label="$t('analytics.conversions.dayAfterSend')" numeric sortable>
              {{ props.row.day === null ? '—' : `D${props.row.day}` }}
            </b-table-column>
            <b-table-column v-slot="props" field="sales_usd" :label="$t('analytics.conversions.sales')" numeric sortable>
              {{ usd(props.row.sales_usd) }}
            </b-table-column>
            <b-table-column v-slot="props" field="tracked" :label="$t('analytics.conversions.tracked')" centered sortable>
              <b-icon v-if="props.row.tracked" icon="check" size="is-small" />
            </b-table-column>
            <b-table-column v-slot="props" field="matched" :label="$t('analytics.conversions.matched')" centered sortable>
              <b-icon v-if="props.row.matched" icon="check" size="is-small" />
            </b-table-column>
          </b-table>
        </template>
        <p v-else-if="!conversions.ordersLoading" class="has-text-grey">{{ $t('analytics.conversions.noOrders') }}</p>
      </div>
    </section>

    <!-- Integrations DOC-ALIGNMENT-SPEC D7 (lifecycle item 13: the skipped count stays on the
         campaign's analytics) -- each selected campaign's Smart Sending skips, rendered by the
         Campaign Matrix's own cell (a journey '—', a switched-off broadcast "off"). Display only. -->
    <p v-if="skippedRows.length" class="is-size-7 mt-5 analytics-skipped" data-cy="analytics-skipped">
      <span class="has-text-weight-bold" :title="$t('campaigns.skippedHelp')">{{ $t('campaigns.skipped') }}</span>
      <!-- Integrations SIXTY-DAY-OPENS-SPEC D5 -- the Matrix's glyph: expanded, each campaign's figure
           is followed by its three reason counts (component state, collapsed on every load). -->
      <button type="button" class="expand-btn ml-1" data-cy="analytics-skipped-expand"
        :title="$t(skippedExpanded ? 'analytics.matrix.skippedCollapse' : 'analytics.matrix.skippedExpand')"
        :aria-label="$t(skippedExpanded ? 'analytics.matrix.skippedCollapse' : 'analytics.matrix.skippedExpand')"
        :aria-expanded="skippedExpanded ? 'true' : 'false'" @click="skippedExpanded = !skippedExpanded" />
      <span v-for="s in skippedRows" :key="s.id" class="ml-3" :data-cy="`analytics-skipped-${s.id}`">{{ s.name }}: {{ s.text }}<template
        v-if="s.reasons"> (<span v-for="(r, i) in s.reasons" :key="r.field" :title="$t(`${r.label}Help`)">{{ i ? ', ' : '' }}{{ $t(r.label) }} {{ r.text }}</span>)</template></span>
    </p>

    <section class="charts mt-5">
      <div class="chart" v-for="(v, k) in charts" :key="k">
        <div class="columns">
          <div class="column is-9">
            <b-loading v-if="v.loading" :active="v.loading" :is-full-page="false" />
            <!-- Fork (campaign rates) -- the total as a rate over the selection's Sent, count in grey,
                 the campaigns list's shape; the count alone when nothing was sent. -->
            <!-- Fork (campaign send series, integrations CAMPAIGN-SEND-SERIES-SPEC D7) -- the combined
                 Bounces chart and its split are replaced by the Hard Bounces, Soft Bounces and
                 Complaints charts; each header is its own series summed over the window, over Sent. -->
            <!-- Integrations CONFIRMED-OPENS-SPEC D2 -- beside the Views figure, Confirmed opens from the
                 Gmail gap rows this pane already holds (no request of its own); not rendered while that
                 read loads, when it failed, or with no rate (gmailGap.mjs::confirmedOpens). -->
            <h4 v-if="v.type !== 'bar'" :data-cy="`${k}-total`">
              {{ v.name }}
              <template v-if="!v.loading && totalCells[k].pct">{{ totalCells[k].pct }}</template>
              <span class="has-text-grey-light">({{ totalCells[k].count }})</span>
              <span v-if="k === 'views' && confirmedFigure" class="has-text-grey-light is-size-6 ml-2"
                :title="$t('analytics.confirmedOpensHelp')" data-cy="confirmed-opens">
                {{ $t('analytics.confirmedOpens', confirmedFigure) }}
              </span>
            </h4>
            <!-- Fork (shop-link header total, 2026-10-19) -- Links too: its clicks over Sent, count in grey. -->
            <h4 v-else-if="k !== 'shopLinks'">
              {{ v.name }}
              <template v-if="!v.loading && totalCells[k].pct">{{ totalCells[k].pct }}</template>
              <span class="has-text-grey-light">({{ totalCells[k].count }})</span>
            </h4>
            <!-- Fork (shop-link rate, integrations SHOP-LINK-RATE-SPEC D6) -- the Counts | Rate toggle
                 in the chart's header row (the .segmented LaunchFilter shape). -->
            <div v-else class="shop-links-head" data-cy="shop-links-head">
              <!-- Fork (shop-link header total, 2026-10-19) -- the Clicks header's shape: the
                   shop-link clicks as a rate over Sent, the count in grey. -->
              <h4>
                {{ v.name }}
                <template v-if="!v.loading && shopLinksHeaderCell.pct">{{ shopLinksHeaderCell.pct }}</template>
                <span class="has-text-grey-light">({{ shopLinksHeaderCell.count }})</span>
              </h4>
              <div class="shop-links-controls">
                <!-- Fork (hide No link, 2026-10-19) -- drops the No link bar from either view. -->
                <b-checkbox v-model="shopLinksHideNoneModel" size="is-small" data-cy="shop-links-hide-none">
                  {{ $t('analytics.shopLinksHideNone') }}
                </b-checkbox>
                <b-field class="segmented" role="group" :aria-label="$t('analytics.shopLinksView')">
                  <b-radio-button v-model="shopLinksViewModel" native-value="counts" size="is-small" type="is-primary"
                    data-cy="shop-links-counts">
                    {{ $t('analytics.shopLinksCounts') }}
                  </b-radio-button>
                  <b-radio-button v-model="shopLinksViewModel" native-value="rate" size="is-small" type="is-primary"
                    data-cy="shop-links-rate">
                    {{ $t('analytics.shopLinksRate') }}
                  </b-radio-button>
                </b-field>
              </div>
            </div>
            <!-- Fork (shop-link header total, 2026-10-19) -- the Clicks and Links hints: unique clickers
                 versus per-link clickers. -->
            <p v-if="k === 'clicks'" class="is-size-7 has-text-grey" data-cy="clicks-hint">{{ $t('analytics.clicksHint') }}</p>
            <!-- Fork (bounce types, integrations BOUNCE-TYPES-SPEC D4) -- the Bounces hint. -->
            <p v-if="k === 'hardBounces'" class="is-size-7 has-text-grey" data-cy="bounces-hint">{{ $t('analytics.bouncesHint') }}</p>
            <p v-if="k === 'links'" class="is-size-7 has-text-grey" data-cy="links-hint">{{ $t('analytics.linksHint') }}</p>
            <!-- Fork (shop-link attribution, integrations SHOP-LINK-ATTRIBUTION-SPEC D5) -- the hint under the title. -->
            <p v-if="k === 'shopLinks'" class="is-size-7 has-text-grey" data-cy="shop-links-hint">{{ $t('analytics.shopLinksHint') }}</p>
            <!-- Fork (shop-link rate, integrations SHOP-LINK-RATE-SPEC D6/D7) -- the rate view's notes. -->
            <template v-if="k === 'shopLinks' && !v.loading && shopLinksView === 'rate'">
              <p v-if="shopLinksNoSnapshot" class="is-size-7 has-text-grey mt-2" data-cy="shop-links-no-snapshot">
                {{ $t('analytics.shopLinksNoSnapshot') }}
              </p>
              <p v-else-if="shopLinksPartial" class="is-size-7 has-text-grey" data-cy="shop-links-partial">
                {{ $t('analytics.shopLinksPartial') }}
              </p>
            </template>
            <!-- Fork (campaign send series, D7) -- the line charts carry their send-overlay options
                 (sends on the left axis, the metric on the right); the bar charts none. -->
            <chart :type="v.type" v-if="!v.loading && !(k === 'shopLinks' && shopLinksView === 'rate' && shopLinksNoSnapshot)"
              :data="v.data" :options="v.options || null" :on-click="v.onClick" />
          </div>
          <!-- Fork (campaign send series, D7) -- Views and Clicks keep their ring; the three bounce-type
               charts have none. -->
          <div class="column is-2 donut-container">
            <chart type="donut" v-if="!v.loading && !v.noDonut" :data="v.donutData" />
          </div>
        </div>
      </div>
    </section>

    <!-- Fork (location stats, integrations LOCATION-STATS-SPEC D8): views and clicks per country for
    the same campaigns and date range. The view owns the sort (countryRows.mjs) so Unknown stays
    last in every direction. -->
    <!-- Fork (matrix polish, integrations MATRIX-POLISH-SPEC D8.1) -- Location and Email clients take
         the Dashboard panels' aligned grid (.share-grid): each count followed by its fixed-width share
         slot (parenShare), empty when there is no share, so the counts end on one edge. -->
    <section v-if="countries.fetched" class="location share-grid mt-5">
      <h4>{{ $t('analytics.location') }}</h4>
      <p class="is-size-7 has-text-grey mb-3">{{ $t('analytics.locationHint') }}</p>
      <b-table :data="countryTableRows" :loading="countries.loading" hoverable narrowed
        backend-sorting :default-sort="[countries.sort.field, countries.sort.order]" @sort="onCountrySort">
        <b-table-column v-slot="props" field="name" :label="$t('analytics.locationCountry')" sortable>
          <span :class="{ 'has-text-grey': props.row.unknown }" :title="props.row.country">{{ props.row.name }}</span>
        </b-table-column>
        <!-- Fork (campaign rates) -- per country the COUNT first, then its share of the column's
             own total (Unknown included) in grey: a share of the table, not a rate over Sent, hence
             the reversed order. The count alone when the column is empty. -->
        <b-table-column v-slot="props" field="views" :label="$t('campaigns.views')" numeric sortable>
          {{ $utils.formatNumber(props.row.views) }}<span class="cl-share is-size-7 has-text-grey">{{ parenShare(countryShare(props.row.views, 'views')) }}</span>
        </b-table-column>
        <b-table-column v-slot="props" field="clicks" :label="$t('campaigns.clicks')" numeric sortable>
          {{ $utils.formatNumber(props.row.clicks) }}<span class="cl-share is-size-7 has-text-grey">{{ parenShare(countryShare(props.row.clicks, 'clicks')) }}</span>
        </b-table-column>
        <template #empty v-if="!countries.loading">
          <p class="has-text-grey">{{ $t('globals.messages.emptyState') }}</p>
        </template>
      </b-table>
    </section>

    <!-- Fork (client stats, integrations CLIENT-STATS-SPEC D5/D8/D9): views and clicks per email
    client for the same campaigns and date range, the Location table's shape (clientRows.mjs owns
    the sort: Unknown last always, Other next-to-last by default). A row's tooltip lists the Inspect
    clients that render-verify it (clientRoster.mjs, advisory). Integrations GMAIL-GAP-SPEC D6: the
    Combined column is retired. -->
    <section v-if="clients.fetched" class="clients share-grid mt-5" data-cy="clients">
      <!-- Fork (integrations GMAIL-GAP-SPEC D5) -- the Gmail gap of the selection (its campaigns
           pooled as one audience; journeys skipped), above the Email clients table: the ratio,
           colored against the stored line, then the two open rates in grey and the reading. The
           arithmetic is gmailGap.mjs's; the server returns counts and the stored line only. -->
      <div class="gmail-gap mb-4" data-cy="gmail-gap">
        <h4>
          {{ $t('analytics.gmailGap') }}
          <span :class="gapBlock.cls || null" :title="$t(gapBlock.tip.key, gapBlock.tip.params)"
            data-cy="gmail-gap-ratio">{{ gmailGap.loading ? '' : gapBlock.text }}</span>
          <span v-if="!gmailGap.loading && gapBlock.counts" class="has-text-grey-light is-size-6" data-cy="gmail-gap-opens">
            {{ $t('analytics.gmailGapOpens', gapOpensParams) }}
          </span>
        </h4>
        <p class="is-size-7 has-text-grey" data-cy="gmail-gap-hint">{{ $t(gapHintLine.key, gapHintLine.params) }}</p>
      </div>
      <h4>{{ $t('analytics.clients') }}</h4>
      <!-- Fork (client vocabulary, integrations CLIENT-VOCABULARY-SPEC D8): the three trust-tier
           subtotals plus the untiered remainder, over Views and Clicks ONLY, rendered separately and
           NEVER summed into one figure. Integrations GMAIL-GAP-SPEC D6: they are trailing DATA rows
           of this table (clientRows.mjs::withTierRows; sortClientRows keeps them last in every
           sort), so Views and Clicks sit column-for-column under the clients' cells; a tier row has
           no share (the empty slot) and never enters the share denominators. -->
      <b-table :data="clientTableRows" :loading="clients.loading" hoverable narrowed :row-class="clientRowClass"
        backend-sorting :default-sort="[clients.sort.field, clients.sort.order]" @sort="onClientSort">
        <b-table-column v-slot="props" field="name" :label="$t('analytics.clientsClient')" sortable>
          <span v-if="props.row.tier" :title="$t('analytics.clientsTier')" :data-cy="`client-tier-${props.row.key}`">{{ props.row.name }}</span>
          <span v-else :class="{ 'has-text-grey': props.row.unknown }" :title="clientRosterTip(props.row.client)">{{ props.row.name }}</span>
        </b-table-column>
        <b-table-column v-slot="props" field="views" :label="$t('campaigns.views')" numeric sortable>
          {{ $utils.formatNumber(props.row.views) }}<span class="cl-share is-size-7 has-text-grey">{{ parenShare(clientShare(props.row, 'views')) }}</span>
        </b-table-column>
        <b-table-column v-slot="props" field="clicks" :label="$t('campaigns.clicks')" numeric sortable>
          {{ $utils.formatNumber(props.row.clicks) }}<span class="cl-share is-size-7 has-text-grey">{{ parenShare(clientShare(props.row, 'clicks')) }}</span>
        </b-table-column>
        <template #empty v-if="!clients.loading">
          <p class="has-text-grey">{{ $t('globals.messages.emptyState') }}</p>
        </template>
      </b-table>
      <p class="is-size-7 has-text-grey mt-2">{{ $t('analytics.clientsHint') }}</p>
      <p v-if="clients.rows.length" class="is-size-7 has-text-grey mt-2">{{ $t('analytics.clientsTierHint') }}</p>
    </section>
    </template>
  </section>
</template>

<script>
import dayjs from 'dayjs';
import Vue from 'vue';
import { mapGetters, mapState } from 'vuex';
import { colors } from '../constants';
import Chart from '../components/Chart.vue';
import { DEFAULT_SORT, shapeCountryRows, sortCountryRows } from '../countryRows.mjs'; // eslint-disable-line import/extensions
import { defaultFromDate } from '../accessPolicy.mjs'; // eslint-disable-line import/extensions
import { measuredGapRows, rateCell } from '../campaignRates.mjs'; // eslint-disable-line import/extensions
import {
  DEFAULT_SORT as CLIENT_DEFAULT_SORT, TIER_ROWS, clientTotals,
  shapeClientRows, sortClientRows, withTierRows,
} from '../clientRows.mjs'; // eslint-disable-line import/extensions
import { rosterFor } from '../clientRoster.mjs'; // eslint-disable-line import/extensions
import {
  confirmedOpens, gapHint, gapSummary, ratePct,
} from '../gmailGap.mjs'; // eslint-disable-line import/extensions
import { metricAxisMax, sendOverlayOptions, shapeSendOverlay } from '../sendOverlay.mjs'; // eslint-disable-line import/extensions
import { aggregateShopLinkRate, shapeShopLinkBars, totalShopLinkClicks } from '../shopLinkBars.mjs'; // eslint-disable-line import/extensions
import { campaignBrand, contextNotice } from '../brandScope.mjs'; // eslint-disable-line import/extensions
import {
  MEASURES as CONVERSION_MEASURES, analyticsCells, conversionTooltip, formatUsd,
} from '../conversionCells.mjs'; // eslint-disable-line import/extensions
import {
  DEFAULT_ORDER_SORT, arrivals, csvFileName, shapeOrderRows, sortOrderRows, toCsv,
} from '../conversionOrders.mjs'; // eslint-disable-line import/extensions
import brandScopeMixin from '../brandScopeMixin';
import BrandContextNotice from '../components/BrandContextNotice.vue';
import CampaignMatrix from '../components/CampaignMatrix.vue';
import {
  ANALYTICS_PANE_PREF, initialAnalyticsPane, readPane, writePane,
} from '../paneState.mjs'; // eslint-disable-line import/extensions
import { sessionStore } from '../brandMatrix.mjs'; // eslint-disable-line import/extensions
import { clearPageState, loadPageState, savePageState } from '../pageState.mjs'; // eslint-disable-line import/extensions
import {
  ANALYTICS_PAGE, analyticsClearsState, analyticsRestoreQuery, saveAnalyticsPage,
} from '../analyticsPage.mjs'; // eslint-disable-line import/extensions
import { viewPaneValue } from '../langScope.mjs'; // eslint-disable-line import/extensions
import { pickerParams } from '../tagScope.mjs'; // eslint-disable-line import/extensions
import { analyticsSkippedRows } from '../campaignMatrix.mjs'; // eslint-disable-line import/extensions
import { pickerLabel } from '../promoSeries.mjs'; // eslint-disable-line import/extensions
import {
  memberLabel, pickerFill, pickerLabel as groupPickerLabel,
} from '../campaignGroups.mjs'; // eslint-disable-line import/extensions

// Fork (campaign rates) -- decimals per metric, the campaigns list's (views/clicks 1, bounces 2).
// Fork (shop-link header total, 2026-10-19) -- shopLinks joins the rate headers: the shop-link
// clicks (every kind, the sum getData keeps in counts.shopLinks) over the selection's Sent.
// EVERY chart in `charts` needs an entry here AND in `counts` -- the header template reads
// totalCells[k] for each one, and a missing key is an undefined cell at render.
// Fork (campaign send series, integrations CAMPAIGN-SEND-SERIES-SPEC D7) -- the three bounce-type
// charts replace bounces, two decimals each.
const RATE_DIGITS = {
  views: 1, clicks: 1, hardBounces: 2, softBounces: 2, complaints: 2, links: 1, shopLinks: 1,
};

// The view's end-of-day convention for To: today 23:59.
const endOfToday = () => dayjs().set('hour', 23).set('minute', 59).set('seconds', 0);

const chartColorRed = '#ee7d5b';
const chartColors = [
  colors.primary,
  '#FFB50D',
  '#41AC9C',
  chartColorRed,
  '#7FC7BC',
  '#3a82d6',
  '#688ED9',
  '#FFC43D',
];

export default Vue.extend({
  components: {
    Chart,
    BrandContextNotice,
    CampaignMatrix,
  },

  // Fork (global brand, integrations GLOBAL-BRAND-SPEC D4/D9/D11).
  mixins: [brandScopeMixin],

  data() {
    return {
      // Integrations SIXTY-DAY-OPENS-SPEC D5 -- the Skipped line's reason breakdown (never persisted).
      skippedExpanded: false,
      // Fork (campaign matrix, integrations CAMPAIGN-MATRIX-SPEC D3) -- ?id= forces Campaign (the URL
      // is read once: a matrix row's link remounts this view). Fork (matrix polish, MATRIX-POLISH-SPEC
      // D2) -- Matrix | Campaign, Matrix by default, kept per browser session (sessionStorage).
      pane: initialAnalyticsPane(
        readPane(sessionStore(window), ANALYTICS_PANE_PREF),
        this.$utils.parseQueryIDs(this.$route.query.id).length > 0,
      ),
      isSearchLoading: false,
      queriedCampaigns: [],
      // Fork (global brand, D9) -- the picker's last search (re-run on a selection change; null =
      // the picker has not been opened yet) and each prefilled campaign's lists ({ id: lists }),
      // read where the user may read the campaign; absent = brand underivable.
      lastQuery: null,
      prefillLists: {},

      // Data for each view.
      counts: {
        views: 0,
        clicks: 0,
        hardBounces: 0,
        softBounces: 0,
        complaints: 0,
        links: 0,
        // Fork (shop-link attribution, SHOP-LINK-ATTRIBUTION-SPEC D5).
        shopLinks: 0,
      },
      urls: [],
      // Fork (shop-link rate, integrations SHOP-LINK-RATE-SPEC D6) -- the Counts | Rate view (read
      // from the pref at mount; this view is the pref's one writer), and the raw rows and selection
      // size of the last fetch, kept so a toggle re-shapes the chart without a refetch.
      shopLinksView: 'counts',
      // Fork (hide No link, 2026-10-19) -- the "Hide No link" checkbox's state (pref
      // analytics.shopLinksHideNone, read at mount; the shopLinksHideNoneModel setter is its one writer).
      shopLinksHideNone: false,
      shopLinks: { rows: [], selection: 0 },
      // Fork (campaign rates) -- the Sent of the campaigns the charts were fetched for: the
      // total (headers, Location) and per id (the ring). Set at fetch time, so editing the picker
      // before the next search does not move the denominators under the numbers.
      sent: { total: 0, byId: {} },
      // Fork (campaign send series, integrations CAMPAIGN-SEND-SERIES-SPEC D7) -- the five line
      // charts carry the selection's sends as translucent bars (overlay: true; one sends fetch per
      // search, shared). Views and Clicks keep their ring; the bounce-type charts have none.
      charts: {
        views: {
          name: this.$t('campaigns.views'),
          type: 'line',
          data: null,
          options: null,
          overlay: true,
          fn: this.$api.getCampaignViewCounts,
          chartFn: this.makeCharts,
          loading: false,
        },

        clicks: {
          name: this.$t('campaigns.clicks'),
          type: 'line',
          data: null,
          options: null,
          overlay: true,
          fn: this.$api.getCampaignClickCounts,
          chartFn: this.makeCharts,
          loading: false,
        },

        // Fork (matrix polish, integrations MATRIX-POLISH-SPEC D8.3) -- Links and Shop Link
        // Attribution sit directly under the Clicks chart, before the bounce charts (the sections
        // render in this object's key order).
        links: {
          name: this.$t('analytics.links'),
          type: 'bar',
          data: null,
          loading: false,
          fn: this.$api.getCampaignLinkCounts,
          chartFn: this.makeLinksChart,
          onClick: this.onLinkClick,
        },

        // Fork (shop-link attribution, integrations SHOP-LINK-ATTRIBUTION-SPEC D5) -- directly after
        // links so it renders under it; a bar per stored kind, no ring, no click-through.
        shopLinks: {
          name: this.$t('analytics.shopLinks'),
          type: 'bar',
          data: null,
          loading: false,
          fn: this.$api.getCampaignShopLinkCounts,
          chartFn: this.makeShopLinksChart,
        },

        hardBounces: {
          name: this.$t('analytics.hardBounces'),
          type: 'line',
          data: null,
          options: null,
          overlay: true,
          noDonut: true,
          fn: this.$api.getCampaignHardBounceCounts,
          chartFn: this.makeCharts,
          loading: false,
        },

        softBounces: {
          name: this.$t('analytics.softBounces'),
          type: 'line',
          data: null,
          options: null,
          overlay: true,
          noDonut: true,
          fn: this.$api.getCampaignSoftBounceCounts,
          chartFn: this.makeCharts,
          loading: false,
        },

        complaints: {
          name: this.$t('analytics.complaints'),
          type: 'line',
          data: null,
          options: null,
          overlay: true,
          noDonut: true,
          fn: this.$api.getCampaignComplaintCounts,
          chartFn: this.makeCharts,
          loading: false,
        },
      },

      // Fork (location stats) -- the Location table.
      countries: {
        rows: [],
        loading: false,
        fetched: false,
        sort: { ...DEFAULT_SORT },
      },

      // Fork (client stats) -- the Email clients table.
      clients: {
        rows: [],
        loading: false,
        fetched: false,
        sort: { ...CLIENT_DEFAULT_SORT },
      },

      // Fork (integrations GMAIL-GAP-SPEC D5) -- the gmail_gap rows (one per selected campaign; a
      // journey's counts null) and the stored line (gap_thresholds), read with the clients table.
      gmailGap: {
        rows: [],
        // Integrations CONFIRMED-OPENS-SPEC D2 (Stage 4b R1) -- the rows Confirmed opens reads: those
        // of the SEARCHED campaigns started on or after CONFIRMED_FROM, kept when the read lands so
        // the figure describes the same selection as the Views figure beside it.
        measuredRows: [],
        thresholds: null,
        loading: false,
        // A failed read: '—' with the neutral unavailable hover (gmailGap.mjs::gapSummary).
        failed: false,
      },

      // Fork (campaign conversions, CAMPAIGN-CONVERSIONS-SPEC D11) -- the last conversions read
      // (null until fetched, or on a failed read: every cell '—').
      conversions: {
        data: null,
        loading: false,
        fetched: false,
        // The drill-down (2026-10-29): collapsed by default, read on first expand for the current
        // campaigns and range (params), dropped whenever those change.
        params: null,
        open: false,
        orders: null,
        ordersLoading: false,
        ordersSort: { ...DEFAULT_ORDER_SORT },
      },

      form: {
        campaigns: [],
        from: null,
        to: null,
      },
    };
  },

  methods: {
    // Fork (campaign matrix, CAMPAIGN-MATRIX-SPEC D3; MATRIX-POLISH-SPEC D2) -- the stored choice's
    // one writer (a pill click only; ?id= never writes it).
    onPaneChange() {
      writePane(sessionStore(window), ANALYTICS_PANE_PREF, this.pane);
    },

    // Fork (page model) -- a tab click.
    selectPane(v) {
      this.pane = v;
      this.onPaneChange();
    },

    onFromDateChange() {
      if (this.form.from > this.form.to) {
        this.form.to = dayjs(this.form.from).add(7, 'day').toDate();
      }
    },

    onToDateChange() {
      if (this.form.from > this.form.to) {
        this.form.from = dayjs(this.form.to).add(-7, 'day').toDate();
      }
    },

    formatDateTime(s) {
      return dayjs(s).format('YYYY-MM-DD HH:mm');
    },

    usd(n) {
      return formatUsd(n);
    },

    // Fork (brand analytics, BRAND-ANALYTICS-SPEC D11) -- From = start of the day of the earliest
    // send start of the selection (created_at for a campaign that never started), To = today 23:59.
    // Called from the picker's @add/@remove and after an ?id= prefill without from/to -- never a
    // watcher on form.campaigns, which the prefill also mutates. An empty selection leaves both.
    applyDefaultDates() {
      const from = defaultFromDate(this.form.campaigns);
      if (!from) {
        return;
      }
      this.form.from = from;
      this.form.to = endOfToday().toDate();
    },

    isCampaignSelected(camp) {
      // Fork (campaign mode, integrations CAMPAIGN-MODE-SPEC D6) -- a group row is never a chip:
      // choosing it puts every member into the input (de-duplicated, campaignGroups.mjs::pickerFill)
      // and the default dates follow the selection, as an @add would.
      if (camp && camp.groupRow) {
        this.form.campaigns = pickerFill(this.form.campaigns, camp.groupRow);
        this.applyDefaultDates();
        return false;
      }
      return !this.form.campaigns.find(({ id }) => id === camp.id);
    },

    makeLinksChart(typ, camps, data) {
      const labels = data.map((l) => {
        try {
          this.urls.push(l.url);
          const u = new URL(l.url);
          if (l.url.length > 80) {
            return `${u.hostname}${u.pathname.substr(0, 50)}..`;
          }
          return u.hostname + u.pathname;
        } catch {
          return l.url;
        }
      });

      const out = {
        labels,
        datasets: [
          {
            data: data.map((l) => l.count),
            // Fork (shop-link rate, integrations SHOP-LINK-RATE-SPEC D8) -- the counts at the bar ends.
            texts: data.map((l) => this.$utils.formatNumber(l.count)),
            backgroundColor: chartColors,
          }],
      };

      return { points: out, donut: null };
    },

    // Fork (shop-link attribution, integrations SHOP-LINK-ATTRIBUTION-SPEC D5; shop-link rate,
    // SHOP-LINK-RATE-SPEC D6) -- keeps the fetch's raw rows and selection size, then shapes them for
    // the current view.
    makeShopLinksChart(typ, camps, data) {
      this.shopLinks = { rows: Array.isArray(data) ? data : [], selection: camps.length };
      return { points: this.shopLinksPoints(), donut: null };
    },

    // The bars' order, labels and texts are shopLinkBars.mjs's; the Links bar styling.
    shopLinksPoints() {
      const { labels, data: points, texts } = shapeShopLinkBars(this.shopLinks.rows, {
        self: this.$t('analytics.shopLinkSelf'),
        creator: this.$t('analytics.shopLinkCreator'),
        founder: this.$t('analytics.shopLinkFounder'),
        corporate: this.$t('analytics.shopLinkCorporate'),
        none: this.$t('analytics.shopLinkNone'),
        unknown: this.$t('analytics.shopLinkUnknown'),
      }, this.shopLinksView, (n) => this.$utils.formatNumber(n), { hideNone: this.shopLinksHideNone });

      return {
        labels,
        datasets: [
          {
            data: points,
            texts,
            backgroundColor: chartColors,
          }],
      };
    },

    // Fork (campaign send series, integrations CAMPAIGN-SEND-SERIES-SPEC D7) -- the metric as one
    // line per campaign on the right axis and that campaign's sends as translucent bars on the left,
    // in the same color (sendOverlay.mjs owns the shaping; buckets are Mountain, shown verbatim).
    makeCharts(typ, campaigns, data, sends) {
      // Make a campaign id => camp lookup map to group incoming
      // data by campaigns.
      const camps = campaigns.reduce((obj, c) => {
        const out = { ...obj };
        out[c.id] = c;
        return out;
      }, {});
      // Stage 4 F2 -- the ring iterates the campaigns in the picker's order, the order the lines and
      // bars take chartColors[n] in (Object.keys would sort the ids and mismatch the colors).
      const campIDs = campaigns.map((c) => String(c.id));
      const overlay = shapeSendOverlay({
        campaigns: campaigns.map((c) => ({ id: c.id, name: c.name })),
        metric: data,
        sends,
        palette: chartColors,
        sendsLabel: (name) => this.$t('analytics.sendsOf', { name }),
      });
      const options = sendOverlayOptions({
        sendsTitle: this.$t('campaigns.sent'),
        metricTitle: this.charts[typ].name,
        metricMax: metricAxisMax(data),
      });

      if (this.charts[typ].noDonut) {
        return { points: overlay, donut: null, options };
      }

      // Donut.
      const labels = [];
      const points = campIDs.map((id) => {
        labels.push(camps[id].name);
        const cId = parseInt(id, 10);
        const sum = data.reduce((a, item) => (item.campaignId === cId ? a + item.count : a), 0);
        return sum;
      });

      // Fork (campaign rates) -- each slice's rate over its own campaign's Sent (Chart.vue's donut
      // tooltip shows it rate-first when present).
      const rates = campIDs.map((id, i) => rateCell(points[i], this.sent.byId[id], RATE_DIGITS[typ]).pct);
      const donut = {
        labels,
        datasets: [{
          data: points, backgroundColor: chartColors, borderWidth: 6, rates,
        }],
      };
      return { points: overlay, donut, options };
    },

    onSubmit() {
      this.$router.push({ query: { id: this.form.campaigns.map((c) => c.id), from: dayjs(this.form.from).unix(), to: dayjs(this.form.to).unix() } });
    },

    // Fork (brand analytics, BRAND-ANALYTICS-SPEC D3/D4) -- the narrow, list-scoped picker endpoint
    // for every user, so the picker never offers a campaign the analytics endpoint would refuse.
    // Fork (global brand, D9) -- with the global brand's list ids (none under All brands); the
    // first scoped fetch waits for the lists (I13).
    queryCampaigns(q) {
      const query = typeof q === 'string' ? q : '';
      if (this.brandScope.pending) {
        // Queue ONE fetch for the lists' arrival; later calls before then only update the query
        // it will run (Stage 4 review F2 -- every focus/typing event used to queue another).
        if (this.lastQuery === null) {
          this.afterListsLoaded(() => this.queryCampaigns(this.lastQuery));
        }
        this.lastQuery = query;
        return;
      }
      this.lastQuery = query;
      this.isSearchLoading = true;
      // CAMPAIGN-TAG-FILTER-SPEC D5 -- and the Tag selector's tag; the picked campaigns stay.
      const params = pickerParams({
        query, scopeListIds: this.scopeListIds, tag: this.tagSelection, grouped: this.campaignMode === 'groups',
      });
      // Fork (campaign mode, integrations CAMPAIGN-MODE-SPEC D6) -- the dropdown lists top-level rows:
      // a group row labelled with its name (a series its Code) and its count; a single campaign as
      // today. The input still holds campaigns.
      if (this.campaignMode === 'groups') {
        this.$api.getAnalyticsCampaigns(params).then((data) => {
          this.isSearchLoading = false;
          this.queriedCampaigns = (Array.isArray(data) ? data : []).map((g, i) => {
            if (g.kind === 'campaign' && g.campaigns.length === 1) {
              return { ...g.campaigns[0], name: memberLabel(g.campaigns[0]) };
            }
            return {
              id: `group-${i}`,
              name: groupPickerLabel(g, {
                nSteps: (n) => this.$tc('campaigns.group.nSteps', n, { num: n }),
                nCampaigns: (n) => this.$tc('campaigns.group.nCampaigns', n, { num: n }),
              }),
              groupRow: g,
            };
          });
        });
        return;
      }
      this.$api.getAnalyticsCampaigns(params).then((data) => {
        this.isSearchLoading = false;
        this.queriedCampaigns = data.map((c) => {
          // Change the name to include the ID in the auto-suggest results.
          const camp = c;
          // Fork (promo series, integrations PROMO-SERIES-SPEC D7) -- and ` · <Code> S<step>` when
          // a Code is set (promoSeries.mjs::pickerLabel).
          camp.name = pickerLabel(`#${c.id}: ${c.name}`, c.promoCode, c.promoStep);
          return camp;
        });
      });
    },

    // Fork (campaign rates) -- the Sent denominators for one fetch of the charts and the table.
    setSent(camps) {
      const byId = {};
      let total = 0;
      camps.forEach((c) => {
        const n = Number.isFinite(c.sent) ? c.sent : 0;
        byId[c.id] = n;
        total += n;
      });
      this.sent = { total, byId };
    },

    // A country's share of the column's own total (the rows' sum, Unknown included), so every
    // table sums to 100% even though the column total legitimately differs from the header.
    countryShare(n, field) {
      return rateCell(n, this.countryTotals[field], 1).pct;
    },

    // Fork (campaign send series, D7) -- an overlay chart waits for the search's one sends fetch
    // (sends, a promise of the rows; a failed sends fetch is no bars, never a failed chart).
    getData(typ, camps, sends) {
      this.charts[typ].loading = true;
      // Call the HTTP API.
      const metric = this.charts[typ].fn({
        id: camps.map((c) => c.id),
        from: this.form.from,
        to: this.form.to,
      });
      const overlay = this.charts[typ].overlay ? sends : Promise.resolve([]);
      Promise.all([metric, overlay]).then(([data, sendRows]) => {
        // Set the total count.
        this.counts[typ] = data.reduce((sum, d) => sum + d.count, 0);

        const { points, donut, options } = this.charts[typ].chartFn(typ, camps, data, sendRows);
        this.charts[typ].data = points;
        this.charts[typ].donutData = donut;
        if (options) {
          this.charts[typ].options = options;
        }
        this.charts[typ].loading = false;
      });
    },

    // The selection's sends per bucket for the overlay charts, fetched once per search.
    getSends(camps) {
      return this.$api.getCampaignSendCounts({
        id: camps.map((c) => c.id),
        from: this.form.from,
        to: this.form.to,
      }).then((rows) => (Array.isArray(rows) ? rows : [])).catch(() => []);
    },

    // Fork (location stats) -- fetched alongside the charts, for the same campaigns and range.
    getCountries(camps) {
      this.countries.loading = true;
      this.countries.fetched = true;
      this.$api.getCampaignCountryCounts({
        id: camps.map((c) => c.id),
        from: this.form.from,
        to: this.form.to,
      }).then((data) => {
        this.countries.rows = shapeCountryRows(data, {
          locale: this.locale,
          unknownLabel: this.$t('analytics.locationUnknown'),
        });
      }).finally(() => {
        this.countries.loading = false;
      });
    },

    onCountrySort(field, order) {
      this.countries.sort = { field, order };
    },

    // Fork (client stats) -- fetched alongside the Location table, same campaigns and range.
    getClients(camps) {
      this.clients.loading = true;
      this.clients.fetched = true;
      this.$api.getCampaignClientCounts({
        id: camps.map((c) => c.id),
        from: this.form.from,
        to: this.form.to,
      }).then((data) => {
        this.clients.rows = shapeClientRows(data, {
          locale: this.locale,
          unknownLabel: this.$t('analytics.clientsUnknown'),
        });
      }).finally(() => {
        this.clients.loading = false;
      });
    },

    onClientSort(field, order) {
      this.clients.sort = { field, order };
    },

    // Fork (integrations GMAIL-GAP-SPEC D5) -- fetched with the clients table, same campaigns and
    // range (the range bounds the openers' views, not the recipients). A failed read (or one with
    // no rows) is '—' with the neutral unavailable hover, never the journey wording.
    getGmailGap(camps) {
      this.gmailGap.loading = true;
      this.gmailGap.failed = false;
      this.$api.getCampaignGmailGap({
        id: camps.map((c) => c.id),
        from: this.form.from,
        to: this.form.to,
      }).then((data) => {
        this.gmailGap.rows = (data && Array.isArray(data.rows)) ? data.rows : [];
        this.gmailGap.measuredRows = measuredGapRows(this.gmailGap.rows, camps);
        this.gmailGap.thresholds = (data && data.gap_thresholds) || null;
      }).catch(() => {
        this.gmailGap.rows = [];
        this.gmailGap.measuredRows = [];
        this.gmailGap.thresholds = null;
        this.gmailGap.failed = true;
      }).finally(() => {
        this.gmailGap.loading = false;
      });
    },

    // Fork (campaign conversions, D7/D11) -- fetched alongside the tables, same campaigns and range.
    getConversions(camps) {
      this.conversions.loading = true;
      this.conversions.fetched = true;
      this.conversions.params = { id: camps.map((c) => c.id), from: this.form.from, to: this.form.to };
      this.conversions.orders = null;
      this.$api.getCampaignConversions(this.conversions.params).then((data) => {
        this.conversions.data = data || null;
      }).catch(() => {
        this.conversions.data = null;
      }).finally(() => {
        this.conversions.loading = false;
      });
      // Read with the totals: the arrivals chart beside Matched is built from these rows.
      this.getConversionOrders();
    },

    // The drill-down's read, for the campaigns and range the totals were read for.
    getConversionOrders() {
      if (!this.conversions.params) {
        return;
      }
      // A response for an older selection is dropped (Stage 4b F1): params is replaced on every
      // campaign or date change, so only the read for the current params may land.
      const { params } = this.conversions;
      this.conversions.ordersLoading = true;
      this.$api.getCampaignConversionOrders(params).then((data) => {
        if (params !== this.conversions.params) return;
        this.conversions.orders = shapeOrderRows(data);
        this.conversions.ordersLoading = false;
      }).catch(() => {
        if (params !== this.conversions.params) return;
        this.conversions.orders = [];
        this.conversions.ordersLoading = false;
      });
    },

    toggleConversionOrders() {
      this.conversions.open = !this.conversions.open;
      if (this.conversions.open && this.conversions.orders === null) {
        this.getConversionOrders();
      }
    },

    onConversionOrdersSort(field, order) {
      this.conversions.ordersSort = { field, order };
    },

    // The CSV of the drill-down's rows (all of them, in the table's order), saved in the browser.
    downloadConversionOrders() {
      // A UTF-8 byte-order mark first, so Excel reads non-ASCII campaign names as UTF-8 (Stage 4b F2).
      const blob = new Blob(['﻿', toCsv(this.conversionOrderRows)], { type: 'text/csv;charset=utf-8' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = csvFileName(this.conversions.params ? this.conversions.params.id : []);
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(url);
    },

    // A client's share of the column's own total (Unknown included), as countryShare. A trust-tier
    // row has no share (GMAIL-GAP-SPEC D6): its slot stays empty.
    clientShare(row, field) {
      if (!row || row.tier) {
        return '';
      }
      return rateCell(row[field], this.clientTotalsSum[field], 1).pct;
    },

    // GMAIL-GAP-SPEC D6 -- the tier rows' styling (a top rule on the first, muted italic text).
    clientRowClass(row) {
      if (!row.tier) {
        return '';
      }
      return row.key === TIER_ROWS[0].key ? 'client-tier-row client-tier-first' : 'client-tier-row';
    },

    // Fork (matrix polish, MATRIX-POLISH-SPEC D8.1) -- the Dashboard's slot rule: a share for its
    // fixed-width slot, parenthesized, or '' -- the slot stays either way, so counts align.
    parenShare(pct) {
      return pct ? `(${pct})` : '';
    },

    // The row tooltip: the Inspect clients that render-verify the token (advisory, D8).
    clientRosterTip(token) {
      const ids = rosterFor(token);
      return ids.length ? this.$t('analytics.clientsRoster', { ids: ids.join(', ') }) : '';
    },

    onLinkClick(e) {
      const bars = e.chart.getElementsAtEventForMode(e, 'nearest', { intersect: true }, true);
      if (bars.length > 0) {
        window.open(this.urls[bars[0].index], '_blank', 'noopener noreferrer');
      }
    },
  },

  computed: {
    ...mapState(['serverConfig']),
    ...mapState({ storeLists: 'lists' }),

    // Fork (page model) -- the page tabs.
    paneTabs() {
      return [
        {
          value: 'matrix', label: this.$t('analytics.panes.matrix'), icon: 'table-large', cy: 'analytics-pane-matrix',
        },
        {
          value: 'campaign', label: this.$t('analytics.panes.campaign'), icon: 'chart-bar', cy: 'analytics-pane-campaign',
        },
      ];
    },
    // Fork (campaign mode, integrations CAMPAIGN-MODE-SPEC D6) -- the navbar toggle.
    ...mapGetters(['campaignMode', 'tagSelection']),

    locale() {
      return (this.$i18n && this.$i18n.locale) || 'en';
    },

    // Integrations DOC-ALIGNMENT-SPEC D7 -- the Skipped figure per selected campaign, from the picker
    // rows themselves (GET /api/analytics/campaigns carries skipped / smart_off), through the
    // Campaign Matrix's own cell function (campaignMatrix.mjs::analyticsSkippedRows).
    skippedRows() {
      return analyticsSkippedRows(this.form.campaigns, (n) => this.$utils.formatNumber(n), (k, p) => this.$t(k, p), this.skippedExpanded);
    },

    // Fork (shop-link rate, integrations SHOP-LINK-RATE-SPEC D6/D7) -- the toggle's model: the only
    // writer of the analytics.shopLinksView pref; a change re-shapes the kept rows (no refetch).
    shopLinksViewModel: {
      get() {
        return this.shopLinksView;
      },
      set(v) {
        this.shopLinksView = v === 'rate' ? 'rate' : 'counts';
        this.$utils.setPref('analytics.shopLinksView', this.shopLinksView);
        if (this.charts.shopLinks.data) {
          this.charts.shopLinks.data = this.shopLinksPoints();
        }
      },
    },

    // Fork (hide No link, 2026-10-19) -- the checkbox's model: the only writer of the
    // analytics.shopLinksHideNone pref; a change re-shapes the kept rows (no refetch).
    shopLinksHideNoneModel: {
      get() {
        return this.shopLinksHideNone;
      },
      set(v) {
        this.shopLinksHideNone = !!v;
        this.$utils.setPref('analytics.shopLinksHideNone', this.shopLinksHideNone ? 'true' : 'false');
        if (this.charts.shopLinks.data) {
          this.charts.shopLinks.data = this.shopLinksPoints();
        }
      },
    },

    // No selected campaign has an audience snapshot (every audience null).
    shopLinksNoSnapshot() {
      return !this.shopLinks.rows.some((r) => r && r.audience !== null && r.audience !== undefined);
    },

    // Some, not all, of the selected campaigns have a snapshot.
    shopLinksPartial() {
      const r = this.shopLinks.rows[0];
      const n = r && Number.isFinite(r.snapshots) ? r.snapshots : 0;
      return n > 0 && n < this.shopLinks.selection;
    },

    // The chart headers' { pct, count } per metric (review tidy: a computed, not a :set attribute).
    totalCells() {
      const fmt = this.$utils.formatNumber.bind(this.$utils);
      return Object.fromEntries(Object.keys(RATE_DIGITS).map((k) => [k, rateCell(this.counts[k], this.sent.total, RATE_DIGITS[k], fmt)]));
    },

    // Fork (shop-link header total, 2026-10-19) -- the Shop Link Attribution header's cell: in
    // the Counts view the clicks over Sent (totalCells, the Clicks header's shape); in the Rate
    // view the aggregate rate, clicks over the snapshot audience, with "n of N" in grey. With no
    // audience the Rate view shows the Counts cell.
    shopLinksHeaderCell() {
      const fmt = this.$utils.formatNumber.bind(this.$utils);
      const opts = { hideNone: this.shopLinksHideNone };
      if (this.shopLinksView === 'rate') {
        const agg = aggregateShopLinkRate(this.shopLinks.rows, fmt, opts);
        if (agg.pct) {
          return { pct: agg.pct, count: `${agg.count} of ${agg.audience}` };
        }
        // No snapshot: the count alone -- a rate over Sent here would contradict the view's
        // "No audience snapshot" note (sanity check 2026-10-19).
        return { pct: '', count: fmt(totalShopLinkClicks(this.shopLinks.rows, opts)) };
      }
      // The header describes the bars on screen: Hide No link drops that row from the total too.
      return rateCell(totalShopLinkClicks(this.shopLinks.rows, opts), this.sent.total, RATE_DIGITS.shopLinks, fmt);
    },

    // Fork (campaign conversions, D11) -- the two header cells ({ orders, sales }) and their hovers.
    // The drill-down's rows in the table's sort, and how they arrived over the days after the send.
    conversionOrderRows() {
      return sortOrderRows(this.conversions.orders || [], this.conversions.ordersSort);
    },

    // Matched only, so the bars sum to the Matched order count beside them.
    conversionArrivals() {
      return arrivals(this.conversions.orders || [], 'matched');
    },

    conversionHeaderCells() {
      const { data } = this.conversions;
      const cells = analyticsCells(data, (n) => this.$utils.formatNumber(n));
      return CONVERSION_MEASURES.map((key) => ({
        key, cell: cells[key], tip: conversionTooltip(key, data, (k, p) => this.$t(k, p)),
      }));
    },

    countryTotals() {
      return this.countries.rows.reduce((t, r) => ({ views: t.views + (r.views || 0), clicks: t.clicks + (r.clicks || 0) }), { views: 0, clicks: 0 });
    },

    countryTableRows() {
      const { field, order } = this.countries.sort;
      return sortCountryRows(this.countries.rows, field, order, this.locale);
    },

    clientTotalsSum() {
      return clientTotals(this.clients.rows);
    },

    // Fork (integrations GMAIL-GAP-SPEC D5) -- the selection's pooled Gmail gap (gmailGap.mjs).
    gapBlock() {
      return gapSummary(this.gmailGap.rows, this.gmailGap.thresholds, {
        failed: this.gmailGap.failed, fmt: (n) => this.$utils.formatNumber(n),
      });
    },

    // Integrations CONFIRMED-OPENS-SPEC D2 -- the Views headline's Confirmed opens params, or null
    // (not rendered) while the Gmail gap read loads, when it failed, or with no rate. Stage 4 F1 --
    // only rows of selected campaigns started on or after CONFIRMED_FROM (campaignRates.mjs).
    confirmedFigure() {
      if (this.gmailGap.loading || this.gmailGap.failed) {
        return null;
      }
      const c = confirmedOpens(this.gmailGap.measuredRows);
      if (!Number.isFinite(c.rate)) {
        return null;
      }
      const fmt = (n) => this.$utils.formatNumber(n);
      return { rate: ratePct(c.rate), openers: fmt(c.openers), recipients: fmt(c.recipients) };
    },

    // The reading line: the stored red line interpolated, or the no-number wording without one.
    gapHintLine() {
      return gapHint(this.gmailGap.thresholds);
    },

    gapOpensParams() {
      const c = this.gapBlock.counts || {};
      const fmt = (n) => this.$utils.formatNumber(n);
      return {
        gmailRate: ratePct(this.gapBlock.gmailRate),
        gmailOpeners: fmt(c.gmail_proxy || 0),
        gmail: fmt(c.gmail || 0),
        yahooRate: ratePct(this.gapBlock.yahooRate),
        yahooOpeners: fmt(c.yahoo_proxy || 0),
        yahoo: fmt(c.yahoo || 0),
      };
    },

    // The client rows, then (GMAIL-GAP-SPEC D6) the four trust-tier rows as trailing data rows --
    // the tier map, their order and their pinning are clientRows.mjs's (the tier's single home);
    // this only labels them.
    clientTableRows() {
      const { field, order } = this.clients.sort;
      const rows = withTierRows(this.clients.rows, (k) => this.$t(k));
      return sortClientRows(rows, field, order, this.locale);
    },

    // Fork (global brand, D11) -- the distinct brands of the selected campaigns that carry a
    // notice under the current selection (contextNotice non-null).
    noticeBrands() {
      if (this.brandScope.pending) {
        return [];
      }
      const out = [];
      this.form.campaigns.forEach((c) => {
        const b = this.prefillLists[c.id] ? campaignBrand(this.prefillLists[c.id], this.storeLists) : undefined;
        if (b !== undefined && !out.includes(b) && contextNotice(b, this.brandSelection, this.brandRows)) {
          out.push(b);
        }
      });
      return out;
    },
  },

  // Fork (global language, integrations GLOBAL-LANG-SPEC D2, S2-5) -- the pane leaves with the view.
  beforeDestroy() {
    this.$store.commit('setViewPane', '');
  },

  watch: {
    // Fork (global language, GLOBAL-LANG-SPEC D2, S2-5) -- the navbar toggle reads this pane's
    // applicability (Matrix all, Campaign none) from the store.
    pane: {
      immediate: true,
      handler(p) {
        this.$store.commit('setViewPane', viewPaneValue('analytics', p));
      },
    },

    // Fork (global brand, D4) -- re-fetch the picker under the new selection; the picked
    // campaigns stay (D9).
    brandKey(now) {
      if (!this.brandChanged(now) || this.lastQuery === null) {
        return;
      }
      this.queryCampaigns(this.lastQuery);
    },

    // Fork (campaign mode, CAMPAIGN-MODE-SPEC D1/D6) -- the toggle re-runs the picker's last search;
    // the picked campaigns stay.
    campaignMode() {
      if (this.lastQuery !== null) {
        this.queryCampaigns(this.lastQuery);
      }
    },

    // Fork (integrations CAMPAIGN-TAG-FILTER-SPEC D5) -- a Tag selector change re-runs the picker's
    // last search; the picked campaigns stay.
    tagSelection() {
      if (this.lastQuery !== null) {
        this.queryCampaigns(this.lastQuery);
      }
    },
  },

  created() {
    const now = endOfToday();
    const weekAgo = now.subtract(7, 'day').set('hour', 0).set('minute', 0);
    const from = this.$route.query.from ? dayjs.unix(this.$route.query.from) : weekAgo;
    const to = this.$route.query.to ? dayjs.unix(this.$route.query.to) : now;
    this.form.from = from.toDate();
    this.form.to = to.toDate();
  },

  mounted() {
    // Fork (shop-link rate, integrations SHOP-LINK-RATE-SPEC D6) -- the remembered view, read at
    // mount; default counts.
    this.shopLinksView = this.$utils.getPref('analytics.shopLinksView') === 'rate' ? 'rate' : 'counts';
    // Fork (hide No link, 2026-10-19) -- the remembered checkbox; default shown.
    this.shopLinksHideNone = this.$utils.getPref('analytics.shopLinksHideNone') === 'true';

    // Integrations PAGE-STATE-SPEC D8 -- a bare entry on the Campaign pane replaces once to this
    // session's last search (a single remount); never when the route has a query (a link wins).
    const restoreQuery = analyticsRestoreQuery(loadPageState(sessionStore(window), ANALYTICS_PAGE), this.$route.query, this.pane);
    if (restoreQuery) {
      this.$router.replace({ query: restoreQuery }).catch(() => {});
      return;
    }
    // Review R6 -- every campaign removed and submitted: the user cleared the kept search.
    if (analyticsClearsState(this.$route.query)) {
      clearPageState(sessionStore(window), ANALYTICS_PAGE);
    }

    // Fetch one or more campaigns if there are ?id params, wait for the fetches
    // to finish, add them to the campaign selector and submit the form.
    const ids = this.$utils.parseQueryIDs(this.$route.query.id);
    if (ids.length > 0) {
      // PAGE-STATE-SPEC D6 -- the search this mount applies is the one the session keeps.
      savePageState(sessionStore(window), ANALYTICS_PAGE, saveAnalyticsPage(this.$route.query));
      // Fork (brand analytics, D4) -- one read through the picker endpoint; ids the user may not
      // see (or that do not exist) are simply absent, so a shared link degrades to the permitted
      // subset. Kept in the URL's order.
      this.isSearchLoading = true;
      this.$api.getAnalyticsCampaigns({ id: ids }).catch(() => []).then((data) => {
        [...data].sort((a, b) => ids.indexOf(a.id) - ids.indexOf(b.id)).forEach((c) => {
          const camp = c;
          camp.name = `#${camp.id}: ${camp.name}`;
          this.form.campaigns.push(camp);
        });

        // Fork (global brand, D9/D11) -- the prefill is never filtered by the selection (no
        // list_id above). A prefilled campaign's brand comes from its lists, readable only to a
        // user who may read the campaign itself; an analytics-only user's is underivable, so no
        // notice (D11). Fork (brand roles, review R2) -- a campaign reached only through an
        // analytics-level list is a 403 here (checkCampaignPerm): no toast, no notice.
        if (this.$can('campaigns:get_all', 'campaigns:get')) {
          this.form.campaigns.forEach((c) => {
            this.$api.getCampaignQuiet(c.id, true).then((full) => {
              this.$set(this.prefillLists, c.id, (full && full.lists) || []);
            }).catch(() => {});
          });
        }

        // D11 (b): the Campaigns-page link carries only id -- default the range to the selection.
        // A URL with from/to is honoured as-is.
        if (!this.$route.query.from && !this.$route.query.to) {
          this.applyDefaultDates();
        }

        this.$nextTick(() => {
          this.isSearchLoading = false;

          // Nothing permitted to show: no analytics requests (they would 400 on an empty id set).
          if (this.form.campaigns.length === 0) {
            return;
          }

          this.setSent(this.form.campaigns);

          // Fork (campaign send series, D7) -- the sends, once, shared by the overlay charts.
          const sends = this.getSends(this.form.campaigns);

          // Fetch count for each analytics type (views, clicks, the bounce types, links);
          Object.keys(this.charts).forEach((k) => {
            this.charts[k].data = null;
            this.charts[k].donutData = null;

            // Fetch views, clicks, bounces for every campaign.
            this.getData(k, this.form.campaigns, sends);
          });

          // Fork (location stats) -- the Location table.
          this.getCountries(this.form.campaigns);
          // Fork (client stats) -- the Email clients table.
          this.getClients(this.form.campaigns);
          // Fork (integrations GMAIL-GAP-SPEC D5) -- the Gmail gap block above it.
          this.getGmailGap(this.form.campaigns);
          // Fork (campaign conversions) -- the Tracked and Matched header cells.
          this.getConversions(this.form.campaigns);
        });
      });
    }
  },
});
</script>
