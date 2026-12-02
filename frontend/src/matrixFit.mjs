// Fork (page model 2, the user 2026-12-02) -- the table window fit (fitTables, every table box on
// every page: App.vue) and v-matrix-fit, on a matrix's scroll box (.table-container of the Campaign
// Matrix and the Brand Matrix). Three things, so a table behaves like one spreadsheet window:
//   1. the box ends at the bottom of the browser window (fitTarget), so the page itself never
//      scrolls and the header, toolbar and frozen rows stay on screen (style.scss also stops a
//      scroll at the box's end from carrying on into the page: overscroll-behavior contain);
//   2. the Total row (tr.bm-totals, the table's last row) is pinned to the box's bottom while the
//      table is longer than the box (style.scss: position sticky, bottom 0);
//   3. a fade over the three rows above the Total row while rows remain below, and over the three
//      rows under the frozen header once the box is scrolled (rows remain above).
// The pure rules are exported and tested (matrixFit.test.mjs); the directive only measures and
// applies them. The fades are two overlay elements beside the box (its parent is position:
// relative), pointer-events none.

// The rows a fade covers (the user: "the bottom three rows").
export const FADE_ROWS = 3;

// The most page content allowed below a box for it to be fitted: the bottom page numbers and the
// page's own padding. A box with more below it (the Brands Usage guide, the Dashboard) is left to
// its stylesheet cap -- fitting it would squeeze it to the floor.
export const MAX_BELOW = 160;
export const FIT_FLOOR = 240;

// Every table's scroll box (the user, 2026-12-02: "honor the freeze even with bottom scroll; on all
// pages"): the box ends where the window ends, less what the page shows below it, so the page itself
// never scrolls and the header, toolbar and frozen rows stay on screen. All values are document px:
// boxTop / boxBottom the box's edges, docHeight the page's full height, windowHeight the viewport's.
// Returns the max-height, or null to leave the box as the stylesheet has it.
export function fitTarget({
  boxTop, boxBottom, docHeight, windowHeight,
}) {
  const below = Math.max(0, docHeight - boxBottom);
  if (below > MAX_BELOW) {
    return null;
  }
  return Math.max(FIT_FLOOR, Math.floor(windowHeight - boxTop - below));
}

// Measures and fits one scroll box (fitTarget); true when it was fitted. The box is measured at its
// NATURAL height (its cap lifted for the measurement, inside one frame, its scroll position kept):
// measuring the capped box read the empty space a previous, smaller fit left below it as "content
// below", so a box first fitted before its rows arrived stayed that short (erinos.567: the Total row
// sat mid-screen, not at the window's bottom).
export function fitBox(el) {
  /* eslint-disable no-param-reassign */
  const { scrollTop } = el;
  el.style.maxHeight = 'none';
  const r = el.getBoundingClientRect();
  const doc = document.documentElement;
  const h = fitTarget({
    boxTop: r.top + window.scrollY,
    boxBottom: r.bottom + window.scrollY,
    docHeight: doc.scrollHeight,
    windowHeight: window.innerHeight,
  });
  el.style.maxHeight = h === null ? '' : `${h}px`;
  el.scrollTop = scrollTop;
  /* eslint-enable no-param-reassign */
  return h !== null;
}

// The scroll boxes fitTables fits: every frozen-header table box (style.scss).
export const TABLE_BOXES = '.main .table-container, .main .b-table .table-wrapper';

// Fits every table box on the page; App.vue runs it after each route change, resize and DOM update.
// A matrix box (v-matrix-fit) is fitted through its directive, which places its fades too.
export function fitTables(root = document) {
  root.querySelectorAll(TABLE_BOXES).forEach((el) => (el.matrixFit ? el.matrixFit.run() : fitBox(el)));
}

// Which fades show: top once scrolled down, bottom while rows remain below the visible part. A
// 2px tolerance absorbs sub-pixel scroll positions.
export function fadeState(scrollTop, scrollHeight, clientHeight) {
  return {
    top: scrollTop > 2,
    bottom: scrollTop + clientHeight < scrollHeight - 2,
  };
}

// Each fade's box, from the measurements (all px, relative to the scroll box's offset parent).
// head: the frozen caption + header height; totals: the pinned Total row's height (0 without one);
// row: one body row's height.
export function fadeBoxes({
  boxTop, boxLeft, clientWidth, clientHeight, head, totals, row,
}) {
  const height = Math.max(0, Math.round(row * FADE_ROWS));
  return {
    top: {
      top: boxTop + head, left: boxLeft, width: clientWidth, height,
    },
    bottom: {
      top: boxTop + clientHeight - totals - height, left: boxLeft, width: clientWidth, height,
    },
  };
}

const px = (n) => `${n}px`;

function place(fade, b, on) {
  Object.assign(fade.style, {
    top: px(b.top), left: px(b.left), width: px(b.width), height: px(b.height),
  });
  fade.classList.toggle('is-on', on);
}

// refit: also fit the box to the window (on load, resize and row changes) -- a scroll only moves the
// fades (fitting lifts the cap for a moment, which must never happen mid-scroll).
function measure(el, refit) {
  const st = el.matrixFit;
  if (!st) {
    return;
  }
  if (refit) {
    fitBox(el);
  }

  const table = el.querySelector('table');
  const caption = table ? table.querySelector(':scope > caption') : null;
  const thead = table ? table.querySelector(':scope > thead') : null;
  const totals = table ? table.querySelector('tr.bm-totals') : null;
  const firstRow = table ? table.querySelector('tbody > tr:not(.bm-totals)') : null;
  const boxes = fadeBoxes({
    boxTop: el.offsetTop,
    boxLeft: el.offsetLeft,
    clientWidth: el.clientWidth,
    clientHeight: el.clientHeight,
    head: (caption ? caption.offsetHeight : 0) + (thead ? thead.offsetHeight : 0),
    totals: totals ? totals.offsetHeight : 0,
    row: firstRow ? firstRow.offsetHeight : 0,
  });
  const on = fadeState(el.scrollTop, el.scrollHeight, el.clientHeight);
  place(st.top, boxes.top, on.top);
  place(st.bottom, boxes.bottom, on.bottom);
}

export const matrixFit = {
  inserted(el) {
    const fade = (cls) => {
      const d = document.createElement('div');
      d.className = `matrix-fade ${cls}`;
      d.setAttribute('aria-hidden', 'true');
      el.parentNode.insertBefore(d, el.nextSibling);
      return d;
    };
    const run = () => measure(el, true);
    const onScroll = () => measure(el, false);
    // eslint-disable-next-line no-param-reassign
    el.matrixFit = {
      top: fade('matrix-fade-top'), bottom: fade('matrix-fade-bottom'), run, onScroll,
    };
    el.addEventListener('scroll', onScroll, { passive: true });
    window.addEventListener('resize', run);
    run();
  },

  componentUpdated(el) {
    // After the rows re-render (data, sort, a toggle): measure once the DOM has settled.
    if (el.matrixFit) {
      window.requestAnimationFrame(el.matrixFit.run);
    }
  },

  unbind(el) {
    const st = el.matrixFit;
    if (!st) {
      return;
    }
    el.removeEventListener('scroll', st.onScroll);
    window.removeEventListener('resize', st.run);
    st.top.remove();
    st.bottom.remove();
    // eslint-disable-next-line no-param-reassign
    delete el.matrixFit;
  },
};
