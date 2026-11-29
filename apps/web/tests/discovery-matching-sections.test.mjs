import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';

const queryPage = await readFile(fileURLToPath(new URL('../src/routes/discovery/+page.svelte', import.meta.url)), 'utf8');
const documentItem = await readFile(fileURLToPath(new URL('../src/lib/DocumentListItem.svelte', import.meta.url)), 'utf8');

test('Discovery shares document-list items and presents percentages as uncalibrated evidence scores', () => {
  assert.match(queryPage, /import DocumentListItem/);
  assert.match(queryPage, /scorePercent=\{scorePercent\(card\)\}/);
  assert.match(documentItem, /\{scorePercent\}% score/);
  assert.match(documentItem, /not a probability/);
  assert.doesNotMatch(queryPage + documentItem, /Checked labels:/);
  assert.doesNotMatch(documentItem, /<span>\{badge\.label\}<\/span>/, 'facet names stay out of the visible result badges');
  assert.match(documentItem, /aria-label=\{`\$\{badge\.label\}:/);
});

test('Discovery result items navigate to validated cited spans and show only bounded page numbers', () => {
  assert.match(queryPage, /discoverySpanSourceHref\(card\.document_id, firstSpan, source\)/);
  assert.match(queryPage, /pagesFor\(card\)/);
  assert.match(documentItem, /pages\.join\(', '\)/);
  assert.match(queryPage, /function cardHref\(card: DiscoveryQueryCard\)/);
});
