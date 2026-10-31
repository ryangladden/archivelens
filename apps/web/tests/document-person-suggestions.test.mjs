import assert from 'node:assert/strict';
import { test } from 'node:test';
import { canonicalRelationship, matchingAuthorRelationships, nameParts, rankPersonNameMatches } from '../src/lib/document-person-suggestions.ts';

test('name suggestions rank accessible exact and close person records first', () => {
  const people = [
    { id: '1', first_name: 'Jane', last_name: 'Smyth' },
    { id: '2', first_name: 'Jane', last_name: 'Smith' },
    { id: '3', first_name: 'John', last_name: 'Smith' },
    { id: '4', first_name: 'Robert', last_name: 'Brown' }
  ];
  assert.deepEqual(rankPersonNameMatches('Jane Smith', people).map(({ id }) => id), ['2', '1']);
});

test('confirmed nicknames suggest all matching people but do not choose one automatically', () => {
  const people = [
    { id: 'william', first_name: 'William', last_name: 'Brown', aliases: ['Billy'] },
    { id: 'william-2', first_name: 'William', last_name: 'Jones', aliases: ['Billy'] },
    { id: 'robert', first_name: 'Robert', last_name: 'Smith' }
  ];
  assert.deepEqual(rankPersonNameMatches('Billy', people).map(({ id }) => id), ['william', 'william-2']);
});

test('relationship matching checks every document author', () => {
  const authors = [{ id: 'a', first_name: 'Author', last_name: 'One' }, { id: 'b', first_name: 'Author', last_name: 'Two' }];
  const relationships = {
    a: [{ id: 'r1', relationship: 'daughter', person_id: 'p1' }],
    b: [{ id: 'r2', relationship: 'wife', person_id: 'p2' }]
  };
  assert.deepEqual(matchingAuthorRelationships('my wife', authors, relationships).map((match) => [match.author.id, match.relationship.person_id]), [['b', 'p2']]);
});

test('relationship references normalize into relationship type keys', () => {
  assert.equal(canonicalRelationship('my wife'), 'wife');
  assert.equal(canonicalRelationship('my sister-in-law'), 'sister_in_law');
  assert.deepEqual(nameParts('Jane Marie Smith'), { firstName: 'Jane Marie', lastName: 'Smith' });
  assert.deepEqual(nameParts('Mary Jane Smith'), { firstName: 'Mary Jane', lastName: 'Smith' });
  assert.deepEqual(nameParts('Madonna'), { firstName: 'Madonna', lastName: '' });
  assert.deepEqual(nameParts('  Jane   Smith  '), { firstName: 'Jane', lastName: 'Smith' });
});
