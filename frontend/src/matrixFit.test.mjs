// Fork (page model 2, the user 2026-12-02) -- matrixFit.mjs: the matrices' window fit, pinned Total
// row and fades. Run: node --test src/matrixFit.test.mjs.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  FADE_ROWS, FIT_FLOOR, MAX_BELOW, TABLE_BOXES, fadeBoxes, fadeState, fitTarget,
} from './matrixFit.mjs'; // eslint-disable-line import/extensions

const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8');

test('the box ends at the window bottom less what the page shows below it, never below the floor', () => {
  // A matrix: only the page padding (24px) below the box.
  assert.equal(fitTarget({
    boxTop: 200, boxBottom: 1800, docHeight: 1824, windowHeight: 1000,
  }), 776);
  // A b-table: the bottom page numbers (50px) and the padding below the box.
  assert.equal(fitTarget({
    boxTop: 260, boxBottom: 900, docHeight: 974, windowHeight: 1000,
  }), 666);
  assert.equal(fitTarget({
    boxTop: 900, boxBottom: 1300, docHeight: 1320, windowHeight: 1000,
  }), FIT_FLOOR, 'a short window keeps a usable box');
  // A box with a section below it (the Brands Usage guide) is left alone.
  assert.equal(fitTarget({
    boxTop: 200, boxBottom: 600, docHeight: 600 + MAX_BELOW + 1, windowHeight: 1000,
  }), null);
  assert.equal(fitTarget({
    boxTop: 200, boxBottom: 600, docHeight: 600 + MAX_BELOW, windowHeight: 1000,
  }), 1000 - 200 - MAX_BELOW);
});

test('every page fits its tables; the boxes stop a scroll at their end from moving the page', () => {
  assert.match(TABLE_BOXES, /\.b-table \.table-wrapper/);
  assert.match(TABLE_BOXES, /\.main \.table-container/);
  // erinos.567 regression: a box is measured at its natural height (cap lifted), never capped --
  // otherwise a box first fitted before its rows arrived kept that short height.
  const src = read('./matrixFit.mjs');
  assert.match(src, /el\.style\.maxHeight = 'none';\n {2}const r = el\.getBoundingClientRect\(\);/);
  // A scroll only moves the fades; it never refits.
  assert.match(src, /const onScroll = \(\) => measure\(el, false\);/);
  assert.match(src, /el\.addEventListener\('scroll', onScroll/);
  const app = read('./App.vue');
  assert.match(app, /fitTables\(/);
  assert.match(read('./assets/style.scss'), /overscroll-behavior: contain;/);
});

test('fades: top once scrolled, bottom while rows remain below', () => {
  assert.deepEqual(fadeState(0, 2000, 600), { top: false, bottom: true });
  assert.deepEqual(fadeState(300, 2000, 600), { top: true, bottom: true });
  assert.deepEqual(fadeState(1400, 2000, 600), { top: true, bottom: false });
  assert.deepEqual(fadeState(1399, 2000, 600), { top: true, bottom: false }, 'sub-pixel tolerance');
  assert.deepEqual(fadeState(0, 500, 600), { top: false, bottom: false }, 'a table that fits: no fades');
});

test('the fade boxes: three rows under the frozen header and above the Total row', () => {
  assert.equal(FADE_ROWS, 3);
  const b = fadeBoxes({
    boxTop: 100, boxLeft: 10, clientWidth: 800, clientHeight: 600, head: 90, totals: 30, row: 28,
  });
  assert.deepEqual(b.top, {
    top: 190, left: 10, width: 800, height: 84,
  });
  assert.deepEqual(b.bottom, {
    top: 100 + 600 - 30 - 84, left: 10, width: 800, height: 84,
  });
  const none = fadeBoxes({
    boxTop: 0, boxLeft: 0, clientWidth: 100, clientHeight: 300, head: 40, totals: 0, row: 20,
  });
  assert.equal(none.bottom.top, 240, 'no Total row: the fade sits on the box bottom');
});

test('both matrices carry the directive on their scroll box, and no note under the table', () => {
  ['./components/CampaignMatrix.vue', './components/BrandMatrix.vue'].forEach((p) => {
    const vue = read(p);
    assert.match(vue, /<div v-matrix-fit class="table-container">/, p);
    assert.doesNotMatch(vue, /data-cy="(cm|matrix)-note"/, `${p}: the note moved to the Matrices doc page`);
  });
  assert.match(read('./main.js'), /Vue\.directive\('matrix-fit', matrixFit\);/);
  const scss = read('./assets/style.scss');
  assert.match(scss, /tr\.bm-totals td \{[^}]*position: sticky;[^}]*bottom: 0;/);
  assert.match(scss, /\.matrix-fade \{/);
});
