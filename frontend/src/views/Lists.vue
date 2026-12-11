<template>
  <section class="lists">
    <!-- Fork (page model 2, the user 2026-12-02) -- THE page header (components/PageHead.vue). -->
    <page-head>
      <template #title>
        {{ $t('globals.terms.lists') }}
        <span v-if="queryParams.status === 'archived'" class="has-text-grey-light">/ {{ queryParams.status }} </span>
        <span v-if="brandSelection.kind === 'none'" class="has-text-grey-light">/ {{ $t('lists.nobrand') }} </span>
        <span v-if="!isNaN(lists.total)">({{ lists.total }})</span>
      </template>
      <template #end>
      <div class="is-size-7">
      <router-link v-if="queryParams.status !== 'archived'" :to="{ name: 'lists', query: { status: 'archived' } }">
      {{ $t('globals.buttons.view') }} {{ $t('lists.archived').toLowerCase() }} &rarr;
      </router-link>
      <router-link v-else :to="{ name: 'lists' }">
      {{ $t('globals.buttons.view') }} {{ $t('menu.allLists').toLowerCase() }} &rarr;
      </router-link>
      </div>
      <!-- Fork (name guardrails, integrations NAME-GUARDRAILS-SPEC D7) -- New needs one brand in
           the navbar selector, exactly as Campaigns' New (the one predicate, canCreateCampaign). -->
      <!-- Fork (brand opt-out guard, integrations BRAND-OPTOUT-GUARD-SPEC D9) -- lists:manage_all, or a
           brand manager under one of their brands (accessPolicy.mjs::canCreateList). -->
      <template v-if="mayCreateList">
        <b-tooltip :label="$t('campaigns.needBrand')" :active="!canNew" position="is-left" type="is-dark">
          <b-button v-if="canNew" icon-left="plus" class="btn-new page-action" @click="showNewForm" data-cy="btn-new">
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
    <b-table :data="lists.results" :caption="$filterCaption({ allBrands: true })" :loading="loading.listsFull" @check-all="onTableCheck" @check="onTableCheck"
      :checked-rows.sync="bulk.checked" hoverable :default-sort="defaultSort" paginated backend-pagination
      pagination-position="both" @page-change="onPageChange" :current-page="queryParams.page" :per-page="lists.perPage"
      :total="lists.total" checkable backend-sorting @sort="onSort" ref="table">
      <template #top-left>
        <!-- Page model 2 (2026-12-02): the page toolbar -- the search, then the system-lists switch. -->
        <div class="page-toolbar">
          <div class="toolbar-search">
            <form @submit.prevent="onSearch">
              <b-field>
                <b-input v-model="queryParams.query" name="query" expanded icon="magnify" ref="query" data-cy="query"
                  :class="{ 'filter-active': !!queryParams.query }" />
                <p class="controls">
                  <b-button native-type="submit" type="is-primary" icon-left="magnify" data-cy="btn-query" />
                </p>
              </b-field>
            </form>
          </div>
          <!-- Fork (campaign lists, CAMPAIGN-LISTS-SPEC D7; page model 2) -- off hides EVERY system list
          (any join trigger, SKU journeys included, or a sunset queue; hide_system=true); search is
          filtered too. -->
          <div class="system-lists-toggle">
            <b-field>
              <b-switch :value="showSystem" @input="onShowSystemChange" data-cy="show-system-lists">
                {{ $t('lists.showSystem') }}
              </b-switch>
            </b-field>
          </div>
        </div>
        <div class="actions" v-if="bulk.checked.length > 0">
          <a class="a" href="#" @click.prevent="deleteLists" data-cy="btn-delete-lists">
            <b-icon icon="trash-can-outline" size="is-small" /> {{ $t('globals.buttons.delete') }}
          </a>
          <span class="a">
            {{ $tc('globals.messages.numSelected', numSelectedLists, { num: numSelectedLists }) }}
            <!-- Fork (global brand) -- the by-query list delete carries no brand scope, so
                 "select all" is not offered under a brand: a selection is the page's rows by id.
                 CAMPAIGN-LISTS-SPEC D7 (review I-1): nor does it carry hide_system, so it is not
                 offered while system lists are hidden either. -->
            <span v-if="!bulk.all && lists.total > lists.perPage && !scopeListIds && showSystem">
              &mdash;
              <a href="#" @click.prevent="onSelectAll" data-cy="select-all-lists">
                {{ $tc('globals.messages.selectAll', lists.total, { num: lists.total }) }}
              </a>
            </span>
          </span>
        </div>
      </template>

      <!-- Fork (list collapse, LIST-COLLAPSE-SPEC C1/C2). Rows are collapsed by default; the
      chevron expands THIS row in place (never b-table's `detailed` slot, whose full-width detail
      row would take the language lines out of their columns). The column is deliberately its own
      NON-SORTABLE column so the expand-all control can have a #header slot: a slot on a sortable
      column's header drops Buefy's sort arrow, and the <th> click would re-sort. ICONS: the
      fork ships a fontello SUBSET (assets/icons/fontello.css) -- a name that is not in it renders
      nothing at all, silently (chevron-down and alert-outline both did). Check the file. -->
      <b-table-column custom-key="expand" header-class="cy-expand" cell-class="expand-cell" width="40">
        <template #header>
          <button type="button" class="expand-btn" data-cy="btn-expand-all"
            :aria-label="$t('lists.grid.expandAll')" :aria-expanded="allExpanded ? 'true' : 'false'"
            @click.stop="toggleExpandAll" />
        </template>
        <template #default="props">
          <button type="button" class="expand-btn" data-cy="btn-expand"
            :aria-label="$t('lists.grid.expandRow', { name: props.row.name })"
            :aria-expanded="expanded[props.row.id] ? 'true' : 'false'" @click.stop="toggleExpand(props.row.id)" />
        </template>
      </b-table-column>

      <b-table-column v-slot="props" field="name" :label="$t('globals.fields.name')" header-class="cy-name" sortable
        paginated backend-pagination pagination-position="both" :td-attrs="$utils.tdID" @page-change="onPageChange">
        <div>
          <!-- Fork (brand analytics, BRAND-ANALYTICS-SPEC D9): the form only for users who may save
          it; everyone else reads the name as plain text (the server refuses the save anyway). -->
          <!-- Fork (naming standard, NAMING-STANDARD-SPEC D6/D10) -- under a single-brand selection
               the brand's own prefix (exactly `<SLUG> ` or `<display name> `) is hidden
               (naming.mjs::listDisplayName); the hover is the former name when there is one, else
               the full stored name. -->
          <a v-if="canEditList(props.row)" :href="`/lists/${props.row.id}`" @click.prevent="showEditForm(props.row)"
            :title="listNameTitle(props.row)">
            {{ shownListName(props.row) }}
          </a>
          <span v-else data-cy="list-name" :title="listNameTitle(props.row)">{{ shownListName(props.row) }}</span>
          <!-- Fork (LIST-COLLAPSE-SPEC C6). `Other` is an alarm, so it survives the collapse: the
          marker shows on the collapsed row, beside the name, and expands it. -->
          <b-tooltip v-if="hasOther(props.row) && !expanded[props.row.id]" :label="$t('lists.grid.otherHelp')" type="is-dark" multilined
            :triggers="['hover', 'focus']">
            <button type="button" class="grid-other-marker" data-cy="grid-other-marker"
              :aria-label="$t('lists.grid.otherHelp')" @click.stop="expandRow(props.row.id)">
              <b-icon icon="warning-empty" size="is-small" />
            </button>
          </b-tooltip>
          <!-- Fork: the id and brand under the name (`#12 · Ruze Pouches`; `#12` alone for a
          brandless list). List names are not unique, so the brand is what tells two same-named
          lists apart. The brand rides on the row (`brand`, list_brand_tag); its display name comes
          from the roster's brands rows, the slug when the row is missing. Under a one-brand
          selection the brand part is redundant and omitted. Block-level, so it sits below the
          name and the marker, never between them. -->
          <!-- Fork (campaign lists, CAMPAIGN-LISTS-SPEC D8) -- a triggered list's last word is its
          Active switch: green Active, red Inactive (listTrigger.mjs activeWordOf). -->
          <p class="is-size-7 has-text-grey list-subline" data-cy="list-subline">
            {{ listSubline(props.row).text }}
            <template v-if="listSubline(props.row).active !== null">
              ·
              <span :class="activeWord(listSubline(props.row).active).cls" data-cy="list-active-word">
                {{ activeWord(listSubline(props.row).active).word }}
              </span>
            </template>
          </p>
          <!-- C3/C4: tags live behind the expand; one per line (C5) so the column can shrink. -->
          <b-taglist v-if="expanded[props.row.id]" class="stacked-tags">
            <b-tag class="is-small" v-for="t in props.row.tags" :key="t" :title="t">
              {{ t }}
            </b-tag>
          </b-taglist>
        </div>
      </b-table-column>

      <b-table-column v-slot="props" field="type" :label="$t('globals.fields.type')" header-class="cy-type" sortable>
        <!-- C3: the type tag alone when collapsed; C4 adds the opt-in tag and the opt-in campaign
        link on expand. C5: one per line. -->
        <div class="tags stacked-tags">
          <b-tag :class="props.row.type" :data-cy="`type-${props.row.type}`">
            {{ $t(`lists.types.${props.row.type}`) }}
          </b-tag>

          <template v-if="expanded[props.row.id]">
            <b-tag :class="props.row.optin" :data-cy="`optin-${props.row.optin}`">
              <b-icon :icon="props.row.optin === 'double' ? 'account-check-outline' : 'account-off-outline'"
                size="is-small" />
              {{ ' ' }}
              {{ $t(`lists.optins.${props.row.optin}`) }}
            </b-tag>

            <!-- D9: the opt-in campaign needs campaigns:manage(_all) -- the server refuses it otherwise. -->
            <a v-if="props.row.optin === 'double' && $can('campaigns:manage', 'campaigns:manage_all')"
              class="is-size-7 send-optin" href="#"
              @click="$utils.confirm(null, () => createOptinCampaign(props.row))" data-cy="btn-send-optin-campaign">
              <b-tooltip :label="$t('lists.sendOptinCampaign')" type="is-dark">
                <b-icon icon="rocket-launch-outline" size="is-small" />
                {{ $t('lists.sendOptinCampaign') }}
              </b-tooltip>
            </a>
          </template>
        </div>
      </b-table-column>

      <!-- Fork (brand health, integrations BRAND-HEALTH-SPEC D3/D11/D12). The owning brand's
      latest status, per row (lists are not grouped and the table sorts), from the list's own
      API row -- health + health_tag ride on GET /api/lists, so there is no second request and
      no client-side join. Not sortable: it is not a server sort key. Click -> the brand's page.
      The default-sender hint renders as the default row's logo_url mark when set (camelCased to logoUrl by the API layer, like as_of → asOf) (BRANDS-UX-SPEC D8;
      default-row-only: a tagged list's logo_url is deliberately unused). -->
      <b-table-column v-slot="props" field="health" :label="$t('lists.health.column')" header-class="cy-health">
        <!-- Fork (brand analytics, D9): without brands:get the chip is not a link, and the
        default-sender variant (an untagged list showing the default brand) is not rendered at all --
        it is another brand's data. -->
        <span v-if="props.row.health && props.row.health.default && !props.row.healthTag && !canViewBrand"
          data-cy="health-hidden" />
        <health-chip v-else-if="props.row.health" :status="props.row.health.status" :note="props.row.health.note || ''"
          :detail="props.row.health.asOf ? $t('brands.asOf', { date: props.row.health.asOf }) : ''"
          :to="canViewBrand ? { name: 'brand', params: { brand: props.row.health.brand } } : null"
          :hint="props.row.health.default && !props.row.healthTag ? $t('lists.health.defaultSender') : ''"
          :hint-img="props.row.health.default && !props.row.healthTag ? (props.row.health.logoUrl || '') : ''" />
        <health-chip v-else :missing-tag="props.row.healthTag || ''" />
      </b-table-column>

      <!-- Fork (list grid, integrations LIST-GRID-SPEC D8/D9). Six columns that partition the
      list -- Subscribers (total) and the five segments -- by one "all" line and, where the list
      has more than one send language (or a no-language residue, or an unrecognised value), one
      line per SEND language. Every number links to exactly the subscribers it counts
      (?segment=&lang=, filters the server writes). The numbers are the API's subscriber_grid as
      is. Nothing is added up or folded here -- en already includes the no-language rows. -->
      <b-table-column v-for="col in visibleGridCols" :key="col.key" v-slot="props" :field="col.field"
        :label="$t(col.label)" :th-attrs="() => gridThAttrs(col)" :header-class="`cy-${col.key}`"
        cell-class="grid-cell" numeric sortable>
        <!-- Pending cannot occur on a single opt-in list. -->
        <div v-if="!(col.key === 'pending' && props.row.optin === 'single')" class="grid-lines">
          <p v-for="line in visibleLines(props.row)" :key="line.key" :class="['grid-line', `lang-${line.key}`]"
            :data-cy="`grid-${col.key}-${line.key}`">
            <!-- The line's label sits in the first (Subscribers) column. -->
            <span v-if="col.key === 'total' && line.key !== 'all'" class="grid-label-slot">
              <b-tooltip v-if="line.key === 'other'" :label="$t('lists.grid.otherHelp')" type="is-dark" multilined
                :triggers="['hover', 'focus']">
                <component :is="canViewSubs ? 'router-link' : 'span'" :to="gridLink(props.row, '', line.key)"
                  class="grid-label">
                  {{ $t('lists.grid.other') }}
                </component>
              </b-tooltip>
              <!-- EN+ : the send language, en plus no-language (langs.js, the "+" convention). -->
              <component v-else :is="canViewSubs ? 'router-link' : 'span'" :to="gridLink(props.row, '', line.key)"
                class="grid-label" :title="langTitle(line.key)">
                {{ langCode(line.key) }}
              </component>
            </span>

            <span v-if="!line.row[col.key]" class="grid-zero">0</span>
            <b-tooltip v-else-if="line.key === 'en' && line.none && line.none[col.key] > 0" type="is-dark"
              :triggers="['hover', 'focus']" :label="$t('lists.grid.enSplit', {
                en: $utils.formatNumber(line.row[col.key] - line.none[col.key]),
                none: $utils.formatNumber(line.none[col.key]),
              })">
              <component :is="canViewSubs ? 'router-link' : 'span'"
                :to="gridLink(props.row, col.key === 'total' ? '' : col.key, line.key)" :class="col.key">
                {{ $utils.formatNumber(line.row[col.key]) }}
              </component>
            </b-tooltip>
            <component v-else :is="canViewSubs ? 'router-link' : 'span'"
              :to="gridLink(props.row, col.key === 'total' ? '' : col.key, line.key)" :class="col.key">
              {{ $utils.formatNumber(line.row[col.key]) }}
            </component>
          </p>
        </div>
      </b-table-column>

      <b-table-column v-slot="props" field="created_at" :label="$t('globals.fields.createdAt')"
        header-class="cy-created_at" sortable>
        {{ $utils.niceDate(props.row.createdAt) }}
      </b-table-column>
      <b-table-column v-slot="props" field="updated_at" :label="$t('globals.fields.updatedAt')"
        header-class="cy-updated_at" sortable>
        {{ $utils.niceDate(props.row.updatedAt) }}
      </b-table-column>

      <b-table-column v-slot="props" cell-class="actions" align="right">
        <div>
          <router-link v-if="$can('campaigns:manage')" :to="`/campaigns/new?list_id=${props.row.id}`"
            data-cy="btn-campaign">
            <b-tooltip :label="$t('lists.sendCampaign')" type="is-dark">
              <b-icon icon="rocket-launch-outline" size="is-small" />
            </b-tooltip>
          </router-link>

          <a v-if="canEditList(props.row)" href="#"
            @click.prevent="showEditForm(props.row)" data-cy="btn-edit" :aria-label="$t('globals.buttons.edit')">
            <b-tooltip :label="$t('globals.buttons.edit')" type="is-dark">
              <b-icon icon="pencil-outline" size="is-small" />
            </b-tooltip>
          </a>

          <router-link v-if="$can('subscribers:import') || (mayImport && canManageList(props.row.id))"
            :to="{ name: 'import', query: { list_id: props.row.id } }"
            data-cy="btn-import">
            <b-tooltip :label="$t('import.title')" type="is-dark">
              <b-icon icon="file-upload-outline" size="is-small" />
            </b-tooltip>
          </router-link>

          <a v-if="canDeleteList(props.row)" href="#"
            @click.prevent="deleteList(props.row)" data-cy="btn-delete" :aria-label="$t('globals.buttons.delete')">
            <b-tooltip :label="$t('globals.buttons.delete')" type="is-dark">
              <b-icon icon="trash-can-outline" size="is-small" />
            </b-tooltip>
          </a>
        </div>
      </b-table-column>

      <template #empty v-if="!loading.listsFull">
        <empty-placeholder />
      </template>
    </b-table>

    <!-- Add / edit form modal -->
    <b-modal scroll="keep" :aria-modal="true" :active.sync="isFormVisible" :width="600" @close="onFormClose">
      <list-form :data="curItem" :is-editing="isEditing" @finished="formFinished" />
    </b-modal>

    <p v-if="settings['app.cache_slow_queries']" class="has-text-grey">
      *{{ $t('globals.messages.slowQueriesCached') }}
      <a href="https://listmonk.app/docs/maintenance/performance/" target="_blank" rel="noopener noreferer"
        class="has-text-grey">
        <b-icon icon="link-variant" /> {{ $t('globals.buttons.learnMore') }}
      </a>
    </p>
  </section>
</template>

<script>
import Vue from 'vue';
import { mapGetters, mapState } from 'vuex';
import EmptyPlaceholder from '../components/EmptyPlaceholder.vue';
import ListForm from './ListForm.vue';
import HealthChip from '../components/HealthChip.vue';
import { isSendPlus, sendLangCode } from '../langs';
import {
  canManageList, canViewBrand, canCreateList, canImport, isBrandScopedListCreator, manageBrands,
} from '../accessPolicy.mjs'; // eslint-disable-line import/extensions
import { isLockedList } from '../listBrand.mjs'; // eslint-disable-line import/extensions
import { brandLabelOf, canCreateCampaign, listsScopeParams } from '../brandScope.mjs'; // eslint-disable-line import/extensions
import { formerNameOf, listDisplayName } from '../naming.mjs'; // eslint-disable-line import/extensions
import { withSunsetItem } from '../listSunset.mjs'; // eslint-disable-line import/extensions
import { journeyLockedOf, withTriggerItem, activeWordOf } from '../listTrigger.mjs'; // eslint-disable-line import/extensions
import {
  LISTS_PAGE, restoreListsPage, saveListsPage, showSystemLists, systemListsParams, SHOW_SYSTEM_PREF,
} from '../listsPage.mjs'; // eslint-disable-line import/extensions
import {
  loadPageState, pageContextOf, savePageState, sessionStore,
} from '../pageState.mjs'; // eslint-disable-line import/extensions
// Fork (list grid; dashboard counts, integrations DASHBOARD-COUNTS-SPEC D7) -- the one lines rule,
// shared with the Dashboard.
import { gridLines, langGridLines } from '../gridLines.mjs'; // eslint-disable-line import/extensions
import brandScopeMixin from '../brandScopeMixin';

// Fork. Columns whose FIRST click sorts ascending (see onSort). Text columns go here; every other
// sortable column -- counts and dates -- sorts biggest/newest first.
const ASC_FIRST_FIELDS = ['name', 'type'];

export default Vue.extend({
  components: {
    ListForm,
    EmptyPlaceholder,
    HealthChip,
  },

  // Fork (global brand, integrations GLOBAL-BRAND-SPEC D4/D6).
  mixins: [brandScopeMixin],

  data() {
    // Integrations PAGE-STATE-SPEC D5 -- the session's search/sort/page unless the route carries
    // ?status= (a link wins); null otherwise. Page 1 under another brand/language (review R1).
    const restored = restoreListsPage(
      loadPageState(sessionStore(window), LISTS_PAGE, pageContextOf(this.$store.getters)),
      this.$route.query,
    );
    return {
      // Current list item being edited.
      curItem: null,
      isEditing: false,
      isFormVisible: false,
      lists: [],

      // Fork (list grid). field = a column in core.go listQuerySortFields (the grid's all row).
      // title (LIST-COLLAPSE-SPEC C9) = the full word behind an abbreviated header, rendered as
      // the <th>'s title through :th-attrs -- NEVER a #header slot, which would drop the sort
      // arrow. globals.terms.subscribers and lists.grid.unsubscribed are shared keys and are not
      // edited: the short forms are their own keys (V6).
      gridCols: [
        {
          key: 'total',
          field: 'subscriber_count',
          label: 'lists.grid.totalShort',
          title: 'globals.terms.subscribers',
        },
        { key: 'active', field: 'active_count', label: 'lists.grid.active' },
        { key: 'held', field: 'held_count', label: 'lists.grid.held' },
        {
          key: 'unsubscribed',
          field: 'unsubscribed_count',
          label: 'lists.grid.unsubscribedShort',
          title: 'lists.grid.unsubscribed',
        },
        { key: 'pending', field: 'pending_count', label: 'lists.grid.pending' },
        { key: 'blocked', field: 'blocked_count', label: 'lists.grid.blocked' },
      ],

      // Fork (list collapse, C1). Expanded row ids, { [listId]: true }. A plain object because
      // Vue 2.7 does not make a Set reactive. Not persisted: reset on every mount, and it
      // survives paging, sorting and getLists() refreshes within the visit (ids that are no
      // longer on the page are simply inert).
      expanded: {},

      // Fork (list collapse, C10). Does ANY list (under the page's status, ignoring search and
      // pagination) have Pending? Starts hidden; a rejected probe shows the column -- a hidden
      // non-zero Pending is worse than a column of zeros.
      hasPending: false,

      // Fork (campaign lists, CAMPAIGN-LISTS-SPEC D7) -- "View system lists", default off,
      // persisted per viewer (pref lists.showSystem).
      showSystem: showSystemLists(this.$utils.getPref(SHOW_SYSTEM_PREF)),

      queryParams: {
        page: restored ? restored.page : 1,
        query: restored ? restored.query : '',
        // Fork -- must name a column in core.go listQuerySortFields; anything else is
        // silently replaced by created_at DESC server-side, and must match default-sort.
        orderBy: restored ? restored.orderBy : 'created_at',
        order: restored ? restored.order : 'desc',
        status: this.$route.query.status || 'active',
      },
      // PAGE-STATE-SPEC D3 -- Buefy reads default-sort once: a restored sort shows its arrow.
      defaultSort: restored ? [restored.orderBy, restored.order] : ['created_at', 'desc'],

      // Table bulk row selection states.
      bulk: {
        checked: [],
        all: false,
      },
    };
  },

  methods: {
    onPageChange(p) {
      this.queryParams.page = p;
      this.getLists();
    },

    // Review R1(a) -- a search starts on page 1 (a later page of the old result may be past the end).
    onSearch() {
      this.queryParams.page = 1;
      this.getLists();
    },

    // Fork. Counts and dates sort biggest/newest first on the FIRST click of a column; Name and
    // Type stay A-Z. Buefy's default-sort-direction is table-wide and read inside sort() before
    // it emits, so the per-column rule lives here: on a click that CHANGES the column Buefy has
    // just set isAsc = true and emits 'asc' -- flip its isAsc (the arrow reads it; Buefy does not
    // touch it again after the emit) and ask the server for desc. A second click on the same
    // column is Buefy's own toggle and passes through untouched. isAsc is Buefy-internal state
    // (verified against 0.9.29): if an upgrade ever removes it, skip the whole override and fall
    // back to stock asc-first, so the arrow and the data can never disagree.
    onSort(field, direction) {
      let order = direction;
      const { table } = this.$refs;
      const descFirst = !ASC_FIRST_FIELDS.includes(field);
      if (descFirst && field !== this.queryParams.orderBy && direction === 'asc'
        && table && typeof table.isAsc === 'boolean') {
        table.isAsc = false;
        order = 'desc';
      }
      this.queryParams.orderBy = field;
      this.queryParams.order = order;
      this.getLists();
    },

    // Fork (brand analytics, D9) -- Super Admin, lists:manage_all or per-list list:manage; unlike
    // $canList, lists:get_all alone is not enough.
    canManageList(id) {
      return canManageList(this.profile, id);
    },

    // Fork (BRAND-PICKER-SPEC D4) -- the locked render catalog list offers no edit or delete
    // control (the server refuses both with 409 regardless).
    canEditList(row) {
      return this.canManageList(row.id) && !isLockedList(row);
    },

    // Fork (journey lists, integrations JOURNEY-LISTS-SPEC D12) -- a standard journey list
    // (journey_locked, the server's definition) offers no delete without lists:journeys; its edit
    // form still opens (read-only, with the Active switch). The server refuses with 403 regardless.
    canDeleteList(row) {
      return this.canEditList(row) && !(journeyLockedOf(row) && !this.$can('lists:journeys'));
    },

    // Fork (campaign lists, D8) -- the Active switch's word and class.
    activeWord(active) {
      return activeWordOf(active);
    },

    // Fork (campaign lists, CAMPAIGN-LISTS-SPEC D7) -- the "View system lists" toggle: persisted per
    // viewer, and a change re-reads the listing (and the Pending probe) from page 1.
    onShowSystemChange(val) {
      this.showSystem = val === true;
      this.$utils.setPref(SHOW_SYSTEM_PREF, this.showSystem);
      this.queryParams.page = 1;
      this.bulk = { checked: [], all: false };
      this.refresh();
    },

    // Fork: `#<id> · <brand display name>`, the brand omitted for a brandless list and under a
    // one-brand selection (every row is that brand). Returns {text, active} (withTriggerItem):
    // active is the trigger's Active switch, null for a list without a trigger.
    listSubline(row) {
      const id = `#${row.id}`;
      // Fork (sunset v2, SUNSET-V2-SPEC D8): a re-engagement queue's countdown is one more
      // dot-separated item; a list without a stored sunset renders none (listSunset.mjs).
      // LIST-JOIN-TRIGGER-SPEC D7: a list with a join trigger gains one more item, its kind and
      // sync state (listTrigger.mjs) -- for a NO-PURCHASE-STEPS-SPEC D7 step, `joins on day <N>
      // no-purchase`.
      if (!row.brand || this.brandSelection.kind === 'brand') {
        return withTriggerItem(withSunsetItem(id, row.sunset), row);
      }
      return withTriggerItem(withSunsetItem(`${id} · ${brandLabelOf(row.brand, this.brandRows)}`, row.sunset), row);
    },

    // Fork (naming standard, NAMING-STANDARD-SPEC D6/D10).
    shownListName(row) {
      return listDisplayName(row, this.brandSelection, this.brandRows);
    },

    listNameTitle(row) {
      const f = formerNameOf(row);
      if (f) return this.$t('naming.formerName', { name: f });
      return this.shownListName(row) !== row.name ? row.name : null;
    },

    // Show the edit list form.
    showEditForm(list) {
      this.curItem = list;
      this.isFormVisible = true;
      this.isEditing = true;
    },

    // Show the new list form.
    showNewForm() {
      this.curItem = {};
      this.isFormVisible = true;
      this.isEditing = false;
    },

    formFinished() {
      this.refresh();
    },

    // A refresh that may have changed the data re-asks the Pending question too (C10).
    refresh() {
      this.getLists();
      this.probePending();
    },

    // Fork (list collapse, C1/C2).
    toggleExpand(id) {
      this.$set(this.expanded, id, !this.expanded[id]);
    },

    expandRow(id) {
      this.$set(this.expanded, id, true);
    },

    // If any row on the page is collapsed, expand all; otherwise collapse all.
    toggleExpandAll() {
      const expand = !this.allExpanded;
      this.pageRows.forEach((l) => this.$set(this.expanded, l.id, expand));
    },

    // C6. The unrecognised-language alarm, which must be visible without expanding.
    hasOther(list) {
      // With app.lang_enable off gridLines shows no Other line, so there is nothing to expand to;
      // nor under a language selection (GLOBAL-LANG D7: the L line alone).
      if (!this.serverConfig.lang_enabled || this.langEffective !== 'all') {
        return false;
      }
      const grid = list.subscriberGrid || {};
      return !!(grid.other && grid.other.total > 0);
    },

    // C3/C4. Collapsed = the "all" line alone; expanded = today's gridLines rule, unchanged.
    // GLOBAL-LANG D7 -- under a language selection every row shows L's line alone (gridLines.mjs::
    // langGridLines), expanded or not; its cells link to that language (EN: lang=en, the send
    // language), as the grid's EN line does.
    visibleLines(list) {
      if (this.langEffective !== 'all') {
        return langGridLines(list.subscriberGrid, this.serverConfig.lang_enabled, this.langEffective);
      }
      const lines = this.gridLines(list);
      return this.expanded[list.id] ? lines : lines.slice(0, 1);
    },

    // The grid's language labels are send languages (langs.js, the "+" convention).
    langCode(key) {
      return sendLangCode(key);
    },

    langTitle(key) {
      return isSendPlus(key) ? this.$t('langs.sendPlusHelp') : null;
    },

    // C9. The full word behind an abbreviated header.
    gridThAttrs(col) {
      return col.title ? { title: this.$t(col.title) } : {};
    },

    onFormClose() {
      if (this.$route.params.id) {
        this.$router.push({ name: 'lists' });
      }
    },

    // Fork (list grid). The lines of one list's grid -- the rule lives in gridLines.mjs
    // (DASHBOARD-COUNTS-SPEC D7), unchanged.
    gridLines(list) {
      return gridLines(list.subscriberGrid, this.serverConfig.lang_enabled);
    },

    // The subscribers page filtered to exactly what a cell counts. segment '' = the whole
    // line, lang 'all' = the whole column.
    gridLink(list, segment, lang) {
      const query = {};
      if (segment) {
        query.segment = segment;
      }
      if (lang && lang !== 'all') {
        query.lang = lang;
      }
      return { path: `/subscribers/lists/${list.id}`, query };
    },

    getLists() {
      // Integrations PAGE-STATE-SPEC D6 -- what this fetch applies is what the session keeps.
      savePageState(sessionStore(window), LISTS_PAGE, saveListsPage(this.queryParams), pageContextOf(this.$store.getters));
      this.$api.queryLists({
        page: this.queryParams.page,
        query: this.queryParams.query.replace(/[^\p{L}\p{N}\s]/gu, ' '),
        order_by: this.queryParams.orderBy,
        order: this.queryParams.order,
        status: this.queryParams.status,
        // Fork (global brand, D6) -- tag=brand:<slug> / nobrand=true; nothing under All brands.
        // Fork (brand groups, integrations BRAND-GROUPS-SPEC D5) -- brand=<slug> per member for a group.
        ...listsScopeParams(this.brandSelection),
        // Fork (campaign lists, D7) -- hide_system=true while "View system lists" is off.
        ...systemListsParams(this.showSystem),
      }).then((resp) => {
        this.lists = resp;
      });

      // Also fetch the minimal lists for the global store that appears
      // in dropdown menus on other pages like import and campaigns. Never scoped: the store is
      // the brand roster's source (GLOBAL-BRAND-SPEC D1).
      this.$api.getLists({ minimal: true, per_page: 'all', status: 'active' });
    },

    // Fork (list collapse, C10). Is the Pending column worth a column at all? One extra
    // query-lists execution ordered by pending_count -- read as subscriberGrid.all.pending,
    // because pending_count itself is `json:"-"` (a sort key only) and would be undefined.
    // Issued with the page's first load and after a write, never on paging, sorting or search,
    // so the column set is stable across pages. An empty result set means hidden; a rejected
    // request shows the column (fail open, V8).
    probePending() {
      this.$api.probeListsPending({
        status: this.queryParams.status,
        ...listsScopeParams(this.brandSelection),
        ...systemListsParams(this.showSystem),
      }).then((resp) => {
        const results = (resp && resp.results) || [];
        this.hasPending = ((results[0] && results[0].subscriberGrid
          && results[0].subscriberGrid.all && results[0].subscriberGrid.all.pending) || 0) > 0;
      }).catch(() => {
        this.hasPending = true;
      });
    },

    deleteList(list) {
      this.$utils.confirm(
        this.$t('lists.confirmDelete'),
        () => {
          this.$api.deleteList(list.id).then(() => {
            this.getLists();
            this.probePending();

            this.$utils.toast(this.$t('globals.messages.deleted', { name: list.name }));
          });
        },
      );
    },

    // Mark all lists in the query as selected.
    onSelectAll() {
      this.bulk.all = true;
    },

    onTableCheck() {
      // Disable bulk.all selection if there are no rows checked in the table.
      if (this.bulk.checked.length !== this.lists.total) {
        this.bulk.all = false;
      }
    },

    deleteLists() {
      const name = this.$tc('globals.terms.list', this.numSelectedCampaigns);

      const fn = () => {
        const params = {};
        if (!this.bulk.all && this.bulk.checked.length > 0) {
          // If 'all' is not selected, delete lists by IDs.
          params.id = this.bulk.checked.map((l) => l.id);
        } else {
          // 'All' is selected, delete by query.
          params.query = this.queryParams.query.replace(/[^\p{L}\p{N}\s]/gu, ' ');
          params.all = this.bulk.all;
        }

        this.$api.deleteLists(params)
          .then(() => {
            this.getLists();
            this.probePending();
            this.$utils.toast(this.$tc(
              'globals.messages.deletedCount',
              this.numSelectedLists,
              { num: this.numSelectedLists, name },
            ));
          });
      };

      this.$utils.confirm(this.$tc(
        'globals.messages.confirmDelete',
        this.numSelectedLists,
        { num: this.numSelectedLists, name: name.toLowerCase() },
      ), fn);
    },

    createOptinCampaign(list) {
      const data = {
        name: this.$t('lists.optinTo', { name: list.name }),
        subject: this.$t('lists.confirmSub', { name: list.name }),
        lists: [list.id],
        from_email: this.settings['app.from_email'],
        content_type: 'richtext',
        messenger: 'email',
        type: 'optin',
      };

      this.$api.createCampaign(data).then((d) => {
        this.$router.push({ name: 'campaign', hash: '#content', params: { id: d.id } });
      });
      return false;
    },
  },

  computed: {
    ...mapState(['loading', 'settings', 'serverConfig', 'profile']),
    // GLOBAL-LANG D7 -- the effective language selection (All with app.lang_enable off).
    ...mapGetters(['langEffective']),

    // Fork (name guardrails, NAME-GUARDRAILS-SPEC D7) -- the one predicate, shared with
    // Campaigns.vue and Navigation.vue: New needs one brand selected.
    canNew() {
      if (!canCreateCampaign(this.brandSelection)) {
        return false;
      }
      // Fork (brand opt-out guard, D9) -- a brand manager creates lists for their own brands only.
      return !isBrandScopedListCreator(this.profile) || manageBrands(this.profile).includes(this.brandSelection.slug);
    },

    // Fork (brand opt-out guard, D9/D10) -- accessPolicy.mjs.
    mayCreateList() {
      return canCreateList(this.profile);
    },

    mayImport() {
      return canImport(this.profile);
    },

    // Fork (brand analytics, BRAND-ANALYTICS-SPEC D9) -- accessPolicy.mjs.
    canViewBrand() {
      return canViewBrand(this.profile);
    },

    // Without a subscribers permission the grid is plain numbers.
    canViewSubs() {
      return this.$can('subscribers:get_all', 'subscribers:get');
    },

    numSelectedLists() {
      return this.bulk.all ? this.lists.total : this.bulk.checked.length;
    },

    // Fork (list collapse, C2). The rows of the current page.
    pageRows() {
      return this.lists.results || [];
    },

    allExpanded() {
      return this.pageRows.length > 0 && this.pageRows.every((l) => this.expanded[l.id]);
    },

    // Fork (list collapse, C10). Pending renders only when some list has Pending -- or while it
    // is the active sort key: Buefy reads default-sort once, so destroying the sorted column
    // would strand the sort with no way to reset it.
    visibleGridCols() {
      return this.gridCols.filter((c) => c.key !== 'pending'
        || this.hasPending || this.queryParams.orderBy === 'pending_count');
    },
  },

  watch: {
    // Fork (global brand, D4) -- a selection change re-reads the listing from page 1; the bulk
    // selection made under the old brand is dropped.
    brandKey(now) {
      if (!this.brandChanged(now) || this.$route.params.id) {
        return;
      }
      this.queryParams.page = 1;
      this.bulk = { checked: [], all: false };
      this.refresh();
    },
  },

  created() {
    this.$root.$on('page.refresh', this.refresh);
  },

  destroyed() {
    this.$root.$off('page.refresh', this.refresh);
  },

  mounted() {
    if (this.$route.params.id) {
      this.$api.getList(parseInt(this.$route.params.id, 10)).then((data) => {
        this.showEditForm(data);
      });
    } else {
      // Fork (global brand, D3) -- the first scoped fetch waits for the lists (I13).
      this.afterListsLoaded(() => {
        this.getLists();
        this.probePending();
      });
    }
  },
});
</script>
