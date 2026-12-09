import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { selectMinWidth, widestLabel } from './optionWidth.mjs'; // eslint-disable-line import/extensions

test('widestLabel: the widest label by the measure; 0 for none', () => {
  assert.equal(widestLabel(['All lists', 'JOYBELLE Replenish Brush On Glue', 'x'], (t) => t.length * 7), 32 * 7);
  assert.equal(widestLabel([], (t) => t.length), 0);
});

test('selectMinWidth: label + horizontal padding + borders, rounded up; missing values read 0', () => {
  const cs = {
    paddingLeft: '9.75px', paddingRight: '32.5px', borderLeftWidth: '1px', borderRightWidth: '1px',
  };
  assert.equal(selectMinWidth(180.2, cs), 225);
  assert.equal(selectMinWidth(100, {}), 100);
});

test('every page-toolbar select carries v-option-width (base-select would size it to its selection)', () => {
  ['views/Campaigns.vue', 'views/Subscribers.vue'].forEach((f) => {
    const src = readFileSync(new URL(f, import.meta.url), 'utf8');
    const toolbar = src.slice(src.indexOf('class="page-toolbar"'));
    const selects = toolbar.slice(0, toolbar.indexOf('</template>')).match(/<b-select\b[^>]*>/g) || [];
    assert.ok(selects.length > 0, f);
    selects.forEach((s) => assert.match(s, /v-option-width/, `${f}: ${s}`));
  });
});
