// Fork (page model 2, 2026-12-02) -- every icon name the admin UI uses exists in the fork's fontello
// SUBSET (assets/icons/fontello.css). A name that is not in it renders as an empty box, silently --
// the Matrix and Health tabs, the official-template lock and the Tracked/Matched checks all did.
// To add a glyph: frontend/README.md (fontello), or the fontTools route the 2026-12-02 glyphs took
// (the comment above them in fontello.css), then mark it selected in fontello/config.json.
// Run: node --test src/iconFont.test.mjs.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';

const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8');
const css = read('./assets/icons/fontello.css');
const defined = new Set([...css.matchAll(/\.mdi-([a-z0-9-]+):before/g)].map((m) => m[1]));

// TinyMCE's own icon registry, not fontello (RichtextEditor.vue registers or names TinyMCE icons).
const TINYMCE = new Set(['sourcecode', 'code-sample', 'emoji', 'code-braces']);

function files(dir) {
  return readdirSync(new URL(dir, import.meta.url), { withFileTypes: true }).flatMap((d) => {
    if (d.isDirectory()) {
      return files(`${dir}${d.name}/`);
    }
    return /\.(vue|js|mjs)$/.test(d.name) && !d.name.endsWith('.test.mjs') ? [`${dir}${d.name}`] : [];
  });
}

test('every icon name used is defined in the fontello subset', () => {
  const missing = [];
  files('./').forEach((p) => {
    const src = read(p);
    const names = [
      ...src.matchAll(/\bicon(?:-left|-right)?="([a-z0-9-]+)"/g),
      ...src.matchAll(/\bicon: '([a-z0-9-]+)'/g),
      ...src.matchAll(/\bmdi mdi-([a-z0-9-]+)/g),
    ].map((m) => m[1]);
    names.filter((n) => !TINYMCE.has(n) && !defined.has(n)).forEach((n) => missing.push(`${p}: ${n}`));
  });
  assert.deepEqual(missing, []);
});

test('the glyphs added 2026-12-02 are defined and selected in the fontello config', () => {
  const config = JSON.parse(readFileSync(new URL('../fontello/config.json', import.meta.url), 'utf8'));
  const selected = new Set(config.glyphs.filter((g) => g.selected).map((g) => g.css));
  ['table-large', 'heart-outline', 'view-dashboard-outline', 'lock-outline', 'check', 'download', 'clock-alert-outline']
    .forEach((n) => {
      assert.ok(defined.has(n), `${n} in fontello.css`);
      assert.ok(selected.has(n), `${n} selected in fontello/config.json`);
    });
});
