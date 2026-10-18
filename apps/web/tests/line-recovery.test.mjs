import assert from 'node:assert/strict';
import { test } from 'node:test';

import { orderedLineCorners, recoveredPolygonPoints, suggestedLineAnchor } from '../src/lib/line-recovery.ts';

const box = (top, bottom) => [[20, top], [200, top + 10], [200, bottom], [20, bottom - 10]];
const selection = [[0.1, 0.45], [0.9, 0.45], [0.9, 0.5], [0.1, 0.5]];

test('corners can be clicked in any order without changing the selected area', () => {
  assert.deepEqual(orderedLineCorners([selection[2], selection[0], selection[3], selection[1]]), selection);
  assert.deepEqual(orderedLineCorners(selection.slice(0, 3)), selection.slice(0, 3));
});

test('new line is placed after the preceding OCR span', () => {
  const spans = [
    { id: 'first', source_geometry: box(100, 150) },
    { id: 'second', source_geometry: box(700, 750) }
  ];
  assert.equal(suggestedLineAnchor(spans, selection, 1000, 500), 'first');
});

test('relative recovered geometry participates in subsequent placement', () => {
  const spans = [
    { id: 'first', source_geometry: box(100, 150) },
    { id: 'recovered', source_geometry: { unit: 'relative', points: [[0.1, 0.3], [0.8, 0.3], [0.8, 0.35], [0.1, 0.35]] } },
    { id: 'last', source_geometry: box(700, 750) }
  ];
  assert.equal(suggestedLineAnchor(spans, selection, 1000, 500), 'recovered');
});

test('relative recovered geometry becomes percentage polygon coordinates', () => {
  assert.equal(recoveredPolygonPoints({
    unit: 'relative',
    points: [[0.1, 0.2], [0.9, 0.2], [0.9, 0.4], [0.1, 0.4]]
  }), '10,20 90,20 90,40 10,40');
});

test('invalid recovered geometry is not rendered', () => {
  assert.equal(recoveredPolygonPoints(null), null);
  assert.equal(recoveredPolygonPoints([[0.1, 0.2], [0.9, 0.2], [0.9, 0.4], [0.1, 0.4]]), null);
  assert.equal(recoveredPolygonPoints({ unit: 'pixels', points: [[0, 0], [1, 0], [1, 1], [0, 1]] }), null);
  assert.equal(recoveredPolygonPoints({ unit: 'relative', points: [[0, 0], [1, 0], [1, 1]] }), null);
  assert.equal(recoveredPolygonPoints({ unit: 'relative', points: [[0, 0], [1, 0], [1, 1], [0, 2]] }), null);
  assert.equal(recoveredPolygonPoints({ unit: 'relative', points: [[0, 0], [1, 0], [1, 1], ['0', 1]] }), null);
});

test('incomplete selection or unavailable geometry defaults to start of page', () => {
  assert.equal(suggestedLineAnchor([{ id: 'plain' }], selection, 1000, 500), '');
  assert.equal(suggestedLineAnchor([{ id: 'plain' }], selection.slice(0, 3), 1000, 500), '');
});
