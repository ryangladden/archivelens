import assert from 'node:assert/strict';
import { test } from 'node:test';
import nspell from 'nspell';
import english from 'dictionary-en';
import { distinctSpellingOptions, isSpellcheckableWord } from '../src/lib/spelling-word.ts';

test('spellcheck applies only to one selected word', () => {
  assert.equal(isSpellcheckableWord('J0hn'), true);
  assert.equal(isSpellcheckableWord("O'Neill"), true);
  assert.equal(isSpellcheckableWord('two words'), false);
  assert.equal(isSpellcheckableWord('1902'), false);
  assert.equal(isSpellcheckableWord('word,'), false);
  assert.equal(isSpellcheckableWord('a'.repeat(65)), false);
});

test('English dictionary offers a correction without duplicating the selected word', () => {
  const spell = nspell(english);
  const options = distinctSpellingOptions('wrod', spell.suggest('wrod'));
  assert.ok(options.includes('word'));
  assert.deepEqual(distinctSpellingOptions('word', ['Word', 'world', 'world']), ['world']);
});
