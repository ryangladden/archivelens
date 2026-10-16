import nspell from 'nspell';
import affUrl from '../../node_modules/dictionary-en/index.aff?url';
import dicUrl from '../../node_modules/dictionary-en/index.dic?url';
import { distinctSpellingOptions, isSpellcheckableWord } from './spelling-word.ts';

let checkerPromise: Promise<ReturnType<typeof nspell>> | null = null;

async function dictionaryText(url: string): Promise<string> {
  const response = await fetch(url);
  if (!response.ok) throw new Error('The spelling dictionary could not be loaded.');
  return response.text();
}

function checker(): Promise<ReturnType<typeof nspell>> {
  if (!checkerPromise) {
    checkerPromise = Promise.all([dictionaryText(affUrl), dictionaryText(dicUrl)])
      .then(([aff, dic]) => nspell(aff, dic))
      .catch((error: unknown) => {
        checkerPromise = null;
        throw error;
      });
  }
  return checkerPromise;
}

export async function spellingOptions(word: string): Promise<string[]> {
  if (!isSpellcheckableWord(word)) return [];
  const spell = await checker();
  return distinctSpellingOptions(word, spell.suggest(word));
}
