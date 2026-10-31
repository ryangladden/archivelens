import assert from 'node:assert/strict';
import { test } from 'node:test';
import { personMenuPosition } from '../src/lib/person-menu-position.ts';

test('Person menu opens by the highlighted name and stays in the viewport', () => {
  const view = { width: 800, height: 600 };
  const nearTop = personMenuPosition({ left: 100, right: 150, top: 70, bottom: 90 }, view, 280);
  assert.deepEqual(nearTop, { left: 100, top: 98, width: 336, maxHeight: 494 });
  const nearBottom = personMenuPosition({ left: 700, right: 760, top: 500, bottom: 520 }, view, 240);
  assert.deepEqual(nearBottom, { left: 456, top: 252, width: 336, maxHeight: 484 });
});

test('Person menu clamps horizontally and limits height on a narrow viewport', () => {
  const result = personMenuPosition({ left: 170, right: 188, top: 100, bottom: 120 }, { width: 200, height: 220 }, 300);
  assert.equal(result.left, 8);
  assert.equal(result.width, 184);
  assert.ok(result.top >= 8);
  assert.ok(result.top + result.maxHeight <= 212);
});
