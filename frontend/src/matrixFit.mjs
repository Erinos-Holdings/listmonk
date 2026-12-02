// Fork (page model 2, the user 2026-12-02) -- v-matrix-fit, on a matrix's scroll box (.table-container
// of the Campaign Matrix and the Brand Matrix). Three things, so the matrix behaves like one
// spreadsheet window on the screen:
//   1. the box ends at the bottom of the browser window (max-height from its own top), so the page
//      itself never scrolls and the box's frozen rows stay on screen;
//   2. the Total row (tr.bm-totals, the table's last row) is pinned to the box's bottom while the
//      table is longer than the box (style.scss: position sticky, bottom 0);
//   3. a fade over the three rows above the Total row while rows remain below, and over the three
//      rows under the frozen header once the box is scrolled (rows remain above).
// The pure rules are exported and tested (matrixFit.test.mjs); the directive only measures and
// applies them. The fades are two overlay elements beside the box (its parent is position:
// relative), pointer-events none.

// The rows a fade covers (the user: "the bottom three rows").
export const FADE_ROWS = 3;

// The box's height: from its top to the window's bottom, less a small margin; never under the floor
// (a short window still shows a usable box).
export function fitHeight(boxTop, windowHeight, margin = 12, floor = 240) {
  const h = Math.floor(windowHeight - boxTop - margin);
  return Math.max(floor, h);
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

function measure(el) {
  const st = el.matrixFit;
  if (!st) {
    return;
  }
  const top = el.getBoundingClientRect().top + window.scrollY;
  el.style.maxHeight = px(fitHeight(top, window.innerHeight)); // eslint-disable-line no-param-reassign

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
    const run = () => measure(el);
    // eslint-disable-next-line no-param-reassign
    el.matrixFit = {
      top: fade('matrix-fade-top'), bottom: fade('matrix-fade-bottom'), run,
    };
    el.addEventListener('scroll', run, { passive: true });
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
    el.removeEventListener('scroll', st.run);
    window.removeEventListener('resize', st.run);
    st.top.remove();
    st.bottom.remove();
    // eslint-disable-next-line no-param-reassign
    delete el.matrixFit;
  },
};
