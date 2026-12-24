<template>
  <section class="campaigns">
    <!-- Fork (page model 2, the user 2026-12-02) -- THE page header (components/PageHead.vue). -->
    <page-head>
      <template #title>
        {{ $t('globals.terms.campaigns') }}
        <span v-if="!isNaN(campaigns.total)">({{ campaigns.total }})</span>
      </template>
      <template #end>
      <!-- Fork (integrations EDITOR-DEFAULTS-SPEC D1) -- New needs one brand in the navbar
           selector (canCreateCampaign); disabled, it is a plain button with the hover. -->
      <template v-if="$can('campaigns:manage')">
        <b-tooltip :label="$t('campaigns.needBrand')" :active="!canNew" position="is-left" type="is-dark" append-to-body>
          <b-button v-if="canNew" :to="newCampaignRoute" tag="router-link" class="btn-new page-action"
            icon-left="plus" data-cy="btn-new">
            {{ $t('globals.buttons.new') }}
          </b-button>
          <b-button v-else disabled class="btn-new page-action" icon-left="plus"
            data-cy="btn-new" :aria-label="$t('campaigns.needBrand')">
            {{ $t('globals.buttons.new') }}
          </b-button>
        </b-tooltip>
      </template>
      </template>
    </page-head>

    <!-- Polish 2026-11-14: the filter caption -- the selected brand and language (filterBar.mjs). -->
    <!-- Fork (campaign mode, integrations CAMPAIGN-MODE-SPEC D9) -- in Campaign mode the data is the
         grouped response flattened (campaignGroups.mjs::flattenGroups): group rows, each followed by
         its member rows -- the unmodified server rows, through the same column templates -- when
         expanded. Not checkable then, and no bulk bar (bulk actions are Phase 2/3). -->
    <b-table :data="tableData" :caption="$filterCaption({ tag: true, allBrands: true })" :loading="loading.campaigns" :row-class="highlightedRow"
      @check-all="onTableCheck" @check="onTableCheck" :checked-rows.sync="bulk.checked"
      :custom-is-checked="(a, b) => a.id === b.id" paginated backend-pagination
      pagination-position="both" @page-change="onPageChange" :current-page="queryParams.page"
      :per-page="tablePaging.perPage" :total="tablePaging.total" hoverable :checkable="!groupMode" backend-sorting @sort="onSort">
      <template #top-left>
        <!-- Fork (integrations JOURNEY-UX-SPEC A1.15) -- the scope toggle far left, then the search,
             then the list filter (the user, 2026-12-09: Lists right of the search). -->
        <!-- Page model 2 (2026-12-02): the page toolbar (style.scss .page-toolbar). -->
        <div class="page-toolbar">
          <div>
            <!-- Fork (evergreen) -- Broadcasts | Automations scope pill. Server-side filter;
                 switching resets the page and the bulk selection (bulk delete is scoped too).
                 Disabled while a fetch is in flight so two quick clicks cannot leave the table
                 showing one kind while the pill (and a bulk delete) is on the other. -->
            <!-- DASHBOARDS-POLISH3-SPEC D3 -- All | Broadcasts | Automations; the pill's value is the
                 scope KIND string (campaignsRouteQuery.mjs evergreenOfKind/kindOfEvergreen), All =
                 evergreen null = no evergreen param. -->
            <b-field class="segmented">
              <!-- G5: All first (the navbar launch toggle's All-first order); a fresh session
                   still defaults to Broadcasts (campaignsRouteQuery.mjs::scopeKindPref). -->
              <b-radio-button v-model="scopeKind" native-value="all" type="is-primary"
                :disabled="loading.campaigns"
                data-cy="scope-all" @input="onScopeChange">
                {{ $t('campaigns.typeAll') }}
              </b-radio-button>
              <b-radio-button v-model="scopeKind" native-value="broadcasts" type="is-primary"
                :disabled="loading.campaigns"
                data-cy="scope-broadcasts" @input="onScopeChange">
                {{ $t('campaigns.typeBroadcasts') }}
              </b-radio-button>
              <b-radio-button v-model="scopeKind" native-value="automations" type="is-primary"
                :disabled="loading.campaigns"
                data-cy="scope-automations" @input="onScopeChange">
                {{ $t('campaigns.typeAutomations') }}
              </b-radio-button>
            </b-field>
          </div>
          <!-- DASHBOARDS-POLISH3-SPEC D2 -- the status filter's chip (a Dashboard broadcast link's
               status=finished, or a Status header pick): only its dismissal (or the header's "All
               statuses") clears it; a list pick, a brand change and the scope pill keep it
               (CAMPAIGN-STATUS-FILTER-SPEC D6 amendment; campaignsRouteQuery.mjs::routeStatusAfter). -->
          <div v-if="queryParams.routeStatus">
            <b-tag type="is-primary" size="is-medium" closable
              :title="$t('campaigns.statusScopeHelp')" data-cy="route-status"
              @close="onDismissStatus">
              {{ $t('campaigns.statusScope', { status: $t(`campaigns.status.${queryParams.routeStatus}`) }) }}
            </b-tag>
          </div>
          <!-- MATRIX-POLISH-SPEC D10.2 -- the route id scope's chip (the Brand Usage "Last broadcast"
               link's ?id=...): cleared exactly as the status chip (campaignsRouteQuery.mjs::routeIdsAfter). -->
          <div v-if="queryParams.routeIDs">
            <b-tag type="is-primary" size="is-medium" closable
              :title="$t('campaigns.idScopeHelp')" data-cy="route-ids"
              @close="onDismissStatus">
              {{ $tc('campaigns.idScope', queryParams.routeIDs.length, { num: queryParams.routeIDs.length }) }}
            </b-tag>
          </div>
          <div class="toolbar-search">
            <form @submit.prevent="onSearch">
              <div>
                <b-field>
                  <b-input v-model="queryParams.query" name="query" expanded
                    :placeholder="$t('campaigns.queryPlaceholder')" icon="magnify" ref="query"
                    :class="{ 'filter-active': !!queryParams.query }" />
                  <p class="controls">
                    <b-button native-type="submit" type="is-primary" icon-left="magnify" />
                  </p>
                </b-field>
              </div>
            </form>
          </div>
          <div>
            <!-- Fork (list filter) -- server-side list_id filter on GET /api/campaigns.
                 Single-select (the API param is repeatable); "All lists" sends no param.
                 Deliberately NOT sticky, unlike the scope pill. Its options are the global brand's
                 lists (integrations GLOBAL-BRAND-SPEC D7); "All lists" then sends the scope.
                 DASHBOARDS-POLISH2-SPEC D2: a Dashboard link carrying SEVERAL list ids is the route
                 list scope, shown as the disabled "n linked lists" option; picking any real list
                 (or All lists) clears it (campaignsRouteQuery.mjs::selectList). -->
            <b-field>
              <b-select v-option-width v-model="listSelect" :disabled="loading.campaigns"
                name="list_id" data-cy="filter-list">
                <option v-if="queryParams.routeListIDs" :value="routeScopeOption" disabled data-cy="filter-list-route">
                  {{ $tc('campaigns.linkedLists', queryParams.routeListIDs.length, { num: queryParams.routeListIDs.length }) }}
                </option>
                <option :value="null">{{ $t('campaigns.allLists') }}</option>
                <!-- SUBSCRIBERS-FILTERS-2-SPEC D5 -- the Subscribers page's grouping (listGroups.mjs). -->
                <option v-for="l in filterLists.ordinary" :key="l.id" :value="l.id">{{ l.name }}</option>
                <optgroup v-if="filterLists.system.length" :label="$t('subscribers.systemLists')">
                  <option v-for="l in filterLists.system" :key="l.id" :value="l.id">{{ l.name }}</option>
                </optgroup>
              </b-select>
            </b-field>
          </div>
        </div>

        <div class="actions" v-if="bulk.checked.length > 0 && !groupMode">
          <a class="a" href="#" @click.prevent="deleteCampaigns" data-cy="btn-delete-campaigns">
            <b-icon icon="trash-can-outline" size="is-small" /> Delete
          </a>
          <span class="a">
            {{ $tc('globals.messages.numSelected', numSelectedCampaigns, { num: numSelectedCampaigns }) }}
            <!-- Fork (list filter) -- "select all N" selects the whole QUERY, and the
                 by-query bulk delete carries only query + evergreen, never list_id, so
                 offering it under a list filter would delete campaigns the page is not
                 showing. Page-level checkboxes stay available. The same holds under a global
                 brand (GLOBAL-BRAND-SPEC D7), whose scope is a list_id too, and under a
                 Dashboard link's route list scope (DASHBOARDS-POLISH2-SPEC D2) --
                 campaignsRouteQuery.mjs::canSelectAll. -->
            <span v-if="selectAllOffered">
              &mdash;
              <a href="#" @click.prevent="onSelectAll" data-cy="select-all-campaigns">
                {{ $tc('globals.messages.selectAll', campaigns.total, { num: campaigns.total }) }}
              </a>
            </span>
          </span>
        </div>
      </template>

      <b-table-column cell-class="status" field="status" :label="$t('globals.fields.status')" width="10%"
        sortable :td-attrs="statusTdAttrs" header-class="cy-status">
        <!-- Fork (integrations CAMPAIGN-STATUS-FILTER-SPEC D6) -- the header is the Status filter: a
             dropdown of the statuses present under the page's filters (with counts), All first. The
             click stop sits on the dropdown ROOT (never the button: Buefy opens from a click on its
             own trigger wrapper), so a click on it never sorts; the rest of the cell still sorts. A
             #header slot drops Buefy's sort arrow, so the arrow is re-drawn from queryParams. The
             pick sets the ONE status state (campaignsRouteQuery.mjs::pickStatus). -->
        <template #header>
          <!-- append-to-body (polish 2026-12-01): the table scrolls inside its own box now (frozen
               headers), which would clip a menu opened inside it. -->
          <b-dropdown class="status-filter" :disabled="loading.campaigns" @click.native.stop append-to-body
            @active-change="onStatusMenu">
            <template #trigger>
              <b-button size="is-small" :type="queryParams.routeStatus ? 'is-primary' : null" data-cy="status-filter">
                {{ statusHeaderText }} <span aria-hidden="true">&#9662;</span>
              </b-button>
            </template>
            <b-dropdown-item v-if="statusMenu.loading" custom data-cy="status-filter-loading">
              {{ $t('campaigns.statusFilterLoading') }}
            </b-dropdown-item>
            <template v-else>
              <b-dropdown-item v-for="o in statusOpts" :key="o.value || 'all'"
                :class="{ 'is-active': o.value === queryParams.routeStatus }" :data-cy="`status-filter-${o.value || 'all'}`"
                @click="onPickStatus(o.value)">
                {{ statusOptionText(o) }}
              </b-dropdown-item>
            </template>
          </b-dropdown>
          <b-icon icon="arrow-up" both size="is-small" class="sort-icon"
            :class="{ 'is-desc': queryParams.order !== 'asc', 'is-invisible': queryParams.orderBy !== 'status' }" />
        </template>
        <template #default="props">
          <!-- Campaign mode (D8/D9): a group row's status summary, e.g. "4 finished, 1 draft". -->
          <p v-if="props.row.group" class="is-size-7" data-cy="group-status">
            {{ groupStatusText(props.row) }}
          </p>
          <div v-else>
            <p>
              <router-link :to="{ name: 'campaign', params: { id: props.row.id } }">
                <b-tag :class="props.row.status">
                  {{ $t(`campaigns.status.${props.row.status}`) }}
                </b-tag>
                <!-- Fork (send retry, SEND-RETRY-SPEC D6) -- a finished broadcast that did not
                     reach every recipient is a warning, not a quiet "Finished". -->
                <b-tooltip v-if="isShortfall(props.row)" :label="$t('campaigns.shortfallHelp')" type="is-dark"
                  multilined>
                  <b-tag type="is-warning" class="shortfall" data-cy="tag-shortfall">
                    {{ $t('campaigns.shortfall', { sent: $utils.formatNumber(props.row.sent), toSend: $utils.formatNumber(props.row.toSend) }) }}
                  </b-tag>
                </b-tooltip>
                <!-- Fork (full-mailbox retry, integrations MAILBOX-FULL-RETRY-SPEC D9.2) -- a transactional
                     notice re-sent once to recipients whose mailbox was full (sent re-sends only). -->
                <b-tooltip v-if="props.row.resent > 0" :label="$t('campaigns.resentHelp', { n: $utils.formatNumber(props.row.resent) })"
                  type="is-dark" multilined>
                  <b-tag class="resent" data-cy="tag-resent">
                    {{ $t('campaigns.resent', { n: $utils.formatNumber(props.row.resent) }) }}
                  </b-tag>
                </b-tooltip>
                <span class="spinner is-tiny" v-if="isRunning(props.row.id)">
                  <b-loading :is-full-page="false" active />
                </span>
              </router-link>
            </p>
            <p v-if="isSheduled(props.row)">
              <span class="is-size-7 has-text-grey scheduled">
                <b-icon icon="alarm" size="is-small" />
                <span v-if="!isDone(props.row) && !isRunning(props.row)">
                  {{ $utils.duration(new Date(), props.row.sendAt, true) }}
                  <br />
                </span>
                {{ $utils.niceDate(props.row.sendAt, true) }}
              </span>
            </p>
          </div>
        </template>
      </b-table-column>
      <b-table-column v-slot="props" field="name" :label="$t('globals.fields.name')" width="25%" sortable
        header-class="cy-name">
        <!-- Campaign mode (D9): the standard +/- box (.expand-btn), the group brand's chip (the row's returned brand;
             members keep their own chip, review R9) and the newest member's name, with the count. -->
        <div v-if="props.row.group">
          <p>
            <button type="button" class="expand-btn is-inline" :aria-expanded="props.row.expanded ? 'true' : 'false'"
              :aria-label="$t(props.row.expanded ? 'campaigns.group.collapse' : 'campaigns.group.expand')"
              data-cy="group-toggle" @click.prevent="toggleGroup(props.row, $event)" />
            <b-tag v-if="groupChip(props.row)" class="is-small brand-chip" data-cy="group-brand-chip">
              {{ groupChip(props.row) }}
            </b-tag>
            <strong>{{ props.row.name }}</strong>
          </p>
          <p class="is-size-7 has-text-grey" data-cy="group-count">
            {{ $tc(props.row.kind === 'series' ? 'campaigns.group.seriesCount' : 'campaigns.group.setCount',
                   props.row.count, { num: props.row.count }) }}
          </p>
        </div>
        <div v-else>
          <p>
            <b-tag v-if="props.row.type === 'optin'" class="is-small">
              {{ $t('lists.optin') }}
            </b-tag>
            <!-- Fork (naming standard, NAMING-STANDARD-SPEC D1) -- the brand chip (the list brand, in
                 capitals), hidden when the brand selector already selects it; none when absent
                 (naming.mjs::chipsFor). The language is the Lang column (polish 2026-11-14). -->
            <b-tag v-if="chipsOf(props.row).brand" class="is-small brand-chip" data-cy="brand-chip">
              {{ chipsOf(props.row).brand }}
            </b-tag>
            <!-- NAMING-STANDARD-SPEC D14: the stored name, shown whole (the brand is the chip).
                 D10: the hover is the former name when there is one. -->
            <router-link :to="{ name: 'campaign', params: { id: props.row.id } }" :title="nameTitle(props.row)">
              {{ props.row.name }}
              <copy-text :text="props.row.name" hide-text />
            </router-link>
          </p>
          <!-- Fork: the id leads the subject line (`#12 · <subject>`), the Lists page's sub-line
          treatment; the subject keeps its copy control. -->
          <p class="is-size-7 has-text-grey">
            <span data-cy="campaign-id">#{{ props.row.id }}</span> ·
            <copy-text :text="props.row.subject" />
          </p>
          <b-taglist>
            <b-tag class="is-small" v-for="t in props.row.tags" :key="t">
              {{ t }}
            </b-tag>
          </b-taglist>
        </div>
      </b-table-column>
      <!-- Polish 2026-12-23 (the user): Lists sits between Name and Lang. -->
      <b-table-column v-slot="props" cell-class="lists" field="lists" :label="$t('globals.terms.lists')" width="15%">
        <ul>
          <li v-for="l in props.row.lists" :key="l.id">
            <router-link :to="{ name: 'list', params: { id: l.id } }">
              {{ l.name }}
            </router-link>
          </li>
        </ul>
      </b-table-column>
      <!-- Polish 2026-11-14 (the user): the campaign's send language as its own column, right of
           Name, in plain text (the send-language code, EN+ with its hover; '—' with none) -- shown only
           under All languages; otherwise the blue filter bar names the language. Replaces the chip. -->
      <b-table-column v-if="showLang" v-slot="props" field="lang" :label="$t('analytics.matrix.lang')" width="5%" centered>
        <!-- Campaign mode (D9): a group row's language codes. -->
        <span v-if="props.row.group" data-cy="group-lang">{{ groupLangText(props.row) }}</span>
        <span v-else data-cy="campaign-lang" :title="langChipTitle(props.row)">{{ langText(props.row) }}</span>
      </b-table-column>
      <!-- Fork (promo series, integrations PROMO-SERIES-SPEC D7) -- Step and Code, from the served
           fields; blank for a journey (promoSeries.mjs::promoCells). Columns only. Campaign mode
           (D8/D9): a series row its Code, a set row its Step when every member agrees. -->
      <b-table-column v-slot="props" field="promo_step" :label="$t('campaigns.promoStepShort')" width="4%" centered>
        <span v-if="props.row.group" data-cy="group-promo-step">{{ props.row.step === null ? '' : props.row.step }}</span>
        <span v-else data-cy="campaign-promo-step">{{ promoCellsOf(props.row).step }}</span>
      </b-table-column>
      <b-table-column v-slot="props" field="promo_code" :label="$t('campaigns.promoCode')" width="7%">
        <span v-if="props.row.group" data-cy="group-promo-code">{{ props.row.code }}</span>
        <span v-else data-cy="campaign-promo-code">{{ promoCellsOf(props.row).code }}</span>
      </b-table-column>
      <b-table-column v-slot="props" field="created_at" :label="$t('campaigns.timestamps')" width="19%" sortable
        header-class="cy-timestamp">
        <!-- Campaign mode (D9): a group row's earliest Started only. -->
        <div v-if="props.row.group" class="fields timestamps" data-cy="group-started">
          <p v-if="props.row.startedAt">
            <label for="#">{{ $t('campaigns.startedAt') }}</label>
            <span>{{ $utils.niceDate(props.row.startedAt, true) }}</span>
          </p>
        </div>
        <div v-else class="fields timestamps" :set="stats = getCampaignStats(props.row)">
          <p>
            <label for="#">{{ $t('globals.fields.createdAt') }}</label>
            <span>{{ $utils.niceDate(props.row.createdAt, true) }}</span>
          </p>
          <p v-if="stats.startedAt">
            <label for="#">{{ $t('campaigns.startedAt') }}</label>
            <span>{{ $utils.niceDate(stats.startedAt, true) }}</span>
          </p>
          <!-- Fork (integrations CAMPAIGN-STATUS-FILTER-SPEC D4) -- the latest pause, from the raw row
               (never the live stats); the rule is campaignStatusFilter.mjs::pausedAtOf. -->
          <p v-if="pausedAtOf(props.row)" data-cy="paused-at">
            <label for="#">{{ $t('campaigns.pausedAt') }}</label>
            <span>{{ $utils.niceDate(pausedAtOf(props.row), true) }}</span>
          </p>
          <p v-if="isDone(props.row)">
            <label for="#">{{ $t('campaigns.ended') }}</label>
            <span>{{ $utils.niceDate(stats.updatedAt, true) }}</span>
          </p>
          <p v-if="stats.startedAt && stats.updatedAt" class="is-capitalized">
            <label for="#"><b-icon icon="alarm" size="is-small" /></label>
            <span>{{ $utils.duration(stats.startedAt, stats.updatedAt) }}</span>
          </p>
        </div>
      </b-table-column>

      <b-table-column v-slot="props" field="stats" :label="$t('campaigns.stats')" width="15%">
        <!-- Campaign mode (D8/D9): Sent, then Views, Clicks, H. Bounces and Complaints summed over the
             members with rates over the summed Sent (campaignRates.mjs); Views and Clicks are counted
             per campaign, and say so on hover. No audience, progress or send-rate line. -->
        <div v-if="props.row.group" class="fields stats" data-cy="group-stats">
          <!-- G5 amendment -- the members' send lines summed (campaignGroups.mjs::groupSendLine). -->
          <p :set="line = groupSendLine(props.row)" data-cy="group-send-line">
            <label for="#">{{ $t(line.label === 'toSend' ? 'campaigns.toSend' : 'campaigns.sent') }}</label>
            <span v-if="line.state" :data-cy="`group-to-send-${line.state}`">
              <template v-if="line.label === 'sent'">{{ $utils.formatNumber(line.sent) }} / </template>
              {{ line.state === 'pending' ? '…' : '—' }}
            </span>
            <span v-else-if="line.label === 'toSend'">{{ $utils.formatNumber(line.total) }}</span>
            <span v-else>
              {{ $utils.formatNumber(line.sent) }}<template v-if="line.total !== null">
                / {{ $utils.formatNumber(line.total) }}</template>
            </span>
          </p>
          <p v-for="f in rateFields" :key="f.field" :set="cell = rateOf(props.row, f)">
            <label for="#">{{ $t(f.label) }}</label>
            <span :title="groupRateTip(props.row, f)" :data-cy="`group-stat-${f.field}`">
              <template v-if="cell.pct">
                <span :class="tierClassOf(props.row, f)">{{ cell.pct }}</span>
                <span class="is-size-7 has-text-grey">({{ cell.count }})</span>
              </template>
              <template v-else>{{ cell.count }}</template>
            </span>
          </p>
        </div>
        <div v-else class="fields stats" :set="stats = getCampaignStats(props.row)">
          <!-- Fork (list-page audience) -- a broadcast that has not started shows the LIVE
               count it would send to now (its lists, opt-in rules and language), not the
               stored to_send, which stays 0 until the send-time claim. Zero is a warning. -->
          <!-- LIST-AUDIENCE-SPEED-SPEC D4 -- "…" while the row's own read is pending, "—" when it
               failed (unknown, never zero). -->
          <p v-if="audienceStateOf(props.row)" data-cy="stat-to-send">
            <label for="#">{{ $t('campaigns.toSend') }}</label>
            <span :data-cy="`to-send-${audienceStateOf(props.row)}`">
              {{ audienceStateOf(props.row) === 'pending' ? '…' : '—' }}
            </span>
          </p>
          <p v-else-if="hasAudience(props.row)" data-cy="stat-to-send">
            <label for="#">{{ $t('campaigns.toSend') }}</label>
            <!-- Fork (smart sending, SMART-SENDING-SPEC D3) -- audience minus the would-be Smart
                 Sending skips (audience-box.mjs::toSendOf). -->
            <b-tooltip :label="toSendHelp(props.row)" type="is-dark" multilined>
              <span :class="{ 'has-text-danger has-text-weight-bold': toSendCount(props.row) === 0 }">
                {{ $utils.formatNumber(toSendCount(props.row)) }}
              </span>
            </b-tooltip>
          </p>
          <p v-else>
            <label for="#">{{ $t('campaigns.sent') }}</label>
            <span v-if="props.row.evergreen">
              {{ $utils.formatNumber(stats.sent) }}
            </span>
            <span v-else>
              {{ $utils.formatNumber(stats.sent) }} /
              {{ $utils.formatNumber(stats.toSend) }}
            </span>
          </p>
          <!-- Fork (smart sending, SMART-SENDING-SPEC D5) -- the recorded skips, and a bypass. -->
          <p v-if="props.row.skipped > 0" data-cy="stat-skipped">
            <label for="#">{{ $t('campaigns.skipped') }}</label>
            <b-tooltip :label="$t('campaigns.skippedHelp')" type="is-dark" multilined>
              <span>{{ $utils.formatNumber(props.row.skipped) }}</span>
            </b-tooltip>
          </p>
          <p v-if="isSmartOff(props.row)" data-cy="stat-smart-off">
            <b-tag size="is-small" class="smart-off">{{ $t('campaigns.smartSendingOff') }}</b-tag>
          </p>
          <!-- Fork (campaign list rates, CAMPAIGN-RATES-SPEC D5-D7) -- Views, Clicks and Bounces
               show the rate over Sent (props.row.sent, the same fetch as the counts) with the
               count in grey; with nothing sent the count stands alone and there is no hover. -->
          <!-- Fork (campaign send series, integrations CAMPAIGN-SEND-SERIES-SPEC D8/D9) -- H. Bounces
               and Complaints replace the combined Bounces: both link to the Bounces page for the
               campaign, and their rate text takes the stored tier color (campaignTiers.mjs; none
               without thresholds). -->
          <!-- Integrations CONFIRMED-OPENS-SPEC D3/D4 -- the Views rate's hover (only) adds the row's
               Confirmed opens sentence when it has a rate, then the ceiling note. -->
          <p v-for="f in rateFields" :key="f.field" :set="cell = rateOf(props.row, f)">
            <label for="#">{{ $t(f.label) }}</label>
            <span :title="rateTip(props.row, f)">
              <router-link v-if="f.bouncesLink"
                :to="{ name: 'bounces', query: { campaign_id: props.row.id } }" :data-cy="`stat-${f.field}`">
                <template v-if="cell.pct">
                  <span :class="tierClassOf(props.row, f)">{{ cell.pct }}</span>
                  <span class="is-size-7 has-text-grey">({{ cell.count }})</span>
                </template>
                <template v-else>{{ cell.count }}</template>
              </router-link>
              <template v-else-if="cell.pct">
                {{ cell.pct }}
                <span class="is-size-7 has-text-grey">({{ cell.count }})</span>
              </template>
              <template v-else>{{ cell.count }}</template>
            </span>
          </p>
          <p v-if="stats.rate">
            <label for="#"><b-icon icon="speedometer" size="is-small" /></label>
            <span class="send-rate">
              <b-tooltip
                :label="`${stats.netRate} / ${$t('campaigns.rateMinuteShort')} @ ${$utils.duration(stats.startedAt, stats.updatedAt)}`"
                type="is-dark" append-to-body>
                {{ stats.rate.toFixed(0) }} / {{ $t('campaigns.rateMinuteShort') }}
              </b-tooltip>
            </span>
          </p>
          <p v-if="isRunning(props.row.id) && !props.row.evergreen">
            <label for="#">
              {{ $t('campaigns.progress') }}
              <span class="spinner is-tiny">
                <b-loading :is-full-page="false" active />
              </span>
            </label>
            <span>
              <b-progress :value="stats.sent / stats.toSend * 100" size="is-small" />
            </span>
          </p>
        </div>
      </b-table-column>

      <b-table-column v-slot="props" cell-class="actions" width="15%" align="right">
        <!-- Campaign mode (D9): the analytics glyph opens Campaign Analytics with every member id of the
             row as shown. Integrations CAMPAIGN-GROUP-ACTIONS-SPEC D2 and CAMPAIGN-GROUP-MANAGE-SPEC D2:
             Start, Pause, Cancel, Preview and Delete act when campaignGroups.mjs::groupActionState
             says so, else render disabled with its hover; Clone "Not available for a group".
             CAMPAIGN-GROUP-EDIT-SPEC D9: Edit (first) and Schedule act the same way. The glyphs
             are campaignGroups.mjs's GROUP_ACTIONS table.
             CAMPAIGN-INSPECT-ROW-SPEC D4: Inspect is the inspection row below them. -->
        <div v-if="props.row.group" class="group-actions" data-cy="group-actions">
          <div class="group-glyph-row">
          <template v-for="g in groupActions">
            <template v-if="g.action === 'analytics'">
              <router-link v-if="$can('campaigns:get_analytics')" :key="g.action" :to="groupAnalyticsRoute(props.row)"
                :data-cy="`group-btn-${g.action}`" :aria-label="$t(g.label)">
                <b-tooltip :label="$t(g.tip)" type="is-dark" append-to-body>
                  <b-icon :icon="g.icon" size="is-small" />
                </b-tooltip>
              </router-link>
            </template>
            <a v-else-if="groupGlyph(props.row, g.action).enabled" :key="g.action" href="#"
              :data-cy="`group-btn-${g.action}`" :aria-label="$t(g.label)"
              @click.prevent="onGroupAction(props.row, g.action)">
              <b-tooltip :label="$t(groupGlyph(props.row, g.action).tip)" type="is-dark" append-to-body>
                <b-icon :icon="g.icon" size="is-small" />
              </b-tooltip>
            </a>
            <a v-else :key="g.action" href="#" class="group-disabled" aria-disabled="true"
              :data-cy="`group-btn-${g.action}`"
              :aria-label="$t(g.label)" @click.prevent>
              <b-tooltip :label="$t(groupGlyph(props.row, g.action).tip)" type="is-dark" append-to-body>
                <b-icon :icon="g.icon" size="is-small" />
              </b-tooltip>
            </a>
          </template>
          </div>
          <!-- Integrations CAMPAIGN-INSPECT-ROW-SPEC D4 -- the inspection row, while the gate is on: the
               AI glyph (group Inspect, coloured by the group state) then one button per member in
               member order, labelled with its language, each coloured/labelled per D2 and clicking per
               D5. One segmented strip on one row, left-aligned with the glyph row above (amended
               2026-12-09). -->
          <div v-if="groupCtx.reviewEnabled" class="group-inspect-row inspect-strip" data-cy="group-inspect-row">
            <inspect-button icon="creation" :state="groupInspectStateOf(props.row)"
              :blockers="groupBlockersOf(props.row)"
              :decision="groupInspectGlyph(props.row).decision"
              :tip="groupInspectGlyph(props.row).tip" cy="group-btn-inspect"
              @activate="onGroupInspect(props.row, $event)" />
            <inspect-button v-for="c in inspectButtonOrder(groupMembers(props.row))" :key="`inspect-${c.id}`"
              :state="inspectStateOfRow(c)" :blockers="c.reviewBlockers || 0" :decision="inspectDecision(c)"
              :attrs="inspectAttrs(c)" :tip="inspectMessage(c)" :prefix="c.name" :text="langText(c)"
              :cy="`group-inspect-${c.id}`" @activate="onInspectClick(c, $event)" />
          </div>
          <!-- Integrations EXCLUSION-TAGS-SPEC D1 -- below the inspection row (gate on or off): one line per
               member that gets one (D2), in the inspection row's order, led by its language. -->
          <div v-if="groupExclusionLines(props.row).length" class="exclusion-lines" data-cy="group-exclusion-lines">
            <div v-for="m in groupExclusionLines(props.row)" :key="`excl-${m.c.id}`" class="exclusion-line"
              :data-cy="`exclusion-line-${m.c.id}`">
              <span class="exclusion-lang has-text-grey-dark">{{ langText(m.c) }}</span>
              <b-tooltip v-for="t in m.tags" :key="t.key" :label="$t(t.helpKey)" type="is-dark" multilined
                append-to-body>
                <span :class="exclusionClass(t)" :data-cy="`exclusion-${t.key}`">
                  {{ exclusionLabel(t) }} <b>{{ exclusionValue(t) }}</b>
                </span>
              </b-tooltip>
            </div>
          </div>
        </div>
        <div v-else>
          <!-- Integrations CAMPAIGN-GROUP-EDIT-SPEC D9 -- a member row holds an empty placeholder where its
               group row has the Edit glyph, so the glyph columns stay aligned. -->
          <a v-if="isGroupMember(props.row)" href="#" data-disabled aria-label=" " class="glyph-placeholder"
            data-cy="member-edit-placeholder">
            <b-icon icon="pencil-outline" size="is-small" class="is-invisible" />
          </a>
          <!-- Integrations CAMPAIGN-INSPECT-ROW-SPEC D6 -- with the gate on, every non-optin row shows
               the Inspect glyph for every user who sees the row, always: coloured/marked/labelled per
               D2 (the server's review_state and the page's click overlay), clicking per D5 (open the
               checklist, or start a quiet inspection with the checklist window opened first).
               Start / Resume / Schedule sit beside it exactly when listGlyph says (a passed row and a
               user who can send, LIST-START-GLYPH-SPEC D3); otherwise that slot is the placeholder. -->
          <inspect-button v-if="groupCtx.reviewEnabled && props.row.type !== 'optin'" icon="creation"
            :state="inspectStateOfRow(props.row)" :blockers="props.row.reviewBlockers || 0"
            :decision="inspectDecision(props.row)" :attrs="inspectAttrs(props.row)"
            :tip="inspectMessage(props.row)" cy="btn-inspect" @activate="onInspectClick(props.row, $event)" />

          <!-- start / pause / resume / scheduled -->
          <template v-if="$can('campaigns:send')">
            <a v-if="glyph(props.row) === 'start'" href="#"
              @click.prevent="$utils.confirm(null, () => changeCampaignStatus(props.row, 'running'))"
              data-cy="btn-start" :aria-label="$t('campaigns.start')">
              <b-tooltip :label="$t('campaigns.start')" type="is-dark" append-to-body>
                <b-icon icon="rocket-launch-outline" size="is-small" />
              </b-tooltip>
            </a>

            <a v-if="canPause(props.row)" href="#"
              @click.prevent="$utils.confirm(null, () => changeCampaignStatus(props.row, 'paused'))" data-cy="btn-pause"
              :aria-label="$t('campaigns.pause')">
              <b-tooltip :label="$t('campaigns.pause')" type="is-dark" append-to-body>
                <b-icon icon="pause-circle-outline" size="is-small" />
              </b-tooltip>
            </a>

            <a v-if="glyph(props.row) === 'resume'" href="#"
              @click.prevent="$utils.confirm(null, () => changeCampaignStatus(props.row, 'running'))"
              data-cy="btn-resume" :aria-label="$t('campaigns.send')">
              <b-tooltip :label="$t('campaigns.send')" type="is-dark" append-to-body>
                <b-icon icon="rocket-launch-outline" size="is-small" />
              </b-tooltip>
            </a>

            <a v-if="glyph(props.row) === 'schedule'" href="#"
              @click.prevent="$utils.confirm($t('campaigns.confirmSchedule'), () => changeCampaignStatus(props.row, 'scheduled'))"
              data-cy="btn-schedule" :aria-label="$t('campaigns.schedule')">
              <b-tooltip :label="$t('campaigns.schedule')" type="is-dark" append-to-body>
                <b-icon icon="clock-start" size="is-small" />
              </b-tooltip>
            </a>

            <!-- placeholder: no start-side glyph and not running (finished, cancelled, scheduled, or
                 -- CAMPAIGN-INSPECT-ROW-SPEC D6 -- a gated row not yet accepted / a user who cannot send). -->
            <a v-if="glyph(props.row) === 'none' && !canPause(props.row)" href="#" data-disabled
              aria-label=" ">
              <b-icon icon="rocket-launch-outline" size="is-small" />
            </a>

            <a v-if="canCancel(props.row)" href="#"
              @click.prevent="$utils.confirm(null, () => changeCampaignStatus(props.row, 'cancelled'))"
              data-cy="btn-cancel" :aria-label="$t('globals.buttons.cancel')">
              <b-tooltip :label="$t('globals.buttons.cancel')" type="is-dark" append-to-body>
                <b-icon icon="cancel" size="is-small" />
              </b-tooltip>
            </a>
            <a v-else href="#" data-disabled aria-label=" ">
              <b-icon icon="cancel" size="is-small" />
            </a>
          </template>

          <a href="#" @click.prevent="previewCampaign(props.row)" data-cy="btn-preview"
            :aria-label="$t('campaigns.preview')">
            <b-tooltip :label="$t('campaigns.preview')" type="is-dark" append-to-body>
              <b-icon icon="file-find-outline" size="is-small" />
            </b-tooltip>
          </a>
          <!-- Fork (naming standard, NAMING-STANDARD-SPEC D7/D3) -- the copy is `Clone<N> <name>`
               (naming.mjs::cloneName), the input limited to 30 with the hint and count; over 30 the
               server refuses on save (no silent truncation). -->
          <!-- Integrations LANGUAGE-CLONE-BUTTON-SPEC B8 -- the glyph asks langClone.mjs::cloneEntry: today's
               prompt, or (campaigns:lang_clone on a visual English row) the Standard / Language clone dialog. -->
          <a v-if="$can('campaigns:manage')" href="#" @click.prevent="onClone(props.row)"
            data-cy="btn-clone" :aria-label="$t('globals.buttons.clone')">
            <b-tooltip :label="$t('globals.buttons.clone')" type="is-dark" append-to-body>
              <b-icon icon="file-multiple-outline" size="is-small" />
            </b-tooltip>
          </a>
          <router-link v-if="$can('campaigns:get_analytics')"
            :to="{ name: 'campaignAnalytics', query: { id: props.row.id } }">
            <b-tooltip :label="$t('globals.terms.analytics')" type="is-dark" append-to-body>
              <b-icon icon="chart-bar" size="is-small" />
            </b-tooltip>
          </router-link>
          <a v-if="$can('campaigns:manage')" href="#"
            @click.prevent="$utils.confirm($t('campaigns.confirmDelete', { name: props.row.name }), () => deleteCampaign(props.row))"
            data-cy="btn-delete" :aria-label="$t('globals.buttons.delete')">
            <b-icon icon="trash-can-outline" size="is-small" />
          </a>
          <!-- Integrations EXCLUSION-TAGS-SPEC D1 -- a plain row's line below its glyphs; a member row of an
               expanded group shows none (its group row does). -->
          <div v-if="!isGroupMember(props.row) && exclusionTags(props.row)" class="exclusion-line"
            data-cy="exclusion-line">
            <b-tooltip v-for="t in exclusionTags(props.row)" :key="t.key" :label="$t(t.helpKey)" type="is-dark"
              multilined append-to-body>
              <span :class="exclusionClass(t)" :data-cy="`exclusion-${t.key}`">
                {{ exclusionLabel(t) }} <b>{{ exclusionValue(t) }}</b>
              </span>
            </b-tooltip>
          </div>
        </div>
      </b-table-column>

      <template #empty v-if="!loading.campaigns">
        <empty-placeholder />
      </template>
    </b-table>

    <campaign-preview v-if="previewItem" type="campaign" :id="previewItem.id" :title="previewItem.name"
      @close="closePreview" />

    <!-- Integrations CAMPAIGN-GROUP-ACTIONS-SPEC D4/D5, CAMPAIGN-GROUP-MANAGE-SPEC D2a -- the group
         Start / Pause / Cancel / Delete confirm, driven by its action plan. -->
    <b-modal scroll="keep" :aria-modal="true" :active="!!groupModal" :width="760"
      :can-cancel="groupModal && groupModal.busy ? false : ['escape', 'x', 'outside']" @close="closeGroupModal">
      <group-action-modal v-if="groupModal" :plan="groupModal.plan" :members="groupModal.members"
        :state="groupModal.state" :prev-status="groupModal.prevStatus" :filter-on="groupModal.filterOn"
        :duplicates="groupModal.duplicates" :backlog="groupModal.backlog" :results="groupModal.results"
        :busy="groupModal.busy" @confirm="confirmGroupModal" @close="closeGroupModal" />
    </b-modal>

    <!-- Integrations CAMPAIGN-GROUP-EDIT-SPEC D11 -- the group Edit form (the whole set, from GET .../set). -->
    <b-modal scroll="keep" :aria-modal="true" :active="!!groupEdit" :width="760"
      :can-cancel="groupEdit && groupEdit.busy ? false : ['escape', 'x']" @close="closeGroupEdit">
      <group-edit-modal v-if="groupEdit" :anchor="groupEdit.anchor" :members="groupEdit.members"
        :fields="groupEdit.fields" :review-enabled="groupEdit.reviewEnabled" :brand-row="groupEdit.brandRow"
        :audiences="serverConfig.audiences || []" :brands="brandRows"
        @saved="onGroupEditSaved" @changed="getCampaigns" @busy="onGroupEditBusy" @close="closeGroupEdit" />
    </b-modal>

    <!-- Integrations LANGUAGE-CLONE-BUTTON-SPEC B8 -- the Clone dialog (Standard clone / Language clone). -->
    <b-modal scroll="keep" :aria-modal="true" :active="!!langCloneRow" :width="900"
      :can-cancel="['escape', 'x']" @close="closeLangClone">
      <lang-clone-dialog v-if="langCloneRow" :campaign="langCloneRow" :review-enabled="groupCtx.reviewEnabled"
        @standard="onStandardClone" @drafts="langCloneDrafts = true" @inspect="onLangCloneInspect" @close="closeLangClone" />
    </b-modal>
  </section>
</template>

<script>
import dayjs from 'dayjs';
import Vue from 'vue';
import { mapGetters, mapState } from 'vuex';
import CampaignPreview from '../components/CampaignPreview.vue';
import CopyText from '../components/CopyText.vue';
import EmptyPlaceholder from '../components/EmptyPlaceholder.vue';
import GroupActionModal from '../components/GroupActionModal.vue';
import GroupEditModal from '../components/GroupEditModal.vue';
import InspectButton from '../components/InspectButton.vue';
import LangCloneDialog from '../components/LangCloneDialog.vue';
import { isSendPlus } from '../langs';
import { cloneEntry } from '../langClone.mjs'; // eslint-disable-line import/extensions
import {
  cloneAttribs, hasEnSplit, enSplit, skipSplitOf, smartSendingOf, toSendOf, audienceMembersOf,
} from '../audience-box.mjs'; // eslint-disable-line import/extensions
import { audienceLabelKey } from '../audienceSelect.mjs'; // eslint-disable-line import/extensions
import { promoCells } from '../promoSeries.mjs'; // eslint-disable-line import/extensions
import { exclusionTagsOf, exclusionValue } from '../exclusionTags.mjs'; // eslint-disable-line import/extensions
import {
  confirmedByCampaign, confirmedRequestIds, rateCell, rateTipKey, viewsTip,
} from '../campaignRates.mjs'; // eslint-disable-line import/extensions
import { thresholdsFromDocs, tierClass, tierOf } from '../campaignTiers.mjs'; // eslint-disable-line import/extensions
import {
  canCreateCampaign, storeLists,
} from '../brandScope.mjs'; // eslint-disable-line import/extensions
import {
  campaignBrandOf, chipsFor, cloneBaseOf, cloneName, formerNameOf, isNameBlocked, langColumnText, nameCounter,
  nameWarnings, showLangColumn,
} from '../naming.mjs'; // eslint-disable-line import/extensions
import { inspectClick, inspectLinkAttrs, listGlyph } from '../campaignGlyph.mjs'; // eslint-disable-line import/extensions
import { newToken, postOpenerHandshake } from '../reviewNavigate.mjs'; // eslint-disable-line import/extensions
import { findBrandRow } from '../personaFrom.mjs'; // eslint-disable-line import/extensions
import {
  LEGACY_SCOPE_PREF, ROUTE_SCOPE_OPTION, SCOPE_KIND_PREF, afterBrandChange, afterScopeChange, campaignListOptions,
  campaignsRouteQuery, canSelectAll, deleteEvergreenParam, displayedRunning, evergreenOfKind, kindOfEvergreen,
  listSelectValue, pickStatus, pollsStats, preEnablesEvergreen, routeEvergreen, routeIdsAfter, routeIdsOf, routeStatusAfter,
  routeStatusOf, scopeKindPref, selectList,
  CAMPAIGNS_PAGE, offeredCampaignListIds, restoreCampaignsPage, saveCampaignsPage,
} from '../campaignsRouteQuery.mjs'; // eslint-disable-line import/extensions
import {
  keptListId, loadPageState, pageContextOf, savePageState, sessionStore,
} from '../pageState.mjs'; // eslint-disable-line import/extensions
import {
  campaignFilterParams, campaignSearchText, pausedAtOf, statusCountParams, statusOptions,
} from '../campaignStatusFilter.mjs'; // eslint-disable-line import/extensions
import {
  GROUP_ACTIONS, flattenGroups, tablePaging, inspectButtonOrder, groupOpenPlan, groupAnalyticsRoute, groupSendLine, memberRows, statusSummaryText, statusTdAttrs,
  confirmable, duplicateLangPairs, filterOn, freshGroupMembers, groupActionPlan, groupActionState, groupPreviewRoute,
  resumeBacklog, runGroupInspect, isInspectable, groupHolding,
  eligibleMembers,
  displayedRunningIds, displayedState, groupInspectState, overlayRunning, pollIds, refetchOnReturn, settledIds, supersededIds,
} from '../campaignGroups.mjs'; // eslint-disable-line import/extensions
import {
  audienceState, failAudience, fillFromList, pendingIds,
} from '../audienceFill.mjs'; // eslint-disable-line import/extensions
import brandScopeMixin from '../brandScopeMixin';

// Fork (campaign list rates, CAMPAIGN-RATES-SPEC D5/D6) -- the rate cells, in column order after
// Sent / To send. Bounces keep two decimals (the Dashboard's bounce digits).
// Fork (campaign send series, integrations CAMPAIGN-SEND-SERIES-SPEC D8/D9/D10) -- H. Bounces (raw
// type 'hard') and Complaints replace the combined Bounces, each with its tier key in the stored
// campaignThresholds.
const RATE_FIELDS = [
  { field: 'views', label: 'campaigns.views', digits: 1 },
  { field: 'clicks', label: 'campaigns.clicks', digits: 1 },
  {
    field: 'hardBounces', label: 'campaigns.hardBounces', digits: 2, tier: 'hardBounce', bouncesLink: true,
  },
  {
    field: 'complaints', label: 'campaigns.complaints', digits: 2, tier: 'complaint', bouncesLink: true,
  },
];

export default Vue.extend({
  components: {
    CampaignPreview,
    EmptyPlaceholder,
    CopyText,
    GroupActionModal,
    GroupEditModal,
    InspectButton,
    LangCloneDialog,
  },

  // Fork (global brand, integrations GLOBAL-BRAND-SPEC D4/D7).
  mixins: [brandScopeMixin],

  data() {
    // Fork (brand usage, integrations BRAND-USAGE-V2-SPEC D4/I8; DASHBOARDS-POLISH-SPEC D2/I3;
    // DASHBOARDS-POLISH2-SPEC D2/I2) -- the Dashboard's Brand Usage links land here with
    // ?list_id=<id>&evergreen=true (welcome / trigger cells), or with the brand's active list ids
    // as a repeated list_id and evergreen=true (Journeys) / evergreen=false (broadcast cells).
    // One id preselects the list; several are the route list scope (routeListIDs). Exactly "true"
    // forces Automations and exactly "false" forces Broadcasts for this visit; anything else keeps
    // the pref. Applied to the query state only: never written to the sticky
    // campaigns.scopeAutomations pref (a link must not flip it), nor to any other pref.
    // DASHBOARDS-POLISH3-SPEC D3 -- the standing kind is the string pref campaigns.scopeKind (the
    // legacy boolean read only while it is unset, never written again); a route evergreen=all
    // forces All (evergreen null) for this visit. D2 -- a route status (enum-validated) is the
    // route status scope, in-page state only.
    const fromRoute = campaignsRouteQuery(
      this.$route && this.$route.query,
      evergreenOfKind(scopeKindPref(this.$utils.getPref(SCOPE_KIND_PREF), this.$utils.getPref(LEGACY_SCOPE_PREF))),
    );
    // MATRIX-POLISH-SPEC D10.2 -- a route id scope (?id=..., repeatable): only those campaigns, the
    // kind pill at All for this view (never written to the pref).
    const routeIDs = routeIdsOf(this.$route && this.$route.query);
    // Integrations PAGE-STATE-SPEC D5 -- this session's last search/list/status/sort/page, only on
    // an entry with none of the page's query parameters (a link wins); null otherwise. The list id
    // is validated once the lists have loaded (mounted, D7).
    const restored = restoreCampaignsPage(
      loadPageState(sessionStore(window), CAMPAIGNS_PAGE, pageContextOf(this.$store.getters)),
      this.$route && this.$route.query,
    );
    return {
      previewItem: null,
      rateFields: RATE_FIELDS,
      // Integrations CONFIRMED-OPENS-SPEC D3 -- campaign id -> confirmedOpens result from the page's
      // quiet gmail_gap read, and the read's sequence (a stale response is dropped).
      confirmed: { seq: 0, byId: {} },
      // Fork (campaign mode, integrations CAMPAIGN-MODE-SPEC D9) -- a group row's glyphs, and the
      // keys of the expanded group rows -- kept with the page state (2026-12-09, the user: back from
      // a campaign, the same groups are open; PAGE-STATE-SPEC D5's restore rules apply).
      groupActions: GROUP_ACTIONS,
      expandedGroups: restored ? restored.expanded : [],
      // Integrations CAMPAIGN-GROUP-ACTIONS-SPEC -- page session state, never stored: the click
      // overlay (CAMPAIGN-INSPECT-ROW-SPEC D3: campaign id -> { startFailed, message, latest }, both
      // modes), the rows with a group action in flight (D6), the Start / Pause modal (D4/D5) and the
      // inspection poll (D3.4).
      inspectOverlay: {},
      groupBusy: {},
      groupModal: null,
      // Integrations CAMPAIGN-GROUP-EDIT-SPEC D11 -- the group Edit form's state (anchor, the GET's
      // members / fields / review_enabled, the set brand's row), or null.
      groupEdit: null,
      // Integrations LANGUAGE-CLONE-BUTTON-SPEC B8 -- the row whose Clone dialog is open, or null.
      langCloneRow: null,
      // Create drafts was confirmed in the open Clone dialog (its close refreshes the list).
      langCloneDrafts: false,
      inspectPollID: null,
      inspectPolling: false,
      // PAGE-STATE-SPEC D7 -- true while a restored list id awaits validation (mounted).
      restoredListCheck: !!restored,
      queryParams: {
        page: restored ? restored.page : 1,
        query: restored ? restored.query : '',
        orderBy: restored ? restored.orderBy : 'created_at',
        order: restored ? restored.order : 'desc',
        // Fork (evergreen) -- false = Broadcasts (default), true = Automations, null = All
        // (POLISH3 D3). Sticky across refresh/navigation via the shared localStorage pref (a route
        // query's evergreen=true / false / all selects Automations / Broadcasts / All for this
        // visit only).
        evergreen: routeEvergreen(fromRoute.evergreen, routeIDs),
        // DASHBOARDS-POLISH3-SPEC D2 -- the route status scope (one campaign status, or null).
        routeStatus: restored ? restored.routeStatus : routeStatusOf(this.$route && this.$route.query),
        // MATRIX-POLISH-SPEC D10.2 -- the route id scope (campaign ids, or null).
        routeIDs,
        // Fork (list filter) -- null = all lists (no param sent). In-page state only; a route
        // query's single list_id preselects it.
        listID: restored ? restored.listID : fromRoute.listID,
        // DASHBOARDS-POLISH2-SPEC D2 -- the route list scope (a link's several list ids), or
        // null. In-page state only, never a pref; cleared by any real list selection and by any
        // brand-selector change (campaignsRouteQuery.mjs).
        routeListIDs: fromRoute.routeListIDs,
      },
      routeScopeOption: ROUTE_SCOPE_OPTION,
      pollID: null,
      campaignStatsData: {},
      // Fork (campaign send series, D9) -- the stored tier thresholds from the ses document; null =
      // no coloring (absent, malformed, failed or forbidden read).
      campaignThresholds: null,

      // Table bulk row selection states.
      bulk: {
        checked: [],
        all: false,
      },

      // Fork (CAMPAIGN-STATUS-FILTER-SPEC D6) -- the Status dropdown's counts (null = not loaded /
      // failed) and its own loading flag; seq drops a response overtaken by a newer open.
      statusMenu: {
        counts: null,
        loading: false,
        seq: 0,
      },
    };
  },

  methods: {
    // Fork (naming standard, NAMING-STANDARD-SPEC D1/D10) -- the title cell's chips and hover.
    chipsOf(row) {
      return chipsFor({ ...row, brand: campaignBrandOf({ lists: row.lists }, this.listBrands) }, {
        brandSelection: this.brandSelection, langSelection: this.langSelection,
      });
    },

    nameTitle(row) {
      const f = formerNameOf(row);
      return f ? this.$t('naming.formerName', { name: f }) : row.name;
    },

    // Fork (campaign mode, integrations CAMPAIGN-MODE-SPEC D9) -- a group row's cells.
    groupStatusText(row) {
      return statusSummaryText(row.statusSummary, (s) => this.$t(`campaigns.status.${s}`));
    },

    // The group brand's chip (the row's returned brand), hidden when the brand selector selects it.
    groupChip(row) {
      return chipsFor({ brand: row.brand }, { brandSelection: this.brandSelection, langSelection: this.langSelection }).brand;
    },

    groupLangText(row) {
      return row.langs.length ? row.langs.map((l) => l.toUpperCase()).join(', ') : langColumnText('');
    },

    // D8 -- Views and Clicks on a group row are counted per campaign; the other rates name Sent.
    // CONFIRMED-OPENS-SPEC D4 (Stage 4 F3) -- Views ends with the ceiling note (no Confirmed opens).
    groupRateTip(row, f) {
      if (f.field === 'views' || f.field === 'clicks') {
        const tip = this.$t('analytics.matrix.perCampaign');
        return f.field === 'views' ? `${tip} ${this.$t('analytics.viewsCeiling')}` : tip;
      }
      return this.rateTip(row);
    },

    groupAnalyticsRoute(row) {
      return groupAnalyticsRoute(row);
    },

    statusTdAttrs(row) {
      return statusTdAttrs(row);
    },

    // G5 amendment -- the group row's send line over its members (expanded or not), each read as
    // its own row reads it: the live poll stats, the audience To send and its pending state.
    groupSendLine(row) {
      const ids = new Set(row.memberIds || []);
      const members = memberRows((this.campaigns && this.campaigns.results) || []).filter((c) => ids.has(c.id));
      return groupSendLine(members, {
        statsOf: (c) => this.getCampaignStats(c),
        toSendOf: (c) => toSendOf(c),
        stateOf: (c) => audienceState(c),
      });
    },

    toggleGroup(row, ev) {
      const i = this.expandedGroups.indexOf(row.key);
      if (i === -1) {
        this.expandedGroups.push(row.key);
        this.revealGroup(ev && ev.currentTarget);
      } else {
        this.expandedGroups.splice(i, 1);
      }
      this.savePage();
    },

    // The user, 2026-12-09: expanding a group near the bottom of the screen scrolls just enough to
    // show its last member row (nothing moves when it is already in view). The table scrolls inside
    // its own box (.table-wrapper, fitted to the window -- style.scss), so the box is scrolled by the
    // measured overflow, never past the group row (it stays under the sticky header). Measured again
    // once the scroll has settled, in case the rows grew after the first paint.
    revealGroup(btn) {
      const tr = btn && btn.closest('tr');
      if (!tr) {
        return;
      }
      const reveal = () => {
        if (!tr.isConnected) {
          return;
        }
        let last = tr;
        while (last.nextElementSibling && last.nextElementSibling.classList.contains('campaign-group-member')) {
          last = last.nextElementSibling;
        }
        if (last === tr) {
          return;
        }
        const box = tr.closest('.table-wrapper');
        if (!box) {
          last.scrollIntoView({ block: 'nearest' });
          return;
        }
        const boxRect = box.getBoundingClientRect();
        const overflow = last.getBoundingClientRect().bottom - Math.min(boxRect.bottom, window.innerHeight);
        if (overflow <= 1) {
          return;
        }
        const head = box.querySelector('thead');
        const room = tr.getBoundingClientRect().top - (head ? head.getBoundingClientRect().bottom : boxRect.top);
        const by = Math.min(overflow, Math.max(room, 0));
        if (by > 0) {
          box.scrollTo({ top: box.scrollTop + by, behavior: 'smooth' });
        }
      };
      this.$nextTick(() => requestAnimationFrame(() => {
        reveal();
        setTimeout(reveal, 600);
      }));
    },

    // Integrations PAGE-STATE-SPEC D6 -- what the page shows is what the session keeps (the fetch's
    // fields and, 2026-12-09, the expanded groups).
    savePage() {
      const kept = saveCampaignsPage({ ...this.queryParams, expanded: this.expandedGroups });
      savePageState(sessionStore(window), CAMPAIGNS_PAGE, kept, pageContextOf(this.$store.getters));
    },

    // --- Integrations CAMPAIGN-GROUP-ACTIONS-SPEC: group Inspect, Start and Pause. Every decision is
    // campaignGroups.mjs's; these methods wire it to the API and the page state. ---

    // A group row's members as the page shows them, in member order.
    // CAMPAIGN-INSPECT-ROW D4 -- the inspection row's buttons in EN ES FR DE IT order.
    inspectButtonOrder(members) {
      return inspectButtonOrder(members);
    },

    groupMembers(row) {
      const byId = new Map(memberRows((this.campaigns && this.campaigns.results) || []).map((c) => [c.id, c]));
      return (row.memberIds || []).map((id) => byId.get(id)).filter(Boolean);
    },

    memberById(id) {
      return memberRows((this.campaigns && this.campaigns.results) || []).find((c) => c.id === id) || null;
    },

    // D2 -- a group glyph's { enabled, tip, ... }.
    groupGlyph(row, action) {
      return groupActionState(action, this.groupMembers(row), this.groupCtx);
    },

    // D6 -- a click while a previous group action on the row is in flight does nothing.
    onGroupAction(row, action) {
      if (this.groupBusy[row.key]) {
        return;
      }
      if (action === 'preview') {
        this.groupPreview(row);
      } else if (action === 'edit') {
        // CAMPAIGN-GROUP-EDIT-SPEC D11 -- its own form, built from the server's set.
        this.openGroupEdit(row);
      } else {
        // CAMPAIGN-GROUP-MANAGE-SPEC D2a -- every modal action is its plan (null: nothing).
        this.openGroupModal(row, action);
      }
    },

    // CAMPAIGN-GROUP-MANAGE-SPEC D5 -- the group preview page, the members in member order (same tab).
    groupPreview(row) {
      const st = groupActionState('preview', this.groupMembers(row), this.groupCtx);
      if (st.enabled) {
        this.$router.push(groupPreviewRoute(st.eligible)).catch(() => {});
      }
    },

    // CAMPAIGN-INSPECT-ROW-SPEC D4 (amended 2026-12-09, the user: multi-tab) -- the AI glyph's plan:
    // each member's own D5 decision in button order (campaignGroups.mjs::groupOpenPlan).
    groupOpenPlanOf(row) {
      return groupOpenPlan(this.groupMembers(row), (c) => this.inspectDecision(c));
    },

    // The AI glyph's decision ('start' = enabled: it acts) and hover.
    groupInspectGlyph(row) {
      const enabled = this.groupOpenPlanOf(row).length > 0;
      return {
        decision: enabled ? 'start' : 'disabled',
        tip: this.$t(enabled ? 'campaigns.group.openAllChecklists' : 'campaigns.group.noChecklists'),
      };
    },

    // The AI glyph's click: one checklist tab per member, every tab opened synchronously in the click
    // (a never-inspected or edited member's on the run protocol, as D5), each the member's named Inspect window with this tab as its opener (openReviewWindow); then the quiet
    // starts. Opening several tabs from one click needs the site's pop-ups allowed: a blocked tab is
    // counted and the toast says how to allow them. A click while a previous group action on the row
    // is in flight does nothing (CAMPAIGN-GROUP-ACTIONS D6).
    async onGroupInspect(row, ev) {
      if (ev) ev.preventDefault();
      if (this.groupBusy[row.key]) {
        return;
      }
      const plan = this.groupOpenPlanOf(row);
      if (plan.length === 0) {
        return;
      }
      let blocked = 0;
      plan.forEach(({ c, decision }) => {
        const attrs = inspectLinkAttrs(c, decision, this.$router, decision === 'start' ? newToken() : undefined);
        if (!this.openReviewWindow(c, attrs)) {
          blocked += 1;
        }
      });
      if (blocked > 0) {
        this.$utils.toast(this.$tc('campaigns.group.popupsBlocked', blocked, { num: blocked }), 'is-warning');
      }
      const starts = plan.filter((p) => p.decision === 'start').map((p) => p.c);
      if (starts.length === 0) {
        return;
      }
      Vue.set(this.groupBusy, row.key, true);
      try {
        const outcomes = await this.startInspections(starts);
        const n = outcomes.filter((o) => !o.failed).length;
        if (n > 0) {
          this.$utils.toast(this.$tc('campaigns.group.inspectStarted', n, { num: n }));
        }
      } finally {
        Vue.delete(this.groupBusy, row.key);
      }
    },

    // CAMPAIGN-INSPECT-ROW D3 -- one quiet start per inspectable member (campaignGroups.mjs::
    // runGroupInspect), each recorded in the overlay: running from the click (never a second start
    // while it is pending), then the answer (200/409 running, any other refusal failed with the
    // server's message). Then the poll.
    async startInspections(members) {
      const { reviewEnabled } = this.groupCtx;
      const targets = members.filter((c) => isInspectable(c, reviewEnabled));
      targets.forEach((c) => Vue.set(this.inspectOverlay, c.id, { startFailed: false, message: '', latest: null }));
      const outcomes = await runGroupInspect(targets, this.$api, { reviewEnabled });
      outcomes.forEach((o) => {
        Vue.set(this.inspectOverlay, o.id, { startFailed: o.failed, message: o.message, latest: null });
      });
      this.startInspectPoll();
      return outcomes;
    },

    // CAMPAIGN-INSPECT-ROW D3 -- a row's displayed state (the server's review_state and the overlay).
    inspectStateOfRow(c) {
      return displayedState(c.reviewState, this.inspectOverlay[c.id]);
    },

    // D5 -- the click's decision, on the server's state (overlay running -> open).
    inspectDecision(c) {
      return inspectClick(c, c.reviewState, overlayRunning(this.inspectOverlay[c.id]), {
        reviewEnabled: this.groupCtx.reviewEnabled, canManage: this.groupCtx.canManage,
      });
    },

    // D5 -- an `open` control links to the checklist (no run); a `start` control's window is opened
    // by the click with a fresh run token (onInspectClick), so its href is '#'.
    inspectAttrs(c) {
      const d = this.inspectDecision(c);
      return d === 'open' ? inspectLinkAttrs(c, 'open', this.$router) : null;
    },

    // A refused start's server message, as the control's hover.
    inspectMessage(c) {
      const o = this.inspectOverlay[c.id];
      return o && o.startFailed && o.message ? o.message : '';
    },

    // D5 -- open: the link itself opens the checklist. start: the checklist tab FIRST, synchronously
    // in the click (`?run=<fresh token>&base=<row's reviewJob or none>`, INSPECT-EDITED-START D3; a
    // tab opened after an awaited request is
    // popup-blocked), then one quiet start recorded in the overlay. disabled: nothing.
    onInspectClick(c, ev) {
      const d = this.inspectDecision(c);
      if (d === 'open') {
        // A modified click (new tab/window) stays the browser's; a plain click opens the named
        // Inspect window here so this tab can claim it as its opener.
        if (ev && (ev.button > 0 || ev.ctrlKey || ev.metaKey || ev.shiftKey || ev.altKey)) {
          return;
        }
        if (ev) ev.preventDefault();
        this.openReviewWindow(c, inspectLinkAttrs(c, 'open', this.$router));
        return;
      }
      if (ev) ev.preventDefault();
      if (d !== 'start') {
        return;
      }
      const attrs = inspectLinkAttrs(c, 'start', this.$router, newToken());
      this.openReviewWindow(c, attrs);
      this.startInspections([c]);
    },

    // The campaign's named Inspect window, opened WITH this tab as its opener and told so (a window
    // reused from another tab keeps that tab as window.opener), so a finding click in it returns to
    // this tab instead of a new one (reviewNavigate.mjs::reviewWindowName). Returns the window, or
    // null when the browser blocked it.
    openReviewWindow(c, attrs) {
      const w = window.open(attrs.href, attrs.target);
      if (w) {
        postOpenerHandshake(w, c.id, window.location.origin);
      }
      return w;
    },

    // D4 -- a group's state (campaignGroups.mjs::groupInspectState over its members' displayed states).
    groupInspectStateOf(row) {
      return groupInspectState(this.groupMembers(row).map((c) => this.inspectStateOfRow(c)));
    },

    // The group's "Needs decisions ({n})": the blockers of its blocked members.
    groupBlockersOf(row) {
      return this.groupMembers(row)
        .filter((c) => this.inspectStateOfRow(c) === 'blocked')
        .reduce((n, c) => n + (Number(c.reviewBlockers) || 0), 0);
    },

    // The page's rows (members in Campaign mode).
    pageRows() {
      return memberRows((this.campaigns && this.campaigns.results) || []);
    },

    // D3 -- the ids whose displayed state is `running` (groupActionState's ctx.inspecting).
    runningInspectIds() {
      return displayedRunningIds(this.pageRows(), this.inspectOverlay);
    },

    // D3 (Stage 2 S3) -- the poll set (campaignGroups.mjs::pollIds).
    inspectPollIds() {
      return pollIds(this.pageRows(), this.inspectOverlay);
    },

    // After every list fetch: drop the overlay entries settled when the fetch was SENT and still
    // settled (campaignGroups.mjs::supersededIds), then poll whatever is running (an inspection
    // started on the campaign page or by another user too).
    afterListFetch(sentSettled) {
      supersededIds(sentSettled, this.inspectOverlay).forEach((id) => Vue.delete(this.inspectOverlay, id));
      this.startInspectPoll();
    },

    startInspectPoll() {
      // Stage 4 R1: never start a timer on a left page (an Inspect click whose starts answered late).
      if (this.isGone || this.inspectPollID || this.inspectPollIds().length === 0) {
        return;
      }
      this.inspectPollID = setInterval(this.pollInspect, 5000);
    },

    stopInspectPoll() {
      clearInterval(this.inspectPollID);
      this.inspectPollID = null;
    },

    // D3.4 -- every 5 s, the quiet latest-review read of each polled id; a list refetch on the tick
    // any run settles (review_state comes from the server; a failed refetch retries next tick), and
    // stop once nothing is polled or settled (Stage 4 R1). A failed read marks the id `failed`
    // (Stage 4 R2: it ends that id's poll and never leaves it blocking Start as "Inspecting"); its
    // control then clicks per its server state (INSPECT-EDITED-START D1: an edited row starts again).
    async pollInspect() {
      if (this.inspectPolling) {
        return;
      }
      const ids = this.inspectPollIds();
      if (ids.length > 0) {
        this.inspectPolling = true;
        const entry = (id) => this.inspectOverlay[id] || { startFailed: false, message: '', latest: null };
        try {
          await Promise.all(ids.map((id) => this.$api.getCampaignReview(id, true).then((latest) => {
            Vue.set(this.inspectOverlay, id, { ...entry(id), latest });
          }, () => {
            Vue.set(this.inspectOverlay, id, { ...entry(id), startFailed: true });
          })));
        } finally {
          this.inspectPolling = false;
        }
      }
      if (this.isGone) {
        return;
      }
      // Stage 4 R1: refetch as soon as any run settles (its row reads running until then), and stop
      // only once nothing is polled or waiting for a refetch (a failed refetch retries next tick).
      if (settledIds(this.inspectOverlay).length > 0 && this.listFetchInFlight === 0) {
        this.refreshCampaigns();
      }
      if (this.inspectPollID && this.inspectPollIds().length === 0 && settledIds(this.inspectOverlay).length === 0) {
        this.stopInspectPoll();
      }
    },

    // CAMPAIGN-INSPECT-ROW D7 -- back on the page (visible again, or the window regains focus): one
    // list refetch, so an acceptance made in a checklist tab shows without a reload.
    onReturn() {
      // Never before the page's own first fetch (it waits for the lists, GLOBAL-BRAND D3).
      if (!this.listFetchStarted) {
        return;
      }
      if (refetchOnReturn(this.isGone, document.visibilityState, this.listFetchInFlight > 0)) {
        this.refreshCampaigns();
      }
    },

    // D4/D5 -- refetch the list first (review S1), then the modal from that response; its state
    // (and so the ids the confirm sends) is snapshotted here. CAMPAIGN-GROUP-MANAGE-SPEC D2a: the
    // action's plan gives its permission (a manage-only user can Delete); no plan, nothing opens.
    async openGroupModal(row, action) {
      const plan = groupActionPlan(action);
      if (!plan || !this.groupCtx[plan.permission]) {
        return;
      }
      Vue.set(this.groupBusy, row.key, true);
      let data = null;
      try {
        data = await this.refreshCampaigns();
      } finally {
        Vue.delete(this.groupBusy, row.key);
      }
      if (this.isGone) {
        return;
      }
      // Stage 4 R3/R5: the same group key or nothing -- never a nearby group; say why nothing opened.
      const members = data ? freshGroupMembers(data.results, row.key) : null;
      if (!members) {
        if (data) {
          this.$utils.toast(this.$t('campaigns.group.changed'));
        }
        return;
      }
      // CAMPAIGN-GROUP-RENAME-SPEC D6 -- `now` as the modal opens (Schedule's past-send-time check).
      const state = groupActionState(action, members, { ...this.groupCtx, now: Date.now() });
      const prevStatus = {};
      members.forEach((c) => {
        prevStatus[c.id] = c.status;
      });
      this.groupModal = {
        plan,
        rowKey: row.key,
        members: [...members],
        state: {
          ...state,
          eligible: [...state.eligible],
          skipped: [...state.skipped],
          blocked: [...state.blocked],
        },
        prevStatus,
        filterOn: filterOn(campaignFilterParams(this.filterState())),
        // CAMPAIGN-GROUP-RENAME-SPEC D7 -- the plan's flags; the duplicate line reads the eligible members.
        duplicates: plan.dupCheck ? duplicateLangPairs(eligibleMembers(members, state)) : [],
        backlog: plan.backlog && resumeBacklog(members),
        results: null,
        busy: false,
      };
    },

    // D4/D5 -- the confirm: exactly the snapshotted ids, quiet, one at a time, every one attempted;
    // then the result list and one refetch. No rollback. CAMPAIGN-GROUP-MANAGE-SPEC D2a: the runner
    // (a status, or Delete) is the plan's.
    async confirmGroupModal() {
      const m = this.groupModal;
      if (!m || m.busy || m.results || !confirmable(m.state)) {
        return;
      }
      m.busy = true;
      Vue.set(this.groupBusy, m.rowKey, true);
      try {
        m.results = await m.plan.run(m.state.eligible, this.$api);
      } finally {
        m.busy = false;
        Vue.delete(this.groupBusy, m.rowKey);
      }
      if (!this.isGone) {
        this.refreshCampaigns();
      }
    },

    closeGroupModal() {
      if (this.groupModal && this.groupModal.busy) {
        return;
      }
      this.groupModal = null;
    },

    // Integrations CAMPAIGN-GROUP-EDIT-SPEC D11 -- open the group Edit form from GET .../set for the
    // row's first member id: the server resolves the whole set (never the page's rows, D9). A 403 /
    // 404 / 400 is the API client's toast and opens nothing.
    async openGroupEdit(row) {
      if (!this.groupCtx.canManage || !row || !Array.isArray(row.memberIds) || !row.memberIds.length) {
        return;
      }
      const anchor = row.memberIds[0];
      Vue.set(this.groupBusy, row.key, true);
      let data = null;
      try {
        data = await this.$api.getCampaignSet(anchor);
      } catch (e) {
        data = null;
      } finally {
        Vue.delete(this.groupBusy, row.key);
      }
      if (this.isGone || !data || !Array.isArray(data.members)) {
        return;
      }
      this.groupEdit = {
        anchor,
        members: data.members,
        fields: Array.isArray(data.fields) ? data.fields : [],
        reviewEnabled: data.reviewEnabled === true,
        brandRow: findBrandRow(this.brandRows, row.brand),
        busy: false,
      };
    },

    // The form's preview / save in flight: the modal cannot be closed meanwhile.
    onGroupEditBusy(busy) {
      if (this.groupEdit) {
        this.groupEdit.busy = busy;
      }
    },

    // D11 step 3 -- a 200 write: close, toast, refetch the list.
    onGroupEditSaved(count) {
      this.groupEdit = null;
      this.$utils.toast(this.$tc('campaigns.group.editSaved', count, { num: count }));
      if (!this.isGone) {
        this.refreshCampaigns();
      }
    },

    closeGroupEdit() {
      if (this.groupEdit && this.groupEdit.busy) {
        return;
      }
      this.groupEdit = null;
    },

    // D2 -- a member row of an expanded group (it holds the Edit placeholder).
    isGroupMember(row) {
      return !!row && this.expandedMemberIds.has(row.id);
    },

    // Integrations LANGUAGE-CLONE-BUTTON-SPEC B8 -- the Clone glyph: today's prompt, or the dialog.
    onClone(row) {
      if (cloneEntry(row, (p) => this.$can(p)) === 'dialog') {
        this.langCloneRow = row;
        return;
      }
      this.promptClone(row);
    },

    // B8 -- the dialog's Standard clone: closes it and opens today's name prompt, as it is.
    onStandardClone() {
      const row = this.langCloneRow;
      this.langCloneRow = null;
      this.promptClone(row);
    },

    // Integrations LANGUAGE-CLONE-CLEANUP-SPEC D6 -- "Close & Inspect drafts": one Inspect tab per
    // draft of this trial, every tab opened synchronously in the click (openReviewWindow). A draft
    // whose row is on the page takes that row's own decision (open, start, or nothing when
    // disabled); a draft not on the page yet is new and starts with a fresh run token. A blocked tab
    // is counted in the group glyph's toast. Then one quiet start per `start` draft, not waiting for
    // the list, and the dialog closes as Close does after Create drafts (D5).
    onLangCloneInspect(ids) {
      const src = this.langCloneRow;
      const rows = this.pageRows();
      const plan = [];
      (Array.isArray(ids) ? ids : []).forEach((id) => {
        const row = rows.find((r) => r && r.id === id);
        if (row) {
          const decision = this.inspectDecision(row);
          if (decision === 'open' || decision === 'start') {
            plan.push({ c: row, decision });
          }
          return;
        }
        // Never the English source: only the ids the dialog offers (this trial's drafts). A new
        // language version is a draft of its English campaign's type.
        // Stage 4 S4-1: one whose start this page already posted (a second click) opens, never starts.
        const decision = overlayRunning(this.inspectOverlay[id]) ? 'open' : 'start';
        plan.push({ c: { id, status: 'draft', type: (src && src.type) || 'regular' }, decision });
      });
      let blocked = 0;
      plan.forEach(({ c, decision }) => {
        const attrs = inspectLinkAttrs(c, decision, this.$router, decision === 'start' ? newToken() : undefined);
        if (!this.openReviewWindow(c, attrs)) {
          blocked += 1;
        }
      });
      if (blocked > 0) {
        this.$utils.toast(this.$tc('campaigns.group.popupsBlocked', blocked, { num: blocked }), 'is-warning');
      }
      const starts = plan.filter((p) => p.decision === 'start').map((p) => p.c);
      if (starts.length) {
        this.startInspections(starts);
      }
      this.langCloneDrafts = true;
      this.closeLangClone();
    },

    // Closing after Create drafts (the user, 2026-12-23): the list is read again so the new drafts
    // show, and in Campaign mode the group now holding the cloned campaign is expanded (a group's
    // key is its newest member, so the drafts change it and an open group would otherwise close).
    async closeLangClone() {
      const row = this.langCloneRow;
      const drafts = this.langCloneDrafts;
      this.langCloneRow = null;
      this.langCloneDrafts = false;
      if (!row || !drafts) {
        return;
      }
      await this.refreshCampaigns();
      if (!this.groupMode) {
        return;
      }
      // The group row holding the cloned campaign (campaignGroups.mjs::groupHolding, CLEANUP-SPEC D5).
      const group = groupHolding(flattenGroups((this.campaigns && this.campaigns.results) || []), row.id);
      if (group && !this.expandedGroups.includes(group.key)) {
        this.expandedGroups.push(group.key);
        this.savePage();
      }
    },

    // D7 -- the clone prompt: `Clone<N> <name>`, N over every campaign whose name carries the base
    // (one quiet search for the base, review S4-10 -- not only this page), 30 with the hint and count.
    // A failed search falls back to this page's names.
    async promptClone(row) {
      const base = cloneBaseOf(row.name);
      // Campaign mode (D9, review R5): every member row of the page, expanded or not.
      let names = memberRows((this.campaigns && this.campaigns.results) || []).map((c) => c.name);
      try {
        const res = await this.$api.findCampaignsByName(base);
        names = names.concat(((res && res.results) || []).map((c) => c.name));
      } catch (e) {
        // Keep the page's names.
      }
      const value = cloneName(row.name, names);
      const count = nameCounter('campaign', value);
      this.$utils.prompt(
        `${this.$t('globals.buttons.clone')} — ${this.$t('naming.hint')} (${this.$t('naming.counter', { n: count.n, max: count.max })})`,
        { placeholder: this.$t('globals.fields.name'), value, maxlength: count.maxlength || 200 },
        (name) => {
          // Polish 2026-11-14 (review R7): the clone prompt is a name input too -- an exact check
          // failing refuses the clone, as the campaign form refuses the save.
          // NAME-BLOCKS-SPEC D7: with the brand rows, so a leading brand (now blocking) refuses too.
          if (isNameBlocked(nameWarnings('campaign', name, { brands: this.brandRows }))) {
            this.$utils.toast(this.$t('naming.cloneBlocked'), 'is-danger');
            return;
          }
          this.cloneCampaign(name, row);
        },
      );
    },

    // Fork (langs.js, the "+" convention). The chip names a send audience: EN+.
    // Polish 2026-11-14: the Lang column's cell -- the plain two-letter code (the Matrix's and
    // Templates' rule, review R6), '—' with none; English keeps its "also reaches no-language
    // subscribers" hover (langChipTitle).
    langText(row) {
      return langColumnText(row && row.attribs ? row.attribs.lang : '');
    },

    langChipTitle(row) {
      return row.attribs && isSendPlus(row.attribs.lang) ? this.$t('langs.sendPlusHelp') : null;
    },

    // Campaign statuses.
    canStart(c) {
      return c.status === 'draft' && !c.sendAt;
    },
    // Fork (campaign review, LIST-START-GLYPH-SPEC D3; CAMPAIGN-INSPECT-ROW D6): the row's start-side glyph --
    // 'start', 'resume', 'schedule' or 'none'. The row is camelCased by the API client.
    glyph(c) {
      return listGlyph(
        {
          status: c.status, type: c.type, send_at: c.sendAt, review_passed: c.reviewPassed,
        },
        this.serverConfig.review_enabled,
        this.$can('campaigns:send'),
      );
    },
    canSchedule(c) {
      return c.status === 'draft' && c.sendAt;
    },
    canPause(c) {
      return c.status === 'running';
    },
    canCancel(c) {
      return c.status === 'running' || c.status === 'paused';
    },
    isSheduled(c) {
      return c.status === 'scheduled' || c.sendAt !== null;
    },
    isDone(c) {
      return c.status === 'finished' || c.status === 'cancelled';
    },
    // Fork (list-page audience). The server decides which rows carry `audience`
    // (core.wantsAudience -- not-yet-started broadcasts); null means "no estimate", never zero.
    hasAudience(c) {
      return c.audience !== null && c.audience !== undefined;
    },

    // LIST-AUDIENCE-SPEED-SPEC D4 -- 'pending' ("…") until the row's own read lands, 'unknown'
    // ("—") when it failed, else null (audienceFill.mjs::audienceState).
    audienceStateOf(c) {
      return audienceState(c);
    },

    // LIST-AUDIENCE-SPEED-SPEC D3/D5 (stage-4 R1/R2) -- after a plain-list fetch, ONE follow-up
    // list request for the pending rows' ids; each returned row is merged into the displayed row
    // with its id (a campaign no longer on screen finds none). A failed request marks every
    // still-pending row unknown.
    fillAudiences() {
      const rows = () => memberRows((this.campaigns && this.campaigns.results) || []);
      const ids = pendingIds(rows());
      if (ids.length === 0) {
        return;
      }
      this.$api.getCampaignAudiences(ids).then((data) => {
        fillFromList(rows(), ids, data && data.results, Vue.set);
      }).catch(() => {
        ids.forEach((id) => failAudience(rows(), id, Vue.set));
      });
    },

    // Fork (campaign list rates, CAMPAIGN-RATES-SPEC D5) -- a Views/Clicks/Bounces cell's
    // { pct, count }, the rate over the row's own sent (null with nothing sent).
    rateOf(c, f) {
      return rateCell(c[f.field], c.sent, f.digits, (n) => this.$utils.formatNumber(n));
    },

    // Fork (campaign send series, D9) -- the tier class of a tiered cell's rate text ('' = today's
    // styling).
    tierClassOf(c, f) {
      return f.tier ? tierClass(tierOf(c[f.field], c.sent, f.tier, this.campaignThresholds, f.digits)) : '';
    },

    // D9 -- the thresholds, read once, quietly: a reader without brands:get (the endpoint's
    // permission) is not asked, and any failure leaves the columns uncolored.
    fetchCampaignThresholds() {
      if (!this.$can('brands:get')) {
        return;
      }
      this.$api.getSystemHealthQuiet('ses', 7).then((docs) => {
        this.campaignThresholds = thresholdsFromDocs(docs);
      }).catch(() => {
        this.campaignThresholds = null;
      });
    },

    // D7 -- the hover names the denominator and the counting mode; none when there is no rate.
    // CONFIRMED-OPENS-SPEC D3/D4 -- the Views field's hover is composed by campaignRates.mjs::viewsTip.
    rateTip(c, f) {
      const unique = !!(this.serverConfig.privacy && this.serverConfig.privacy.individual_tracking);
      const key = rateTipKey(unique, c.sent);
      const base = key ? this.$t(key, { sent: this.$utils.formatNumber(c.sent) }) : null;
      if (!f || f.field !== 'views') {
        return base;
      }
      return viewsTip(base, this.confirmed.byId[c.id], (k, p) => this.$t(k, p), (n) => this.$utils.formatNumber(n));
    },

    // CONFIRMED-OPENS-SPEC D3 -- after each page of campaigns loads, one quiet gmail_gap read (the
    // Campaign Matrix's call shape) over the page's sent, non-automation member rows. Not made
    // without campaigns:get_analytics or with no such row; a failure, or a row without counts, leaves
    // the hover without the sentence (no toast); a response for a page no longer shown is dropped.
    fillConfirmedOpens() {
      this.confirmed.seq += 1;
      const { seq } = this.confirmed;
      const ids = this.$can('campaigns:get_analytics')
        ? confirmedRequestIds(memberRows((this.campaigns && this.campaigns.results) || []))
        : [];
      if (ids.length === 0) {
        this.confirmed.byId = {};
        return;
      }
      this.$api.getCampaignGmailGapQuiet({ id: ids, from: '1970-01-01T00:00:00Z', to: new Date().toISOString() }).then((resp) => {
        if (seq === this.confirmed.seq) {
          this.confirmed.byId = confirmedByCampaign(resp);
        }
      }).catch(() => {
        if (seq === this.confirmed.seq) {
          this.confirmed.byId = {};
        }
      });
    },

    // An English audience with no-language rows hovers as the Lists grid's EN+ split
    // ("n en + m no language"); every other campaign keeps the plain To send text.
    // Fork (smart sending, SMART-SENDING-SPEC D3) -- the hover appends the Smart Sending sentence
    // when somebody would be skipped; the EN+ split partitions the raw audience.
    toSendHelp(c) {
      const lang = (c.attribs && c.attribs.lang) || '';
      let base = this.$t('campaigns.toSendHelp');
      if (hasEnSplit(lang, 'audience', c.audienceNoLang)) {
        const parts = enSplit(c.audience, c.audienceNoLang);
        base = this.$t('lists.grid.enSplit', {
          en: this.$utils.formatNumber(parts.en),
          none: this.$utils.formatNumber(parts.none),
        });
      }
      // 60-day opens (integrations SIXTY-DAY-OPENS-SPEC D4; Stage 4 V3) -- the served skip count is
      // the TOTAL, so each cause gets its own sentence with its own share, as on the Campaign page.
      const ts = toSendOf(c);
      if (!ts) {
        return base;
      }
      // Audience select (integrations AUDIENCE-SELECT-SPEC D5) -- the Audience named by its label with
      // its "N of M"; To send (toSendOf) already subtracts the list's audience outside it.
      if (c.audienceKey) {
        const m = audienceMembersOf(c);
        const labelKey = audienceLabelKey(this.serverConfig.audiences, c.audienceKey);
        base = `${base} ${this.$t('campaigns.toSendAudience', {
          label: labelKey ? this.$t(labelKey) : c.audienceKey,
          n: this.$utils.formatNumber(m.members),
          total: this.$utils.formatNumber(m.total),
        })}`;
      }
      const sp = skipSplitOf(c);
      let out = sp.smart > 0 ? `${base} ${this.$t('campaigns.toSendSkipped', {
        n: this.$utils.formatNumber(sp.smart), total: this.$utils.formatNumber(ts.total),
      })}` : base;
      // Promo series (integrations PROMO-SERIES-SPEC D5) -- the purchased share's own sentence.
      if (sp.purchased > 0) {
        out = `${out} ${this.$t('campaigns.toSendPurchasedList', { n: this.$utils.formatNumber(sp.purchased) })}`;
      }
      if (sp.silent > 0) {
        out = `${out} ${this.$t('campaigns.toSendSilentList', { n: this.$utils.formatNumber(sp.silent) })}`;
      }
      return out;
    },

    // Fork (promo series, PROMO-SERIES-SPEC D7) -- the Code and Step cells.
    promoCellsOf(c) {
      return promoCells(c);
    },

    toSendCount(c) {
      const ts = toSendOf(c);
      return ts ? ts.count : null;
    },

    // Integrations EXCLUSION-TAGS-SPEC D5 -- the row's ordered exclusion tags, or null for no line
    // (exclusionTags.mjs decides; the page only binds).
    exclusionTags(c) {
      return exclusionTagsOf(c, this.serverConfig.audiences);
    },

    // D1 -- a group row's lines: its members in the inspection row's order, each with its tags; a member
    // with no line (D2) is omitted.
    groupExclusionLines(row) {
      return inspectButtonOrder(this.groupMembers(row))
        .map((c) => ({ c, tags: this.exclusionTags(c) }))
        .filter((m) => m.tags);
    },

    // D3 -- the tag's classes: an off switch greyed (Bulma helpers, no hex in the style block).
    exclusionClass(t) {
      return ['exclusion-tag', 'has-background-white-ter', `is-${t.state}`,
        t.state === 'off' ? 'has-text-grey-light' : 'has-text-grey-darker'];
    },

    // D3 -- the tag's label: the i18n key, or the raw Audience key the registry does not hold.
    exclusionLabel(t) {
      return t.labelKey ? this.$t(t.labelKey) : t.text;
    },

    // D3/D4 -- the tag's figure (exclusionTags.mjs::exclusionValue decides; never 0 for an unknown count).
    exclusionValue(t) {
      return exclusionValue(t, (n) => this.$utils.formatNumber(n), this.$t('campaigns.exclusionOff'));
    },

    // D5 -- a broadcast whose stored attribs switch Smart Sending off (the server's smart_sending,
    // audience-box.mjs::smartSendingOf -- the one read, shared with the Campaign page).
    isSmartOff(c) {
      return !c.evergreen && c.type !== 'optin' && !smartSendingOf(c);
    },

    // Fork (send retry, SEND-RETRY-SPEC D6). to_send is recomputed from live list
    // membership per scan tick, so this also flags a mid-send list edit; the tooltip says so.
    isShortfall(c) {
      return c.status === 'finished' && !c.evergreen && c.toSend > 0 && c.sent < c.toSend;
    },

    isRunning(id) {
      if (id in this.campaignStatsData) {
        return true;
      }
      return false;
    },

    highlightedRow(data) {
      // Campaign mode (D9) -- a group row has no status of its own.
      if (data.group) {
        return ['campaign-group'];
      }
      // Review S1 -- a member of an expanded group is indented under its group row.
      // Re-review T1 -- a running member keeps its running highlight.
      if (this.expandedMemberIds.has(data.id)) {
        return ['campaign-group-member', ...(data.status === 'running' ? ['running'] : [])];
      }
      if (data.status === 'running') {
        return ['running'];
      }
      return '';
    },

    onPageChange(p) {
      this.queryParams.page = p;
      this.refreshCampaigns();
    },

    // Review R1(a) -- a search starts on page 1 (a later page of the old result may be past the
    // end); the fetch itself is the submit's former getCampaigns().
    onSearch() {
      this.queryParams.page = 1;
      this.getCampaigns();
    },

    onSort(field, direction) {
      this.queryParams.orderBy = field;
      this.queryParams.order = direction;
      this.refreshCampaigns();
    },

    // Campaign actions.
    previewCampaign(c) {
      this.previewItem = c;
    },

    closePreview() {
      this.previewItem = null;
    },

    // Fork (evergreen) -- the scope pill. Resets the page and clears any bulk
    // selection (a stale selection would carry rows of the other kind), then refetches.
    // DASHBOARDS-POLISH3-SPEC D3 -- writes the string pref campaigns.scopeKind (the legacy
    // boolean is never written again). A scope change clears the route id scope and KEEPS the
    // status filter (CAMPAIGN-STATUS-FILTER-SPEC D6 amendment).
    onScopeChange() {
      this.$utils.setPref(SCOPE_KIND_PREF, kindOfEvergreen(this.queryParams.evergreen));
      // SUBSCRIBERS-FILTERS-2-SPEC D6 (S2-2) -- a selected list that carries no campaign of the new
      // kind resets to All lists (the page and bulk selection reset below); routeListIDs untouched.
      this.queryParams.listID = afterScopeChange(this.queryParams.listID, this.lists, this.queryParams.evergreen);
      this.queryParams.routeStatus = routeStatusAfter(this.queryParams.routeStatus, 'scope');
      this.queryParams.routeIDs = routeIdsAfter(this.queryParams.routeIDs, 'scope');
      this.queryParams.page = 1;
      this.bulk.checked = [];
      this.bulk.all = false;
      this.refreshCampaigns();
    },

    // DASHBOARDS-POLISH3-SPEC D2 -- the status chip's dismissal: the scope clears, the list-change
    // hygiene and refetch run. Never a pref.
    // MATRIX-POLISH-SPEC D10.2 -- the id chip's dismissal too: both route scopes clear together
    // (the same STATUS_CLEARING interactions clear each).
    onDismissStatus() {
      this.queryParams.routeStatus = routeStatusAfter(this.queryParams.routeStatus, 'dismiss');
      this.queryParams.routeIDs = routeIdsAfter(this.queryParams.routeIDs, 'dismiss');
      this.onListChange();
    },

    // Fork (list filter) -- same selection hygiene as the scope pill: a stale selection
    // would carry rows that are no longer shown.
    onListChange() {
      this.queryParams.page = 1;
      this.bulk.checked = [];
      this.bulk.all = false;
      this.refreshCampaigns();
    },

    // Anything that changes WHICH rows are displayed, or that the user invokes to get
    // current data, must go through here. getCampaigns() alone leaves the poll in
    // whatever state the previous view left it: stopped (a running campaign then sits
    // frozen) or running against rows that are gone. Keeping the pair in one method is
    // what stops the next handler from forgetting half of it.
    // Returns the fetch (the response data, null on a failure) -- the group Start / Pause modal is
    // built from it (CAMPAIGN-GROUP-ACTIONS-SPEC D4, review S1).
    refreshCampaigns() {
      const p = this.getCampaigns();
      this.pollStats();
      return p;
    },

    // Fork (integrations CAMPAIGN-STATUS-FILTER-SPEC D7) -- the page state the ONE filter-params
    // builder reads (campaignStatusFilter.mjs::campaignFilterParams): the search, the kind pill
    // (evergreen omitted under All, POLISH3 D2/D3), the status (the route/header status state), the
    // route id scope, the list filter (the single filter, else the route list scope, else the
    // GLOBAL-BRAND-SPEC D7 brand scope; "All lists" sends no param) and the language toggle
    // (NAMING-STANDARD-SPEC D2; absent under All).
    filterState() {
      return {
        query: this.queryParams.query,
        evergreen: this.queryParams.evergreen,
        routeStatus: this.queryParams.routeStatus,
        routeIDs: this.queryParams.routeIDs,
        listID: this.queryParams.listID,
        routeListIDs: this.queryParams.routeListIDs,
        scopeListIds: this.scopeListIds,
        langSelection: this.langSelection,
        tagSelection: this.tagSelection,
      };
    },

    getCampaigns() {
      const params = {
        ...campaignFilterParams(this.filterState()),
        page: this.queryParams.page,
        order_by: this.queryParams.orderBy,
        order: this.queryParams.order,
        no_body: true,
        // Integrations CAMPAIGN-INSPECT-ROW-SPEC D1 -- this page opts in to every row's review_state.
        review_state: true,
      };
      // Integrations PAGE-STATE-SPEC D6 -- what this fetch applies is what the session keeps.
      this.savePage();
      // Fork (campaign mode, CAMPAIGN-MODE-SPEC D5/D9) -- top-level rows (grouped=true) only in
      // Campaign mode; the ungrouped request is unchanged otherwise (G4).
      // G5 amendment -- and, like the plain list, without the audience count: To send fills after
      // the rows land (fillAudiences walks memberRows).
      // CAMPAIGN-INSPECT-ROW-SPEC D3/D7 -- after every fetch the overlay drops what it superseded and
      // the inspection poll picks up any running row; the in-flight count guards the return refetch.
      this.listFetchInFlight += 1;
      this.listFetchStarted = true;
      // Stage 4 R1 -- a fetch supersedes only the entries already settled when it was sent (a run
      // that settles mid-flight waits for the next fetch, whose rows carry its verdict).
      const supersedes = settledIds(this.inspectOverlay);
      const landed = (data) => {
        this.listFetchInFlight -= 1;
        this.fillAudiences();
        this.fillConfirmedOpens();
        this.afterListFetch(supersedes);
        return data;
      };
      const failed = () => {
        this.listFetchInFlight -= 1;
        return null;
      };
      if (this.groupMode) {
        return this.$api.getCampaignGroups({ ...params, no_audience: true }).then(landed, failed);
      }
      // LIST-AUDIENCE-SPEED-SPEC D3 -- the plain list skips the audience count; To send is read for
      // the pending rows after the rows land.
      return this.$api.getCampaigns({ ...params, no_audience: true }).then(landed, failed);
    },

    // D4 -- the Paused row's value (null = no row).
    pausedAtOf(row) {
      return pausedAtOf(row);
    },

    // D6 -- every open of the Status dropdown re-reads the counts for the list's filters minus
    // status, on its own loading flag (never models.campaigns, which would blank the table). A
    // failure offers every status uncounted. A response that lands after a newer open is dropped.
    onStatusMenu(active) {
      if (!active) {
        return;
      }
      this.statusMenu.seq += 1;
      const { seq } = this.statusMenu;
      this.statusMenu.loading = true;
      this.$api.getCampaignStatuses(statusCountParams(this.filterState())).then((counts) => {
        if (seq === this.statusMenu.seq) {
          this.statusMenu.counts = Array.isArray(counts) ? counts : null;
        }
      }).catch(() => {
        if (seq === this.statusMenu.seq) {
          this.statusMenu.counts = null;
        }
      }).finally(() => {
        if (seq === this.statusMenu.seq) {
          this.statusMenu.loading = false;
        }
      });
    },

    statusOptionText(o) {
      if (o.value === null) {
        return this.$t('campaigns.allStatuses');
      }
      const status = this.$t(`campaigns.status.${o.value}`);
      return o.count === null ? status : this.$t('campaigns.statusOption', { status, count: this.$utils.formatNumber(o.count) });
    },

    // D6 -- a pick (a status, or All = null): the ONE status state, page 1, the selection cleared,
    // the route id scope kept (campaignsRouteQuery.mjs::pickStatus); then the refetch.
    onPickStatus(value) {
      const next = pickStatus(this.queryParams, value);
      this.queryParams.routeStatus = next.routeStatus;
      this.queryParams.routeIDs = next.routeIDs;
      this.queryParams.page = next.page;
      this.bulk.checked = next.bulk.checked;
      this.bulk.all = next.bulk.all;
      this.refreshCampaigns();
    },

    // Stats returns the campaign object with stats (sent, toSend etc.)
    // if there's live stats available for running campaigns. Otherwise,
    // it returns the incoming campaign object that has the static stats
    // values.
    getCampaignStats(c) {
      if (c.id in this.campaignStatsData) {
        return this.campaignStatsData[c.id];
      }
      return c;
    },

    pollStats() {
      // Clear any running status polls.
      clearInterval(this.pollID);

      // Fork (evergreen) -- Automations are never polled. An evergreen campaign runs
      // indefinitely by design, so polling it is an unbounded 1/sec request stream for
      // a counter nobody watches live. The Automations tab shows the state as of the
      // last fetch: switching to the tab, refreshing, or acting on a campaign refetches.
      // POLISH3 D3 (stage 2 F2) -- the poll runs whenever broadcasts are displayed: Broadcasts
      // and All (campaignsRouteQuery.mjs::pollsStats).
      if (!pollsStats(this.queryParams.evergreen)) {
        return;
      }

      // Poll for the status as long as the import is running.
      this.pollID = setInterval(() => {
        this.$api.getCampaignStats().then((data) => {
          // A row rendered as "running" that the server no longer reports as running
          // is stale -- the campaign finished, paused or was cancelled since the last
          // list fetch -- so refetch to pick up its final status and counts.
          //
          // Keyed on the DISPLAYED rows rather than on the response becoming empty,
          // for two reasons. An evergreen campaign runs indefinitely, so with one
          // active the response is never empty and the old empty-response branch
          // never fired, leaving every finished broadcast stuck on "running" until a
          // manual reload. And a short campaign can finish between two polls without
          // ever appearing in one, so keying on ids leaving the response would miss
          // it. Both sides read campaigns.status from the DB
          // (GetRunningCampaignStats -> get-campaign-status), so this is never a race
          // against a still-registering campaign: it is true only when the list is
          // genuinely behind, and it clears after one refetch. Ids are compared as
          // strings because the response carries numbers.
          const runningIDs = new Set(data.map((c) => String(c.id)));
          // Campaign mode (D9, review R5) -- every member of every top-level row, expanded or not
          // (ungrouped: the rows themselves), so a running member of a collapsed group keeps the poll.
          const stale = memberRows(this.campaigns.results).some(
            (c) => c.status === 'running' && !runningIDs.has(String(c.id)),
          );

          // Turn the list of campaigns [{id: 1, ...}, {id: 2, ...}] into
          // a map indexed by the id: {1: {}, 2: {}}. Empty when nothing is running.
          this.campaignStatsData = data.reduce((obj, cur) => ({ ...obj, [cur.id]: cur }), {});

          // Guarded on the in-flight flag: `stale` is computed from campaigns.results,
          // which only updates when the fetch resolves, so an unguarded call would
          // stack another refetch on every poll until it did.
          // getCampaigns(), never refreshCampaigns(): this runs INSIDE the poll, and
          // the wrapper would restart the interval on every tick.
          if (stale && !this.loading.campaigns) {
            this.getCampaigns();
          }

          // Stop polling once nothing ON SCREEN is running. Checking the displayed rows
          // rather than `data.length === 0` is what makes this terminate at all: the
          // response carries EVERY running campaign, including evergreens that never
          // finish, so an empty-response condition is never met while an automation is
          // live. The Broadcasts tab filters evergreens out server-side, so once the
          // refetch above lands the finished status, no displayed row is running and the
          // poll ends -- on an idle tab, after a single request. POLISH3 D3: under All the
          // displayed running EVERGREENS are not followed (they never finish), so the same rule
          // ends the poll there too (campaignsRouteQuery.mjs::displayedRunning).
          if (!displayedRunning(memberRows(this.campaigns.results))) {
            clearInterval(this.pollID);
          }
        }, () => {
          clearInterval(this.pollID);
        });
      }, 1000);
    },

    changeCampaignStatus(c, status) {
      this.$api.changeCampaignStatus(c.id, status).then((d) => {
        this.$utils.toast(this.$t('campaigns.statusChanged', { name: c.name, status }));
        this.$utils.showWarnings(d.warnings);
        this.refreshCampaigns();
      });
    },

    async cloneCampaign(name, c) {
      // Fetch the template body from the server.
      let body = '';
      let bodySource = null;
      await this.$api.getCampaign(c.id).then((data) => {
        body = data.body;
        bodySource = data.bodySource;
      });

      const now = this.$utils.getDate();
      const sendLater = !!c.sendAt;
      let sendAt = null;
      if (sendLater) {
        sendAt = dayjs(c.sendAt).isAfter(now) ? c.sendAt : now.add(7, 'day');
      }

      const data = {
        name,
        subject: c.subject,
        lists: c.lists.map((l) => l.id),
        type: c.type,
        from_email: c.fromEmail,
        content_type: c.contentType,
        messenger: c.messenger,
        tags: c.tags,
        template_id: c.templateId,
        body,
        body_source: bodySource,
        altbody: c.altbody,
        headers: c.headers,
        // attribs carry the preheader; without them a clone silently loses it.
        // Fork (60-day opens, SIXTY-DAY-OPENS-SPEC D4) -- but never the 60-day opens toggle: every
        // new campaign, cloned or not, starts off (audience-box.mjs::cloneAttribs).
        attribs: cloneAttribs(c.attribs),
        send_later: sendLater,
        send_at: sendAt,
        archive: c.archive,
        archive_template_id: c.archiveTemplateId,
        archive_meta: c.archiveMeta,
        media: c.media.map((m) => m.id),
        // Fork (evergreen) -- a clone keeps the flag; starting it while the original runs
        // is refused server-side (same list + same delay).
        evergreen: !!c.evergreen,
        send_delay_secs: c.sendDelaySecs || 0,
      };

      if (c.archive) {
        data.archive_slug = `${name.toLowerCase().replace(/[^a-z0-9]/g, '-')}-${Date.now().toString().slice(-4)}`;
      }

      this.$api.createCampaign(data).then((d) => {
        this.$router.push({ name: 'campaign', params: { id: d.id } });
      });
    },

    deleteCampaign(c) {
      this.$api.deleteCampaign(c.id).then(() => {
        this.refreshCampaigns();
        this.$utils.toast(this.$t('globals.messages.deleted', { name: c.name }));
      });
    },

    // Mark all campaigns in the query as selected.
    onSelectAll() {
      this.bulk.all = true;
    },

    onTableCheck() {
      // Disable bulk.all selection if there are no rows checked in the table.
      if (this.bulk.checked.length !== this.campaigns.total) {
        this.bulk.all = false;
      }
    },

    deleteCampaigns() {
      const name = this.$tc('globals.terms.campaign', this.numSelectedCampaigns);

      const fn = () => {
        const params = {};
        if (!this.bulk.all && this.bulk.checked.length > 0) {
          // If 'all' is not selected, delete campaigns by IDs.
          params.id = this.bulk.checked.map((c) => c.id);
        } else {
          // 'All' is selected, delete by query.
          params.query = campaignSearchText(this.queryParams.query);
          params.all = this.bulk.all;
          // Fork (evergreen) -- scope the by-query delete to the kind shown on the page; POLISH3
          // D3: All omits the param, matching exactly the both-kinds view on screen.
          Object.assign(params, deleteEvergreenParam(this.queryParams.evergreen));
        }

        this.$api.deleteCampaigns(params)
          .then(() => {
            this.refreshCampaigns();
            this.$utils.toast(this.$tc(
              'globals.messages.deletedCount',
              this.numSelectedCampaigns,
              { num: this.numSelectedCampaigns, name },
            ));
          });
      };

      this.$utils.confirm(this.$tc(
        'globals.messages.confirmDelete',
        this.numSelectedCampaigns,
        { num: this.numSelectedCampaigns, name: name.toLowerCase() },
      ), fn);
    },
  },

  computed: {
    // Polish 2026-11-14: the Lang column only under All languages.
    showLang() {
      return showLangColumn(this.langSelection);
    },

    // Fork (CAMPAIGN-STATUS-FILTER-SPEC D6) -- the Status header's text and the dropdown's items.
    statusHeaderText() {
      const s = this.queryParams.routeStatus;
      return s ? this.$t('campaigns.statusFilterActive', { status: this.$t(`campaigns.status.${s}`) })
        : this.$t('globals.fields.status');
    },

    statusOpts() {
      return statusOptions(this.statusMenu.counts, this.queryParams.routeStatus);
    },

    ...mapState(['campaigns', 'lists', 'loading', 'serverConfig']),
    // Fork (naming standard, NAMING-STANDARD-SPEC D2) -- the navbar language toggle; All while
    // app.lang_enable is off (GLOBAL-LANG-SPEC D1: the toggle is hidden then).
    ...mapGetters({ langSelection: 'langEffective', campaignMode: 'campaignMode' }),
    ...mapGetters(['tagSelection']),

    // Fork (campaign mode, integrations CAMPAIGN-MODE-SPEC D9) -- the navbar toggle; the table's rows
    // (flattened top-level rows in Campaign mode, the server rows otherwise).
    groupMode() {
      return this.campaignMode === 'groups';
    },

    tableData() {
      const results = (this.campaigns && this.campaigns.results) || [];
      // A response of the other mode can sit in the store until the re-fetch lands: flattenGroups
      // passes ungrouped rows through, memberRows unwraps grouped ones.
      return this.groupMode ? flattenGroups(results, new Set(this.expandedGroups)) : memberRows(results);
    },

    // The table's per-page and total: expanded group members never get sliced away by the table
    // (campaignGroups.mjs::tablePaging).
    tablePaging() {
      return tablePaging(this.tableData.length, this.campaigns.perPage, this.campaigns.total);
    },

    // Integrations CAMPAIGN-GROUP-ACTIONS-SPEC D2 -- groupActionState's ctx: the permissions, the
    // review gate and the ids whose inspection chip is running.
    groupCtx() {
      return {
        canSend: this.$can('campaigns:send'),
        canManage: this.$can('campaigns:manage_all', 'campaigns:manage'),
        reviewEnabled: !!this.serverConfig.review_enabled,
        inspecting: new Set(this.runningInspectIds()),
        // The time (the modal opens with a fresh one).
        now: Date.now(),
      };
    },

    // Review S1 -- the member ids of the expanded group rows (the row-class function's input).
    expandedMemberIds() {
      const results = (this.campaigns && this.campaigns.results) || [];
      if (!this.groupMode) {
        return new Set();
      }
      return new Set(flattenGroups(results, new Set(this.expandedGroups))
        .filter((r) => r.group && r.expanded).flatMap((r) => r.memberIds));
    },

    // D1 -- list id -> brand slug from the lists store (the brand chip's source).
    listBrands() {
      const out = {};
      storeLists(this.lists).forEach((l) => {
        if (l && l.brand) out[l.id] = l.brand;
      });
      return out;
    },

    // Fork (integrations EDITOR-DEFAULTS-SPEC D1) -- the one predicate, shared with Navigation.vue.
    canNew() {
      return canCreateCampaign(this.brandSelection);
    },

    // Fork (evergreen) -- New from the Automations scope pre-enables the evergreen
    // toggle on the create form (Campaign.vue reads the query param).
    newCampaignRoute() {
      const r = { name: 'campaign', params: { id: 'new' } };
      // POLISH3 D3 -- only from Automations (never from All).
      if (preEnablesEvergreen(this.queryParams.evergreen)) {
        r.query = { evergreen: '1' };
      }
      return r;
    },

    // DASHBOARDS-POLISH3-SPEC D3 -- the pill's value: the kind string over queryParams.evergreen
    // (false / true / null). The setter runs before onScopeChange (v-model's callback first).
    scopeKind: {
      get() {
        return kindOfEvergreen(this.queryParams.evergreen);
      },
      set(v) {
        this.queryParams.evergreen = evergreenOfKind(v);
      },
    },

    numSelectedCampaigns() {
      return this.bulk.all ? this.campaigns.total : this.bulk.checked.length;
    },

    // Fork (global brand, D7) -- the in-page list filter's options: the scope's lists.
    // SUBSCRIBERS-FILTERS-2-SPEC D5/D6 -- of the scope pill's kind (a list carrying a broadcast /
    // an automation; All: every list), grouped ordinary / System lists, the selected list always
    // among them (campaignsRouteQuery.mjs::campaignListOptions).
    filterLists() {
      return campaignListOptions(this.lists, this.scopeListIds, this.queryParams.evergreen, this.queryParams.listID);
    },

    // DASHBOARDS-POLISH2-SPEC D2 -- the Lists select's value: the route-scope placeholder while a
    // link's list set is active, else the single filter. Picking any real list (or All lists)
    // clears the route scope, then the list-change hygiene and refetch run.
    listSelect: {
      get() {
        return listSelectValue(this.queryParams);
      },
      set(v) {
        const next = selectList(this.queryParams, v);
        this.queryParams.listID = next.listID;
        this.queryParams.routeListIDs = next.routeListIDs;
        // POLISH3 D2 -- a real list pick (or All lists) clears the route status scope; the
        // disabled placeholder, were it ever emitted, changes nothing.
        if (v !== ROUTE_SCOPE_OPTION) {
          this.queryParams.routeStatus = routeStatusAfter(this.queryParams.routeStatus, 'list');
          this.queryParams.routeIDs = routeIdsAfter(this.queryParams.routeIDs, 'list');
        }
        this.onListChange();
      },
    },

    // Stage 2 F1 -- "select all N" (the by-query bulk delete) only on an unnarrowed query.
    selectAllOffered() {
      return canSelectAll({
        bulkAll: this.bulk.all,
        total: this.campaigns.total,
        perPage: this.campaigns.perPage,
        listID: this.queryParams.listID,
        routeListIDs: this.queryParams.routeListIDs,
        scopeListIds: this.scopeListIds,
        routeStatus: this.queryParams.routeStatus,
        routeIDs: this.queryParams.routeIDs,
        // NAMING-STANDARD-SPEC D2 (review S4-1) -- the by-query delete carries no language.
        lang: this.langSelection,
        // CAMPAIGN-TAG-FILTER-SPEC D5 -- nor a tag.
        tag: this.tagSelection,
      });
    },
  },

  watch: {
    // Fork (campaign mode, integrations CAMPAIGN-MODE-SPEC D1) -- the toggle re-fetches from page 1,
    // no reload; the selection and the expand state reset.
    campaignMode() {
      this.queryParams.page = 1;
      this.bulk.checked = [];
      this.bulk.all = false;
      this.expandedGroups = [];
      this.refreshCampaigns();
    },

    // Fork (naming standard, NAMING-STANDARD-SPEC D2) -- a toggle change refetches from page 1.
    langSelection() {
      this.queryParams.page = 1;
      this.bulk.checked = [];
      this.bulk.all = false;
      this.refreshCampaigns();
    },

    // Fork (integrations CAMPAIGN-TAG-FILTER-SPEC D5) -- a Tag selector change, the same.
    tagSelection() {
      this.queryParams.page = 1;
      this.bulk.checked = [];
      this.bulk.all = false;
      this.refreshCampaigns();
    },

    // Fork (global brand, D4) -- reset the in-page list filter to "All lists" when the chosen
    // list is outside the new scope, then fetch through refreshCampaigns (the poll's path).
    // DASHBOARDS-POLISH2-SPEC D2 (stage 2 F2) -- ANY selector change also clears the route list
    // scope (campaignsRouteQuery.mjs::afterBrandChange). The initial resolution of the stored
    // selection is not a user change and leaves it in place (brandChanged: brandKeyStep).
    brandKey(now) {
      if (!this.brandChanged(now)) {
        return;
      }
      const next = afterBrandChange(this.queryParams, this.scopeListIds);
      this.queryParams.listID = next.listID;
      this.queryParams.routeListIDs = next.routeListIDs;
      // POLISH3 D2 -- any selector change also clears the route status scope.
      this.queryParams.routeStatus = routeStatusAfter(this.queryParams.routeStatus, 'brand');
      this.queryParams.routeIDs = routeIdsAfter(this.queryParams.routeIDs, 'brand');
      this.queryParams.page = 1;
      this.bulk.checked = [];
      this.bulk.all = false;
      this.refreshCampaigns();
    },
  },

  created() {
    this.$root.$on('page.refresh', this.refreshCampaigns);
    // CAMPAIGN-INSPECT-ROW-SPEC D7 (non-reactive) -- list fetches in flight; the return refetch waits.
    this.listFetchInFlight = 0;
    this.listFetchStarted = false;
    document.addEventListener('visibilitychange', this.onReturn);
    window.addEventListener('focus', this.onReturn);
  },

  mounted() {
    // Fork (global brand, D3) -- the first scoped fetch waits for the lists (I13).
    // PAGE-STATE-SPEC D7 -- a restored list id is kept only when the Lists select offers it.
    this.afterListsLoaded(() => {
      if (this.restoredListCheck) {
        this.restoredListCheck = false;
        this.queryParams.listID = keptListId(
          this.queryParams.listID,
          offeredCampaignListIds(this.lists, this.scopeListIds, this.queryParams.evergreen),
        );
      }
      this.refreshCampaigns();
    });
    // SUBSCRIBERS-FILTERS-2-SPEC D6 -- refresh the store's minimal lists (their has_broadcasts /
    // has_automations), so a campaign created this session reaches the Lists dropdown. App.vue's
    // request; nothing is reset on mount.
    this.$api.getLists({ minimal: true, per_page: 'all', status: 'active' }).catch(() => {});
    // Fork (campaign send series, D9) -- the H. Bounces / Complaints tier thresholds.
    this.fetchCampaignThresholds();
  },

  destroyed() {
    this.$root.$off('page.refresh', this.refreshCampaigns);
    clearInterval(this.pollID);
    // CAMPAIGN-GROUP-ACTIONS-SPEC D3.4 -- the strip's poll stops on route leave; isGone (non-reactive)
    // stops any group action still awaiting from starting a timer or a refetch afterwards (Stage 4 R1).
    this.isGone = true;
    this.stopInspectPoll();
    document.removeEventListener('visibilitychange', this.onReturn);
    window.removeEventListener('focus', this.onReturn);
  },
});
</script>

<style scoped>
/* Integrations EXCLUSION-TAGS-SPEC D1/D3 -- the exclusion tags under a row's glyphs (a plain row) or
   its inspection row (a group row, one line per member). The table's small text; an off switch is
   greyed. Left-aligned with the glyph row (its first glyph sits 10px in). */
.exclusion-lines {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
}
.exclusion-line {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: flex-start;
  gap: 4px;
  margin: 0.4rem 0 0 10px;
  font-size: 0.75rem;
  line-height: 1.2;
  white-space: nowrap;
}
.exclusion-lang {
  min-width: 1.5rem;
  font-weight: 600;
}
/* Colours are Bulma helper classes in the template (no hex here, pageModel.test.mjs (e)). */
.exclusion-tag {
  display: inline-block;
  padding: 1px 6px;
  border-radius: 4px;
}
.exclusion-tag.is-off b {
  font-weight: normal;
}
</style>
