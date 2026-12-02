// Fork (page model, the user 2026-12-02) -- a b-table's filter caption (the blue bar) with tools at
// its right end, as the hand-built matrices draw it (the Export glyph). Buefy's b-table renders its
// `caption` prop as plain text, so the page renders its tools element elsewhere and this moves the
// element into the caption (Vue keeps patching it by reference wherever it sits). Call it from the
// page's mounted() and updated(): a caption that is re-created (its text emptied and refilled)
// gets the element back. Idempotent; never throws. Styling: style.scss `.caption-tools`.
// eslint-disable-next-line import/prefer-default-export
export function placeInCaption(tableRoot, toolsEl) {
  try {
    if (!tableRoot || !toolsEl || typeof tableRoot.querySelector !== 'function') {
      return false;
    }
    const caption = tableRoot.querySelector('table > caption');
    if (!caption) {
      return false;
    }
    if (toolsEl.parentNode !== caption) {
      caption.appendChild(toolsEl);
    }
    return true;
  } catch {
    return false;
  }
}
