import assert from 'node:assert/strict';
import { test } from 'node:test';

import { canReviewInlineSuggestion, canUpdateTranscription, inlineDocumentParts, inlineSuggestionParts, selectedTextMatches, selectedWordDraft, suggestionLabel, suggestionsBySpan } from '../src/lib/document-suggestions.ts';

function suggestion(id, offset, length, type = 'transcription_correction') {
  return { id, type, state: 'proposed', content_offset: offset, content_length: length };
}

test('selected word draft trims Unicode whitespace and shifts code point offset without mutating selection', () => {
  const selected = { spanId: 'span', offset: 4, originalText: ' \u2003word  ' };
  assert.deepEqual(selectedWordDraft(selected), { spanId: 'span', offset: 6, originalText: 'word' });
  assert.equal(selected.originalText, ' \u2003word  ');
  assert.equal(selectedWordDraft({ ...selected, originalText: ' \u2003  ' }), null);
});

test('suggestions are indexed per span without changing order or input', () => {
  const items = [{ ...suggestion('one', 0, 1), span_id: 'a' }, { ...suggestion('two', 0, 1), span_id: 'b' }, { ...suggestion('three', 1, 1), span_id: 'a' }];
  const lookup = suggestionsBySpan(items);
  assert.deepEqual(lookup.get('a'), [items[0], items[2]]);
  assert.deepEqual(lookup.get('b'), [items[1]]);
  assert.equal(lookup.has('missing'), false);
  assert.equal(items.length, 3);
});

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

test('person tags are independently toggled and retain orange/blue acceptance state', () => {
  const proposed = { ...suggestion('p1', 0, 3, 'person'), suggested_text: 'Ada' };
  const accepted = { ...suggestion('p2', 8, 3, 'person'), state: 'accepted', person_id: 'person-id', suggested_text: 'Ada' };
  const correction = suggestion('c1', 4, 3, 'transcription_correction');
  assert.deepEqual(inlineSuggestionParts('Ada met Ada', [proposed, accepted], true, null), [{ text: 'Ada met Ada' }]);
  const shown = inlineDocumentParts('Ada met Ada', [proposed, accepted, correction], false, null, true);
  assert.deepEqual(shown.map((part) => [part.text, part.correction?.id, part.personTags.map((tag) => tag.id)]), [
    ['Ada', undefined, ['p1']], [' met ', undefined, []], ['Ada', undefined, ['p2']]
  ]);
  assert.equal(inlineDocumentParts('Ada met Ada', [proposed, accepted], false, null, false).some((part) => part.personTags.length), false);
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
