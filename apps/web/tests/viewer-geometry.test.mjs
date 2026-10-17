import assert from 'node:assert/strict';
import { test } from 'node:test';
import { boundingBoxStyle } from '../src/lib/viewer-geometry.ts';

test('transcription boxes widen without moving text or changing original boxes', () => {
  const points = [[10, 20], [30, 30]];
  assert.equal(boundingBoxStyle(points, 100, 100), 'left:10%;top:20%;width:20%;height:10%;');
  assert.equal(boundingBoxStyle(points, 100, 100, .06), 'left:10%;top:20%;width:26%;height:10%;');
  assert.equal(boundingBoxStyle([[95, 20], [99, 30]], 100, 100, .06), 'left:95%;top:20%;width:5%;height:10%;');
});

test('relative boxes scale per page and invalid geometry is ignored', () => {
  assert.equal(boundingBoxStyle({ unit: 'relative', points: [[.1, .2], [.3, .3]] }, 200, 300),
    'left:10%;top:20%;width:20%;height:10%;');
  assert.equal(boundingBoxStyle(null, 100, 100), '');
  assert.equal(boundingBoxStyle([[10, 20]], 0, 100), '');
});
