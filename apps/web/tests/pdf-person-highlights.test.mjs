import assert from 'node:assert/strict';
import { test } from 'node:test';
import { canOpenPdfPersonHighlight, pdfPersonMentions } from '../src/lib/pdf-person-highlights.ts';

test('read-only viewers may open accepted tags but cannot review pending suggestions', () => {
  const suggestion = { type: 'person', state: 'proposed', person_id: undefined };
  assert.equal(canOpenPdfPersonHighlight(suggestion, false), false);
  assert.equal(canOpenPdfPersonHighlight(suggestion, true), true);
  assert.equal(canOpenPdfPersonHighlight({ ...suggestion, state: 'accepted', person_id: 'person-id' }, false), true);
  assert.equal(canOpenPdfPersonHighlight({ ...suggestion, state: 'rejected' }, true), false);
});

test('PDF Person mentions require a current exact source anchor and preserve the PDF page', () => {
  const spans = [{ id: 'line', page_number: 3, original_transcription: 'Dear Mary Smith,', source_geometry: [[0, 0], [1, 0], [1, .1], [0, .1]] }];
  const suggestion = { id: 'pending', span_id: 'line', type: 'person', state: 'proposed', source_offset: 5, source_length: 10, original_text: 'Mary Smith' };
  const mentions = pdfPersonMentions(spans, [suggestion, { ...suggestion, id: 'wrong', source_offset: 0 }, { ...suggestion, id: 'rejected', state: 'rejected' }]);
  assert.equal(mentions.length, 1);
  assert.equal(mentions[0].pageNumber, 3);
  assert.equal(mentions[0].suggestion.id, 'pending');
  assert.equal(pdfPersonMentions([{ ...spans[0], original_transcription: 'Mary Smith Mary Smith' }], [{ ...suggestion, source_offset: 0 }]).length, 0);
  const tagged = { ...suggestion, id: 'manual', source: 'user', state: 'accepted', source_offset: null, source_length: null, content_offset: 5, content_length: 10 };
  assert.equal(pdfPersonMentions([{ ...spans[0], content: 'Dear Mary Smith,' }], [tagged]).length, 1);
  assert.equal(pdfPersonMentions([{ ...spans[0], content: 'Dear someone else,' }], [tagged]).length, 0);
});
