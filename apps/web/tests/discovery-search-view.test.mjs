import assert from 'node:assert/strict';
import test from 'node:test';
import { discoveryFacetState } from '../src/lib/discovery-search-view.ts';

test('result badges mark only API-verified matches and nonmatches', () => {
  assert.equal(discoveryFacetState({ status: 'matched', points: 4, possible: 10 }), 'matched');
  assert.equal(discoveryFacetState({ status: 'no_verified_match', points: 0, possible: 10 }), 'not_matched');

  for (const component of [
    { status: 'not_matched', points: 0, possible: 10 },
    undefined,
    { status: 'unknown', points: 0, possible: 10 },
    { status: 'unavailable', points: 0, possible: 10 },
    { status: 'not_requested', points: 0, possible: 10 },
    { status: 'in_range', points: 5, possible: 5 },
    { status: 'near', points: 0, possible: 5 },
    { status: 'out_of_range', points: 0, possible: 5 },
    { status: 'not_assessed', points: 0, possible: 10 },
    { status: 'unexpected', points: 0, possible: 10 }
  ]) {
    assert.equal(discoveryFacetState(component), 'unknown', `status ${component?.status ?? 'missing'} must not imply a badge result`);
  }
});
