// Fork (integrations listmonk/DOCS-ASK-V2-SPEC §3.1) -- writes dist/docs-corpus.json, the in-app
// corpus of "Ask the docs", after `vite build` (the `build` npm script). The builder is the pure
// src/docsCorpus.mjs; this script only reads its inputs and writes the file. A help key with no
// APP_SCREENS row throws -- the build fails until it is placed.
import { readFileSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { buildCorpus, serialiseCorpus, translator } from '../src/docsCorpus.mjs';
import { seriesGuide } from '../src/brandUsage.mjs';

const frontend = join(dirname(fileURLToPath(import.meta.url)), '..');
const readJSON = (p) => JSON.parse(readFileSync(join(frontend, p), 'utf8'));

const en = readJSON('../i18n/en.json');
const lifecycle = readJSON('../internal/decisions/lifecycle.json');
const corpus = buildCorpus({ en, lifecycle, guide: seriesGuide(translator(en)) });
const out = join(frontend, 'dist', 'docs-corpus.json');
const bytes = serialiseCorpus(corpus);
writeFileSync(out, bytes);
console.log(`docs corpus: ${corpus.entries.length} entries, ${Buffer.byteLength(bytes)} bytes -> ${out}`);
