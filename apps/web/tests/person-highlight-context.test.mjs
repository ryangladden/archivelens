import assert from 'node:assert/strict';
import { test } from 'node:test';
import { personHighlightDraft } from '../src/lib/person-highlight-context.ts';

const span = { id: 'line', normalized_content: 'Dear Billy Brown', content: 'Dear Billy Brown' };
const suggestion = { id: 'tag', type: 'person', state: 'proposed', source: 'machine', span_id: 'line', content_offset: 5, content_length: 5, original_text: 'Billy' };

test('right-clicking a Person highlight anchors to the current normalized text', () => {
  assert.deepEqual(personHighlightDraft(suggestion, span), { spanId: 'line', offset: 5, originalText: 'Billy' });
  assert.equal(personHighlightDraft({ ...suggestion, state: 'rejected' }, span), null);
  assert.equal(personHighlightDraft({ ...suggestion, span_id: 'other' }, span), null);
  assert.equal(personHighlightDraft({ ...suggestion, content_offset: 100 }, span), null);
  assert.equal(personHighlightDraft({ ...suggestion, content_length: 0 }, span), null);
  assert.equal(personHighlightDraft({ ...suggestion, source: 'user', original_text: 'Billie' }, span), null);
});
