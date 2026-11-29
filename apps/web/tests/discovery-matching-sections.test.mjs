import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';

const queryPage = await readFile(fileURLToPath(new URL('../src/routes/discovery/+page.svelte', import.meta.url)), 'utf8');

test('matching-section cards preserve source support and keep their copy separate from scores', () => {
  assert.match(queryPage, /Scores are points, not percentages or probabilities/);
  assert.match(queryPage, /Checked labels:/);
  assert.match(queryPage, /Other checked citations/);
  assert.match(queryPage, /complete verified nonmatch/);
  assert.match(queryPage, /missing, unknown, unavailable, or unrecognized/);
});

test('matching-section navigation and page display use only checked source URLs', () => {
  assert.match(queryPage, /discoverySpanSourceHref\(card\.document_id, firstSpan, source\)/);
  assert.match(queryPage, /\{#if section\.pages\.length\}.*?section\.pages\.join\(', '\)/s);
  assert.match(queryPage, /card\.matching_sections_truncated.*?omitted by the display limit/s);
});
