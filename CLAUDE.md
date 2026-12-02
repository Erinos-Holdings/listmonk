# Claude Code notes — listmonk fork

## Admin UI conventions (the page model)

The code is the standard; `frontend/src/pageModel.test.mjs` enforces these. Extend the shared piece
instead of hand-building a variant.

- **Header:** every page's header is `<page-head>` (`frontend/src/components/PageHead.vue`): the
  title, tabs right of it via `:tabs` (never `<b-tabs>` on a page), actions in `#end`, and the
  page's filters in the default slot.
- **Filters:** a page filter is `b-field.segmented` with All first; the navbar's global filters add
  `is-global`.
- **Actions:** a page action (New, Upload, …) is `.button.page-action`; Reset filters is
  `.global-action`.
- **Tables:** every table shows the blue bar:
  `:caption="$filterCaption({ ..., allBrands: true })"`.
- **Sizes and colours:** control sizes come only from style.scss's Control model (`$control-h` /
  `$control-font`), colours from the stylesheet variables. Never set a control's height or font
  size, never hard-code a hex colour in a component, never use an inline style for size.
- **Icons:** an icon must exist in the fontello subset (`frontend/src/iconFont.test.mjs`).

Details: the "Page model" bullet in the fork section of the integrations repo's
`listmonk/LISTMONK-RUNBOOK.md`.
