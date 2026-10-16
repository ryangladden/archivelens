import assert from 'node:assert/strict';
import { test } from 'node:test';

import { canReviewInlineSuggestion, canUpdateTranscription, inlineSuggestionParts, selectedTextMatches, suggestionLabel } from '../src/lib/document-suggestions.ts';

function suggestion(id, offset, length, type = 'transcription_correction') {
  return { id, type, state: 'proposed', content_offset: offset, content_length: length };
}

test('inline markers use Unicode code point offsets and hide when the toggle is off', () => {
  const items = [suggestion('one', 1, 1), suggestion('two', 3, 2)];
  assert.deepEqual(inlineSuggestionParts('A😀 B C', items, false, null), [{ text: 'A😀 B C' }]);
  assert.deepEqual(inlineSuggestionParts('A😀 B C', items, false, 'one'), [
    { text: 'A' }, { text: '😀', suggestion: items[0] }, { text: ' B C' }
  ]);
  assert.deepEqual(inlineSuggestionParts('A😀 B C', items, true, null), [
    { text: 'A' }, { text: '😀', suggestion: items[0] }, { text: ' ' },
    { text: 'B ', suggestion: items[1] }, { text: 'C' }
  ]);
});

test('selected suggestion takes priority over overlapping markers', () => {
  const items = [suggestion('first', 1, 3), suggestion('second', 2, 2), suggestion('bad', 8, 2)];
  assert.deepEqual(inlineSuggestionParts('abcdef', items, true, 'second'), [
    { text: 'ab' }, { text: 'cd', suggestion: items[1] }, { text: 'ef' }
  ]);
});

test('new corrections require an exact single-span selection', () => {
  assert.equal(selectedTextMatches('A😀 BC', 1, '😀'), true);
  assert.equal(selectedTextMatches('A😀 BC', 1, 'B'), false);
  assert.equal(selectedTextMatches('A😀 BC', 5, 'BC'), false);
  assert.equal(selectedTextMatches('A😀 BC', 0, ''), false);
});

test('suggestion type labels include Person without enabling its review', () => {
  assert.equal(suggestionLabel('transcription_correction'), 'Transcription');
  assert.equal(suggestionLabel('person'), 'Person');
  assert.equal(canReviewInlineSuggestion('read', suggestion('a', 0, 1)), false);
  assert.equal(canReviewInlineSuggestion('share', suggestion('a', 0, 1)), false);
  assert.equal(canReviewInlineSuggestion('edit', suggestion('a', 0, 1)), true);
  assert.equal(canReviewInlineSuggestion('own', suggestion('a', 0, 1)), true);
  assert.equal(canReviewInlineSuggestion('own', suggestion('a', 0, 1, 'person')), false);
  assert.equal(canReviewInlineSuggestion('own', { ...suggestion('a', 0, 1), state: 'accepted' }), false);
  assert.equal(canUpdateTranscription('read'), false);
  assert.equal(canUpdateTranscription('share'), false);
  assert.equal(canUpdateTranscription('edit'), true);
  assert.equal(canUpdateTranscription('own'), true);
});
