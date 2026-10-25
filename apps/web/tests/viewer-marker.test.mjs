import assert from 'node:assert/strict';
import { test } from 'node:test';

import { findViewerMarker } from '../src/lib/viewer-marker.ts';

test('viewer navigation compares untrusted IDs as values, never CSS syntax', () => {
  const hostile = 'id"] * [data-span-id="other';
  const marker = { getAttribute: (name) => name === 'data-span-id' ? hostile : null };
  const selectors = [];
  const root = {
    querySelectorAll(selector) {
      selectors.push(selector);
      return [marker];
    }
  };
  assert.equal(findViewerMarker(root, 'span-id', hostile), marker);
  assert.deepEqual(selectors, ['[data-span-id]']);
  assert.equal(findViewerMarker(root, 'span-id', 'missing'), null);
  assert.equal(findViewerMarker(null, 'span-id', hostile), null);
  assert.equal(findViewerMarker(root, 'suggestion-id', ''), null);
});
