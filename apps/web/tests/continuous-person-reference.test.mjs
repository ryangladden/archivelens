import assert from 'node:assert/strict';
import { test } from 'node:test';
import { continuousReferenceRange, continuousSuggestionRange } from '../src/lib/continuous-person-reference.ts';

test('typed-document reference navigates only a unique exact normalized span and occurrence', () => {
  const span = { id: 'span', content: 'Hello Billy Brown' };
  const tag = { type: 'person', state: 'accepted', span_id: 'span', content_offset: 6, content_length: 5, source: 'user', original_text: 'Billy' };
  assert.deepEqual(continuousReferenceRange('Before. Hello Billy Brown After.', span, tag), { start: 14, end: 19 });
  assert.equal(continuousReferenceRange('Hello Billy Brown Hello Billy Brown', span, tag), null);
  assert.equal(continuousReferenceRange('Hello William Brown', span, tag), null);
  assert.equal(continuousReferenceRange('Hello Billy Brown', span, { ...tag, state: 'proposed' }), null);
  assert.deepEqual(continuousSuggestionRange('Hello Billy Brown', span, { ...tag, state: 'proposed' }), { start: 6, end: 11 });
  assert.equal(continuousReferenceRange('Hello Billy Brown', span, { ...tag, source: 'user', original_text: 'Billie' }), null);
});
