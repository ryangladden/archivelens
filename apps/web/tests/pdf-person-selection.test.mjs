import assert from 'node:assert/strict';
import { test } from 'node:test';
import { pdfPersonDraft } from '../src/lib/pdf-person-selection.ts';

const line = (id, page, text, y, normalized = text) => ({ id, page_number: page, original_transcription: text, content: normalized, source_geometry: [[.1, y], [.8, y], [.8, y + .03], [.1, y + .03]] });

test('PDF selections anchor exactly to the normalized line on the selected page', () => {
  const spans = [line('first', 1, 'Dear Billy Brown', .1), line('second', 2, 'Dear Billy Brown', .1)];
  assert.deepEqual(pdfPersonDraft(spans, 'version', 2, 'Billy', { x: .3, y: .12 }), { normalization_version_id: 'version', span_id: 'second', content_offset: 5, original_text: 'Billy' });
  assert.equal(pdfPersonDraft(spans, 'version', 2, 'Billy', { x: .3, y: .6 }), null);
  assert.equal(pdfPersonDraft(spans, 'version', 2, ' Billy', { x: .3, y: .12 }), null);
});

test('repeated names and ambiguous or changed lines are not guessed', () => {
  assert.equal(pdfPersonDraft([line('repeat', 1, 'Billy Billy', .1)], 'v', 1, 'Billy', { x: .3, y: .12 }), null);
  assert.equal(pdfPersonDraft([line('normalized', 1, 'Dear Billy', .1, 'Dear William')], 'v', 1, 'Billy', { x: .3, y: .12 }), null);
  assert.equal(pdfPersonDraft([line('a', 1, 'Dear Billy', .1), line('b', 1, 'Dear Billy', .1)], 'v', 1, 'Billy', { x: .3, y: .12 }), null);
});
