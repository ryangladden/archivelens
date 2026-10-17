import assert from 'node:assert/strict';
import { test } from 'node:test';

import { relationshipOptions } from '../src/lib/person-relationship-options.ts';

test('the shared Person relationship picker has unique, labeled choices', () => {
  const choices = relationshipOptions.flatMap(([, options]) => options);
  const values = choices.map(([value]) => value);
  assert.equal(new Set(values).size, values.length);
  assert.ok(choices.every(([value, label]) => value && label));
  for (const value of ['mother', 'daughter', 'brother', 'sister', 'sibling', 'friend']) {
    assert.ok(values.includes(value), `${value} is missing`);
  }
});
