import assert from 'node:assert/strict';
import { test } from 'node:test';
import { isOutsideViewerPopup } from '../src/lib/viewer-popup.ts';

test('clicks outside either viewer popup dismiss it', () => {
  const page = new EventTarget();
  assert.equal(isOutsideViewerPopup([page]), true);
  assert.equal(isOutsideViewerPopup([]), true);
});

test('clicks on popup controls stay inside the popup', () => {
  const button = new EventTarget();
  const popup = Object.assign(new EventTarget(), {
    hasAttribute: (name) => name === 'data-viewer-popup'
  });
  assert.equal(isOutsideViewerPopup([button, popup, new EventTarget()]), false);
});
