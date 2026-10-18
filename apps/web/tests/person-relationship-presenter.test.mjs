import assert from 'node:assert/strict';
import { test } from 'node:test';

import { addPersonRelationship, removePersonRelationship } from '../src/lib/person-relationship-presenter.ts';

const relationship = { id: 'relationship-1', person_id: 'person-2', portrait_state: 'available' };
const dependencies = (overrides = {}) => ({
  create: async () => {}, remove: async () => {}, list: async () => [relationship],
  portrait: async () => ({ url: '/portrait' }), ...overrides
});

test('relationship creation saves before loading relationships and portraits', async () => {
  const calls = [];
  const result = await addPersonRelationship('person-1', 'person-2', 'sibling', dependencies({
    create: async (...args) => { calls.push(args); },
    list: async (id) => { calls.push(['list', id]); return [relationship]; },
    portrait: async (...args) => { calls.push(args); return { url: '/portrait' }; }
  }));
  assert.deepEqual(calls, [['person-1', 'person-2', 'sibling'], ['list', 'person-1'], ['person-2', 'thumbnail']]);
  assert.deepEqual(result, { status: 'saved', relationships: [relationship], portraits: { 'person-2': '/portrait' } });
});

test('relationship create failure skips refresh and hides dependency details', async () => {
  let listed = false;
  const result = await addPersonRelationship('person-1', 'person-2', 'sibling', dependencies({
    create: async () => { throw new Error('private detail'); },
    list: async () => { listed = true; return []; }
  }));
  assert.equal(result.status, 'failed');
  assert.match(result.message, /could not be saved/i);
  assert.doesNotMatch(result.message, /private detail/);
  assert.equal(listed, false);
});

test('relationship refresh failure remains distinct from successful create', async () => {
  const result = await addPersonRelationship('person-1', 'person-2', 'sibling', dependencies({
    list: async () => { throw new Error('private detail'); }
  }));
  assert.equal(result.status, 'refresh-failed');
  assert.match(result.message, /relationship was saved, but the list could not be refreshed/i);
});

test('relationship removal returns refreshed state', async () => {
  const calls = [];
  const result = await removePersonRelationship('person-1', relationship, [relationship], { 'person-2': '/old' }, dependencies({
    remove: async (...args) => { calls.push(args); },
    list: async () => { calls.push('list'); return []; }
  }));
  assert.deepEqual(calls, [['person-1', 'relationship-1'], 'list']);
  assert.deepEqual(result, { status: 'saved', relationships: [], portraits: {} });
});

test('relationship removal failure preserves current state and skips refresh', async () => {
  let listed = false;
  const result = await removePersonRelationship('person-1', relationship, [relationship], { 'person-2': '/old' }, dependencies({
    remove: async () => { throw new Error('private detail'); },
    list: async () => { listed = true; return []; }
  }));
  assert.equal(result.status, 'failed');
  assert.match(result.message, /could not be removed/i);
  assert.equal(listed, false);
});

test('relationship refresh failure keeps the removed relation out of displayed state', async () => {
  const other = { id: 'relationship-2', person_id: 'person-3', portrait_state: 'available' };
  const result = await removePersonRelationship('person-1', relationship, [relationship, other],
    { 'person-2': '/old', 'person-3': '/other' }, dependencies({ list: async () => { throw new Error('private detail'); } }));
  assert.equal(result.status, 'refresh-failed');
  assert.deepEqual(result.relationships, [other]);
  assert.deepEqual(result.portraits, { 'person-3': '/other' });
  assert.match(result.message, /relationship was removed, but the list could not be refreshed/i);
});
