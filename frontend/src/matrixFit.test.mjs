// Fork (page model 2, the user 2026-12-02) -- matrixFit.mjs: the matrices' window fit, pinned Total
// row and fades. Run: node --test src/matrixFit.test.mjs.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  FADE_ROWS, fadeBoxes, fadeState, fitHeight,
} from './matrixFit.mjs'; // eslint-disable-line import/extensions

const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8');

test('the box ends at the window bottom, never below the floor', () => {
  assert.equal(fitHeight(200, 1000), 788);
  assert.equal(fitHeight(200, 1000, 0), 800);
  assert.equal(fitHeight(900, 1000), 240, 'a short window keeps a usable box');
  assert.equal(fitHeight(200.6, 1000.4), 787);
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
