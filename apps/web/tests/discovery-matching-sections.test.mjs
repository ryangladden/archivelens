import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';

const queryPage = await readFile(fileURLToPath(new URL('../src/routes/discovery/query/+page.svelte', import.meta.url)), 'utf8');

test('matching-section card copy preserves evidence scope and score separation', () => {
  assert.match(queryPage, /Section scores rank passages separately and do not change this document’s score or rank/);
  assert.match(queryPage, /Feeling and theme labels shown together here matched this same segment/);
  assert.match(queryPage, /People and metadata remain document-level evidence/);
  assert.match(queryPage, /uncalibrated, not a probability/);
});

test('matching-section navigation and page display do not invent source anchors', () => {
  assert.match(queryPage, /discoverySpanSourceHref\(card\.document_id, section\.first_span_id, section\.source_url\)/);
  assert.match(queryPage, /\{#if section\.pages\.length\}.*?section\.pages\.join\(', '\).*?No linked page numbers are available for this segment/s);
  assert.match(queryPage, /Further non-overlapping matching sections were omitted by the display limit/);
});
