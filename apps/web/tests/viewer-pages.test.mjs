import assert from 'node:assert/strict';
import { test } from 'node:test';
import { clampPage, pageAspect, pageAtViewportAnchor, pageFromHash, pageHash } from '../src/lib/viewer-pages.ts';

test('page aspect uses measured page, selected page, then a safe preview fallback', () => {
  const sizes = { 1: { width: 800, height: 1000 }, 2: { width: 900, height: 1200 } };
  assert.equal(pageAspect(2, 1, sizes, { width: 0, height: 0 }), '900 / 1200');
  assert.equal(pageAspect(3, 1, sizes, { width: 0, height: 0 }), '800 / 1000');
  assert.equal(pageAspect(3, 3, {}, { width: 0, height: 0 }), '3 / 4');
});

test('continuous viewer selects the page at the reading anchor before the old page disappears', () => {
  const pages = [{ pageNumber: 1, top: -580 }, { pageNumber: 2, top: 360 }];
  assert.equal(pageAtViewportAnchor(pages, 0, 800), 2);
  assert.equal(pageAtViewportAnchor([{ ...pages[0], top: -560 }, { ...pages[1], top: 390 }], 0, 800), 1);
  assert.equal(pageAtViewportAnchor(pages, 100, 800), 2);
  assert.equal(pageAtViewportAnchor(pages, 0, 0), 1);
  assert.equal(pageAtViewportAnchor([], 0, 800), null);
});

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
