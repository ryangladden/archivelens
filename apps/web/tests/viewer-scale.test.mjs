import assert from 'node:assert/strict';
import { test } from 'node:test';
import { previewStageWidth, scaledTranscriptionFontSize } from '../src/lib/viewer-scale.ts';

test('original and transcription stages share one zoom scale', () => {
  assert.equal(previewStageWidth(1), '100%');
  assert.equal(previewStageWidth(.5), '50%');
  assert.equal(previewStageWidth(2), '200%');
  assert.equal(scaledTranscriptionFontSize(1, 1), '1.125rem');
  assert.equal(scaledTranscriptionFontSize(1, .5), '0.5625rem');
  assert.equal(scaledTranscriptionFontSize(1.25, 2), '2.8125rem');
});
