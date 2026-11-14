import test from 'node:test';
import assert from 'node:assert/strict';
import { pageFromHash } from '../src/lib/viewer-pages.ts';

// The real HTTP/PostgreSQL test checks these target shapes against checked
// page links and the document GET authorization. This checks the viewer's
// existing hash interpreter, not a new Discovery navigation implementation.
test('checked taxonomy page and document fallbacks use viewer navigation', () => {
  const id = '00000000-0000-4000-8000-000000000001';
  const page = new URL(`/documents/${id}#page=2`, 'http://localhost');
  assert.equal(page.pathname, `/documents/${id}`);
  assert.equal(pageFromHash(page.hash), 2);
  const document = new URL(`/documents/${id}`, 'http://localhost');
  assert.equal(document.pathname, page.pathname);
  assert.equal(pageFromHash(document.hash), null);
});
