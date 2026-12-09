// Fork (the user, 2026-12-09) -- v-option-width: a toolbar select keeps its native width (its
// WIDEST option) when the browser draws it with appearance: base-select (style.scss, .page-toolbar).
// base-select sizes a select to its SELECTED option instead, which narrowed the Campaigns
// "All lists" box. The directive sets the select's min-width to the widest option label plus the
// select's own padding and borders. A no-op where base-select is unsupported (the native box
// already sizes itself). Goes on a <b-select> (its root holds the <select>) or a bare <select>.

// The widest of the labels by the given measure (pure; optionWidth.test.mjs).
export function widestLabel(labels, measure) {
  return labels.reduce((max, label) => Math.max(max, measure(label)), 0);
}

// The min-width (px, rounded up) for a select: the widest label plus its horizontal padding and
// borders (pure; the computed-style values arrive as CSS px strings).
export function selectMinWidth(labelWidth, cs) {
  const px = (v) => parseFloat(v) || 0;
  return Math.ceil(labelWidth + px(cs.paddingLeft) + px(cs.paddingRight)
    + px(cs.borderLeftWidth) + px(cs.borderRightWidth));
}

let canvas = null;

function fit(el) {
  if (typeof CSS === 'undefined' || !CSS.supports('appearance', 'base-select')) return;
  const select = el.tagName === 'SELECT' ? el : el.querySelector('select');
  if (!select) return;
  const cs = window.getComputedStyle(select);
  canvas = canvas || document.createElement('canvas');
  const ctx = canvas.getContext('2d');
  ctx.font = `${cs.fontStyle} ${cs.fontWeight} ${cs.fontSize} ${cs.fontFamily}`;
  const widest = widestLabel([...select.options].map((o) => o.text), (t) => ctx.measureText(t).width);
  select.style.minWidth = `${selectMinWidth(widest, cs)}px`;
}

export default {
  inserted(el) {
    fit(el);
    // Measured again once the web fonts load (a first pass may use the fallback font).
    if (document.fonts && document.fonts.ready) document.fonts.ready.then(() => fit(el));
  },
  // The options can arrive later (the brand's lists load after the page).
  componentUpdated(el) {
    fit(el);
  },
};
