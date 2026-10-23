import assert from 'node:assert/strict';
import { test } from 'node:test';

import { relationshipOptions, relationshipOptionsForGender } from '../src/lib/person-relationship-options.ts';

test('the shared Person relationship picker has unique, labeled choices', () => {
  const choices = relationshipOptions.flatMap(([, options]) => options);
  const values = choices.map(([value]) => value);
  assert.equal(new Set(values).size, values.length);
  assert.ok(choices.every(([value, label]) => value && label));
  for (const value of ['mother', 'daughter', 'brother', 'sister', 'sibling', 'friend']) {
    assert.ok(values.includes(value), `${value} is missing`);
  }
});

test('gendered relationship choices match the person on the current page', () => {
  const valuesFor = (gender) => relationshipOptionsForGender(gender).flatMap(([, options]) => options.map(([value]) => value));
  const male = valuesFor('male');
  const female = valuesFor('female');
  const other = valuesFor('other');
  assert.ok(male.includes('husband') && male.includes('father') && male.includes('uncle') && male.includes('brother_in_law'));
  assert.ok(!male.includes('wife') && !male.includes('mother') && !male.includes('sister_in_law'));
  assert.ok(female.includes('wife') && female.includes('mother') && female.includes('sister_in_law'));
  assert.ok(!female.includes('husband') && !female.includes('father') && !female.includes('brother_in_law'));
  assert.ok(other.includes('spouse') && other.includes('parent') && other.includes('sibling'));
  assert.ok(!other.includes('husband') && !other.includes('wife'));
  assert.equal(valuesFor('unspecified').length, relationshipOptions.flatMap(([, options]) => options).length);
});
