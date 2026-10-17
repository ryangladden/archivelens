import assert from 'node:assert/strict';
import { test } from 'node:test';
import { clampPage, pageFromHash, pageHash } from '../src/lib/viewer-pages.ts';

test('document page links use one-based numbers and accept zero-based short links', () => {
  assert.equal(pageHash(5), '#page=5');
  assert.equal(pageFromHash('#page=5'), 5);
  assert.equal(pageFromHash('#0'), 1);
  assert.equal(pageFromHash('#5'), 6);
  for (const invalid of ['', '#page=0', '#page=-2', '#page=abc', '#page=2junk', '#page=999999999999999999999999', '#x=5']) {
    assert.equal(pageFromHash(invalid), null);
  }
  assert.equal(clampPage(9, 5), 5);
  assert.equal(clampPage(-1, 5), 1);
});
