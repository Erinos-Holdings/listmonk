<template>
  <section class="campaign">
    <header class="columns page-header">
      <div class="column is-6">
        <p v-if="isEditing && data.status" class="tags">
          <b-tag v-if="isEditing" :class="data.status">
            {{ $t(`campaigns.status.${data.status}`) }}
          </b-tag>
          <!-- Fork (send retry, SEND-RETRY-SPEC D6) -- sent < to_send on a finished broadcast. -->
          <b-tooltip v-if="isShortfall" :label="$t('campaigns.shortfallHelp')" type="is-dark" multilined>
            <b-tag type="is-warning" class="shortfall" data-cy="tag-shortfall">
              {{ $t('campaigns.shortfall', { sent: $utils.formatNumber(data.sent), toSend: $utils.formatNumber(data.toSend) }) }}
            </b-tag>
          </b-tooltip>
          <!-- Fork (smart sending, SMART-SENDING-SPEC D5) -- the recorded skips and a bypass. -->
          <b-tooltip v-if="data.skipped > 0" :label="$t('campaigns.skippedHelp')" type="is-dark" multilined>
            <b-tag class="smart-skipped" data-cy="tag-skipped">
              {{ $t('campaigns.skipped') }} {{ $utils.formatNumber(data.skipped) }}
            </b-tag>
          </b-tooltip>
          <b-tag v-if="isSmartOff" class="smart-off" data-cy="tag-smart-off">
            {{ $t('campaigns.smartSendingOff') }}
          </b-tag>
          <b-tag v-if="data.type === 'optin'" :class="data.type">
            {{ $t('lists.optin') }}
          </b-tag>
          <span v-if="isEditing" class="has-text-grey-light is-size-7" :data-campaign-id="data.id">
            {{ $t('globals.fields.id') }}: <copy-text :text="`${data.id}`" />
            {{ $t('globals.fields.uuid') }}: <copy-text :text="data.uuid" />
          </span>
        </p>
        <!-- Fork (campaign action log, CAMPAIGN-ACTION-LOG-SPEC D8) -- who last changed the status, and
             every recorded action under History (campaignActions.mjs). Nothing without rows. -->
        <div v-if="isEditing && actionView" class="campaign-actions is-size-7" data-cy="campaign-actions">
          <p class="has-text-grey" data-cy="campaign-actions-latest">{{ actionView.latest }}</p>
          <b-collapse :open="false" class="campaign-history" data-cy="campaign-history">
            <template #trigger="props">
              <a :aria-expanded="props.open ? 'true' : 'false'">
                <b-icon :icon="props.open ? 'minus' : 'plus'" size="is-small" />
                {{ $t('campaigns.actionLog.history') }} ({{ actionView.items.length }})
              </a>
            </template>
            <ul>
              <li v-for="item in actionView.items" :key="item.key">
                {{ item.action }} · {{ item.fromTo }} · {{ item.who }}
                <span v-if="item.reason">({{ item.reason }})</span>
                · {{ item.when }}
              </li>
            </ul>
          </b-collapse>
        </div>
        <h4 v-if="isEditing" class="title is-4">
          {{ data.name }}
        </h4>
        <h4 v-else class="title is-4">
          {{ $t('campaigns.newCampaign') }}
        </h4>
      </div>

      <div class="column is-6" :class="{ 'audience-room': audienceBox }">
        <div v-if="canManage || canSend" class="buttons" ref="headerButtons">
          <!-- Fork (evergreen) -- a running evergreen is edited by pausing it first. -->
          <b-field grouped v-if="isEditing && data.evergreen && data.status === 'running' && canSend">
            <b-field expanded class="send-slot">
              <b-button expanded @click="$utils.confirm(null, pauseCampaign)" :loading="loading.campaigns"
                type="is-primary" icon-left="pause-circle-outline" data-cy="btn-pause-evergreen">
                {{ $t('campaigns.pauseCampaign') }}
              </b-button>
            </b-field>
          </b-field>
          <b-field grouped v-if="isEditing && canEdit">
            <!-- Fork (campaign review, CAMPAIGN-INSPECT-SPEC D11) -- the inspection state of the
                 SAVED campaign; the server gate is the control, this tag is a courtesy. -->
            <b-field v-if="reviewEnabled && canManage" class="review-tag-field">
              <b-tag :type="reviewTagType" class="review-tag" data-cy="review-tag">
                {{ reviewTagLabel }}
              </b-tag>
            </b-field>
            <b-field v-if="canManage" expanded>
              <b-button expanded @click="() => onSubmit('update')" :loading="loading.campaigns" type="is-primary"
                :disabled="isBrandBlocked" icon-left="content-save-outline" data-cy="btn-save"
                aria-keyshortcuts="ctrl+s">
                <span class="has-kbd">{{ $t('globals.buttons.saveChanges') }} <span class="kbd">Ctrl+S</span></span>
              </b-button>
            </b-field>
            <!-- Fork (campaign review, D12) -- Inspect saves first, exactly as Start does. -->
            <b-field v-if="reviewEnabled && canManage" expanded>
              <b-button expanded @click="inspectCampaign" :loading="loading.campaigns || inspecting" type="is-primary"
                :disabled="isBrandBlocked" icon-left="creation" data-cy="btn-inspect"
                :title="$t('campaigns.review.inspectHelp')">
                {{ $t('campaigns.review.inspect') }}
              </b-button>
            </b-field>
            <!-- Page model 2 (the user 2026-12-02): every send button (Start, Schedule, Unschedule,
                 Pause) is one fixed width -- the send column's, style.scss $send-col-width -- text
                 centred, so the audience box under it and its switch rows are always that wide. -->
            <b-field expanded v-if="canSend && canStart" class="send-slot" :style="startFieldStyle">
              <b-button expanded @click="startCampaign" :loading="loading.campaigns" type="is-primary"
                :disabled="isBrandBlocked || reviewBlocksStart" icon-left="rocket-launch-outline" data-cy="btn-start">
                {{ $t('campaigns.start') }}
              </b-button>
            </b-field>
            <b-field expanded v-if="canSend && canSchedule" class="send-slot" :style="startFieldStyle">
              <b-button expanded @click="startCampaign" :loading="loading.campaigns" type="is-primary"
                :disabled="isBrandBlocked || reviewBlocksStart" icon-left="clock-start" data-cy="btn-schedule">
                {{ $t('campaigns.schedule') }}
              </b-button>
            </b-field>
            <!-- Fork (campaign review, D13 phase 1) -- without campaigns:send, Start/Schedule (and a
                 paused automation's Resume, which is the same button) render DISABLED with the
                 notice, never hidden. Derived from $can, never a phase flag. -->
            <b-field expanded v-if="reviewEnabled && !canSend && (canStart || canSchedule)" class="send-slot"
              :style="startFieldStyle">
              <b-tooltip :label="$t('campaigns.review.finalReviewNotice')" type="is-dark" position="is-bottom"
                multilined class="final-review-notice">
                <b-button expanded disabled type="is-primary" data-cy="btn-start-disabled"
                  :icon-left="canSchedule ? 'clock-start' : 'rocket-launch-outline'">
                  {{ canSchedule ? $t('campaigns.schedule') : $t('campaigns.start') }}
                </b-button>
              </b-tooltip>
            </b-field>
            <b-field expanded v-if="canSend && canUnSchedule" class="send-slot">
              <b-button expanded @click="$utils.confirm(null, unscheduleCampaign)" :loading="loading.campaigns"
                type="is-primary" icon-left="clock-start" data-cy="btn-unschedule">
                {{ $t('campaigns.unSchedule') }}
              </b-button>
            </b-field>
          </b-field>
        </div>
        <!-- Fork (user 2026-11-30) -- an invisible Unschedule button, measured (syncAudienceBox): its
             width is the floor for Start/Schedule and for the audience box, so the box and its switch
             rows are as wide on a draft or finished campaign as on a scheduled one. Outside
             headerButtons so it is never "the right-most button". -->
        <b-button v-if="audienceBox" ref="widthGhost" type="is-primary" icon-left="clock-start"
          class="audience-width-ghost" tabindex="-1" aria-hidden="true">
          {{ $t('campaigns.unSchedule') }}
        </b-button>
      </div>
    </header>

    <!-- Fork (global brand, integrations GLOBAL-BRAND-SPEC D11, S4) -- a campaign outside the
         selected brand opens with the notice; nothing else changes. -->
    <brand-context-notice v-if="isEditing" :record-brand="recordBrand"
      :kind="$tc('globals.terms.campaign', 1).toLowerCase()" />

    <b-loading :active="loading.campaigns" />

    <!-- Fork -- stops at the right edge of the Campaign tab's form column (Name, Subject, ...)
         so it never runs under the audience box. -->
    <b-message v-if="isEditing && data.evergreen && data.status === 'running'" type="is-info"
      class="mb-4 evergreen-notice">
      {{ $t('campaigns.evergreenPauseToEdit') }}
    </b-message>

    <!-- Fork (campaign-page audience box; rule in audience-box.mjs). Sits outside the tabs so
         it stays on every tab: right edge on the header's right-most button, the same width as
         that button (measured), bottom on the tab strip's bottom (measured; hence the anchor
         just before the tabs and the upward translate). Draft / scheduled: the LIVE count the
         campaign would send to now, in the send language -- the same number as the Campaigns
         list's To send, the EN+ split on hover as on the Lists grid. In progress: sent so far.
         Done: sent. -->
    <div v-if="audienceBox" class="audience-anchor">
      <div class="audience-box" :class="`is-${audienceBox.tone}`" :style="audienceBoxStyle" data-cy="audience-box">
        <!-- Always two rows: a campaign stored before the create-time language default (no
             lang, past editing) shows a dash. -->
        <p class="audience-head" :title="audienceHeadTitle" data-cy="audience-lang">
          {{ displayLang ? audienceHeadLabel : '—' }}
        </p>
        <!-- append-to-body: the box clips its overflow for the rounded corners, which would
             clip the tooltip too. -->
        <b-tooltip :label="audienceCountHelp" type="is-dark" multilined :triggers="['hover', 'focus']"
          position="is-left" append-to-body>
          <p class="audience-count" tabindex="0" data-cy="audience-count">
            <!-- Audience select (Stage 4 R1): no figure while the preview is wanted and absent.
                 User 2026-12-01: while it loads, the blue spinner (as on the Unengaged 60d row), not '…'. -->
            <span v-if="sendDisplay === 'loading'" class="audience-switch-spinner" data-cy="audience-count-loading"
              aria-hidden="true" />
            <template v-else>{{ sendPendingMark || $utils.formatNumber(audienceBox.count) }}</template>
            <!-- Smart Sending (SMART-SENDING-SPEC D3; user 2026-11-07): the would-be skipped
                 count as a red badge in the box's corner; the wording stays in the hover. -->
            <span v-if="!sendPendingMark && audienceBox.skipped > 0" class="audience-skipped" data-cy="audience-skipped">
              {{ $utils.formatNumber(audienceBox.skipped) }}
            </span>
          </p>
        </b-tooltip>
      </div>
      <!-- Fork (smart sending, integrations SMART-SENDING-SPEC D4; user 2026-11-07) -- the switch sits
           right under the box, where its effect shows: toggling it previews live (audience-box.mjs
           toSendOf's `on`): off removes the red badge and the count rises to the whole audience. A
           non-evergreen regular campaign only, editable while canEdit (a scheduled launch can still be
           switched; a paused one applies from the re-claim). The description is the hover on the
           label. Folded into attribs.smart_sending (foldAttribs). -->
      <!-- ONE positioned stack holds every switch row, in order (Smart Sending first, Unengaged 60d
           directly under it, then Purchased when it applies). The rows themselves are in the stack's
           flow: two rows each positioned at the measured top painted over one another (erinos.476 hid
           Smart Sending under the 60-day row). Pinned by audience-box.test.mjs.
           User 2026-11-29: each row is three columns -- label, switch, and the row's share of the red
           badge right-aligned under it (audience-box.mjs skipRowsOf; '—' while off or unsaved; no
           count once the campaign has started). -->
      <div v-if="showSmartSending" class="audience-switches" :style="audienceBoxStyle" data-cy="audience-switches">
        <div class="audience-switch" data-cy="btn-smart-sending">
          <!-- User 2026-11-29: on this page only the row reads "Journey ±24h" (renamed from "Journey conflict"
               2026-11-30); its hover names
               Smart Sending, the feature's name everywhere else. -->
          <b-tooltip :label="$t('campaigns.smartSendingRowHelp')" type="is-dark" multilined position="is-left"
            append-to-body>
            <span class="audience-switch-label" tabindex="0">{{ $t('campaigns.smartSendingRow') }}</span>
          </b-tooltip>
          <b-switch v-model="form.smartSending" size="is-small" type="is-success" :disabled="!canEdit" />
          <span class="audience-switch-count" data-cy="skip-count-smart">{{ skipRowText('smart') }}</span>
        </div>
        <!-- Fork (Unengaged 60d, integrations SIXTY-DAY-OPENS-SPEC D4) -- directly under Smart
             Sending, the same visibility. Off by default. Editable while draft or paused only: on a
             scheduled campaign it is disabled (the review gate refuses a save that changes a scheduled
             campaign's hash, and this key is hashed) and the hover says to unschedule. Turning it on
             over a stored off previews live (silent-audience; audience-box.mjs toSendOf's `silent`).
             Folded into attribs.silent_skip (foldAttribs). -->
        <div v-if="showSilentSkip" class="audience-switch" data-cy="btn-silent-skip">
          <b-tooltip :label="silentSkipEditable ? $t('campaigns.silentSkipHelp') : $t('campaigns.silentSkipScheduled')"
            type="is-dark" multilined position="is-left" append-to-body>
            <span class="audience-switch-label" tabindex="0">{{ $t('campaigns.silentSkip') }}</span>
          </b-tooltip>
          <!-- Promo series (PROMO-SERIES-SPEC D6): a user click marks the switch touched for this page
               session, so a later Step change never overrides it. -->
          <b-switch v-model="form.silentSkip" size="is-small" type="is-success" :disabled="!silentSkipEditable"
            @input="silentTouched = true" />
          <!-- User 2026-11-26: the live preview takes seconds, so a blue spinner says the count is still
               coming (silentPreviewLoading) -- since 2026-11-29 in the count column, where it will show. -->
          <span class="audience-switch-count" data-cy="skip-count-silent">
            <span v-if="silentPreviewLoading && silentPreviewKey" class="audience-switch-spinner" data-cy="silent-skip-loading"
              aria-hidden="true" />
            <template v-else>{{ skipRowText('silent') }}</template>
          </span>
        </div>
        <!-- User 2026-11-29 (PROMO-SERIES-SPEC D5) -- the purchased share, no switch (it follows the
             Promo series fields); only where it applies (a step 2 or 3 with a Code and Purchase tags). -->
        <div v-if="showPurchasedRow" class="audience-switch" data-cy="row-purchased">
          <b-tooltip :label="$t('campaigns.purchasedSkipHelp')" type="is-dark" multilined position="is-left"
            append-to-body>
            <span class="audience-switch-label" tabindex="0">{{ $t('campaigns.purchasedSkip') }}</span>
          </b-tooltip>
          <span class="audience-switch-none" />
          <span class="audience-switch-count" data-cy="skip-count-purchased">{{ skipRowText('purchased') }}</span>
        </div>
      </div>
    </div>

    <b-tabs type="is-boxed" :animated="false" v-model="activeTab" @input="onTab">
      <b-tab-item :label="$tc('globals.terms.campaign')" label-position="on-border" value="campaign"
        icon="rocket-launch-outline">
        <section class="wrap">
          <div class="columns">
            <div class="column is-7">
              <form @submit.prevent="() => onSubmit(isNew ? 'create' : 'update')">
                <!-- Fork (naming standard, NAMING-STANDARD-SPEC D3/D8) -- the name input shows n/30
                     with the standard's hint (exempt CATALOG names are not limited; the server is the
                     rule), and a NON-blocking warning when another open campaign of the same brand
                     and language already has this name (naming.mjs::duplicateOf).
                     Fork (name guardrails, NAME-GUARDRAILS-SPEC §4) -- live naming warnings
                     (naming.mjs::nameWarnings, warnings only), the grey sample, and on a NEW campaign
                     the `MM-DD-YY ` prefill that one Backspace clears while untouched. -->
                <b-field :label="$t('globals.fields.name')" label-position="on-border"
                  :message="nameMessage" :type="nameMessageType">
                  <b-input :maxlength="nameLimit.maxlength || 200" :ref="'focus'" v-model="form.name" name="name" :disabled="!canEdit"
                    :placeholder="nameSample" required autofocus @blur="onNameBlur"
                    @keydown.native="onNameKeydown" data-cy="campaign-name" />
                </b-field>
                <!-- Integrations CAMPAIGN-GROUP-RENAME-SPEC D13 -- shown, never editable: the link tag fixed at
                     the first send (campaignGroups.mjs::frozenUTM), only when frozen. -->
                <p v-if="frozenUTMValue" class="is-size-7 has-text-grey mb-3" data-cy="campaign-utm-frozen">
                  {{ $t('campaigns.utmFrozen', { value: frozenUTMValue }) }}
                </p>

                <!-- Fork (multi-language campaigns) -- attribs.lang. Hidden behind app.lang_enable
                  until subscribers carry a language; a campaign that already has one always
                  shows it. Locked once started (server-enforced too).
                  Fork (LIST-GRID-SPEC D11) -- a REGULAR campaign has no "All": a whole-list send is
                  English to the fr/es/de/it readers, the server keeps the stored language on
                  update and refuses to start or schedule without one. "All" survives read-only
                  on a language-less campaign that can no longer be edited (history), and as a
                  real choice on an OPT-IN campaign -- the double opt-in confirmation, which must
                  reach every language, so its field shows only when someone hand-set a language
                  and lets them clear it.
                  JOURNEY-UX-SPEC A1.10: between Name and Subject -- it decides the content below. -->
                <b-field :label="$t('campaigns.lang')" label-position="on-border" :message="$t('campaigns.langHelp')"
                  v-if="showLang">
                  <!-- integrations ALT-ON-INSERT-SPEC D5: the change goes through setLang (the alt stamp). -->
                  <b-select :value="form.lang" @input="setLang" name="lang" :disabled="!canEdit || isStarted" expanded data-cy="lang"
                    :title="sendLangTitle(form.lang)"
                    :required="!isOptin">
                    <option v-if="showLangAll" value="">{{ $t('campaigns.langAll') }}</option>
                    <!-- A campaign's language is a SEND audience: English+ (langs.js). -->
                    <option v-for="l in langOptions" :key="l.code" :value="l.code" :title="sendLangTitle(l.code)">
                      {{ sendLangLabel(l.code) }}
                    </option>
                  </b-select>
                </b-field>

                <b-field :label="$t('campaigns.subject')" label-position="on-border">
                  <!-- Fork (emoji picker, integrations EMOJI-PICKER-SPEC D2): the right icon opens the
                    page's one picker (shared with the preheader); none for a non-editor. -->
                  <!-- Fork (attribute picker, integrations ATTRIBUTE-PICKER-SPEC D2/D6): a second
                    in-field glyph left of the emoji one (the same icon as the builder's button,
                    drawn inline -- the fontello subset does not pack it); none for a non-editor,
                    like the emoji icon. One wrapper keeps the b-field to one child (no addons). -->
                  <div class="attribute-field">
                    <b-input :maxlength="5000" v-model="form.subject" name="subject" ref="subject" :disabled="!canEdit"
                      :placeholder="$t('campaigns.subject')" required
                      :icon-right="canEdit ? 'emoticon-outline' : null" icon-right-clickable
                      @icon-right-click="openEmoji('subject')" />
                    <b-dropdown v-if="canEdit" position="is-bottom-left" class="attribute-trigger"
                      @active-change="(on) => on && openAttribute('subject')">
                      <template #trigger>
                        <span class="icon is-clickable" :title="$t('campaigns.insertAttribute')" @mousedown.prevent>
                          <svg viewBox="0 0 24 24" aria-hidden="true">
                            <path fill="currentColor" :d="dataObjectPath" /></svg>
                        </span>
                      </template>
                      <b-dropdown-item v-for="it in attributeItems" :key="it.id"
                        @click="onAttributePick(it.expr)">
                        {{ attributeLabel(it) }}
                      </b-dropdown-item>
                    </b-dropdown>
                  </div>
                </b-field>

                <b-field :label="$t('campaigns.preheader')" label-position="on-border"
                  :message="$t('campaigns.preheaderHelp')">
                  <div class="attribute-field">
                    <b-input :maxlength="500" v-model="form.preheader" name="preheader" ref="preheader" :disabled="!canEdit"
                      :placeholder="$t('campaigns.preheader')"
                      :icon-right="canEdit ? 'emoticon-outline' : null" icon-right-clickable
                      @icon-right-click="openEmoji('preheader')" />
                    <b-dropdown v-if="canEdit" position="is-bottom-left" class="attribute-trigger"
                      @active-change="(on) => on && openAttribute('preheader')">
                      <template #trigger>
                        <span class="icon is-clickable" :title="$t('campaigns.insertAttribute')" @mousedown.prevent>
                          <svg viewBox="0 0 24 24" aria-hidden="true">
                            <path fill="currentColor" :d="dataObjectPath" /></svg>
                        </span>
                      </template>
                      <b-dropdown-item v-for="it in attributeItems" :key="it.id"
                        @click="onAttributePick(it.expr)">
                        {{ attributeLabel(it) }}
                      </b-dropdown-item>
                    </b-dropdown>
                  </div>
                </b-field>
                <emoji-picker-popover :open="emoji.open" :anchor="emoji.anchor" @pick="onEmojiPick"
                  @close="emoji.open = false" />

                <!-- Fork (global brand, integrations GLOBAL-BRAND-SPEC D10) -- the options are the
                     global brand's lists united with the campaign's saved lists (all lists under
                     All brands). The template picker is never filtered (S3). -->
                <!-- JOURNEY-UX-SPEC A1.12: a user's list change re-derives the journey toggles when
                     the selection's class changes (onListsInput); the sender section and the
                     journey block below render campaignListUx.mjs's answers. -->
                <!-- CAMPAIGN-LISTS-SPEC D3/D4: the dropdown offers listChoices (listOptions minus the
                     server's system_hidden lists) and is single-select (a pick replaces). Every
                     other consumer -- journeySelection, hasReengageList, resolvedLists, the brand
                     derivation -- keeps reading listOptions, so a saved or prefilled hidden list
                     stays selected and classified. -->
                <!-- Fork (audience select, integrations AUDIENCE-SELECT-SPEC D5) -- one row, two equal
                     columns: List (a plain single-select of listChoices plus a saved hidden list, no tag
                     chip; a pick goes through onListsInput, as before) and Audience (Whole list, then the
                     server registry's audiences; broadcasts only; editable while draft or paused --
                     the skip switches' lock). The helper line under the Audience is the list's
                     audience members in it ("N of M on this list") from the Send display's figures
                     (the audience preview while the form differs from the save); "Save to see the
                     count" on a new campaign. Folded into attribs.audience (foldAttribs). -->
                <div class="columns audience-select-row" data-cy="audience-select-row">
                  <div class="column is-half">
                    <b-field :label="$t('campaigns.listSelect')" label-position="on-border">
                      <b-select :value="selectedListId" @input="onListPick" :disabled="!canEdit" expanded
                        :placeholder="$t('campaigns.sendToLists')" data-cy="list-select">
                        <option v-for="l in listSelectChoices" :key="l.id" :value="l.id">{{ l.label || l.name }}</option>
                      </b-select>
                    </b-field>
                  </div>
                  <div class="column is-half">
                    <b-field v-if="showAudience" :label="$t('campaigns.audienceSelect')" label-position="on-border"
                      :message="audienceHelperText">
                      <b-tooltip :label="audienceEditable ? $t('campaigns.audienceHelp') : $t('campaigns.audienceScheduled')"
                        type="is-dark" multilined position="is-top" class="audience-select-tip">
                        <b-select v-model="form.audience" :disabled="!audienceEditable" expanded data-cy="audience-select">
                          <option v-for="o in audienceChoices" :key="o.key" :value="o.key">{{ $t(o.labelKey) }}</option>
                        </b-select>
                      </b-tooltip>
                    </b-field>
                  </div>
                </div>

                <!-- READ-ONLY BY DESIGN: the From address is a property of the brand, derived from
                     the selected lists' `from:` tag. The escape hatch is editing the list, not the
                     campaign. `readonly` rather than `disabled` on purpose -- a disabled input is
                     skipped by browser validation, and `required` is the backstop for a derivation
                     that ever yields empty. -->
                <!-- Fork (persona From, integrations PERSONA-FROM-SPEC D5). When the lists map to a
                     brand and its brands row is loaded, the From is a PICKLIST: the brand From
                     first, then the brand's approved persona display names -- a display-name
                     variant on the brand's own address, never free text. The server refuses any
                     other From (cmd/campaigns.go validateCampaignFields); this is the convenience.
                     Unmapped, errored, or the brands fetch failed: the read-only input below.
                     JOURNEY-UX-SPEC A1.9: the sender section follows the list selector and renders
                     only once a list is selected (senderUx, campaignListUx.mjs senderSection); the
                     derivation itself is unchanged. -->
                <b-field v-if="senderUx.picker" :label="$t('campaigns.senderName')" label-position="on-border"
                  :message="brandFromMessage">
                  <b-select v-model="form.fromEmail" name="from_email" :disabled="!canEdit" expanded required>
                    <option v-for="o in senderSelectOptions" :key="o.value" :value="o.value">
                      {{ o.label }}
                    </option>
                  </b-select>
                </b-field>
                <!-- The brand's persona set, for lists:manage_all holders only: one chip per
                     persona whose close is the delete control, and an inline add. The chip's close
                     is disabled while an editable or running campaign carries the persona (the
                     server's 409 is the control); the span keeps the tooltip firing over it.
                     JOURNEY-UX-SPEC D7: behind a collapsible, collapsed by default. A1.8: tight to
                     the sender field above, the gap below it (persona-edit, scoped style). -->
                <b-collapse v-if="senderUx.picker && canManagePersonas" :open="false" class="persona-edit"
                  data-cy="persona-edit">
                  <template #trigger="props">
                    <a class="is-size-7" :aria-expanded="props.open ? 'true' : 'false'">
                      <b-icon :icon="props.open ? 'minus' : 'plus'" size="is-small" />
                      {{ $t('campaigns.personaEdit') }}
                    </a>
                  </template>
                  <div class="persona-admin mt-2" data-cy="persona-admin">
                    <b-taglist v-if="senderRow.personas.length > 0" class="mb-1">
                      <template v-for="p in senderRow.personas">
                        <b-tooltip v-if="personaBlockers(p).length > 0" :key="p" :label="personaInUseLabel(p)"
                          type="is-dark" multilined>
                          <span><b-tag closable disabled>{{ p }}</b-tag></span>
                        </b-tooltip>
                        <b-tag v-else :key="p" closable :disabled="personaBusy" @close="removePersona(p)">
                          {{ p }}
                        </b-tag>
                      </template>
                    </b-taglist>
                    <b-field grouped>
                      <b-input v-model="newPersona" size="is-small" name="new_persona" expanded
                        :placeholder="$t('campaigns.personaAddPlaceholder', { brand: senderRow.display_name })"
                        :disabled="personaBusy" @keydown.native.enter.prevent="addPersona" />
                      <p class="control">
                        <b-button size="is-small" :loading="personaBusy" :disabled="newPersona.trim() === ''"
                          @click="addPersona">
                          {{ $t('campaigns.personaAdd') }}
                        </b-button>
                      </p>
                    </b-field>
                  </div>
                </b-collapse>

                <b-field v-if="senderUx.fallback" :label="$t('campaigns.fromAddress')" label-position="on-border"
                  :type="brandDerivation.error ? 'is-danger' : ''" :message="brandFromMessage">
                  <!-- custom-class, NOT class: in Vue 2 a `class` on a component lands on its ROOT
                       element, which for b-input is the wrapping div.control -- so the styling
                       would never reach the <input>. Buefy's customClass prop is applied directly
                       to the input alongside its own classes. -->
                  <b-input :maxlength="200" v-model="form.fromEmail" name="from_email" :disabled="!canEdit" readonly
                    custom-class="is-derived" :placeholder="$t('campaigns.fromAddressPlaceholder')" required />
                </b-field>

                <!-- JOURNEY-UX-SPEC D3: notices only, never blocking (the server allows both). -->
                <template v-if="canEdit">
                  <b-message v-if="journeyNotices.noPurchase" type="is-info" size="is-small" :closable="false"
                    data-cy="journey-no-purchase-notice">
                    {{ $t('campaigns.noPurchaseListNotice') }}
                  </b-message>
                  <b-message v-if="journeyNotices.broadcastToTrigger" type="is-warning" size="is-small"
                    :closable="false" data-cy="journey-broadcast-warning">
                    {{ $t('campaigns.broadcastToTriggerWarning', { lists: journeyNotices.triggerLists.join(', ') }) }}
                  </b-message>
                  <!-- A1.14: a re-engagement queue list (tagged reengage:) -- both modes are the ask. -->
                  <b-message v-if="reengageNote" type="is-info" size="is-small" :closable="false"
                    data-cy="journey-reengage-note">
                    {{ $t('campaigns.reengageQueueNote') }}
                  </b-message>
                  <p v-if="journeyUx.oneListHint" class="help mb-3" data-cy="journey-one-list-hint">
                    {{ $t('campaigns.evergreenOneList') }}
                  </p>
                </template>

                <!-- Fork (evergreen) -- an evergreen campaign never finishes; it keeps sending to
                     subscribers who join its (single) list after it is started. JOURNEY-UX-SPEC D2/D6:
                     the journey block follows the lists; visibility is journeyUx (campaignListUx.mjs),
                     which keeps the evergreen_enabled || form.evergreen gate (F7). A1.13: a single
                     trigger list locks Journey automation (and a stored schedule) as rendered. -->
                <div class="columns" v-if="journeyUx.showEvergreen">
                  <div class="column is-6">
                    <b-field :label="$t('campaigns.evergreen')" data-cy="btn-evergreen" class="evergreen-field"
                      :message="evergreenMessage">
                      <b-switch v-model="form.evergreen"
                        :disabled="!canEdit || form.sendLater || journeyUx.lockEvergreen" />
                    </b-field>
                  </div>
                  <div class="column">
                    <!-- integrations SKU-JOURNEYS-SPEC D9: labelled by the target list's entry trigger
                    (campaignListUx.mjs::delayField); on a sweep-filled list a read-only line naming the
                    list's own timing, in every campaign status. -->
                    <b-field v-if="delayUx.show" :label="$t(delayUx.labelKey)" class="evergreen-delay"
                      data-cy="evergreen-delay" :message="$t(delayUx.helpKey)">
                      <p v-if="delayUx.readOnly" class="evergreen-timing" data-cy="evergreen-timing">
                        {{ $t(delayUx.timingKey, { n: delayUx.days }) }}
                      </p>
                      <b-numberinput v-else v-model="form.sendDelayDays" :min="0" :max="365" :disabled="!canEdit"
                        controls-position="compact" />
                    </b-field>
                  </div>
                </div>

                <div class="columns" v-if="journeyUx.showSendLater">
                  <div class="column is-4">
                    <b-field :label="$t('campaigns.sendLater')" data-cy="btn-send-later">
                      <b-switch v-model="form.sendLater"
                        :disabled="!canEdit || form.evergreen || journeyUx.lockSendLater" />
                    </b-field>
                  </div>
                  <div class="column">
                    <br />
                    <b-field v-if="form.sendLater" data-cy="send_at" :message="sendAtMessage">
                      <b-datetimepicker v-model="form.sendAtDate" :disabled="!canEdit || journeyUx.lockSendLater"
                        required editable mobile-native
                        position="is-top-right" :placeholder="$t('campaigns.dateAndTime')" icon="calendar-clock"
                        :timepicker="{ hourFormat: '24' }" :datetime-formatter="formatDateTime"
                        horizontal-time-picker />
                    </b-field>
                  </div>
                </div>

                <!-- Fork (promo series, integrations PROMO-SERIES-SPEC D1/D5) -- the Promo series group, in
                     the form's flow (never positioned at the audience box's measured top). Shown where
                     Smart Sending's switch is (a non-evergreen regular campaign), new or saved; editable
                     while draft or paused, disabled on a scheduled campaign with the unschedule hover.
                     Step and Purchase tags are disabled while Code is empty. Every decision is
                     promoSeries.mjs; folded into attribs by foldPromo (foldAttribs). -->
                <div v-if="showPromo" class="promo-series mb-4" data-cy="promo-series"
                  :title="promoEditable ? null : $t('campaigns.promoScheduled')">
                  <!-- 2026-11-22 (user): the group label at the Automation / Send later label size. -->
                  <p class="label mb-2">{{ $t('campaigns.promoSeries') }}</p>
                  <div class="columns mb-0">
                    <div class="column is-5">
                      <b-field :label="$t('campaigns.promoCode')" label-position="on-border"
                        :message="promoCodeMessage" :type="promoCodeProblem ? 'is-danger' : ''">
                        <b-input v-model="form.promoCode" name="promo_code" :disabled="!promoEditable"
                          :maxlength="60" :has-counter="false" data-cy="promo-code" />
                      </b-field>
                    </div>
                    <div class="column is-7">
                      <b-field :label="$t('campaigns.promoStep')" label-position="on-border"
                        :message="$t('campaigns.promoStepHelp')">
                        <b-select :value="form.promoStep" @input="onPromoStep" name="promo_step" expanded
                          :disabled="!promoEditable || !promoHasCode" data-cy="promo-step">
                          <option value="">—</option>
                          <option v-for="s in [1, 2, 3]" :key="s" :value="s">{{ $t(`campaigns.promoStep${s}`) }}</option>
                        </b-select>
                      </b-field>
                    </div>
                  </div>
                  <b-field :label="$t('campaigns.promoTags')" label-position="on-border"
                    :message="promoTagsMessage" :type="promoTagsParsed.problem ? 'is-danger' : ''">
                    <b-input v-model="form.promoTagsText" name="promo_tags" :disabled="!promoEditable || !promoHasCode"
                      :placeholder="$t('campaigns.promoTagsPlaceholder')" data-cy="promo-tags" />
                  </b-field>
                  <p v-if="promoOrdersText" class="help" data-cy="promo-orders">{{ promoOrdersText }}</p>
                  <p v-if="promoNoteFlags.noTags" class="help" data-cy="promo-no-tags">{{ $t('campaigns.promoNoTags') }}</p>
                  <b-message v-if="promoNoteFlags.stale" type="is-warning" class="is-size-7 mt-2" :closable="false"
                    data-cy="promo-stale">
                    {{ $t('campaigns.promoFeedStale') }}
                  </b-message>
                </div>
                <hr />

                <div class="columns">
                  <div class="column is-6">
                    <b-field :label="$tc('globals.terms.messenger')" label-position="on-border">
                      <b-select :placeholder="$tc('globals.terms.messenger')" v-model="form.messenger" name="messenger"
                        :disabled="!canEdit" required expanded>
                        <template v-if="emailMessengers.length > 1">
                          <optgroup label="email">
                            <option v-for="m in emailMessengers" :value="m" :key="m">
                              {{ m }}
                            </option>
                          </optgroup>
                        </template>
                        <template v-else>
                          <option value="email">email</option>
                        </template>
                        <option v-for="m in otherMessengers" :value="m" :key="m">{{ m }}</option>
                      </b-select>
                    </b-field>
                  </div>
                  <div class="column is-6">
                    <b-field :label="$t('campaigns.format')" label-position="on-border" class="mr-4 mb-0">
                      <b-select v-model="form.content.contentType" :disabled="!canEdit || isEditing" value="richtext"
                        expanded>
                        <option v-for="(name, f) in contentTypes" :key="f" name="format" :value="f"
                          :data-cy="`check-${f}`">
                          {{ name }}
                        </option>
                      </b-select>
                    </b-field>
                  </div>
                </div>

                <b-field :label="$t('globals.terms.tags')" label-position="on-border">
                  <b-taginput v-model="form.tags" name="tags" :disabled="!canEdit" ellipsis icon="tag-outline"
                    :placeholder="$t('globals.terms.tags')" />
                </b-field>

                <div>
                  <p class="has-text-right">
                    <a href="#" @click.prevent="onShowHeaders" data-cy="btn-headers">
                      <b-icon icon="plus" />{{ $t('settings.smtp.setCustomHeaders') }}
                    </a>
                  </p>
                  <b-field v-if="form.headersStr !== '[]' || isHeadersVisible" label-position="on-border"
                    :message="$t('campaigns.customHeadersHelp')">
                    <b-input v-model="form.headersStr" name="headers" type="textarea"
                      placeholder="[{&quot;X-Custom&quot;: &quot;value&quot;}, {&quot;X-Custom2&quot;: &quot;value&quot;}]"
                      :disabled="!canEdit" />
                  </b-field>
                </div>
                <hr />

                <b-field v-if="isNew">
                  <b-button native-type="submit" type="is-primary" :loading="loading.campaigns"
                    :disabled="isBrandBlocked" data-cy="btn-continue">
                    {{ $t('campaigns.continue') }}
                  </b-button>
                </b-field>
              </form>
            </div>
            <div v-if="canManage" class="column is-4 is-offset-1">
              <br />
              <div class="box">
                <h3 class="title is-size-6">
                  {{ $t('campaigns.sendTest') }}
                </h3>
                <b-field :message="$t('campaigns.sendTestHelp')">
                  <b-taginput ref="testEmails" v-model="form.testEmails" :before-adding="$utils.validateEmail"
                    :disabled="isNew" ellipsis icon="email-outline" :placeholder="$t('campaigns.testEmails')" />
                </b-field>
                <b-field>
                  <!-- SEND MUST MEAN SEND. Without the mousedown guard the first click is lost:
                       clicking blurs the taginput, Buefy's customOnBlur commits the pending text
                       as a chip SYNCHRONOUSLY, the field grows taller, this button moves down
                       between mousedown and mouseup, and the browser never dispatches a click. The
                       send silently does not happen, with no request and so no server-side trace.
                       Preventing the default on mousedown stops the blur, so nothing reflows and
                       the click lands. Keyboard users are unaffected -- Enter/Space fires click
                       with no mousedown. -->
                  <b-button @mousedown.native.prevent @click="() => onSubmit('test')"
                    :loading="loading.campaigns" :disabled="isNew" type="is-primary" icon-left="email-outline">
                    {{ $t('campaigns.send') }}
                  </b-button>
                </b-field>
              </div>
            </div>
          </div>
        </section>
      </b-tab-item><!-- campaign -->

      <b-tab-item :label="$t('campaigns.content')" icon="text" :disabled="isNew" value="content">
        <editor v-if="data.id" ref="editor" :key="editorKey" v-model="form.content" :id="data.id" :title="data.name"
          :disabled="!canEdit" :templates="templates" :content-types="contentTypes" :brand-palettes="brandPalettes"
          :media-context="mediaContext" :attribs="previewAttribs" @template-imported="onTemplateImported"
          @visual-change="onVisualChange"
          :official-context="officialContext" :official-footers="officialFooters"
          :preview-layout="previewLayout" />

        <div class="columns">
          <div class="column is-6">
            <p v-if="!isAttachFieldVisible" class="is-size-6 has-text-grey">
              <a href="#" @click.prevent="onShowAttachField()" data-cy="btn-attach">
                <b-icon icon="file-upload-outline" size="is-small" />
                {{ $t('campaigns.addAttachments') }}
              </a>
            </p>

            <b-field v-if="isAttachFieldVisible" :label="$t('campaigns.attachments')" label-position="on-border"
              expanded data-cy="media">
              <b-taginput v-model="form.media" name="media" ellipsis icon="tag-outline" ref="media" field="filename"
                @focus="onOpenAttach" :disabled="!canEdit" />
            </b-field>
          </div>
          <div class="column has-text-right">
            <a href="https://listmonk.app/docs/templating/#template-expressions" target="_blank"
              rel="noopener noreferer">
              <b-icon icon="code" /> {{ $t('campaigns.templatingRef') }}</a>
            <span v-if="canEdit && form.content.contentType !== 'plain'" class="is-size-6 has-text-grey ml-6">
              <a v-if="form.altbody === null" href="#" @click.prevent="onAddAltBody">
                <b-icon icon="text" size="is-small" /> {{ $t('campaigns.addAltText') }}
              </a>
              <a v-else href="#" @click.prevent="$utils.confirm(null, onRemoveAltBody)">
                <b-icon icon="trash-can-outline" size="is-small" />
                {{ $t('campaigns.removeAltText') }}
              </a>
            </span>
          </div>
        </div>

        <div v-if="canEdit && form.content.contentType !== 'plain'" class="alt-body">
          <b-input v-if="form.altbody !== null" v-model="form.altbody" type="textarea" :disabled="!canEdit" />
        </div>
      </b-tab-item><!-- content -->

      <b-tab-item :label="$t('globals.terms.attribs')" icon="code" value="attribs" :disabled="isNew">
        <section class="wrap">
          <b-field :label="$t('globals.terms.attribs')" :message="$t('campaigns.attribsHelp')"
            label-position="on-border">
            <b-input v-model="form.attribsStr" type="textarea" :disabled="!canEdit" rows="15" />
          </b-field>
        </section>
      </b-tab-item><!-- attribs -->

      <b-tab-item :label="$t('campaigns.archive')" icon="newspaper-variant-outline" value="archive" :disabled="isNew">
        <section class="wrap">
          <div class="columns">
            <div class="column is-4">
              <b-field :label="$t('campaigns.archiveEnable')" data-cy="btn-archive"
                :message="$t('campaigns.archiveHelp')">
                <div class="columns">
                  <div class="column">
                    <b-switch data-cy="btn-archive" v-model="form.archive" :disabled="!canArchive" />
                  </div>
                  <div class="column is-12">
                    <a :href="`${serverConfig.root_url}/archive/${data.uuid}`" target="_blank" rel="noopener noreferer"
                      :class="{ 'has-text-grey-light': !form.archive }" aria-label="$t('campaigns.archive')">
                      <b-icon icon="link-variant" />
                    </a>
                  </div>
                </div>
              </b-field>
            </div>
            <div class="column is-8">
              <b-field grouped position="is-right">
                <b-field v-if="!canEdit && canArchive">
                  <b-button @click="onUpdateCampaignArchive" :loading="loading.campaigns" type="is-primary"
                    icon-left="content-save-outline" data-cy="btn-save">
                    {{ $t('globals.buttons.saveChanges') }}
                  </b-button>
                </b-field>
              </b-field>
            </div>
          </div>

          <div class="columns">
            <div class="column is-6">
              <b-field :label="$tc('globals.terms.template')" label-position="on-border">
                <b-select :placeholder="$tc('globals.terms.template')" v-model="form.archiveTemplateId" name="template"
                  :disabled="!canArchive || !form.archive || form.content.contentType === 'visual'" required>
                  <template v-for="t in templates">
                    <option v-if="t.type === 'campaign'" :value="t.id" :key="t.id">
                      {{ t.name }}
                    </option>
                  </template>
                </b-select>
              </b-field>
            </div>

            <div class="column is-6">
              <b-field grouped position="is-right">
                <b-field v-if="form.archive && (!this.form.archiveMetaStr || this.form.archiveMetaStr === '{}')">
                  <a class="button is-primary" href="#" @click.prevent="onFillArchiveMeta" aria-label="{}"><b-icon
                      icon="code" /></a>
                </b-field>
                <b-field v-if="form.archive">
                  <b-button @click="onToggleArchivePreview" type="is-primary" icon-left="file-find-outline"
                    data-cy="btn-preview">
                    {{ $t('campaigns.preview') }}
                  </b-button>
                </b-field>
              </b-field>
            </div>
          </div>
          <b-field>
            <b-field :label="$t('campaigns.archiveSlug')" label-position="on-border"
              :message="$t('campaigns.archiveSlugHelp')">
              <b-input :maxlength="200" :ref="'focus'" v-model="form.archiveSlug" name="archive_slug"
                data-cy="archive-slug" :disabled="!canArchive || !form.archive" />
            </b-field>
          </b-field>
          <b-field :label="$t('campaigns.archiveMeta')" :message="$t('campaigns.archiveMetaHelp')"
            label-position="on-border">
            <b-input v-model="form.archiveMetaStr" name="archive_meta" type="textarea" data-cy="archive-meta"
              :disabled="!canArchive || !form.archive" rows="20" />
          </b-field>
        </section>
      </b-tab-item><!-- archive -->
    </b-tabs>

    <b-modal scroll="keep" :aria-modal="true" :active.sync="isAttachModalOpen" :width="900">
      <div class="modal-card content" style="width: auto">
        <section expanded class="modal-card-body">
          <media is-modal :context="mediaContext" @selected="onAttachSelect" />
        </section>
      </div>
    </b-modal>

    <campaign-preview v-if="isPreviewingArchive" @close="onToggleArchivePreview" type="campaign" :id="data.id"
      :archive-meta="form.archiveMetaStr" :title="data.title" :content-type="data.contentType"
      :template-id="form.archiveTemplateId" is-post is-archive />

    <!-- Fork (campaign review) -- integrations ALT-AUTOGEN-SPEC D5 step 6: the builder UMD for the
         alt generation's recompile, in its own hidden frame (the Inspect window's pattern). -->
    <iframe ref="builderFrame" title="builder" aria-hidden="true"
      style="position: absolute; width: 0; height: 0; border: 0; visibility: hidden;" />
  </section>
</template>

<script>
import dayjs from 'dayjs';
import htmlToPlainText from 'textversionjs';
import Vue from 'vue';
import { mapState } from 'vuex';
import {
  readDraft, writeDraft, deleteDraft, DRAFT_MAX_AGE_MS,
} from '../drafts';

import {
  CAMPAIGN_LANGS, campaignLangLabel, isSendPlus, sendLangLabel,
} from '../langs';
import {
  audienceBox, hasEnSplit, enSplit, foldSilentSkip, foldSmartSending, silentSkipOf, skipRowsOf, skipSplitOf, smartSendingOf,
  audienceMembersOf,
} from '../audience-box.mjs'; // eslint-disable-line import/extensions
import {
  audienceOptions, audienceFormOf, audienceHelperOf, audienceLabelKey, audienceSaveKey, foldAudience, latest as latestRequest,
  listPick, listSelectOptions, pendingMark, previewKeyOf as audiencePreviewKeyOf, previewQueryOf, sendDisplayState, withPreview,
} from '../audienceSelect.mjs'; // eslint-disable-line import/extensions
import {
  codeProblem, foldPromo, parseTags, previewKey as promoPreviewKeyOf, previewQuery, promoEditable as promoEditableOf,
  promoFormOf, promoNotes, promoSkipApplies, purchasedArg, applyStepChange, settleForFold, silentSkipForFold,
} from '../promoSeries.mjs'; // eslint-disable-line import/extensions
import {
  OPENER_POST_SCHEDULE_MS, SELECT_POLL_CAP_MS, SELECT_POLL_MS, focusControl, isValidBlockId, newToken, openerMessage, openerReachable, runMessage,
  reviewWindowName, selectFromQuery, targetOf,
} from '../reviewNavigate.mjs'; // eslint-disable-line import/extensions
import { altsMessage, generateAndApply } from '../altGenerate.mjs'; // eslint-disable-line import/extensions
import { createAltInsert } from '../altInsert.mjs'; // eslint-disable-line import/extensions
import { compileCampaignBody, loadFrameBuilder } from '../reviewFixes.mjs'; // eslint-disable-line import/extensions
import { isOfficialName } from '../officialSweep.mjs'; // eslint-disable-line import/extensions
import { extraView, sameDraft, syncDecision } from '../campaignSync.mjs'; // eslint-disable-line import/extensions
import CampaignPreview from '../components/CampaignPreview.vue';
import CopyText from '../components/CopyText.vue';
import Editor from '../components/Editor.vue';
import { pickerLabel } from '../listTrigger.mjs'; // eslint-disable-line import/extensions
import {
  hasReengageList, journeyMatrix, journeyNotices, journeyPayload, selectionChange, selectionClasses,
  selectionClassKey, selectionRow, senderSection, campaignListChoices, preselectListId, delayField,
} from '../campaignListUx.mjs'; // eslint-disable-line import/extensions
import Media from './Media.vue';
import { normalizeMediaTagsLenient } from '../mediaTags';
import {
  BRAND_TAG_PREFIX, FROM_TAG_PREFIX, brandThemePalette, reBrandSlug,
} from '../brand';
import {
  BRANDS_PENDING, BRANDS_LOADED, BRANDS_FAILED, personaFrom, findBrandRow, selectedPersona, displayOptions,
  pickerBrandRow, fromToApply, isSyncRepoint, campaignRefs, blockingCampaigns,
} from '../personaFrom.mjs'; // eslint-disable-line import/extensions
import { canManageBrandPersonas } from '../accessPolicy.mjs'; // eslint-disable-line import/extensions
import {
  campaignBrand, filterByIds, scopeUnion, storeLists,
} from '../brandScope.mjs'; // eslint-disable-line import/extensions
import {
  DATE_NOT_SEND, campaignBrandOf, clearsPrefill, dateNotSend, duplicateOf, isNameBlocked, nameCounter, nameMessageTypeOf,
  namePlaceholder, namePrefill, nameWarnings,
} from '../naming.mjs'; // eslint-disable-line import/extensions
import { frozenUTM } from '../campaignGroups.mjs'; // eslint-disable-line import/extensions
// Fork -- a send date's minute (shared with the group Edit form, CAMPAIGN-GROUP-EDIT-SPEC D11).
import { toSendAtMinute } from '../sendAtMinute.mjs'; // eslint-disable-line import/extensions
import { campaignActionView } from '../campaignActions.mjs'; // eslint-disable-line import/extensions
import { campaignLinkDefault } from '../linkDefaults.mjs'; // eslint-disable-line import/extensions
import brandScopeMixin from '../brandScopeMixin';
import BrandContextNotice from '../components/BrandContextNotice.vue';
import EmojiPickerPopover from '../components/EmojiPickerPopover.vue';
// eslint-disable-next-line import/no-relative-packages
import { insertEmoji } from '../../email-builder/src/emojiInsert';
// eslint-disable-next-line import/no-relative-packages
import { attributeMenu, attributeI18nKey } from '../../email-builder/src/attributes';

// Fork (attribute picker, ATTRIBUTE-PICKER-SPEC D6): the builder button's glyph (MUI
// DataObjectOutlined, 24px viewBox), drawn inline because the fontello subset
// (src/assets/icons) does not pack it. The same path is registered as a TinyMCE icon in
// RichtextEditor.vue.
const DATA_OBJECT_PATH = 'M4 7v2c0 .55-.45 1-1 1H2v4h1c.55 0 1 .45 1 1v2c0 1.65 1.35 3 3 3h3v-2H7c-.55 0-1-.45-1-1'
  + 'v-2c0-1.3-.84-2.42-2-2.83v-.34C5.16 11.42 6 10.3 6 9V7c0-.55.45-1 1-1h3V4H7C5.35 4 4 5.35 4 7m17 3'
  + 'c-.55 0-1-.45-1-1V7c0-1.65-1.35-3-3-3h-3v2h3c.55 0 1 .45 1 1v2c0 1.3.84 2.42 2 2.83v.34'
  + 'c-1.16.41-2 1.52-2 2.83v2c0 .55-.45 1-1 1h-3v2h3c1.65 0 3-1.35 3-3v-2c0-.55.45-1 1-1h1v-4z';

// Fork: the account's local zone for the Send-later helper text. MDT/MST is resolved by Intl
// per date, so DST never needs a code change.
const DISPLAY_TIME_ZONE = 'America/Denver';
// The alt generation's builder load (ALT-AUTOGEN-SPEC D5 step 6): one cache-bust per page load.
const BUILDER_CACHE_BUST = Date.now();

// Canonical casing, folded at the comparison — mirrors `sesTagHeader` in cmd/campaigns_brand.go,
// which is the half that actually enforces this. The header name should exist exactly once per
// implementation; the two implementations have to agree, which is the whole reason both exist.
const SES_TAG_HEADER = 'X-SES-MESSAGE-TAGS';
const BRAND_TAG_KEY = 'brand';

// The mapping for a list carrying neither tag. `curated` pairs with app.from_email — an unmapped
// campaign gets the DEFAULT slug, never no tag at all, so the `unattributed` CloudWatch dimension
// stays reserved for genuine mistakes and the alarm on it stays trustworthy.
//
// MUST MATCH `defaultBrandSlug` in cmd/campaigns_brand.go, which is what actually enforces it.
// Nothing checks that these agree; if they diverge, the editor shows one brand and the backend
// stores another.
const DEFAULT_BRAND = 'curated';

// Rewrite the `brand=` pair inside an "a=b, c=d" SES message-tag value, leaving any other pair
// alone. Replacing the whole value would silently drop a second tag someone added by hand.
const setBrandInTagValue = (value, slug) => {
  const out = [];
  let replaced = false;

  String(value || '').split(',').map((p) => p.trim()).filter((p) => p !== '')
    .forEach((pair) => {
      const eq = pair.indexOf('=');
      const key = (eq === -1 ? pair : pair.slice(0, eq)).trim().toLowerCase();
      if (key === BRAND_TAG_KEY) {
        if (!replaced) {
          out.push(`${BRAND_TAG_KEY}=${slug}`);
          replaced = true;
        }
        return;
      }
      out.push(pair);
    });

  if (!replaced) {
    out.unshift(`${BRAND_TAG_KEY}=${slug}`);
  }

  return out.join(', ');
};

export default Vue.extend({
  components: {
    Editor,
    Media,
    CopyText,
    CampaignPreview,
    BrandContextNotice,
    EmojiPickerPopover,
  },

  // Fork (global brand, integrations GLOBAL-BRAND-SPEC D10/D11).
  mixins: [brandScopeMixin],

  data() {
    return {
      contentTypes: Object.freeze({
        richtext: this.$t('campaigns.richText'),
        html: this.$t('campaigns.rawHTML'),
        markdown: this.$t('campaigns.markdown'),
        plain: this.$t('campaigns.plainText'),
        visual: this.$t('campaigns.visual'),
      }),

      isNew: false,
      isEditing: false,
      isHeadersVisible: false,
      isAttachFieldVisible: false,
      isAttachModalOpen: false,
      isPreviewingArchive: false,
      activeTab: 'campaign',

      // Fork (campaign action log, CAMPAIGN-ACTION-LOG-SPEC D8): GET /api/campaigns/:id/actions rows.
      campaignActions: [],

      // Fork (emoji picker, EMOJI-PICKER-SPEC D2/D6): which field opened the shared picker and
      // that field's selection when it opened.
      emoji: {
        open: false, field: null, anchor: null, start: null, end: null,
      },

      // Fork (attribute picker, ATTRIBUTE-PICKER-SPEC D5): which field opened an attribute
      // dropdown and that field's selection when it opened.
      attribute: { field: null, start: null, end: null },
      dataObjectPath: DATA_OBJECT_PATH,

      data: {},

      // Fork (audience box) -- measured from the header's right-most button and the tab
      // strip (syncAudienceBox); the CSS fallbacks apply until the first measurement.
      audienceLayout: { width: null, tabsHeight: null, floor: null },
      // Fork (user 2026-11-21) -- the Content tab's Preview button, moved out from under the switch
      // stack: the measured size and right edge of the header button left of the right-most
      // (Inspect, else Save), or null (syncAudienceBox).
      previewLayout: null,
      audiencePollID: null,
      // Fork (60-day opens, SIXTY-DAY-OPENS-SPEC D4) -- the live preview's answer ({skipped, gmail,
      // yahoo}) for the loaded campaign, or null; and the id it belongs to.
      silentPreview: null,
      silentPreviewFor: null,
      // User 2026-11-26: true while the live preview's request for silentPreviewFor is in flight (the
      // spinner also needs a live silentPreviewKey, so switching off hides it at once).
      silentPreviewLoading: false,
      // Fork (audience select, AUDIENCE-SELECT-SPEC D4) -- the audience preview's answer (the
      // FillAudience fields for the form's audience and language) and the key it belongs to; the
      // Send display reads it while the form differs from the save.
      audiencePreview: null,
      audiencePreviewFor: null,
      audiencePreviewLoading: false,
      // Fork (promo series, PROMO-SERIES-SPEC D5/D6) -- the group's live preview ({orders, skipped,
      // stale}) and its key; whether the user clicked the Unengaged 60d switch this page session.
      promoPreview: null,
      promoPreviewFor: null,
      promoPreviewTimer: null,
      silentTouched: false,

      // Fork (campaign review, D11/D12) -- the latest inspection state (GET .../reviews/latest,
      // verbatim), the checklist window this page opened, and its poll.
      reviewState: null,
      reviewWindow: null,
      reviewPollID: null,
      // integrations ALT-AUTOGEN-SPEC D1: the Inspect button stays loading until the review has started
      // (save -> generate alts -> save -> start).
      inspecting: false,

      // Fork (editor sync, integrations EDITOR-SYNC-SPEC D1/D2) -- set from the start of a pre-save
      // or on-focus read of the server's copy until the PUT, the adopt or the dialog's answer
      // settles; the in-flight save's promise (a second updateCampaign returns it) and the focus
      // read's; and when the last focus read STARTED (5 s minimum between them).
      syncing: false,
      syncSavePromise: null,
      syncFocusPromise: null,
      syncFocusAt: 0,

      // Fork (review navigation, integrations REVIEW-NAVIGATION-SPEC §4.5) -- a valid `?select=`
      // read ONCE at mount (never re-read from $route.query: history.replaceState does not clear
      // it), consumed when the editor has loaded; and the deep-link select poll. REVIEW-LOCATIONS-SPEC
      // D6: `{blockId, target}` (a `?select=` block or a `?target=` field/tab), or null.
      selectOnLoad: selectFromQuery(this.$route.query),
      selectPollID: null,

      // IDs from ?list_id query param.
      selListIDs: [],

      // Fork (campaign lists, CAMPAIGN-LISTS-SPEC D5) -- the preselect has been evaluated (once).
      preselectDone: false,

      // True between loading an existing campaign and the first settled derivation, so the
      // repoint TOAST fires once per load rather than on every subsequent list edit. The
      // persistent inline notice is the `brandFromRepointed` computed, which is self-clearing.
      brandFromLoadPending: false,

      // True once syncBrandDerivation has reloaded the lists store for a selected list the
      // store lacked (unresolvedLists); one reload per page, never a loop.
      listsRefetched: false,

      // Fork (persona From, PERSONA-FROM-SPEC D5). The brands rows (GET /api/brands, fetched
      // once at mount) and the state of that fetch -- a THIRD async arrival beside the lists
      // store and serverConfig, which syncBrandDerivation waits for like the other two. Then
      // the admin controls' state: the campaigns blocking each persona's removal
      // (GET /api/brands/:slug/personas), the Add input, and an in-flight write.
      brands: [],
      brandsState: BRANDS_PENDING,
      personaUses: [],
      newPersona: '',
      personaBusy: false,

      // The brand swatch row(s) currently pushed into the visual editor's color picker, and
      // the slug of the latest theme request. The slug doubles as the stale-response guard:
      // rapid list changes leave several theme fetches in flight and an older response can
      // resolve last, so a response is discarded unless it answers the latest request.
      brandPalettes: [],
      brandThemeSlug: null,

      // The latest fetched palette (or null), cached so a sweep deferred by an error-transit
      // derivation can be re-evaluated without refetching.
      brandThemePalette: null,

      // DOCUMENT COLOR PROVENANCE — which brand's palette this design's colors are presumed
      // to carry; the rebrand sweep's mapping source. While no document exists it follows
      // each clean found:true derivation silently; once one does, it updates in exactly two
      // places: the first clean found:true derivation (initial load), and an Apply that
      // actually rewrote colors. On Keep it deliberately stays put — the doc still carries
      // the old hexes, so
      // a later swap to a third brand must map from the palette actually in the document.
      // Session-scoped by design (nothing is persisted); the zero-match Apply toast is the
      // mitigation for a reload mislabeling it.
      heldBrandPalette: null,

      // The brand slug the sweep prompt was last offered for, so the derivation watcher
      // (which refires on every unrelated list edit) offers once per brand arrival, while a
      // deliberate re-swap back and forth offers again.
      brandSweepOffered: null,

      // Fork (session expiry): when the campaign finished loading, so a stash written by
      // another tab after that is not clobbered by this one.
      loadedAt: 0,
      // Bumped by applyDraft to re-mount the editor on the restored content.
      editorKey: 0,

      // Fork (naming standard, NAMING-STANDARD-SPEC D8) -- the other open campaign of the same name,
      // brand and language (a warning only), or null.
      duplicateName: null,

      // Fork (name guardrails, NAME-GUARDRAILS-SPEC §3.1/§4) -- the NEW campaign's prefill (''
      // otherwise) and whether the name field has been left or a save tried (handleMissing shows
      // only then, D6).
      namePrefillText: '',
      nameTouched: false,

      // Binds form input values.
      form: {
        archiveSlug: null,
        name: '',
        subject: '',
        preheader: '',
        // Fork (SHALA-CUTOVER-SPEC D9) -- English is preselected on a NEW campaign, matching
        // the server-side create default. A loaded campaign overwrites this from its own
        // attribs (LIST-GRID-SPEC D11: only history and opt-in campaigns can lack one).
        lang: 'en',
        fromEmail: '',
        headersStr: '[]',
        headers: [],
        attribsStr: '{}',
        messenger: 'email',
        lists: [],
        tags: [],
        sendAt: null,
        content: {
          // We only send visual campaigns; a null bodySource makes the builder
          // start from its empty document (Outlook compatibility ON).
          contentType: 'visual',
          body: '',
          bodySource: null,
          templateId: null,
        },
        altbody: null,
        media: [],

        // Parsed Date() version of send_at from the API.
        sendAtDate: null,
        sendLater: false,
        // Fork (smart sending, SMART-SENDING-SPEC D4) -- on unless attribs.smart_sending is false.
        smartSending: true,
        // Fork (60-day opens, SIXTY-DAY-OPENS-SPEC D4) -- off unless attribs.silent_skip is true.
        silentSkip: false,
        // Fork (audience select, AUDIENCE-SELECT-SPEC D1/D5) -- the Audience key ('' = the whole list),
        // from the served audience_key (audienceSelect.mjs audienceFormOf).
        audience: '',
        // Fork (promo series, PROMO-SERIES-SPEC D1) -- the group's three fields (promoSeries.mjs::promoFormOf).
        promoCode: '',
        promoStep: '',
        promoTagsText: '',
        // Fork (evergreen) -- "send automatically to new subscribers", delay in days.
        evergreen: false,
        sendDelayDays: 0,
        // Raw seconds as loaded; sent back unchanged when the days field is untouched so an
        // API-set sub-day delay is not silently rounded to 0 by a UI save.
        sendDelaySecs: 0,
        archive: false,
        archiveMetaStr: '{}',
        archiveMeta: {},
        testEmails: [],
      },
    };
  },

  methods: {
    // Polish 2026-11-14 -- a name failing an exact check is refused before any save leg; the red
    // field message (touched now) says why.
    refuseBlockedName() {
      if (!this.nameBlocked) {
        return false;
      }
      this.nameTouched = true;
      this.$utils.toast(this.$t('naming.nameBlocked'), 'is-danger');
      return true;
    },

    // User 2026-11-29 -- a switch row's count: '' once the campaign has started (no count column),
    // '—' for a switch off or unsaved, else the formatted number.
    skipRowText(row) {
      const r = this.skipRows;
      if (!r) {
        return '';
      }
      return r[row] === null ? '—' : this.$utils.formatNumber(r[row]);
    },

    // Fork (name guardrails, NAME-GUARDRAILS-SPEC §4) -- leaving the field marks it touched (D6).
    onNameBlur() {
      this.nameTouched = true;
      this.checkDuplicateName();
    },

    // Fork (name guardrails, NAME-GUARDRAILS-SPEC §3.1 D5) -- one Backspace clears the untouched
    // prefill: no modifier key, the caret collapsed at the end, the value exactly the prefill.
    onNameKeydown(e) {
      if (e.key !== 'Backspace' || e.ctrlKey || e.metaKey || e.altKey || e.shiftKey) return;
      const el = e.target;
      const value = this.form.name || '';
      if (!el || el.selectionStart !== value.length || el.selectionEnd !== value.length) return;
      if (!clearsPrefill(value, this.namePrefillText)) return;
      e.preventDefault();
      this.form.name = '';
    },

    // Fork (naming standard, NAMING-STANDARD-SPEC D8) -- one quiet search on the name; the warning
    // never blocks a save. The brand is the form's lists' brand, the language the form's.
    checkDuplicateName() {
      const name = (this.form.name || '').trim();
      if (!name) {
        this.duplicateName = null;
        return;
      }
      const brandMap = {};
      storeLists(this.lists).forEach((l) => {
        if (l && l.brand) brandMap[l.id] = l.brand;
      });
      const candidate = {
        id: this.isNew ? 0 : this.data.id,
        name,
        brand: campaignBrandOf({ lists: this.form.lists || [] }, brandMap),
        lang: this.form.lang || '',
      };
      this.$api.findCampaignsByName(name).then((res) => {
        const rows = ((res && res.results) || []).map((r) => ({
          ...r, brand: campaignBrandOf(r, brandMap), lang: (r.attribs && r.attribs.lang) || '',
        }));
        this.duplicateName = duplicateOf(candidate, rows);
      }).catch(() => {
        this.duplicateName = null;
      });
    },

    // Fork (emoji picker, integrations EMOJI-PICKER-SPEC D2/D5/D6). The subject's or preheader's
    // native <input> (b-input wraps it).
    emojiInput(field) {
      const ref = this.$refs[field];
      return ref && ref.$el ? ref.$el.querySelector('input') : null;
    },

    // The right icons carry the tooltip (b-input has no prop for it). No role and no aria-label:
    // Buefy's icon is a non-focusable span, so it must not announce itself as a button, and a
    // label on a generic element is ARIA-prohibited (ignored).
    labelEmojiIcons() {
      ['subject', 'preheader'].forEach((field) => {
        const ref = this.$refs[field];
        const icon = ref && ref.$el ? ref.$el.querySelector('.icon.is-right') : null;
        if (icon) {
          icon.setAttribute('title', this.$t('campaigns.insertEmoji'));
        }
      });
    },

    // Opens the shared picker for a field, recording the field's selection now (D6); the same
    // icon again closes it.
    openEmoji(field) {
      if (!this.canEdit) return;
      if (this.emoji.open && this.emoji.field === field) {
        this.emoji.open = false;
        return;
      }
      const input = this.emojiInput(field);
      const ref = this.$refs[field];
      this.emoji = {
        open: true,
        field,
        anchor: (ref && ref.$el && ref.$el.querySelector('.icon.is-right')) || input,
        start: input ? input.selectionStart : null,
        end: input ? input.selectionEnd : null,
      };
    },

    // Inserts the pick at the recorded selection (D5), closes the picker and puts the caret
    // after the emoji. A field at its maxlength does not grow.
    onEmojiPick(unicode) {
      const { field, start, end } = this.emoji;
      this.emoji.open = false;
      if (!field || !this.canEdit) return;

      const input = this.emojiInput(field);
      const res = insertEmoji(this.form[field] || '', start, end, unicode);
      if (input && input.maxLength > 0 && res.text.length > input.maxLength) {
        this.$nextTick(() => input.focus());
        return;
      }
      this.form[field] = res.text;
      this.$nextTick(() => {
        if (input) {
          input.focus();
          input.setSelectionRange(res.selectionStart, res.selectionEnd);
        }
      });
    },

    // Fork (attribute picker, integrations ATTRIBUTE-PICKER-SPEC D5). Records the field's
    // selection when its dropdown opens, as openEmoji does.
    openAttribute(field) {
      if (!this.canEdit) return;
      const input = this.emojiInput(field);
      this.attribute = {
        field,
        start: input ? input.selectionStart : null,
        end: input ? input.selectionEnd : null,
      };
    },

    // Inserts the roster expression at the recorded selection through the emoji rule and puts
    // the caret after it. A field that would overflow its maxlength is left unchanged.
    onAttributePick(expr) {
      const { field, start, end } = this.attribute;
      if (!field || !expr || !this.canEdit) return;

      const input = this.emojiInput(field);
      const res = insertEmoji(this.form[field] || '', start, end, expr);
      if (input && input.maxLength > 0 && res.text.length > input.maxLength) {
        this.$nextTick(() => input.focus());
        return;
      }
      this.form[field] = res.text;
      this.attribute = { field, start: res.selectionStart, end: res.selectionEnd };
      this.$nextTick(() => {
        if (input) {
          input.focus();
          input.setSelectionRange(res.selectionStart, res.selectionEnd);
        }
      });
    },

    // D8: the roster's English label when a locale lacks the key.
    attributeLabel(item) {
      const key = attributeI18nKey(item.id);
      return this.$te(key) ? this.$t(key) : item.label;
    },

    // Fork (langs.js, the "+" convention). The Language select names a send audience.
    sendLangLabel(code) {
      return sendLangLabel(code);
    },

    sendLangTitle(code) {
      return isSendPlus(code) ? this.$t('langs.sendPlusHelp') : null;
    },

    formatDateTime(s) {
      return dayjs(s).format('YYYY-MM-DD HH:mm');
    },

    // Fork: the `send_at` the API receives — minute-truncated, null unless Send later is on.
    sendAtPayload() {
      return this.form.sendLater ? toSendAtMinute(this.form.sendAtDate) : null;
    },

    onToggleArchivePreview() {
      this.isPreviewingArchive = !this.isPreviewingArchive;
    },

    onAddAltBody() {
      this.form.altbody = htmlToPlainText(this.form.content.body);
    },

    onRemoveAltBody() {
      this.form.altbody = null;
    },

    onShowHeaders() {
      this.isHeadersVisible = !this.isHeadersVisible;
    },

    onShowAttachField() {
      this.isAttachFieldVisible = true;
      this.$nextTick(() => {
        this.$refs.media.focus();
      });
    },

    onOpenAttach() {
      this.isAttachModalOpen = true;
    },

    onAttachSelect(o) {
      if (this.form.media.some((m) => m.id === o.id)) {
        return;
      }

      this.form.media.push(o);
    },

    // Fork (session expiry): upstream compared body/contentType only, so a changed subject
    // or list never armed the leave guard. Now a real diff over the stashable fields, so
    // beforeRouteLeave / onbeforeunload and the draft stash all agree on "dirty".
    isUnsaved() {
      if (!this.isEditing || !this.data.id) {
        return false;
      }
      return JSON.stringify(this.draftFromForm()) !== JSON.stringify(this.draftFromCampaign(this.data));
    },

    // The whitelisted, JSON-safe view of the editor state, from the form ...
    draftFromForm() {
      const f = this.form;
      return this.draftShape({
        name: f.name,
        subject: f.subject,
        preheader: f.preheader,
        lang: f.lang,
        smartSending: f.smartSending,
        silentSkip: f.silentSkip,
        audience: f.audience,
        promoCode: f.promoCode,
        promoStep: f.promoStep,
        promoTagsText: f.promoTagsText,
        altbody: f.altbody,
        tags: f.tags,
        headersStr: f.headersStr,
        attribsStr: f.attribsStr,
        archive: f.archive,
        archiveSlug: f.archiveSlug,
        archiveMetaStr: f.archiveMetaStr,
        archiveTemplateId: f.archiveTemplateId,
        lists: f.lists,
        sendAtDate: f.sendAtDate,
        evergreen: f.evergreen,
        sendDelayDays: f.sendDelayDays,
        content: f.content,
      });
    },

    // ... and the same shape from the loaded campaign, so the two compare as equals.
    draftFromCampaign(c) {
      return this.draftShape({
        name: c.name,
        subject: c.subject,
        preheader: (c.attribs && c.attribs.preheader) || '',
        lang: (c.attribs && c.attribs.lang) || '',
        smartSending: smartSendingOf(c),
        silentSkip: silentSkipOf(c),
        audience: audienceFormOf(c),
        ...promoFormOf(c),
        altbody: c.altbody,
        tags: c.tags,
        headersStr: JSON.stringify(c.headers, null, 4),
        attribsStr: c.attribs ? JSON.stringify(c.attribs, null, 4) : '{}',
        archive: c.archive,
        archiveSlug: c.archiveSlug,
        archiveMetaStr: c.archiveMeta ? JSON.stringify(c.archiveMeta, null, 4) : '{}',
        archiveTemplateId: c.archiveTemplateId,
        lists: c.lists,
        sendAtDate: c.sendAt ? dayjs(c.sendAt).toDate() : null,
        evergreen: c.evergreen,
        sendDelayDays: Math.round((c.sendDelaySecs || 0) / 86400),
        content: {
          body: c.body,
          bodySource: c.bodySource,
          contentType: c.contentType,
          templateId: c.templateId,
        },
      });
    },

    draftShape(f) {
      // Minute-truncated like the saved payload, so a re-pick of the same minute is not dirty.
      const sendAt = toSendAtMinute(f.sendAtDate);
      return {
        name: f.name || '',
        subject: f.subject || '',
        preheader: f.preheader || '',
        lang: f.lang || '',
        smartSending: f.smartSending !== false,
        silentSkip: f.silentSkip === true,
        audience: f.audience || '',
        promoCode: f.promoCode || '',
        promoStep: f.promoStep || '',
        promoTagsText: f.promoTagsText || '',
        altbody: f.altbody || null,
        tags: f.tags || [],
        headersStr: f.headersStr,
        attribsStr: f.attribsStr,
        archive: !!f.archive,
        archiveSlug: f.archiveSlug || null,
        archiveMetaStr: f.archiveMetaStr,
        archiveTemplateId: f.archiveTemplateId || null,
        listIds: (f.lists || []).map((l) => l.id).sort((a, b) => a - b),
        sendAtDate: sendAt ? sendAt.toISOString() : null,
        evergreen: !!f.evergreen,
        sendDelayDays: Number(f.sendDelayDays) || 0,
        content: {
          // Visual content: the builder re-renders `body` from `bodySource` on load and the
          // HTML it emits need not byte-match what was stored, which made every untouched
          // visual campaign read as dirty ("Discard changes?" on navigation). The document
          // is the source of truth there; body is compared only for hand-written content.
          body: f.content.contentType === 'visual' ? '' : (f.content.body || ''),
          bodySource: f.content.bodySource || null,
          contentType: f.content.contentType,
          templateId: f.content.templateId || null,
        },
      };
    },

    // Stash the editor state before the session-expiry redirect. Only when dirty, and never
    // over another tab's stash for the same campaign unless it predates this tab's load.
    stashDraft(e) {
      if (!this.isEditing || !this.data.id || !this.isUnsaved()) {
        return;
      }
      const existing = readDraft(this.data.id);
      if (existing && existing.savedAt > this.loadedAt) {
        // Another tab already kept edits for this campaign; say so rather than "none".
        if (e && e.detail) {
          e.detail.skipped = true;
        }
        return;
      }
      writeDraft(this.data.id, {
        savedAt: Date.now(),
        userId: this.profile.id,
        campaignUpdatedAt: this.data.updatedAt,
        ...this.draftFromForm(),
      });
      if (e && e.detail) {
        e.detail.stashed = true;
      }
    },

    // Offer a stash back after the campaign has loaded and the editor has mounted.
    offerDraftRestore() {
      const { id } = this.data;
      const d = readDraft(id);
      if (!d) {
        return;
      }
      if (Date.now() - d.savedAt > DRAFT_MAX_AGE_MS || d.userId !== this.profile.id || !this.canEdit) {
        deleteDraft(id);
        return;
      }

      const at = dayjs(d.savedAt).format('HH:mm');
      const msg = d.campaignUpdatedAt === this.data.updatedAt
        ? this.$t('campaigns.draftRestore', { at })
        : this.$t('campaigns.draftRestoreChanged', { at, changedAt: dayjs(this.data.updatedAt).format('HH:mm') });

      // Buefy directly rather than $utils.confirm, which HTML-escapes the message; the
      // strings carry markup and no user-supplied text ({at} is a formatted time).
      this.$buefy.dialog.confirm({
        scroll: 'keep',
        message: msg,
        confirmText: this.$t('globals.buttons.ok'),
        cancelText: this.$t('globals.buttons.cancel'),
        onConfirm: () => {
          deleteDraft(id);
          this.applyDraft(d);
        },
        onCancel: () => deleteDraft(id),
      });
    },

    applyDraft(d) {
      this.form = {
        ...this.form,
        name: d.name,
        subject: d.subject,
        preheader: d.preheader,
        lang: d.lang || '',
        smartSending: d.smartSending !== false,
        silentSkip: d.silentSkip === true,
        audience: typeof d.audience === 'string' ? d.audience : '',
        promoCode: d.promoCode || '',
        promoStep: d.promoStep || '',
        promoTagsText: d.promoTagsText || '',
        altbody: d.altbody,
        tags: d.tags,
        headersStr: d.headersStr,
        attribsStr: d.attribsStr,
        archive: d.archive,
        archiveSlug: d.archiveSlug,
        archiveMetaStr: d.archiveMetaStr,
        archiveTemplateId: d.archiveTemplateId,
        lists: (this.lists.results || []).filter((l) => d.listIds.indexOf(l.id) > -1),
        sendAtDate: d.sendAtDate ? new Date(d.sendAtDate) : null,
        sendLater: !!d.sendAtDate,
        evergreen: !!d.evergreen,
        sendDelayDays: Number(d.sendDelayDays) || 0,
        content: { ...d.content },
      };

      // The editor clones its value ONCE (Editor.vue `self`, no watcher on value) and the
      // visual builder reads its source once at iframe load, so a form.content assignment
      // alone leaves both showing the server copy while the form holds the restore — the
      // next input event would silently overwrite it. Re-mount the editor instead: it
      // re-clones from the restored content, and the iframe reloads with it as its source.
      this.editorKey += 1;
    },

    // Push the derived From address and `brand` message tag into the form.
    //
    // THE DERIVED VALUE IS FORM STATE ONLY UNTIL THE USER SAVES, and it is deliberately allowed to
    // mark the form dirty. Do NOT suppress that by rebasing `this.data` to match: the campaign goes
    // on sending with its STORED From until a save lands, so a "clean" form displaying a derived
    // address would show one address while another goes out -- the exact wrong-brand failure this
    // feature exists to prevent, wearing a fix's clothing.
    syncBrandDerivation() {
      // Never rewrite a campaign that cannot be edited anyway (canEditCampaign makes `finished`
      // terminal server-side); and never act before the lists store has loaded, or every campaign
      // would momentarily derive the default mapping and falsely announce a repoint.
      if (!this.canEdit || !this.lists.results || this.lists.results.length === 0) {
        return;
      }

      // Wait for a SETTLED derivation. An empty fromEmail means serverConfig has not loaded yet
      // (App.vue fetches it independently of the lists, so either can win the race) -- acting on
      // it would blank the field AND fire a spurious "updated to undefined" toast, which would
      // also consume the one-shot brandFromLoadPending flag so the REAL repoint never announces
      // itself. Not assigning a falsy value also keeps `required` a genuine backstop rather than
      // something this code trips by itself.
      const d = this.brandDerivation;
      if (d.unsettled && !this.listsRefetched) {
        // A selected list the store lacks: reload the store once (the lists.results watcher
        // re-runs this when it lands). Once only, so a list that is genuinely gone (archived)
        // does not loop; it then stays unsettled with the inline notice, the From untouched.
        this.listsRefetched = true;
        this.$api.getLists({ minimal: true, per_page: 'all', status: 'active' }).catch(() => {});
        return;
      }
      if (d.error || !d.fromEmail) {
        return;
      }

      // Fork (persona From, PERSONA-FROM-SPEC D5) -- the From to hold is no longer always
      // d.fromEmail: a persona From that is valid for the derived brand is KEPT (the stored one on
      // the load pass, the form's own afterwards), and everything else repoints to the brand From
      // exactly as before. That needs the brands row, a third async arrival: while the derivation
      // is mapped and GET /api/brands is still pending, fromToApply returns null and the From is
      // left alone -- no repoint, no toast, brandFromLoadPending untouched -- or a stored persona
      // would be repointed to the brand From before the row that makes it valid arrives, and a
      // routine save would ship the campaign as the brand. The brandsState watcher re-runs this
      // when the fetch settles; only a FAILED fetch falls back to forcing d.fromEmail.
      const stored = this.data.fromEmail || '';
      const apply = fromToApply(
        this.brandFromLoadPending ? stored : null,
        this.form.fromEmail,
        d,
        this.brandRow,
        this.brandsState,
      );
      if (apply !== null) {
        if (this.brandFromLoadPending) {
          this.brandFromLoadPending = false;

          if (stored !== '' && stored !== apply) {
            this.$utils.toast(this.$t('campaigns.brandFromRepointed', { from: stored, to: apply }), 'is-warning', 6000);
          }
        }

        if (this.form.fromEmail !== apply) {
          this.form.fromEmail = apply;
        }
      }

      // Headers is a free-text JSON array carrying other headers too, so replace ONLY the
      // X-SES-MESSAGE-TAGS entry. Malformed JSON is left alone -- onSubmit already reports it.
      const merged = this.mergeBrandHeader(this.form.headersStr, d.brand);
      if (merged !== null && merged !== this.form.headersStr) {
        this.form.headersStr = merged;
      }
    },

    // Fork (persona From, PERSONA-FROM-SPEC D5) -- the admin controls. Every rule on a persona
    // name lives in the server (models/personas.go); nothing here mirrors it. A refused write is
    // toasted verbatim by the api interceptor.

    // The campaigns blocking each persona's removal, for the greyed delete control. A convenience
    // (the PUT's 409 is the control), so a failed read just leaves every chip deletable.
    loadPersonaUses() {
      const row = this.senderRow;
      if (!row || !this.canManagePersonas) {
        this.personaUses = [];
        return;
      }
      const { slug } = row;
      this.$api.getBrandPersonas(slug).then((data) => {
        // Discard an answer for a brand the page has since left.
        if (this.senderRow && this.senderRow.slug === slug) {
          this.personaUses = Array.isArray(data) ? data : [];
        }
      }).catch(() => {
        this.personaUses = [];
      });
    },

    personaBlockers(persona) {
      return blockingCampaigns(this.personaUses, persona);
    },

    personaInUseLabel(persona) {
      return this.$t('campaigns.personaInUse', { campaigns: campaignRefs(this.personaBlockers(persona)) });
    },

    // Replace the brand's row with the one a personas PUT returned.
    applyBrandRow(row) {
      if (!row || !row.slug) {
        return;
      }
      this.brands = this.brands.map((b) => (b.slug === row.slug ? row : b));
      this.loadPersonaUses();
    },

    // Add PUTs the full set plus the typed name. On success the new persona is SELECTED -- that
    // is why it was added -- as form state only, until the campaign is saved.
    addPersona() {
      const row = this.senderRow;
      const name = this.newPersona.trim();
      if (!row || this.personaBusy || name === '') {
        return;
      }
      this.personaBusy = true;
      this.$api.putBrandPersonas(row.slug, [...row.personas, name]).then((updated) => {
        this.applyBrandRow(updated);
        this.newPersona = '';
        if (this.canEdit && Array.isArray(updated.personas) && updated.personas.includes(name)) {
          this.form.fromEmail = personaFrom(name, updated);
        }
      }).catch(() => {}).finally(() => {
        this.personaBusy = false;
      });
    },

    // Delete PUTs the set minus the persona. If this form had it selected (unsaved), the sync
    // repoints the form to the brand From.
    removePersona(persona) {
      const row = this.senderRow;
      if (!row || this.personaBusy) {
        return;
      }
      this.personaBusy = true;
      this.$api.putBrandPersonas(row.slug, row.personas.filter((p) => p !== persona)).then((updated) => {
        this.applyBrandRow(updated);
        this.syncBrandDerivation();
      }).catch(() => {
        // A 409: a campaign took the persona since the list was read. Refresh the greyed state.
        this.loadPersonaUses();
      }).finally(() => {
        this.personaBusy = false;
      });
    },

    // Keep the visual editor's brand swatch row in sync with the derived brand. Display-only:
    // the row follows every CLEAN derivation (mapped or the unmapped default — if `curated`
    // ever publishes a catalog page, unmapped campaigns showing its swatches is intended),
    // while error transits (the add-then-remove list swap passes through a conflict error)
    // leave the current row alone; the next clean derivation refreshes it. Held provenance
    // for the rebrand sweep is separate state with its own rules.
    syncBrandTheme() {
      const d = this.brandDerivation;
      if (d.error || !d.brand) {
        return;
      }

      // Lowercase-fold before fetch and compare: the proxy folds anyway (catalog slugs are
      // canonically lowercase and its API is case-sensitive), and folding here keeps the
      // same-slug guard and the row label consistent for a merely mis-cased `brand:` tag.
      const slug = d.brand.toLowerCase();
      if (slug === this.brandThemeSlug) {
        // Same brand, no refetch — but a sweep may have been deferred: a theme response that
        // arrived while the derivation was transiting an error offers nothing, so re-evaluate
        // against the cached palette on every clean derivation.
        this.maybeOfferBrandSweep(this.brandThemePalette);
        return;
      }
      this.brandThemeSlug = slug;
      // A newly arriving brand may offer the sweep again — the once-only latch is per
      // arrival, not per campaign (a deliberate re-swap back and forth should re-prompt).
      this.brandSweepOffered = null;

      this.$api.getBrandTheme(slug).then((data) => {
        if (slug !== this.brandThemeSlug) {
          return;
        }

        const p = data.found ? brandThemePalette(slug, data.theme) : null;
        this.brandThemePalette = p;
        this.brandPalettes = p ? [p] : [];
        this.maybeOfferBrandSweep(p);
      }).catch(() => {
        // Soft-fail by design: a brand with no page (or a catalog outage past the proxy's
        // stale-serving) means no row, never an editor error. Clear rather than leave a
        // previous brand's row lingering.
        if (slug === this.brandThemeSlug) {
          this.brandThemePalette = null;
          this.brandPalettes = [];
        }
      });
    },

    // Rebrand sweep (confirm-prompted). Seeds held provenance on the first clean found:true
    // derivation; prompts when a later clean derivation's palette differs from it. The fetch's
    // stale guard covers the REQUEST — the derivation is re-read here because it may have
    // changed (to an error, or unmapped) while the response was in flight, and error/unmapped
    // states must neither seed, nor clear, nor prompt.
    maybeOfferBrandSweep(palette) {
      const d = this.brandDerivation;
      if (!palette || d.error || d.unmapped || !d.brand
        || d.brand.toLowerCase() !== palette.label) {
        return;
      }

      // No document yet (an unsaved campaign — the editor is v-if="data.id" — or a campaign
      // whose design was never built): there is nothing to sweep and nothing whose provenance
      // could be pinned, so held provenance silently follows the current brand — the design
      // built from here will carry these colors. Prompting here would offer to re-map a
      // design that does not exist, and Apply's null path would misdiagnose it as "editor
      // isn't ready".
      if (!this.data.id || !this.form.content.bodySource) {
        this.heldBrandPalette = palette;
        return;
      }

      if (!this.heldBrandPalette) {
        this.heldBrandPalette = palette;
        return;
      }
      if (this.heldBrandPalette.label === palette.label) {
        return;
      }

      // The sweep only means anything on a visual campaign, and is offered once per brand
      // arrival (the derivation watcher refires on every unrelated list edit).
      if (this.form.content.contentType !== 'visual' || this.brandSweepOffered === palette.label) {
        return;
      }
      this.brandSweepOffered = palette.label;

      this.$buefy.dialog.confirm({
        scroll: 'keep',
        message: this.$utils.escapeHTML(this.$t('campaigns.brandSweepPrompt', {
          old: this.heldBrandPalette.label, new: palette.label,
        })),
        confirmText: this.$t('campaigns.brandSweepApply'),
        cancelText: this.$t('campaigns.brandSweepKeep'),
        onConfirm: () => this.applyBrandSweep(palette),
        // Keep (cancel/dismiss) is deliberately a no-op: provenance stays with the palette
        // actually in the document.
      });
    },

    applyBrandSweep(newPalette) {
      const replaced = this.$refs.editor
        ? this.$refs.editor.remapBrandColors(this.form.content.bodySource, this.heldBrandPalette, newPalette)
        : null;

      if (replaced === null) {
        this.$utils.toast(this.$t('campaigns.brandSweepUnavailable'), 'is-warning');
        return;
      }
      if (replaced === 0) {
        // Session-scoped provenance can mislabel a design after a Keep-then-save-then-reload;
        // a mute no-op Apply would hide exactly that. Report it, and leave provenance where
        // it was — nothing was rewritten, so nothing changed hands.
        this.$utils.toast(this.$t('campaigns.brandSweepNoMatches'), 'is-warning');
        return;
      }
      this.heldBrandPalette = newPalette;
    },

    // Merge `brand=<slug>` into the campaign's headers array, preserving every other entry and
    // every other key within the X-SES-MESSAGE-TAGS entry itself. Returns null if the textarea
    // does not currently hold a JSON array.
    mergeBrandHeader(headersStr, slug) {
      let arr = null;
      try {
        arr = JSON.parse(headersStr && headersStr.trim() !== '' ? headersStr : '[]');
      } catch (e) {
        return null;
      }

      if (!Array.isArray(arr)) {
        return null;
      }

      let found = false;
      const next = arr.map((entry) => {
        if (!entry || typeof entry !== 'object' || Array.isArray(entry)) {
          return entry;
        }

        const out = {};
        Object.keys(entry).forEach((k) => {
          if (k.toLowerCase() === SES_TAG_HEADER.toLowerCase()) {
            found = true;
            out[k] = setBrandInTagValue(entry[k], slug);
          } else {
            out[k] = entry[k];
          }
        });
        return out;
      });

      if (!found) {
        next.push({ [SES_TAG_HEADER]: `${BRAND_TAG_KEY}=${slug}` });
      }

      return JSON.stringify(next, null, 4);
    },

    onTab(tab) {
      if (tab === 'content' && window.tinymce && window.tinymce.editors.length > 0) {
        this.$nextTick(() => {
          window.tinymce.editors[0].focus();
        });
      }

      // this.$router.replace({ hash: `#${tab}` });
      window.history.replaceState({}, '', `#${tab}`);
    },

    onFillArchiveMeta() {
      const archiveStr = `{"email": "email@domain.com", "name": "${this.$t('globals.fields.name')}", "attribs": {}}`;
      this.form.archiveMetaStr = this.$utils.getPref('campaign.archiveMetaStr') || JSON.stringify(JSON.parse(archiveStr), null, 4);
    },

    onSubmit(typ) {
      // Fork (name guardrails, D6) -- a save attempt counts as touched.
      this.nameTouched = true;
      if (this.refuseBlockedName()) {
        return;
      }

      // The controls are disabled while a derivation is blocked, but Ctrl+S and a native form
      // submit reach here regardless.
      if (this.isBrandBlocked) {
        this.$utils.toast(this.brandDerivation.error, 'is-danger');
        return;
      }

      // Validate custom JSON headers.
      if (this.form.headersStr && this.form.headersStr !== '[]') {
        try {
          this.form.headers = JSON.parse(this.form.headersStr);
        } catch (e) {
          this.$utils.toast(e.toString(), 'is-danger');
          return;
        }
      } else {
        this.form.headers = [];
      }

      // Validate archive JSON body.
      if (this.form.archive && this.form.archiveMetaStr) {
        try {
          this.form.archiveMeta = JSON.parse(this.form.archiveMetaStr);
        } catch (e) {
          this.$utils.toast(e.toString(), 'is-danger');
          return;
        }
      }

      // ONE buildAttribs() for Save, Test and Start -- see the method.
      const attribs = this.buildAttribs();
      if (attribs === false) {
        return;
      }
      this.form.attribs = attribs;

      switch (typ) {
        case 'create':
          this.createCampaign();
          break;
        case 'test':
          this.sendTest();
          break;
        default:
          // The API error is already toasted by the interceptor.
          this.updateCampaign().catch(() => {});
          break;
      }
    },

    // Fold the form's owned attribs keys (preheader, lang) into a parsed attribs object.
    // preheader: a non-empty field wins over any preheader key typed into the raw attribs
    // JSON; an empty field deletes the key only when the server had one (the user actually
    // cleared the field), so a key managed directly in the JSON tab survives saves where
    // the field was simply left untouched. lang (fork, multi-language): the select is the
    // single owner -- "All" (empty) always removes the key.
    // Fork (LIST-GRID-SPEC D12). Importing a visual template sets the campaign's language to
    // the template's -- a campaign's language is its BODY's. (The wrapper template select does
    // not do this: wrappers are chrome.) Opt-in campaigns stay language-less, and a started
    // campaign's language is locked, so there the import leaves it alone and says so.
    onTemplateImported(tpl) {
      const lang = tpl && tpl.lang;
      if (!lang || this.isOptin || lang === this.form.lang) {
        return;
      }
      const name = campaignLangLabel(lang);
      if (this.isStarted) {
        this.$utils.toast(this.$t('campaigns.langImportLocked', { lang: name }), 'is-warning');
        return;
      }
      this.setLang(lang);
      this.$utils.toast(this.$t('campaigns.langImported', { lang: name }));
    },

    // integrations ALT-ON-INSERT-SPEC D5 Trigger 2: a USER language change (the select, or a template
    // import that sets it -- a load never comes here). The legacy map entries are stamped with the
    // language being left, synchronously, then the generation is triggered (altInsert.mjs).
    setLang(lang) {
      const from = this.form.lang;
      this.form.lang = lang;
      if (this.altInsert) {
        this.altInsert.onLangChange(from, lang);
      }
    },

    // integrations ALT-ON-INSERT-SPEC D5 Trigger 1: every builder change (Editor.vue `visual-change`),
    // tagged with the editor mount it came from.
    onVisualChange({ source }) {
      if (this.altInsert) {
        this.altInsert.onBuilderChange({ mount: this.editorKey, source });
      }
    },

    // ALT-ON-INSERT-SPEC D5: the page as the in-editor sequence reads it.
    altInsertState() {
      return {
        mount: this.editorKey,
        contentType: this.form.content && this.form.content.contentType,
        editable: this.canEdit && (this.data.status === 'draft' || this.data.status === 'paused'),
        status: this.data.status,
        name: this.form.name,
        attribsStr: this.form.attribsStr,
        lang: this.form.lang || '',
        source: this.form.content && this.form.content.bodySource,
        body: this.form.content && this.form.content.body,
        saving: !!this.syncSavePromise || !!(this.loading && this.loading.campaigns),
        syncing: this.syncing,
        inspecting: this.inspecting,
      };
    },

    // Fork (promo series, PROMO-SERIES-SPEC D6) -- a USER Step change (the select's input; a load never
    // reaches here): on a draft, new or saved, the Unengaged 60d switch follows the new step's default
    // unless the user clicked it this session or it differs from the default of the step being left
    // (promoSeries.mjs::silentDefaultOnStep).
    onPromoStep(v) {
      const r = applyStepChange(this.form, v, this.promoStepCtx());
      this.form.promoStep = r.promoStep;
      this.form.silentSkip = r.silentSkip;
    },

    promoStepCtx() {
      return { draft: this.isNew || (this.data && this.data.status === 'draft'), touched: this.silentTouched };
    },

    foldAttribs(base) {
      let attribs = base;
      const preheader = (this.form.preheader || '').trim();
      if (preheader) {
        attribs = { ...(attribs || {}), preheader };
      } else if (attribs && this.data.attribs && this.data.attribs.preheader) {
        delete attribs.preheader;
      }
      const lang = this.form.lang || '';
      if (lang) {
        attribs = { ...(attribs || {}), lang };
      } else if (attribs && 'lang' in attribs) {
        delete attribs.lang;
      }
      // Fork (smart sending, SMART-SENDING-SPEC D4) -- the switch is the key's single owner: false
      // when shown and off, otherwise omitted (on), so an API caller that never sends it stays on.
      // Stage 4 R1: foldSmartSending removes both the stored key and the camelCased `smartSending` a
      // legacy row may carry (before ATTRIBS-CASE-SPEC the campaign reads camelCased nested keys).
      // Stage 4b R4: a HIDDEN switch (a broadcast whose only list is a journey trigger list) carries
      // the stored state instead of resetting it to on.
      const smartOff = this.showSmartSending ? this.form.smartSending === false : !smartSendingOf(this.data);
      if (smartOff || (attribs && ('smart_sending' in attribs || 'smartSending' in attribs))) {
        attribs = foldSmartSending(attribs, smartOff);
      }
      // Fork (60-day opens, SIXTY-DAY-OPENS-SPEC D4) -- the 60-day opens switch owns silent_skip the
      // same way: true when shown and on, otherwise removed (off); a hidden switch carries the stored
      // state.
      // Promo series (PROMO-SERIES-SPEC D6, Stage 2 S1): the form's value is read whenever the Smart
      // Sending row applies -- a new campaign included, whose Step change may have set it
      // (promoSeries.mjs::silentSkipForFold). A campaign created without a Step posts what it did.
      // Stage 4 V3 / 4b W1 -- with the Code empty the Step counts as blank AT THE SAVE (D6 re-applied,
      // promoSeries.mjs::settleForFold), so a 60-day default a Step set never outlives its series;
      // nothing is reset while the Code is being typed.
      const settled = settleForFold(this.form, this.promoStepCtx());
      const silentOn = silentSkipForFold({
        showSmartSending: this.showSmartSending, formSilent: settled.silentSkip, storedSilent: silentSkipOf(this.data),
      });
      if (silentOn || (attribs && ('silent_skip' in attribs || 'silentSkip' in attribs))) {
        attribs = foldSilentSkip(attribs, silentOn);
      }
      // Fork (audience select, AUDIENCE-SELECT-SPEC D1/D5) -- the Audience owns attribs.audience: the
      // form's pick where it shows (a new campaign included -- the pick is posted on create), the stored
      // value unchanged where it is hidden (Automation on, an opt-in campaign); the whole list removes
      // the key, and the retired charity_audience / camelCased junk keys are always removed
      // (audienceSelect.mjs audienceSaveKey + foldAudience).
      const storedAudience = (attribs && typeof attribs.audience === 'string' && attribs.audience) || audienceFormOf(this.data);
      const audienceKey = audienceSaveKey({ shown: this.showAudience, formKey: this.form.audience, storedKey: storedAudience });
      const audienceOwned = ['audience', 'charity_audience', 'charityAudience', 'audienceKey'];
      if (audienceKey || (attribs && audienceOwned.some((k) => k in attribs))) {
        attribs = foldAudience(attribs, audienceKey);
      }
      // Fork (promo series, PROMO-SERIES-SPEC D1) -- the group owns promo_code / promo_step /
      // promo_tags (foldPromo, the only normaliser): written when set, removed when blank, junk keys
      // removed, all three removed on an evergreen or opt-in campaign. A form that never shows the
      // group mirrors the stored values, so it re-posts them unchanged.
      const owned = ['promo_code', 'promo_step', 'promo_tags', 'promoCode', 'promoStep', 'promoTags'];
      if (this.form.promoCode || (attribs && owned.some((k) => k in attribs))) {
        attribs = foldPromo(attribs, this.form, !this.form.evergreen && !this.isOptin);
      }
      return attribs;
    },

    // The attribs payload for Save, Test AND the Start path's save leg -- one builder, so
    // Start-without-Save can never send a stale or missing attribs (which used to wipe the
    // preheader: Go bound nil -> JSONB null). Returns false (after a toast) on invalid JSON.
    buildAttribs() {
      let attribs = null;
      if (this.form.attribsStr && this.form.attribsStr.trim()) {
        try {
          attribs = JSON.parse(this.form.attribsStr);
        } catch (e) {
          this.$utils.toast(
            `${this.$t('subscribers.invalidJSON')}: ${e.toString()}`,
            'is-danger',

            3000,
          );
          return false;
        }
      }
      // Always an object: since the server keeps stored attribs on a NULL bind (fork,
      // update-campaign COALESCE), a null here could never clear them from the JSON tab.
      return this.foldAttribs(attribs || {});
    },

    // Fork (journey form UX, JOURNEY-UX-SPEC D2/D4) -- the evergreen, send_at and send_delay_secs
    // fields of the save payload: a hidden toggle submits its forced value, a hidden no_purchase
    // delay submits 0, an untouched days field sends the raw stored seconds (campaignListUx.mjs).
    journeyFields() {
      return journeyPayload(this.journeyUx, {
        evergreen: this.form.evergreen,
        sendLater: this.form.sendLater,
        sendAt: toSendAtMinute(this.form.sendAtDate),
        sendDelayDays: this.form.sendDelayDays,
        sendDelaySecs: this.form.sendDelaySecs,
      });
    },

    // Fork (journey form UX, JOURNEY-UX-SPEC A1.12) -- the list selector's input: take the new
    // selection, then re-derive the toggles if its class changed (a selection change made in this
    // session). A hand-set toggle is plain v-model and sticks until the next class change.
    onListsInput(lists) {
      this.setLists(lists, 'user');
    },

    // Fork (audience select, AUDIENCE-SELECT-SPEC D5) -- the List dropdown's pick (one list) goes
    // through the same path as the old selector's.
    onListPick(id) {
      this.onListsInput(listPick(this.listSelectChoices, id));
    },

    // Fork (campaign lists, CAMPAIGN-LISTS-SPEC D5) -- a NEW campaign under a one-brand selection
    // opens on the brand's one non-system list (campaignListUx.mjs preselectListId). Evaluated
    // exactly once (the guard is set whether or not a list was chosen), from afterListsLoaded so a
    // hard load waits for the lists store and the scope. It calls setLists directly and never
    // writes selListIDs: the selectedLists watcher would re-apply it and override a later change.
    preselectOnce() {
      if (this.preselectDone) {
        return;
      }
      this.preselectDone = true;
      const id = preselectListId({
        isNew: this.isNew,
        prefilled: this.$route.query.list_id !== undefined,
        current: this.form.lists,
        brandOne: this.brandSelection.kind === 'brand',
        options: this.listOptions,
      });
      const option = id === null ? null : this.listOptions.find((l) => l.id === id);
      if (option) {
        this.setLists([option], 'preselect');
      }
    },

    // setLists assigns form.lists and runs the re-derive, classing the previous selection against
    // the options as they stood before the assignment.
    setLists(lists, source) {
      const prevClass = selectionClassKey(this.journeySelection);
      this.form.lists = lists;
      const t = selectionChange({
        source,
        editable: this.journeyEditable,
        prevClass,
        nextClass: selectionClassKey(this.journeySelection),
        evergreenEnabled: !!this.serverConfig.evergreen_enabled,
        toggles: { evergreen: this.form.evergreen, sendLater: this.form.sendLater },
      });
      this.form.evergreen = t.evergreen;
      this.form.sendLater = t.sendLater;
    },

    // Fork (evergreen) -- pause from the editor so a running welcome can be edited.
    pauseCampaign() {
      return this.$api.changeCampaignStatus(this.data.id, 'paused').then(() => {
        this.$utils.toast(this.$t('campaigns.statusChanged', { name: this.data.name, status: 'paused' }));
        return this.getCampaign(this.data.id);
      });
    },

    // Fork (audience box). Width = the header's right-most button (Start / Schedule /
    // Unschedule / Pause -- whichever renders last), top = the tab strip's height so the
    // upward translate lands the box's bottom on the strip's bottom.
    syncAudienceBox() {
      if (!this.audienceBox) {
        this.previewLayout = null;
        return;
      }
      const btns = this.$refs.headerButtons ? this.$refs.headerButtons.querySelectorAll('.button') : [];
      const last = btns.length ? btns[btns.length - 1] : null;
      const tabs = this.$el.querySelector('.b-tabs > .tabs');
      // Floor (user 2026-11-30): the Unschedule button's width (the hidden ghost). Start/Schedule
      // take it as min-width (startFieldStyle); the box never goes narrower, so a finished
      // campaign (no header button) matches too.
      const ghost = this.$refs.widthGhost ? this.$refs.widthGhost.$el || this.$refs.widthGhost : null;
      const floor = ghost ? Math.round(ghost.getBoundingClientRect().width) || null : null;
      const measured = last ? Math.round(last.getBoundingClientRect().width) : null;
      const width = (measured || floor) ? Math.max(measured || 0, floor || 0) : null;
      const tabsHeight = tabs ? Math.round(tabs.getBoundingClientRect().height) : null;
      if (width !== this.audienceLayout.width || tabsHeight !== this.audienceLayout.tabsHeight
        || floor !== this.audienceLayout.floor) {
        this.audienceLayout = { width, tabsHeight, floor };
        // Start/Schedule widen to the floor on the next render, which moves the button left of
        // them (Preview's reference); re-measure once (stable: the values no longer change).
        this.$nextTick(this.syncAudienceBox);
      }

      // Preview (user 2026-11-21): while the switch stack hangs over the Content tab's top-right
      // corner (wide screens only -- below 1001px the stack is in the flow), the Preview button
      // takes the size of the header button left of the right-most (Inspect) and its right edge,
      // so it sits left of the switches, lined up under that button. The tab content box is
      // always laid out (the hidden tab's own column is not), and the editor's columns' negative
      // margins cancel the column padding, so its inner right edge is the Preview column's.
      let preview = null;
      const pane = this.$el.querySelector('.b-tabs > .tab-content');
      const wide = window.matchMedia('(min-width: 1001px)').matches;
      if (this.showSmartSending && wide && btns.length >= 2 && pane) {
        const ref = btns[btns.length - 2].getBoundingClientRect();
        const pr = pane.getBoundingClientRect();
        const innerRight = pr.right - parseFloat(window.getComputedStyle(pane).paddingRight || '0');
        preview = {
          width: Math.round(ref.width),
          height: Math.round(ref.height),
          right: Math.max(0, Math.round(innerRight - ref.right)),
        };
      }
      if (JSON.stringify(preview) !== JSON.stringify(this.previewLayout)) {
        this.previewLayout = preview;
      }
    },

    // Fork (audience box). A running broadcast's sent count moves; read it from the same
    // running-stats endpoint the Campaigns list polls, at a gentler cadence, only while this
    // campaign is running. Evergreens are never polled (see Campaigns.vue pollStats).
    syncAudiencePoll() {
      const wants = this.isEditing && this.data && this.data.status === 'running' && !this.data.evergreen;
      if (!wants) {
        clearInterval(this.audiencePollID);
        this.audiencePollID = null;
        return;
      }
      if (this.audiencePollID) {
        return;
      }
      this.audiencePollID = setInterval(() => {
        this.$api.getCampaignStats().then((rows) => {
          const row = (rows || []).find((r) => `${r.id}` === `${this.data.id}`);
          if (row) {
            this.data = { ...this.data, sent: row.sent, toSend: row.toSend };
          } else {
            // No longer running: refetch the final status and counts. A plain read, not the
            // page loader -- that would replay its load-time brand-repoint notice.
            this.$api.getCampaignQuiet(this.data.id).then((d) => {
              this.data = {
                ...this.data, status: d.status, sent: d.sent, toSend: d.toSend,
              };
            });
          }
        });
      }, 3000);
    },

    getCampaign(id) {
      return this.$api.getCampaign(id).then((data) => this.applyCampaign(data));
    },

    // Fork (campaign action log, CAMPAIGN-ACTION-LOG-SPEC D8) -- re-read on every load and status
    // change (actionsKey). A failed read shows nothing.
    loadActions() {
      const { id } = this.data;
      if (!this.isEditing || !id) {
        this.campaignActions = [];
        return;
      }
      this.$api.getCampaignActions(id).then((rows) => {
        if (this.data.id === id) {
          this.campaignActions = rows;
        }
      }).catch(() => {
        this.campaignActions = [];
      });
    },

    // Load a campaign read into the page (data + form). integrations EDITOR-SYNC-SPEC D1 "Timing":
    // extracted from getCampaign so an adopt applies the pre-save read's OWN response in the same
    // tick -- no second read.
    applyCampaign(data) {
      this.data = data;
      this.form = {
        ...this.form,
        ...data,
        headersStr: JSON.stringify(data.headers, null, 4),
        archiveMetaStr: data.archiveMeta ? JSON.stringify(data.archiveMeta, null, 4) : '{}',
        attribsStr: data.attribs ? JSON.stringify(data.attribs, null, 4) : '{}',
        preheader: (data.attribs && data.attribs.preheader) || '',
        lang: (data.attribs && data.attribs.lang) || '',
        smartSending: smartSendingOf(data),
        silentSkip: silentSkipOf(data),
        audience: audienceFormOf(data),
        ...promoFormOf(data),
        evergreen: !!data.evergreen,
        sendDelayDays: Math.round((data.sendDelaySecs || 0) / 86400),
        sendDelaySecs: data.sendDelaySecs || 0,

        // The structure that is populated by editor input event.
        content: {
          contentType: data.contentType,
          body: data.body,
          bodySource: data.bodySource,
          templateId: data.templateId,
        },
      };
      this.isAttachFieldVisible = this.form.media.length > 0;

      // Re-derive against the loaded campaign, announcing a repoint if the stored From
      // disagrees with what its lists now say.
      this.brandFromLoadPending = true;
      this.syncBrandDerivation();

      this.form.media = this.form.media.map((f) => {
        if (!f.id) {
          return { ...f, filename: `❌ ${f.filename}` };
        }
        return f;
      });
    },

    // integrations EDITOR-SYNC-SPEC D1 "The compared view" -- the sync state of a fresh server read
    // against what the page loaded, computed synchronously when the read resolves (S2): `changed`
    // (the draft view or the From / messenger / attachments differ, campaignSync.mjs extraView) and
    // `unsaved` (isUnsaved(), or the form's From / messenger / attachments differ from the loaded
    // copy -- so a From re-derived at load reads as unsaved, the safe side). Returns the decision.
    syncDecisionFor(fresh) {
      // Stage 4 R1: the draft view blanks a visual campaign's `body`, so the STORED body is compared
      // too -- both sides are server copies (the builder's own re-render never enters), and a
      // body-only write (Fix for me `campaign.resave`, resave-listmonk-visual.ts) is a change.
      const changed = !sameDraft(this.draftFromCampaign(fresh), this.draftFromCampaign(this.data))
        || !sameDraft(extraView(fresh), extraView(this.data))
        || (fresh.body || '') !== (this.data.body || '');
      const unsaved = this.isUnsaved() || !sameDraft(extraView(this.form), extraView(this.data));
      return syncDecision({ changed, unsaved });
    },

    // D1/D2 adopt: load the server's copy (the SAME response), re-mount the editor (it reads its
    // source once -- the applyDraft precedent), one info toast.
    adoptCampaign(fresh) {
      this.applyCampaign(fresh);
      this.editorKey += 1;
      this.$utils.toast(this.$t('campaigns.changedElsewhereLoaded'));
    },

    // D1 ask: the "changed in another window" dialog. Resolves on "Save my version"; REJECTS with a
    // `cancelled` error on Cancel (and on a dismissal). `onAsk` (Inspect, S4) runs synchronously
    // just before the dialog shows.
    askSaveOverChanged(onAsk) {
      return new Promise((resolve, reject) => {
        if (typeof onAsk === 'function') {
          onAsk();
        }
        const cancel = () => {
          const err = new Error('cancelled');
          err.cancelled = true;
          reject(err);
        };
        // Buefy directly (the offerDraftRestore precedent) for the confirm label; the message is a
        // fixed i18n string with no user-supplied text.
        this.$buefy.dialog.confirm({
          scroll: 'keep',
          message: this.$utils.escapeHTML(this.$t('campaigns.changedElsewhereConfirm')),
          confirmText: this.$t('campaigns.changedElsewhereSave'),
          cancelText: this.$t('globals.buttons.cancel'),
          onConfirm: () => resolve(),
          onCancel: cancel,
        });
      });
    },

    // integrations EDITOR-SYNC-SPEC D2: catch up when the user comes back to the page. Skipped while
    // inspecting or syncing, when not editing an existing campaign, when the page cannot save
    // (!canEdit, S5), or within 5 s of the previous read's START (focus also fires on every return
    // from the builder iframe). Adopts only a changed copy over a clean page; changed + unsaved does
    // nothing (D1's dialog decides at save time, S8); a failed read does nothing.
    syncFromServer() {
      if (this.inspecting || this.syncing || !this.isEditing || !this.data.id || !this.canEdit) {
        return Promise.resolve();
      }
      const now = Date.now();
      if (now - this.syncFocusAt < 5000) {
        return Promise.resolve();
      }
      this.syncFocusAt = now;
      this.syncing = true;
      const { id } = this.data;
      const p = this.$api.getCampaignSync(id).then((fresh) => {
        if (!fresh || fresh.id !== this.data.id) {
          return;
        }
        if (this.syncDecisionFor(fresh) === 'adopt') {
          this.adoptCampaign(fresh);
        }
      }).catch(() => {}).finally(() => {
        this.syncing = false;
        this.syncFocusPromise = null;
      });
      this.syncFocusPromise = p;
      return p;
    },

    sendTest() {
      // Commit whatever is still sitting uncommitted in the test-address field. A b-taginput only
      // moves text into the bound array on Enter/comma/Tab/blur, so "type one address, click Send"
      // would otherwise post an empty recipient list. addTag() emits `input` synchronously, so
      // form.testEmails is up to date by the time the payload is built below, and it still honours
      // :before-adding (validateEmail) -- a malformed address is dropped and the server's
      // "no subscribers to target" error is shown rather than nothing happening.
      const ti = this.$refs.testEmails;
      if (ti && ti.newTag && ti.newTag.trim() !== '') {
        ti.addTag();
      }

      // Fork (multi-language campaigns) -- the same builder as Save/Start, so a test send
      // renders the on-screen language and preheader, never the last saved ones.
      const attribs = this.buildAttribs();
      if (attribs === false) {
        return false;
      }
      const data = {
        id: this.data.id,
        name: this.form.name,
        subject: this.form.subject,
        lists: this.form.lists.map((l) => l.id),
        from_email: this.form.fromEmail,
        messenger: this.form.messenger,
        type: 'regular',
        headers: this.form.headers,
        tags: this.form.tags,
        // Always an object, never null: the server only overrides the stored attribs (and
        // so the preheader) when the request carries a non-null value, and a test send
        // should reflect the editor's current state — including a cleared preheader.
        attribs: attribs || {},
        template_id: this.form.content.templateId,
        content_type: this.form.content.contentType,
        body: this.form.content.body,
        altbody: this.form.content.contentType !== 'plain' ? this.form.altbody : null,
        subscribers: this.form.testEmails,
        media: this.form.media.map((m) => m.id),
      };

      this.$api.testCampaign(data).then((d) => {
        this.$utils.toast(this.$t('campaigns.testSent'));
        this.$utils.showWarnings(d.warnings);
      });
      return false;
    },

    createCampaign() {
      const data = {
        archiveSlug: this.form.subject,
        name: this.form.name,
        subject: this.form.subject,
        lists: this.form.lists.map((l) => l.id),
        from_email: this.form.fromEmail,
        content_type: this.form.content.contentType,
        messenger: this.form.messenger,
        type: 'regular',
        tags: this.form.tags,
        headers: this.form.headers,
        attribs: this.form.attribs,
        media: this.form.media.map((m) => m.id),
        // evergreen, send_at, send_delay_secs (JOURNEY-UX-SPEC D2/D4).
        ...this.journeyFields(),
      };

      this.$api.createCampaign(data).then((d) => {
        // .catch: the leave guard's Cancel settles the navigation with next(false), which rejects.
        this.$router.push({ name: 'campaign', hash: '#content', params: { id: d.id } }).catch(() => {});
      });
      return false;
    },

    // suppressWarnings: the editor Start flow saves and then changes status, and BOTH
    // responses carry the same computed render warnings — the save leg stays quiet there
    // so each Start surfaces them exactly once (from the status response, which also
    // carries the preheader nudge).
    //
    // integrations EDITOR-SYNC-SPEC D1: before the PUT, read the server's copy (getCampaignSync) and
    // decide (campaignSync.mjs syncDecision, after the read resolves): unchanged → the PUT as before;
    // changed over a clean page → ADOPT (no PUT: the same response is loaded, the editor re-mounted,
    // the promise resolves so Start / Inspect continue on the server's copy); changed over unsaved
    // edits → ASK ("Save my version" → the PUT, resolving `{ asked: true }`; Cancel → a rejection
    // with `cancelled: true`, no toast). `onAsk` runs just before that dialog (Inspect closes its
    // window, S4). A failed read never blocks the save (I4). While one save is syncing, a second
    // call returns the SAME promise; a save arriving during an on-focus read waits for it.
    updateCampaign(typ, suppressWarnings = false, onAsk = null) {
      if (this.syncSavePromise) {
        return this.syncSavePromise;
      }
      if (this.syncFocusPromise) {
        return this.syncFocusPromise.then(() => this.updateCampaign(typ, suppressWarnings, onAsk));
      }

      const attribs = this.buildAttribs();
      if (attribs === false) {
        return Promise.reject(new Error('invalid attribs'));
      }
      this.form.attribs = attribs;

      this.syncing = true;
      const p = this.$api.getCampaignSync(this.data.id).then(
        (fresh) => {
          if (!fresh || fresh.id !== this.data.id) {
            return 'save';
          }
          // S2: decided and (on adopt) applied in this same tick, from THIS response -- no second read.
          const decision = this.syncDecisionFor(fresh);
          if (decision === 'adopt') {
            this.adoptCampaign(fresh);
          }
          return decision;
        },
        // I4: a failed read is not evidence of a change -- save as before.
        () => 'save',
      ).then((decision) => {
        if (decision === 'adopt') {
          // No PUT: Start / Inspect continue on the server's copy.
          return undefined;
        }
        if (decision === 'ask') {
          return this.askSaveOverChanged(onAsk).then(() => this.putCampaign(typ, suppressWarnings).then(() => ({ asked: true })));
        }
        return this.putCampaign(typ, suppressWarnings);
      });

      this.syncSavePromise = p;
      const clear = () => {
        if (this.syncSavePromise === p) {
          this.syncSavePromise = null;
          this.syncing = false;
        }
      };
      p.then(clear, clear);
      return p;
    },

    // The PUT of the page's form (unchanged from before EDITOR-SYNC-SPEC). Resolves on success; REJECTS
    // on a failed save (Stage 4 finding 7), so neither Start nor Inspect ever proceeds on a stale body.
    putCampaign(typ, suppressWarnings = false) {
      const data = {
        archive_slug: this.form.archiveSlug,
        name: this.form.name,
        subject: this.form.subject,
        lists: this.form.lists.map((l) => l.id),
        from_email: this.form.fromEmail,
        messenger: this.form.messenger,
        type: 'regular',
        tags: this.form.tags,
        headers: this.form.headers,
        attribs: this.form.attribs,
        template_id: this.form.content.templateId,
        content_type: this.form.content.contentType,
        body: this.form.content.body,
        body_source: this.form.content.bodySource,
        altbody: this.form.content.contentType !== 'plain' ? this.form.altbody : null,
        archive: this.form.archive,
        archive_template_id: this.form.archiveTemplateId,
        archive_meta: this.form.archiveMeta,
        media: this.form.media.map((m) => m.id),
        // evergreen, send_at, send_delay_secs (JOURNEY-UX-SPEC D2/D4).
        ...this.journeyFields(),
      };

      let typMsg = 'globals.messages.updated';
      if (typ === 'start') {
        typMsg = 'campaigns.started';
      }

      if (!this.form.sendAtDate) {
        this.form.sendLater = false;
      }

      // This promise is used by startCampaign and inspectCampaign to first save. It REJECTS on a
      // failed save (Stage 4 finding 7), so neither ever proceeds on a stale body.
      return new Promise((resolve, reject) => {
        this.$api.updateCampaign(this.data.id, data).then((d) => {
          this.data = d;
          this.form.archiveSlug = d.archiveSlug;
          this.form.attribsStr = d.attribs ? JSON.stringify(d.attribs, null, 4) : '{}';
          // Keep the field mirroring stored state so the cleared-field detection in
          // onSubmit compares against the right baseline on the next save.
          this.form.preheader = (d.attribs && d.attribs.preheader) || '';
          this.form.lang = (d.attribs && d.attribs.lang) || '';
          this.form.smartSending = smartSendingOf(d);
          this.form.silentSkip = silentSkipOf(d);
          this.form.audience = audienceFormOf(d);
          Object.assign(this.form, promoFormOf(d));

          this.$utils.toast(this.$t(typMsg, { name: d.name }));
          if (!suppressWarnings) {
            this.$utils.showWarnings(d.warnings);
          }
          resolve();
        }, reject);
      });
    },

    onUpdateCampaignArchive() {
      if (this.isEditing && this.canEdit) {
        return;
      }

      const data = {
        archive: this.form.archive,
        archive_template_id: this.form.archiveTemplateId,
        archive_meta: JSON.parse(this.form.archiveMetaStr),
        archive_slug: this.form.archiveSlug,
      };

      this.$api.updateCampaignArchive(this.data.id, data).then((d) => {
        this.form.archiveSlug = d.archiveSlug;
      });
    },

    // Fork (campaign review, D11). One quiet read of the latest inspection.
    loadReview() {
      if (!this.reviewEnabled || !this.isEditing || !this.data.id) {
        return Promise.resolve();
      }
      return this.$api.getCampaignReview(this.data.id, true).then((d) => {
        this.reviewState = d;
      }).catch(() => {});
    },

    // Poll every 3 s while this page's review window is open; stop when it closes.
    syncReviewPoll() {
      const open = this.reviewWindow && !this.reviewWindow.closed;
      if (!open) {
        clearInterval(this.reviewPollID);
        this.reviewPollID = null;
        return;
      }
      if (this.reviewPollID) {
        return;
      }
      this.reviewPollID = setInterval(() => {
        if (!this.reviewWindow || this.reviewWindow.closed) {
          clearInterval(this.reviewPollID);
          this.reviewPollID = null;
          this.loadReview();
          return;
        }
        this.loadReview();
      }, 3000);
    },

    onReviewFocus() {
      this.loadReview();
      // integrations EDITOR-SYNC-SPEC D2: catch up with a change made elsewhere (Fix for me).
      this.syncFromServer();
    },

    // Fork (review navigation) -- integrations REVIEW-NAVIGATION-SPEC §4.5: tell the Inspect
    // window that THIS admin window is its opener (a named window reused from another tab keeps
    // that tab as window.opener). window.open navigates the window, so a message posted at once
    // can land on the outgoing document: it is re-posted over the next few seconds, while the
    // window loads. Same origin only.
    postReviewOpener(win, campaignId = this.data.id) {
      this.postToReviewWindow(win, openerMessage(campaignId));
    },

    // One message to the Inspect window on the shared re-post schedule (OPENER_POST_SCHEDULE_MS --
    // the opener handshake and ALT-AUTOGEN-SPEC D9's alts row). Same origin only; a closed or
    // navigated window is simply skipped.
    postToReviewWindow(win, msg) {
      const post = () => {
        try {
          if (win && !win.closed) {
            win.postMessage(msg, window.location.origin);
          }
        } catch (e) {
          // The window navigated elsewhere; nothing to tell.
        }
      };
      OPENER_POST_SCHEDULE_MS.forEach((ms) => setTimeout(post, ms));
    },

    // integrations ALT-AUTOGEN-SPEC D5 step 6: the generation's recompile -- the same function the
    // Inspect window's applyStagedFixes uses (reviewFixes.mjs compileCampaignBody), with the
    // builder in this page's hidden frame.
    async compileForAlts(campaign) {
      const em = await loadFrameBuilder(this.$refs.builderFrame, BUILDER_CACHE_BUST);
      const [tpls, lists] = await Promise.all([
        this.$api.getTemplatesRaw(),
        (this.lists && this.lists.results && this.lists.results.length) ? Promise.resolve(this.lists.results) : this.$api.getLists({ minimal: true, per_page: 'all' }).then((l) => l.results || l),
      ]);
      return compileCampaignBody(em, campaign, tpls, lists || []);
    },

    // ALT-AUTOGEN-SPEC D6: after a generation save, re-read the campaign AND remount the editor (it
    // reads its source once: a form.content assignment alone would leave the builder on the old
    // document and its next input would overwrite the alts -- the draft-restore precedent in
    // applyDraft). Only when nothing was edited during the generation; otherwise the user's copy is
    // kept and a toast says so (a later Save is caught by the hash gate as "edited since").
    async reloadAfterAlts() {
      if (this.isUnsaved()) {
        this.$utils.toast(this.$t('campaigns.review.alts.reloadToSee'), 'is-warning');
        return;
      }
      await this.getCampaign(this.data.id);
      this.editorKey += 1;
    },

    // Fork (review navigation) -- §4.5: select a block the Inspect window referenced. The content
    // tab is opened through the page's own onTab path (history.replaceState) -- NEVER a router
    // push of a hash or query onto this page: the root <router-view> is keyed on $route.fullPath,
    // so that would remount the page and drop the editor. Resolves `selected` or `unknown`.
    selectReviewBlock(blockId, poll) {
      return new Promise((resolve) => {
        if (!isValidBlockId(blockId) || this.form.content.contentType !== 'visual') {
          resolve('unknown');
          return;
        }
        this.activeTab = 'content';
        this.onTab('content');
        const started = Date.now();
        const attempt = () => {
          const ed = this.$refs.editor;
          if (ed && typeof ed.selectBlock === 'function' && ed.selectBlock(blockId) === true) {
            resolve('selected');
            return;
          }
          if (!poll || Date.now() - started >= SELECT_POLL_CAP_MS) {
            resolve('unknown');
            return;
          }
          this.selectPollID = setTimeout(attempt, SELECT_POLL_MS);
        };
        this.$nextTick(attempt);
      });
    },

    // integrations REVIEW-LOCATIONS-SPEC D2/D6: bring a field (or a tab) forward -- the tab through
    // onTab (never a router push), then the control scrolled into view and focused when it exists and
    // is enabled (reviewNavigate.mjs focusControl). An absent or disabled control never fails:
    // `selected` either way; `unknown` only for a target outside the list.
    selectReviewTarget(target) {
      const t = targetOf(target);
      if (!t) {
        return Promise.resolve('unknown');
      }
      this.activeTab = t.tab;
      this.onTab(t.tab);
      return new Promise((resolve) => {
        this.$nextTick(() => setTimeout(() => {
          focusControl(this.$el, t.selector);
          resolve('selected');
        }, 0));
      });
    },

    // A {blockId, target} request: the block path or the field path.
    selectReviewRef(ref, poll) {
      return ref.target ? this.selectReviewTarget(ref.target) : this.selectReviewBlock(ref.blockId, poll);
    },

    // The receiver (App.vue) found this page showing the referenced campaign. Polls the builder
    // like the deep-link path (250 ms, up to 10 s): the builder may still be mounting.
    onReviewSelect(req) {
      if (!req || (req.campaignId !== undefined && req.campaignId !== this.data.id)) {
        return;
      }
      clearTimeout(this.selectPollID);
      const ref = { blockId: req.blockId || null, target: req.target || null };
      this.selectReviewRef(ref, true).then((result) => {
        this.$events.$emit('review.select-result', { campaignId: this.data.id, ...ref, result });
      });
    },

    // A page mounted with `?select=` / `?target=` (the receiver's navigation, or the Inspect window's
    // new-tab fallback): consume it once, clean the URL without the router (a target keeps its tab's
    // hash, a block `#content`), poll the builder (it mounts on a timer), then report the result.
    consumeSelectOnLoad() {
      const ref = this.selectOnLoad;
      if (!ref) {
        return;
      }
      this.selectOnLoad = null;
      const { pathname } = window.location;
      const tab = ref.target ? targetOf(ref.target).tab : 'content';
      window.history.replaceState({}, '', `${pathname}#${tab}`);
      this.selectReviewRef(ref, true).then((result) => {
        this.$events.$emit('review.select-result', { campaignId: this.data.id, ...ref, result });
      });
    },

    // Fork (campaign review, D12). Open (or focus) the checklist window FIRST -- inside the click,
    // so no pop-up blocker intervenes -- then save exactly as Start does, generate the alt text
    // (integrations ALT-AUTOGEN-SPEC D1/D5: altGenerate.mjs, applied and saved before the hash is
    // taken), and start the inspection ONCE. The window shows the generation row (D9) and polls the job.
    // Generation never stops the inspection; a blocked pop-up still gets both.
    // integrations REVIEW-TRIM-2-SPEC D4: the window is opened with `?run=<token>` (the click's
    // token, also its alts messages' run) so it renders the starting state at first render and never
    // the previous report; a start failure (409/503 included) posts the run's `failed` message.
    async inspectCampaign() {
      // integrations ALT-ON-INSERT-SPEC D5: an Inspect click cancels a pending in-editor generation
      // (Inspect generates itself).
      if (this.altInsert) {
        this.altInsert.onInspect();
      }
      if (this.refuseBlockedName()) {
        return;
      }
      const { id } = this.data;
      const run = newToken();
      // Post-release fix (2026-11-05): the base job id the window must NOT treat as this run's,
      // known here synchronously (reviewState) -- `none` when no review exists yet.
      const base = (this.reviewState && this.reviewState.review && this.reviewState.review.job_id) || 'none';
      const { href } = this.$router.resolve({ name: 'campaignReview', params: { id }, query: { run, base } });
      const win = window.open(href, reviewWindowName(id));
      if (!win) {
        this.$utils.toast(this.$t('campaigns.review.windowBlocked'), 'is-danger');
      } else {
        this.reviewWindow = win;
        win.focus();
        this.postReviewOpener(win);
      }
      this.inspecting = true;
      try {
        // integrations EDITOR-SYNC-SPEC D1 / S4: the window is in front of this page, so a "changed
        // in another window" dialog here would sit behind it -- close it just before the dialog.
        const closeForAsk = () => {
          if (win && !win.closed) {
            win.close();
          }
          this.reviewWindow = null;
        };
        let saved;
        try {
          saved = await this.updateCampaign(null, true, closeForAsk);
        } catch (e) {
          // EDITOR-SYNC-SPEC S4: Cancel in the dialog ends the click silently (the window is closed).
          if (e && e.cancelled) {
            return;
          }
          // Stage 4 finding 7: the save failed, so nothing was inspected -- never leave the window
          // showing the previous inspection as if it were this one.
          this.$utils.toast(this.$t('campaigns.review.saveFailed'), 'is-danger');
          if (win && !win.closed) {
            win.close();
          }
          this.reviewWindow = null;
          return;
        }
        // EDITOR-SYNC-SPEC S4: "Save my version" saved, but this click ends -- no generation and no
        // review start; the user clicks Inspect again.
        if (saved && saved.asked) {
          this.$utils.toast(this.$t('campaigns.review.inspectAgain'));
          return;
        }
        let seq = 0;
        const gen = await generateAndApply({
          id,
          api: {
            generateAlts: (cid) => this.$api.generateAlts(cid),
            getCampaignRaw: (cid) => this.$api.getCampaignRaw(cid),
            updateCampaign: (cid, payload) => this.$api.updateCampaign(cid, payload),
          },
          compile: (c) => this.compileForAlts(c),
          notify: (m) => {
            seq += 1;
            this.postToReviewWindow(win, altsMessage(id, run, seq, m));
          },
        });
        if (gen.saved) {
          await this.reloadAfterAlts().catch(() => {});
        }
        await this.$api.startCampaignReview(id).then(() => this.loadReview(), () => {
          // REVIEW-TRIM-2-SPEC D4: no job follows -- the window ends on the latest report with the line.
          this.postToReviewWindow(win, runMessage(id, run, 'failed'));
          return this.loadReview();
        });
      } finally {
        this.inspecting = false;
        this.syncReviewPoll();
      }
    },

    // Starts or schedule a campaign.
    startCampaign() {
      if (!this.canStart && !this.canSchedule) {
        return;
      }
      if (this.refuseBlockedName()) {
        return;
      }

      this.$utils.confirm(
        null,
        () => {
          // First save the campaign. Warnings are suppressed on this save leg —
          // the status response below re-computes and shows the same set once.
          this.updateCampaign(null, true).then(() => {
            // Then start/schedule it.
            let status = '';
            if (this.canStart) {
              status = 'running';
            } else if (this.canSchedule) {
              status = 'scheduled';
            } else {
              return;
            }

            this.$api.changeCampaignStatus(this.data.id, status).then((d) => {
              // Toasts are global, so they survive the route change below.
              this.$utils.showWarnings(d.warnings);
              // .catch: a Cancel in the leave guard (next(false)) rejects the push.
              this.$router.push({ name: 'campaigns' }).catch(() => {});
            });
          }).catch(() => {
            // The failed save is already toasted; nothing is started (unchanged behaviour). Also
            // EDITOR-SYNC-SPEC D1: a Cancel in the "changed in another window" dialog (a
            // `cancelled` rejection) starts nothing, silently. "Save my version" resolves and starts.
          });
        },
      );
    },

    unscheduleCampaign() {
      this.$api.changeCampaignStatus(this.data.id, 'draft').then((d) => {
        this.data = d;
      });
    },
  },

  computed: {
    ...mapState(['serverConfig', 'loading', 'lists', 'templates', 'profile']),

    // Fork (campaign action log, CAMPAIGN-ACTION-LOG-SPEC D8/I9) -- the latest line and the History
    // items, from the pure module (null = nothing shown).
    actionView() {
      return campaignActionView(this.campaignActions, {
        t: (key, params) => this.$t(key, params),
        when: (iso) => this.$utils.niceDate(iso, true),
      });
    },

    // Changes on the campaign's load and on every status change -- the History re-reads then.
    actionsKey() {
      return this.isEditing && this.data.id ? `${this.data.id}:${this.data.status}` : '';
    },

    // Fork (global brand, GLOBAL-BRAND-SPEC D10/I6) -- the list selector's options: the scope
    // united with the campaign's SAVED lists, so an existing campaign outside the scope keeps its
    // lists addable and removable; a new campaign offers the scope. Every list under All brands.
    // LIST-JOIN-TRIGGER-SPEC D7: each option carries a derived dropdown label -- a list with a
    // join trigger reads "<name> — Post-purchase series day 0 / joins on SKU purchase / Welcome
    // series day N / Post-purchase series day N" (LIFECYCLE-SERIES-SPEC S10); the chosen tag shows
    // the name unchanged (ListSelector).
    listOptions() {
      return filterByIds(this.lists, scopeUnion(this.scopeListIds, [this.data.lists]))
        .map((l) => ({ ...l, label: pickerLabel(l) }));
    },

    // Fork (campaign lists, CAMPAIGN-LISTS-SPEC D3/D3.1) -- the dropdown's choices only: listOptions
    // without the server's system_hidden lists (campaignListUx.mjs campaignListChoices). Nothing
    // else reads this.
    listChoices() {
      return campaignListChoices(this.listOptions);
    },

    // Fork (journey form UX, JOURNEY-UX-SPEC D1/D2/D3) -- the selected lists classified by their
    // join triggers (resolved against the list options; an unresolvable id is none, F6), the D2
    // row, and campaignListUx.mjs's answers. Editable = canEdit && !isStarted (D2.2).
    journeySelection() {
      return selectionClasses(this.form.lists, this.listOptions);
    },

    journeyRow() {
      return selectionRow(this.journeySelection);
    },

    journeyEditable() {
      return this.canEdit && !this.isStarted;
    },

    journeyUx() {
      return journeyMatrix({
        row: this.journeyRow,
        editable: this.journeyEditable,
        evergreenEnabled: !!this.serverConfig.evergreen_enabled,
        evergreen: this.form.evergreen,
        sendLater: this.form.sendLater,
        storedEvergreen: this.isEditing && !!this.data.evergreen,
      });
    },

    // integrations SKU-JOURNEYS-SPEC D9 -- the delay field's label, help and lock.
    delayUx() {
      return delayField({ selected: this.form.lists, options: this.listOptions, matrix: this.journeyUx });
    },

    journeyNotices() {
      const evergreen = !!this.form.evergreen && !this.journeyUx.forceEvergreenOff;
      return journeyNotices(this.journeySelection, evergreen);
    },

    // A1.13: the switch's help -- why it is locked (a single trigger list), then the evergreen
    // help when on. b-field renders an array as one line per entry.
    evergreenMessage() {
      const out = [];
      if (this.journeyUx.lockEvergreen) out.push(this.$t('campaigns.evergreenTriggerLocked'));
      if (this.form.evergreen) out.push(this.$t('campaigns.evergreenHelp'));
      return out.length > 0 ? out : '';
    },

    // A1.14: a selected re-engagement queue list (tagged reengage:).
    reengageNote() {
      return hasReengageList(this.form.lists, this.listOptions);
    },

    // A1.9: the sender section, only once a list is selected.
    senderUx() {
      return senderSection((this.form.lists || []).length, !!this.senderRow);
    },

    // Fork (global brand, D11) -- the saved campaign's brand, from its lists in the active-lists
    // store; undefined (no notice) when none of them is there.
    recordBrand() {
      return campaignBrand(this.data.lists, this.lists);
    },

    // Integrations CAMPAIGN-GROUP-RENAME-SPEC D13 -- the frozen utm_campaign, '' until frozen.
    frozenUTMValue() {
      return frozenUTM(this.data);
    },

    // Fork (naming standard, NAMING-STANDARD-SPEC D3) -- the name input's limit (null when exempt).
    nameLimit() {
      return nameCounter('campaign', this.form.name);
    },

    // Fork (name guardrails, NAME-GUARDRAILS-SPEC §4) -- the shown warning codes: none on a form
    // the user cannot edit (legacy names on finished campaigns must not light up); handleMissing
    // only once touched (D6).
    // NAME-BLOCKS-SPEC D6: then the amber dateNotSend, appended last (never blocking).
    nameWarningCodes() {
      if (!this.canEdit) return [];
      const codes = nameWarnings('campaign', this.form.name, { brands: this.brands })
        .filter((c) => c !== 'handleMissing' || this.nameTouched);
      return this.nameSendDate ? codes.concat(DATE_NOT_SEND) : codes;
    },

    // NAME-BLOCKS-SPEC D6 -- the send date (MM-DD-YY / MM-YYYY, Mountain) when the name's leading
    // date differs from it; '' otherwise. The send instant: a scheduled campaign's send_at (the
    // form's picker while Send later is on), else started_at. Never on an evergreen (dateless by
    // convention) and never on a form the user cannot edit.
    nameSendDate() {
      if (!this.canEdit || this.form.evergreen || (this.data && this.data.evergreen)) return '';
      let at = this.data && this.data.startedAt;
      if (this.data && this.data.status === 'scheduled') {
        at = this.form.sendLater && this.form.sendAtDate ? this.form.sendAtDate : this.data.sendAt;
      } else if (!at && this.form.sendLater && this.form.sendAtDate) {
        // Review R4 (D6 amended): a draft or paused campaign with a picked Send-later time.
        at = this.form.sendAtDate;
      }
      return dateNotSend(this.form.name, at || null);
    },

    // The field's message: the warnings (one per line, code order), then the duplicate warning;
    // the hint (D4) when neither.
    nameMessage() {
      const lines = this.nameWarningCodes.map((c) => this.$t(`naming.warn.${c}`, { date: this.nameSendDate }));
      if (this.duplicateName) {
        lines.push(this.$t('naming.duplicate', { name: this.duplicateName.name, id: this.duplicateName.id }));
      }
      return lines.length ? lines : this.$t('naming.hint');
    },

    // Polish 2026-11-14: red when an exact check fails (naming.mjs::nameMessageTypeOf).
    nameMessageType() {
      return nameMessageTypeOf(this.nameWarningCodes, !!this.duplicateName);
    },

    // Polish 2026-11-14: an exact check failing blocks every save leg (Save, Test, Inspect, Start),
    // touched or not -- an untouched new campaign is just the date. Never on a form the user
    // cannot edit (a finished campaign's legacy name).
    nameBlocked() {
      return this.canEdit && isNameBlocked(nameWarnings('campaign', this.form.name, { brands: this.brands }));
    },

    // The grey sample in the empty field (D3).
    nameSample() {
      return namePlaceholder('campaign', { today: new Date() });
    },

    // Fork: the Send-later helper text — the scheduled instant in Mountain time (MDT/MST
    // resolved by Intl for that date) and in UTC, 12-hour, no seconds, one format for both.
    sendAtMessage() {
      const d = this.sendAtPayload();
      if (!d) {
        return '';
      }
      const fmt = (timeZone) => {
        const date = new Intl.DateTimeFormat('en-US', {
          timeZone,
          weekday: 'short',
          month: 'short',
          day: 'numeric',
          year: 'numeric',
        }).format(d);
        const time = new Intl.DateTimeFormat('en-US', {
          timeZone,
          hour: 'numeric',
          minute: '2-digit',
          hour12: true,
          timeZoneName: 'short',
        }).format(d);
        return `${date} ${time}`;
      };
      return this.$t('campaigns.sendLaterHelp', { mt: fmt(DISPLAY_TIME_ZONE), utc: fmt('UTC') });
    },

    // Fork (multi-language campaigns).
    isStarted() {
      return !!(this.data && this.data.startedAt);
    },

    // Fork (LIST-GRID-SPEC D11). The STORED type and language -- the form's own lang must not
    // decide whether its field exists, or clearing it would remove the field mid-edit.
    isOptin() {
      return !!this.data && this.data.type === 'optin';
    },

    // Fork (smart sending, SMART-SENDING-SPEC D4) -- the switch shows on a non-evergreen regular
    // campaign only, in Send later's row.
    showSmartSending() {
      return this.journeyUx.showSendLater && !this.form.evergreen && !this.isOptin;
    },

    // D5 -- the header's "Smart Sending off" mark: a stored bypass on a broadcast.
    isSmartOff() {
      const d = this.data;
      return !!d && !!d.id && !d.evergreen && d.type !== 'optin' && !smartSendingOf(d);
    },

    storedLang() {
      return (this.data && this.data.attribs && this.data.attribs.lang) || '';
    },

    showLang() {
      if (this.isOptin) {
        return !!this.storedLang;
      }
      return this.serverConfig.lang_enabled || !!this.form.lang;
    },

    // "All" is an option for an opt-in campaign, and the read-only value of a language-less
    // regular campaign that is past editing. Never a choice on an editable regular campaign.
    showLangAll() {
      return this.isOptin || (!this.canEdit && !this.form.lang);
    },

    // Fork (campaign-page audience box; audience-box.mjs).
    audienceBox() {
      // The form's switch previews live (off = nothing skipped); the server's stored value agrees
      // after a save. Only meaningful where the switch shows; elsewhere the stored state applies.
      // Fork (60-day opens) -- and the 60-day opens switch, previewed the same way (silentArg).
      // Fork (promo series, PROMO-SERIES-SPEC D5) -- and the purchased share (promoPurchased).
      // Fork (audience select, AUDIENCE-SELECT-SPEC D4) -- every figure is read from audienceData: the
      // served campaign, or the audience preview's figures while the form's audience or language
      // differs from the save. The list's audience members outside the Audience are subtracted from To
      // send but never counted in the red badge.
      return this.isEditing
        ? audienceBox(this.audienceData, this.smartSendingFormOn, this.silentArg, this.promoPurchased) : null;
    },

    // Fork (audience select, AUDIENCE-SELECT-SPEC D5) -- the List and Audience row.
    listSelectChoices() {
      return listSelectOptions(this.listChoices, this.form.lists);
    },

    selectedListId() {
      const l = (this.form.lists || [])[0];
      return l ? l.id : null;
    },

    // The registry from the server config (never a JS copy).
    audienceChoices() {
      return audienceOptions(this.serverConfig.audiences);
    },

    // Broadcasts only: hidden while Automation is on or for an opt-in campaign (a hidden Audience
    // saves the stored value unchanged -- foldAttribs).
    showAudience() {
      return !this.form.evergreen && !this.isOptin;
    },

    // The skip switches' lock: editable on a new campaign and while draft or paused; shown disabled
    // once scheduled (the hover says to unschedule).
    audienceEditable() {
      return this.isNew || this.silentSkipEditable;
    },

    // D4 -- the preview's query ({audience, lang?}) while the form's audience or language differs
    // from the saved one on a saved draft / scheduled broadcast; null otherwise (the served fields).
    audienceQuery() {
      const d = this.data;
      if (!this.isEditing || !d || !d.id || d.evergreen || (d.status !== 'draft' && d.status !== 'scheduled')) {
        return null;
      }
      return previewQueryOf({
        form: { audience: this.showAudience ? this.form.audience : audienceFormOf(d), lang: this.form.lang },
        saved: { audience: audienceFormOf(d), lang: this.storedLang },
        langs: CAMPAIGN_LANGS.map((l) => l.code),
      });
    },

    audiencePreviewKey() {
      return audiencePreviewKeyOf(this.data, this.audienceQuery);
    },

    // The campaign as the Send display reads it (audienceSelect.mjs withPreview). While a preview is
    // wanted but has not answered, the served figures stay (the last request wins -- the watcher).
    audienceData() {
      if (this.sendDisplay !== 'preview') {
        return this.data;
      }
      return withPreview(this.data, this.audiencePreview);
    },

    // Stage 4 R1 -- served / preview / loading / failed (audienceSelect.mjs sendDisplayState): while a
    // preview is wanted and absent the Send display shows no figure (sendPendingMark).
    sendDisplay() {
      return sendDisplayState({
        previewKey: this.audiencePreviewKey,
        previewFor: this.audiencePreviewFor,
        preview: this.audiencePreview,
        loading: this.audiencePreviewLoading,
      });
    },

    sendPendingMark() {
      return pendingMark(this.sendDisplay);
    },

    // The language the Send display names: the form's only while the preview's figures are applied,
    // else the stored one (Stage 4 R1).
    displayLang() {
      const q = this.audienceQuery;
      return (this.sendDisplay === 'preview' && q && q.lang) || this.storedLang;
    },

    // The helper line under the Audience: "Save to see the count" on a new campaign, "N of M on this
    // list" from the Send display's figures, nothing for the whole list.
    audienceHelperText() {
      const h = audienceHelperOf({ isNew: this.isNew, formKey: this.form.audience, c: this.audienceData });
      if (!h) {
        return '';
      }
      if (h.saveFirst) {
        return this.$t('campaigns.audienceSaveToCount');
      }
      if (this.sendPendingMark) {
        return this.sendPendingMark;
      }
      return this.$t('campaigns.audienceCount', {
        n: this.$utils.formatNumber(h.members), total: this.$utils.formatNumber(h.total),
      });
    },

    // User 2026-11-30 -- Start/Schedule are at least as wide as Unschedule (syncAudienceBox's floor),
    // so the audience box under them fits its switch rows.
    startFieldStyle() {
      return this.audienceLayout.floor ? { minWidth: `${this.audienceLayout.floor}px` } : {};
    },

    audienceBoxStyle() {
      const st = {};
      if (this.audienceLayout.width) {
        st.width = `${this.audienceLayout.width}px`;
      }
      if (this.audienceLayout.tabsHeight) {
        st.top = `${this.audienceLayout.tabsHeight}px`;
      }
      return st;
    },

    // The head names the SEND audience -- English+ (langs.js, the "+" convention). Audience select
    // (AUDIENCE-SELECT-SPEC D4): the form's language while the preview applies (displayLang).
    audienceHeadLabel() {
      return sendLangLabel(this.displayLang);
    },

    audienceHeadTitle() {
      return isSendPlus(this.displayLang) ? this.$t('langs.sendPlusHelp') : null;
    },

    audienceCountHelp() {
      const b = this.audienceBox;
      if (!b) {
        return '';
      }
      const parts = enSplit(b.count, b.noLang, b.en);
      const split = hasEnSplit(this.displayLang, b.kind, b.noLang) ? this.$t('lists.grid.enSplit', {
        en: this.$utils.formatNumber(parts.en),
        none: this.$utils.formatNumber(parts.none),
      }) : '';
      if (b.kind === 'sending') {
        const base = this.$t(this.data.evergreen ? 'campaigns.audienceEvergreenHelp' : 'campaigns.audienceSendingHelp');
        // An English evergreen appends its split; a broadcast has none (noLang is 0).
        return split ? `${base} ${split}.` : base;
      }
      if (b.kind === 'sent') {
        return this.$t('campaigns.audienceSentHelp');
      }
      // Fork (smart sending, SMART-SENDING-SPEC D3) -- the EN+ split partitions the raw audience
      // (b.total); the Smart Sending sentence follows only when somebody would be skipped.
      const audSplit = hasEnSplit(this.displayLang, b.kind, b.noLang) ? this.$t('lists.grid.enSplit', {
        en: this.$utils.formatNumber(enSplit(b.total, b.noLang).en),
        none: this.$utils.formatNumber(enSplit(b.total, b.noLang).none),
      }) : '';
      let base = audSplit || this.$t('campaigns.toSendHelp');
      // Fork (audience select, AUDIENCE-SELECT-SPEC D5) -- with an Audience, its sentence first ("N of
      // M"), the narrowing every skip below applies within.
      const key = this.audienceData && this.audienceData.audienceKey;
      const labelKey = audienceLabelKey(this.serverConfig.audiences, key);
      const m = key ? audienceMembersOf(this.audienceData) : null;
      if (m) {
        base = `${base} ${this.$t('campaigns.toSendAudience', {
          label: labelKey ? this.$t(labelKey) : key,
          n: this.$utils.formatNumber(m.members),
          total: this.$utils.formatNumber(m.total),
        })}`;
      }
      // Fork (60-day opens, SIXTY-DAY-OPENS-SPEC D4) -- the Smart Sending sentence carries Smart
      // Sending's share only; the 60-day opens sentence follows with its own count and, when the live
      // preview has answered, the Gmail / Yahoo split (the three numbers).
      const sp = skipSplitOf(this.audienceData, this.smartSendingFormOn, this.silentArg, this.promoPurchased);
      let out = sp.smart > 0 ? `${base} ${this.$t('campaigns.toSendSkipped', {
        n: this.$utils.formatNumber(sp.smart), total: this.$utils.formatNumber(b.total),
      })}` : base;
      // Promo series (PROMO-SERIES-SPEC D5) -- the purchased sentence, its own share.
      if (sp.purchased > 0) {
        out = `${out} ${this.$t('campaigns.toSendPurchased', { n: this.$utils.formatNumber(sp.purchased) })}`;
      }
      if (sp.silent > 0) {
        const pv = this.silentPreview;
        out = `${out} ${this.$t('campaigns.toSendSilent', {
          n: this.$utils.formatNumber(sp.silent),
          gmail: pv ? this.$utils.formatNumber(pv.gmail) : '—',
          yahoo: pv ? this.$utils.formatNumber(pv.yahoo) : '—',
        })}`;
      }
      return out;
    },

    // Fork (60-day opens, SIXTY-DAY-OPENS-SPEC D4) -- the switch shows where Smart Sending's does, on
    // a saved campaign; editable while draft or paused only (a scheduled one shows it disabled).
    showSilentSkip() {
      return this.showSmartSending && this.isEditing;
    },

    // The preview's key: the campaign id and its stored update time while the form's switch is on
    // over a draft or scheduled broadcast (null otherwise -- no request).
    silentPreviewKey() {
      const d = this.data;
      if (!this.showSilentSkip || this.form.silentSkip !== true || !d || !d.id || d.evergreen
        || (d.status !== 'draft' && d.status !== 'scheduled')) {
        return null;
      }
      // Audience select (AUDIENCE-SELECT-SPEC D4) -- the form's audience / language overrides are part
      // of the key, so a change re-asks with them.
      const q = this.audienceQuery;
      return `${d.id}:${d.updatedAt || ''}${q ? `:${q.audience}:${q.lang || ''}` : ''}`;
    },

    silentSkipEditable() {
      const s = this.data && this.data.status;
      return this.canEdit && (s === 'draft' || s === 'paused');
    },

    // The Smart Sending switch as the box reads it (the form's where shown, else the stored state).
    smartSendingFormOn() {
      return this.showSmartSending ? this.form.smartSending !== false : smartSendingOf(this.data);
    },

    // The 60-day opens switch for the box (audience-box.mjs toSendOf's `silent`): the form's value;
    // over a STORED on the served share counts (count null), over a stored off the live preview's.
    silentArg() {
      const on = this.showSilentSkip ? this.form.silentSkip === true : silentSkipOf(this.data);
      if (!on || silentSkipOf(this.data)) {
        return { on, count: null };
      }
      const pv = this.silentPreview;
      return { on, count: pv ? pv.skipped : 0 };
    },

    // User 2026-11-29 -- the switch rows' counts (audience-box.mjs skipRowsOf), the same arguments the
    // badge is built from, so the rows add up to it.
    skipRows() {
      if (!this.isEditing) {
        return null;
      }
      return skipRowsOf(this.audienceData, {
        smartOn: this.smartSendingFormOn,
        silent: this.silentArg,
        silentLoading: !!(this.silentPreviewLoading && this.silentPreviewKey),
        purchased: this.promoPurchased,
        purchasedApplies: promoSkipApplies(this.form),
      });
    },

    // The Purchased row: only on a saved campaign whose form is a promo step 2 or 3 with tags.
    showPurchasedRow() {
      return this.showSilentSkip && promoSkipApplies(this.form);
    },

    // Fork (promo series, PROMO-SERIES-SPEC D1/D5) -- the group shows where Smart Sending's switch does.
    showPromo() {
      return this.showSmartSending;
    },

    promoEditable() {
      return promoEditableOf(this.data && this.data.status, this.canEdit, this.isNew);
    },

    promoHasCode() {
      return String(this.form.promoCode || '').trim() !== '';
    },

    promoCodeProblem() {
      return codeProblem(this.form.promoCode);
    },

    // The naming standard's hint, or the problem (2026-11-22, user: the `n/30` counter is dropped
    // from the hint; the over-length problem still names the 30-character limit).
    promoCodeMessage() {
      if (this.promoCodeProblem) {
        return this.$t(this.promoCodeProblem, { name: String(this.form.promoCode || '').trim(), max: 30 });
      }
      return this.$t('campaigns.promoCodeHelp');
    },

    promoTagsParsed() {
      return parseTags(this.form.promoTagsText);
    },

    promoTagsMessage() {
      const p = this.promoTagsParsed.problem;
      return p ? this.$t(`campaigns.promoTagsProblem.${p}`) : this.$t('campaigns.promoTagsHelp');
    },

    // "N paid orders match so far" -- on a saved campaign, once the preview has answered.
    promoOrdersText() {
      const pv = this.promoPreview;
      if (!this.isEditing || !pv || !this.promoPreviewKey) {
        return '';
      }
      return this.$t('campaigns.promoOrders', { n: this.$utils.formatNumber(pv.orders) });
    },

    promoNoteFlags() {
      return promoNotes(this.form, this.promoPreviewKey ? this.promoPreview : null);
    },

    // The preview's key (null = no request): promoSeries.mjs::previewKey.
    promoPreviewKey() {
      const k = promoPreviewKeyOf(this.data, this.form, this.showPromo && this.isEditing);
      // Audience select (AUDIENCE-SELECT-SPEC D4) -- the audience / language overrides ride along.
      const q = this.audienceQuery;
      return k && q ? `${k}:${q.audience}:${q.lang || ''}` : k;
    },

    // The box's purchased share (audience-box.mjs skipSplitOf's `purchased`): null while the form's
    // promo fields equal the stored ones (the served share), else the preview's skipped.
    promoPurchased() {
      if (!this.showPromo) {
        return null;
      }
      return purchasedArg(this.form, this.data, this.promoPreviewKey ? this.promoPreview : null);
    },

    // Fork (send retry, SEND-RETRY-SPEC D6) -- mirrors Campaigns.vue's isShortfall.
    isShortfall() {
      const d = this.data;
      return !!d && d.status === 'finished' && !d.evergreen && d.toSend > 0 && d.sent < d.toSend;
    },

    langOptions() {
      return CAMPAIGN_LANGS;
    },

    // What the in-editor preview posts as attribs -- the on-screen preheader and language,
    // not the last saved ones. Invalid raw JSON falls back to the form-owned keys only.
    previewAttribs() {
      let base = null;
      if (this.form.attribsStr && this.form.attribsStr.trim()) {
        try {
          base = JSON.parse(this.form.attribsStr);
        } catch (e) {
          base = null;
        }
      }
      return JSON.stringify(this.foldAttribs(base) || {});
    },

    canManage() {
      return this.$can('campaigns:manage_all', 'campaigns:manage');
    },

    canSend() {
      return this.$can('campaigns:send');
    },

    canEdit() {
      return this.isNew
        || this.data.status === 'draft' || this.data.status === 'scheduled' || this.data.status === 'paused';
    },

    canSchedule() {
      return (this.data.status === 'draft' || this.data.status === 'paused') && (this.form.sendLater && this.form.sendAtDate);
    },

    canUnSchedule() {
      return this.data.status === 'scheduled';
    },

    // Fork (campaign review, D12/D13).
    reviewEnabled() {
      return !!this.serverConfig.review_enabled;
    },

    // not-inspected | inspecting | pass | blocked | edited | failed -- from the SAVED campaign's
    // latest inspection and the fork's verdict (never recomputed here).
    // The verdict the gate reads (Stage 4 finding 2): the newest COMPLETE review of the CURRENT
    // bundle hash when there is one (`gate`), else the newest row's.
    reviewVerdict() {
      const st = this.reviewState;
      if (!st) {
        return null;
      }
      return st.gate ? st.gate.verdict : st.verdict;
    },

    reviewTag() {
      const st = this.reviewState;
      const r = st && st.review;
      if (r && r.status === 'running') {
        return 'inspecting';
      }
      // A newer failed/stale row over a passing complete row of this hash: the gate passes, and so
      // does the tag.
      if (st && st.gate) {
        return st.gate.verdict && st.gate.verdict.verdict === 'pass' ? 'pass' : 'blocked';
      }
      if (!r) {
        return 'notInspected';
      }
      // Fork (NAMING-STANDARD-SPEC §4.7) -- `current` is the server's one answer (either hash; a
      // pre-release review of a renamed, unedited campaign is current), never current_hash alone.
      if (!st.current || r.status === 'stale') {
        return 'edited';
      }
      if (r.status === 'failed') {
        return 'failed';
      }
      return st.verdict && st.verdict.verdict === 'pass' ? 'pass' : 'blocked';
    },

    reviewTagLabel() {
      switch (this.reviewTag) {
        case 'inspecting': return this.$t('campaigns.review.tagInspecting');
        case 'pass': return this.$t('campaigns.review.tagPass');
        case 'blocked': return this.$t('campaigns.review.tagBlocked', { n: ((this.reviewVerdict && this.reviewVerdict.blockers) || []).length });
        case 'edited': return this.$t('campaigns.review.tagEdited');
        case 'failed': return this.$t('campaigns.review.tagFailed');
        default: return this.$t('campaigns.review.tagNotInspected');
      }
    },

    reviewTagType() {
      return {
        pass: 'is-success', blocked: 'is-danger', failed: 'is-danger', inspecting: 'is-info',
      }[this.reviewTag] || 'is-warning';
    },

    // With campaigns:send, Start/Schedule are enabled only while the tag reads pass (the server
    // gate is the control; this is the courtesy). Opt-in campaigns are never gated.
    reviewBlocksStart() {
      return this.reviewEnabled && this.data.type !== 'optin' && this.reviewTag !== 'pass';
    },

    canStart() {
      return (this.data.status === 'draft' || this.data.status === 'paused') && !this.form.sendLater;
    },

    canArchive() {
      return this.data.status !== 'cancelled' && this.data.type !== 'optin';
    },

    selectedLists() {
      if (this.selListIDs.length === 0 || !this.lists.results) {
        return [];
      }

      return this.lists.results.filter((l) => this.selListIDs.indexOf(l.id) > -1);
    },

    // The campaign API returns its lists as {id, name} ONLY -- `get-campaign` in
    // queries/campaigns.sql aggregates JSON_BUILD_OBJECT('id', …, 'name', …), with no tags. So the
    // tags have to come from the lists store, which App.vue loads with minimal=true (`SELECT *
    // FROM lists`, tags included). Resolving by id covers both a freshly-picked list and a loaded
    // campaign; deriving off form.lists directly would silently find no tags on load.
    resolvedLists() {
      const all = this.lists.results || [];
      return (this.form.lists || []).map((l) => all.find((x) => x.id === l.id) || l);
    },

    // The selected lists the loaded lists store has NO entry for. A campaign's own list objects
    // carry no tags, so a list missing from the store (created after the store loaded in a
    // long-lived tab, or archived) must never be read as "unmapped" -- that derived the default
    // From and announced a false repoint to hello@curatedfor.you (2026-10-16, campaign 207).
    unresolvedLists() {
      const all = this.lists.results || [];
      return (this.form.lists || []).filter((l) => !all.some((x) => x.id === l.id));
    },

    // Fork (media tags) -- MEDIA-TAGS-SPEC D3. The media picker's context: the derived brand
    // (the `curated` default for unmapped lists included; nothing on a derivation error) plus
    // the campaign's own Tags, lenient-normalized -- a tag failing the media-tag rule is
    // dropped, and the raw brand slug is lower-folded here.
    mediaContext() {
      const d = this.brandDerivation;
      const brand = d.error === null && d.brand ? [d.brand] : [];
      return normalizeMediaTagsLenient([...brand, ...(this.form.tags || [])]);
    },

    // Fork (official footer) -- OFFICIAL-FOOTER-SPEC D3/D9. What the builder's OfficialFooter
    // blocks resolve against: the campaign's language ('' -> en) and its derived brand,
    // lower-folded. brand is null -- the "Choose a list" placeholder -- while no list is picked
    // (the derivation alone returns the curated default for zero lists) or the derivation errors.
    // Fork (integrations EDITOR-DEFAULTS-SPEC D2/D4) -- `campaign: true` marks an editable campaign
    // (a null body_source opens with the footer pair; TemplateForm never sets it), and
    // `linkDefault` is the default link of the campaign's OWN brand (linkDefaults.mjs, from this
    // derivation and the store's health documents -- never the navbar selection). Neither changes
    // the compile.
    officialContext() {
      const d = this.brandDerivation;
      const noLists = !this.form.lists || this.form.lists.length === 0;
      const brand = noLists || d.error !== null || !d.brand ? null : String(d.brand).toLowerCase();
      return {
        lang: this.form.lang || 'en',
        brand,
        // Stage 4 S4-4 / S4b-1: only where the campaign can be saved -- an editable status AND a
        // user holding campaigns:manage -- else the inserted pair would read as unsaved changes
        // nobody can save.
        campaign: this.canEdit && this.canManage,
        linkDefault: campaignLinkDefault(brand, d.fromEmail, this.$store.state.brandHealth),
      };
    },

    // Fork (attribute picker, ATTRIBUTE-PICKER-SPEC D2): the subject and preheader offer the
    // text group, which needs no brand.
    attributeItems() {
      return attributeMenu('text').items;
    },

    // The official subset of the templates this page already fetches (GET /api/templates
    // returns body_source; no second fetch). The name rule is officialSweep.mjs's (integrations
    // BRAND-FOOTER-SPEC D6).
    officialFooters() {
      return (this.templates || [])
        .filter((t) => t.type === 'campaign_visual' && isOfficialName(t.name))
        .map((t) => ({ id: t.id, name: t.name, body_source: t.bodySource }));
    },

    // Resolve the selected lists to one brand + From pair, or to the reason it cannot be done.
    // Returns { error, brand, fromEmail, unmapped, unsettled }.
    brandDerivation() {
      const err = (error) => ({
        error, brand: null, fromEmail: null, unmapped: false, unsettled: false,
      });

      // A selected list the store has not loaded is not yet derivable: no From (so
      // syncBrandDerivation and fromToApply wait, as they do for an unloaded server config),
      // no error (nothing is blocked -- the server enforces the From on save anyway).
      if (this.lists.results && this.unresolvedLists.length > 0) {
        return {
          error: null, brand: null, fromEmail: null, unmapped: false, unsettled: true,
        };
      }

      const mapped = [];
      const halfTagged = [];

      this.resolvedLists.forEach((l) => {
        const tags = l.tags || [];
        const brandTag = tags.find((t) => t.startsWith(BRAND_TAG_PREFIX));
        const fromTag = tags.find((t) => t.startsWith(FROM_TAG_PREFIX));

        if (!brandTag && !fromTag) {
          return;
        }

        // A list carrying one tag but not the other is a misconfiguration, not an unmapped list:
        // it is how a brand ends up attributed but wrongly addressed, or vice versa.
        if (!brandTag || !fromTag) {
          halfTagged.push(l.name);
          return;
        }

        mapped.push({
          name: l.name,
          brand: brandTag.slice(BRAND_TAG_PREFIX.length),
          fromEmail: fromTag.slice(FROM_TAG_PREFIX.length),
        });
      });

      if (halfTagged.length > 0) {
        return err(this.$t('campaigns.brandFromHalfTagged', { lists: halfTagged.join(', ') }));
      }

      // No tagged list at all -> the default mapping. Not an error: the internal seed list and the
      // bounce simulator are deliberately unmapped and must keep working.
      if (mapped.length === 0) {
        return {
          error: null,
          brand: DEFAULT_BRAND,
          fromEmail: this.serverConfig.from_email,
          unmapped: true,
        };
      }

      // Multi-brand campaigns are blocked by decision, not deferred -- a cross-brand send has no
      // valid single From. Name both brands rather than silently picking the first.
      const brands = [...new Set(mapped.map((m) => m.brand))];
      if (brands.length > 1) {
        return err(this.$t('campaigns.brandFromConflict', { brands: brands.join(', ') }));
      }

      const addrs = [...new Set(mapped.map((m) => m.fromEmail))];
      if (addrs.length > 1) {
        return err(this.$t('campaigns.brandFromAddressConflict', { addresses: addrs.join(', ') }));
      }

      if (!reBrandSlug.test(brands[0])) {
        return err(this.$t('campaigns.brandFromInvalidSlug', { brand: brands[0], list: mapped[0].name }));
      }

      return {
        error: null, brand: brands[0], fromEmail: addrs[0], unmapped: false,
      };
    },

    // Blocks save/start/schedule/continue. A test send is blocked too, via onSubmit: testing with
    // an unresolvable brand proves nothing about what the audience would receive.
    isBrandBlocked() {
      return this.brandDerivation.error !== null;
    },

    // True while the derived From differs from what is STORED on the campaign — i.e. while there
    // is a repoint the user has not saved yet. Computed rather than a sticky flag so it clears
    // itself the instant a save lands (updateCampaign refreshes this.data), instead of telling
    // someone to save a change they already saved. A notice that says "not yet applied" when it
    // has been applied is the same class of lie this feature exists to remove, and it trains
    // people to ignore the one message that matters.
    //
    // Fork (persona From, PERSONA-FROM-SPEC D5) -- true only when the SYNC changed the value: the
    // form holds the derived brand From and the stored From differs (personaFrom.mjs
    // isSyncRepoint). A deliberate persona pick also differs from the stored From, and is not a
    // repoint -- it shows the senderPersona line instead.
    brandFromRepointed() {
      return this.isEditing
        && isSyncRepoint(this.data.fromEmail, this.form.fromEmail, this.brandDerivation);
    },

    brandFromMessage() {
      if (this.brandDerivation.error) {
        return this.brandDerivation.error;
      }

      if (this.brandFromRepointed) {
        return this.$t('campaigns.brandFromRepointed', {
          from: this.data.fromEmail, to: this.form.fromEmail,
        });
      }

      if (this.brandDerivation.unmapped) {
        return this.$t('campaigns.brandFromDefault', { brand: this.brandDerivation.brand });
      }

      if (this.brandDerivation.unsettled) {
        return this.$t('campaigns.brandFromUnsettled', {
          lists: this.unresolvedLists.map((l) => l.name).join(', '),
        });
      }

      const derived = this.$t('campaigns.brandFromDerived', { brand: this.brandDerivation.brand });
      if (this.senderPersonaName) {
        // b-field renders an array as one line per entry.
        return [derived, this.$t('campaigns.senderPersona', {
          name: this.senderPersonaName, address: this.senderRow.address,
        })];
      }
      return derived;
    },

    // Fork (persona From, PERSONA-FROM-SPEC D5). The derived brand's brands row (null until
    // GET /api/brands has loaded, and for a brand with no row).
    brandRow() {
      return findBrandRow(this.brands, this.brandDerivation.brand);
    },

    // The row the sender picker is built from, or null for today's read-only input: unmapped or
    // errored derivation, brands not loaded or failed, no row, or a row that disagrees with the
    // lists' from: tag.
    senderRow() {
      return pickerBrandRow(this.brandDerivation, this.brandRow, this.brandsState);
    },

    senderSelectOptions() {
      return displayOptions(this.form.fromEmail, this.senderRow);
    },

    // The persona the form's From names, or null (the brand From).
    senderPersonaName() {
      return this.senderRow ? selectedPersona(this.form.fromEmail, this.senderRow) : null;
    },

    // The add/delete controls need lists:manage_all (accessPolicy.mjs); choosing needs only the
    // ability to edit the campaign.
    canManagePersonas() {
      return canManageBrandPersonas(this.profile);
    },

    emailMessengers() {
      return ['email', ...this.serverConfig.messengers.filter((m) => m.startsWith('email-'))];
    },

    otherMessengers() {
      return this.serverConfig.messengers.filter((m) => m !== 'email' && !m.startsWith('email-'));
    },
  },

  beforeRouteLeave(to, from, next) {
    if (this.isUnsaved()) {
      // Fork (review navigation, REVIEW-NAVIGATION-SPEC §4.5): Cancel settles the navigation
      // (next(false)), so a push from the review receiver rejects and answers `declined`.
      this.$utils.confirm(this.$t('globals.messages.confirmDiscard'), () => next(true), () => next(false));
      return;
    }
    next(true);
  },

  watch: {
    // Fork (campaign action log, CAMPAIGN-ACTION-LOG-SPEC D8).
    actionsKey() {
      this.loadActions();
    },

    // Fork (60-day opens, SIXTY-DAY-OPENS-SPEC D4) -- the live preview: fetched when the form's switch
    // is on for a draft or scheduled broadcast (over a stored off for the count, over a stored on for
    // the hover's Gmail / Yahoo split), once per campaign load; re-fetched after a save (the lists or
    // language may have changed).
    silentPreviewKey: {
      immediate: true,
      handler(key) {
        if (!key || this.silentPreviewFor === key) {
          return;
        }
        this.silentPreviewFor = key;
        this.silentPreview = null;
        this.silentPreviewLoading = true;
        const { id } = this.data;
        // Audience select (AUDIENCE-SELECT-SPEC D4) -- with the form's audience / language overrides.
        this.$api.getCampaignSilentAudience(id, this.audienceQuery || {}).then((r) => {
          if (this.silentPreviewFor === key && r) {
            this.silentPreview = { skipped: Number(r.skipped) || 0, gmail: Number(r.gmail) || 0, yahoo: Number(r.yahoo) || 0 };
          }
        }).catch(() => {}).finally(() => {
          if (this.silentPreviewFor === key) {
            this.silentPreviewLoading = false;
          }
        });
      },
    },

    // Fork (audience select, AUDIENCE-SELECT-SPEC D4) -- the Send display's figures for the form's
    // audience and language, fetched (debounced) whenever they differ from the save; the last request
    // wins (a token per request, audienceSelect.mjs latest, and the key it was asked for). Back at the
    // saved values the key is null and the served fields apply at once.
    audiencePreviewKey: {
      immediate: true,
      handler(key) {
        if (this.audiencePreviewTimer) {
          clearTimeout(this.audiencePreviewTimer);
          this.audiencePreviewTimer = null;
        }
        if (!key) {
          this.audiencePreviewFor = null;
          this.audiencePreview = null;
          this.audiencePreviewLoading = false;
          return;
        }
        if (this.audiencePreviewFor === key && this.audiencePreview) {
          return;
        }
        this.audiencePreview = null;
        this.audiencePreviewFor = key;
        this.audiencePreviewLoading = true;
        if (!this.audienceRequests) {
          this.audienceRequests = latestRequest();
        }
        this.audiencePreviewTimer = setTimeout(() => {
          this.audiencePreviewTimer = null;
          const token = this.audienceRequests.start();
          const { id } = this.data;
          this.$api.getCampaignAudiencePreview(id, this.audienceQuery || {}).then((r) => {
            if (this.audienceRequests.isCurrent(token) && this.audiencePreviewFor === key && r) {
              this.audiencePreview = r;
            }
          }).catch(() => {}).finally(() => {
            if (this.audienceRequests.isCurrent(token) && this.audiencePreviewFor === key) {
              this.audiencePreviewLoading = false;
            }
          });
        }, 300);
      },
    },

    // Fork (promo series, PROMO-SERIES-SPEC D5) -- the group's live preview, fetched (after a short
    // pause in typing) whenever its key changes: the form's Code / Step / tags over a saved broadcast.
    promoPreviewKey: {
      immediate: true,
      handler(key) {
        if (this.promoPreviewTimer) {
          clearTimeout(this.promoPreviewTimer);
          this.promoPreviewTimer = null;
        }
        if (!key) {
          this.promoPreviewFor = null;
          this.promoPreview = null;
          return;
        }
        if (this.promoPreviewFor === key && this.promoPreview) {
          return;
        }
        // Stage 4 V2: the previous values' numbers are never shown for new values -- cleared as the
        // timer is armed (and the answer's owner forgotten, so returning to it refetches).
        this.promoPreview = null;
        this.promoPreviewFor = null;
        this.promoPreviewTimer = setTimeout(() => {
          this.promoPreviewTimer = null;
          this.promoPreviewFor = key;
          const { id } = this.data;
          // Audience select (AUDIENCE-SELECT-SPEC D4) -- with the form's audience / language overrides.
          this.$api.getCampaignPromoAudience(id, { ...previewQuery(this.form), ...(this.audienceQuery || {}) }).then((r) => {
            if (this.promoPreviewFor === key && r) {
              this.promoPreview = { orders: Number(r.orders) || 0, skipped: Number(r.skipped) || 0, stale: r.stale === true };
            }
          }).catch(() => {
            // A failed request leaves no answer.
            if (this.promoPreviewFor === key) {
              this.promoPreview = null;
            }
          });
        }, 400);
      },
    },

    selectedLists() {
      // Fork (journey form UX, A1.12) -- a new campaign's preselected lists (?list_id=) re-derive
      // like a user's pick; a store reload that leaves the ids as they are does not, and a stored
      // campaign's lists never do ('load').
      const ids = (ls) => (ls || []).map((l) => l.id).sort((a, b) => a - b).join(',');
      const changed = ids(this.form.lists) !== ids(this.selectedLists);
      this.setLists(this.selectedLists, this.isNew && changed ? 'preselect' : 'load');
    },

    // Fork (emoji picker): the right icons appear/disappear with canEdit; label them when they do.
    canEdit: {
      immediate: true,
      handler(on) {
        if (!on) this.emoji.open = false;
        this.$nextTick(this.labelEmojiIcons);
      },
    },

    // Re-derive on every list change, and again when the lists store finishes loading (which is
    // what carries the tags -- see the resolvedLists computed).
    brandDerivation: {
      handler() {
        this.syncBrandDerivation();
        this.syncBrandTheme();
      },
      immediate: true,
    },

    // A campaign with no lists derives the same default mapping before and after load, so
    // brandDerivation never changes and its watcher never fires. Watching the store's arrival
    // covers that case.
    'lists.results': function watchListsResults() {
      this.syncBrandDerivation();
      this.syncBrandTheme();
    },

    // Fork (persona From, PERSONA-FROM-SPEC D5) -- the brands rows are the third async arrival
    // syncBrandDerivation waits for; re-run it when the fetch settles (loaded or failed), the
    // lists.results watcher's pattern.
    brandsState() {
      this.syncBrandDerivation();
    },

    // The in-use list belongs to one brand: (re)load it when the picker's brand changes, and
    // again when a save lands (this campaign counts as a carrier of the persona it stores).
    'senderRow.slug': function watchSenderRowSlug() {
      this.loadPersonaUses();
    },

    'data.fromEmail': function watchStoredFrom() {
      this.loadPersonaUses();
    },

    // Fork (audience box). Status and buttons change together; re-measure after render.
    'data.status': function watchDataStatus() {
      this.syncAudiencePoll();
      this.$nextTick(this.syncAudienceBox);
    },

    audienceBox() {
      this.$nextTick(this.syncAudienceBox);
    },

    // The Preview button's placement follows the switch stack (syncAudienceBox).
    showSmartSending() {
      this.$nextTick(this.syncAudienceBox);
    },

    // Fork (campaign review) -- the review tag and the Inspect / disabled-Start buttons change the
    // header's button set; re-measure the audience box after render (fork survey §3).
    reviewTag() {
      this.$nextTick(this.syncAudienceBox);
    },

    reviewEnabled() {
      this.$nextTick(this.syncAudienceBox);
      this.loadReview();
    },

    // eslint-disable-next-line func-names
    'data.sendAt': function () {
      if (this.data.sendAt !== null) {
        this.form.sendLater = true;
        this.form.sendAtDate = dayjs(this.data.sendAt).toDate();
      } else {
        this.form.sendLater = false;
        this.form.sendAtDate = null;
      }
      // Fork (audience box): Start becomes Schedule (and back) with sendAt; re-measure.
      this.$nextTick(this.syncAudienceBox);
    },
  },

  mounted() {
    window.onbeforeunload = () => this.isUnsaved() || null;

    // integrations ALT-ON-INSERT-SPEC D5: the in-editor alt generation (altInsert.mjs). Not reactive
    // state: it holds timers. Its only API is the snapshot route (it never saves); its writes are the
    // open editor (applyAlts) and the form's attribs text.
    this.altInsert = createAltInsert({
      api: { generateAltsDraft: (snapshot) => this.$api.generateAltsDraft(snapshot) },
      getState: () => this.altInsertState(),
      setAttribsStr: (text) => { this.form.attribsStr = text; },
      applyAlts: (fixes) => (this.$refs.editor && typeof this.$refs.editor.applyAlts === 'function' ? this.$refs.editor.applyAlts(fixes) : null),
      toast: (num) => this.$utils.toast(this.$tc('campaigns.altsGenerated', num, { num })),
    });

    // Fill default form fields.
    this.form.fromEmail = this.serverConfig.from_email;

    // Fork (persona From, PERSONA-FROM-SPEC D5) -- the brands rows, once per page (as the list
    // form does). Until this settles a mapped campaign's From is left alone; a failure falls
    // back to the read-only brand From.
    this.$api.getBrands().then((data) => {
      this.brands = Array.isArray(data) ? data : [];
      this.brandsState = BRANDS_LOADED;
    }).catch(() => {
      this.brandsState = BRANDS_FAILED;
    });

    // New campaign.
    const { id } = this.$route.params;
    if (id === 'new') {
      this.isNew = true;

      // Fork (name guardrails, NAME-GUARDRAILS-SPEC D5) -- a NEW campaign starts with today's
      // `MM-DD-YY ` in the name (normal text); one Backspace clears it while untouched.
      this.namePrefillText = namePrefill('campaign', { today: new Date() });
      this.form.name = this.namePrefillText;

      // Fork (evergreen) -- the Campaigns list's New button carries the Automations
      // scope, pre-enabling "send to new subscribers"; still editable before save.
      if (this.$route.query.evergreen === '1') {
        this.form.evergreen = true;
      }

      if (this.$route.query.list_id) {
        // Multiple list_id query params.
        let strIds = [];
        if (typeof this.$route.query.list_id === 'object') {
          strIds = this.$route.query.list_id;
        } else {
          strIds = [this.$route.query.list_id];
        }

        this.selListIDs = strIds.map((v) => parseInt(v, 10));
      }

      // Fork (campaign lists, D5) -- the one-brand preselect, once, after the lists and scope load.
      this.afterListsLoaded(() => this.preselectOnce());
    } else {
      const intID = parseInt(id, 10);
      if (intID <= 0 || Number.isNaN(intID)) {
        this.$utils.toast(this.$t('campaigns.invalid'));
        return;
      }

      this.isEditing = true;
    }

    // Get templates list.
    this.$api.getTemplates().then((data) => {
      if (data.length > 0) {
        if (!this.form.templateId) {
          const tpl = data.find((i) => i.isDefault === true);
          this.form.templateId = tpl.id;
        }
      }
    });

    // Fetch campaign.
    if (this.isEditing) {
      this.getCampaign(id).then(() => {
        if (this.$route.hash !== '') {
          this.activeTab = this.$route.hash.replace('#', '');
        }
        this.loadedAt = Date.now();
        // Fork (campaign review): the inspection state of the saved campaign.
        this.loadReview();
        // Editor mounts on data.id; offer the stash once it exists.
        this.$nextTick(() => this.offerDraftRestore());
        // Fork (review navigation): a `?select=` deep link, once the campaign and editor are in.
        this.$nextTick(() => this.consumeSelectOnLoad());
      });
    } else {
      this.form.messenger = 'email';
    }

    this.$nextTick(() => {
      this.$refs.focus.focus();
    });

    this.$events.$on('campaign.update', () => {
      this.onSubmit('update');
    });

    // Fork (session expiry): the api interceptor dispatches this before redirecting to login.
    window.addEventListener('listmonk:session-expired', this.stashDraft);

    // Fork (audience box): the button and tab-strip sizes it follows change with the viewport.
    window.addEventListener('resize', this.syncAudienceBox);

    // Fork (campaign review, D11): re-read the inspection when the admin comes back to this tab.
    window.addEventListener('focus', this.onReviewFocus);

    // Fork (review navigation): the receiver's in-page select (App.vue, §4.5).
    this.$events.$on('review.select', this.onReviewSelect);

    // Fork (review navigation, 2026-10-11): a page the Inspect window opened as its new-tab
    // fallback (`?select=` or, REVIEW-LOCATIONS-SPEC D6, `?target=`; window.opener = that window) tells it that THIS tab is now its
    // editor, so the next click selects here instead of opening another tab (the admin tab
    // that clicked Inspect was closed, discarded by the browser, or navigated away). The
    // campaign is not loaded yet at mount: the id comes from the route.
    if (this.selectOnLoad && openerReachable(window.opener, window.location.origin)) {
      this.postReviewOpener(window.opener, parseInt(this.$route.params.id, 10));
    }
  },

  beforeDestroy() {
    if (this.altInsert) {
      this.altInsert.destroy();
      this.altInsert = null;
    }
    this.$events.$off('review.select', this.onReviewSelect);
    clearTimeout(this.selectPollID);
    this.$events.$off('campaign.update');
    window.removeEventListener('listmonk:session-expired', this.stashDraft);
    window.removeEventListener('resize', this.syncAudienceBox);
    window.removeEventListener('focus', this.onReviewFocus);
    clearInterval(this.audiencePollID);
    clearInterval(this.reviewPollID);
  },
});
</script>
