import assert from 'node:assert/strict';
import { test } from 'node:test';

import { loadPersonDetail } from '../src/lib/person-detail-presenter.ts';

const person = { id: 'person-1', portrait_state: 'available' };
const relationship = { id: 'relationship-1', person_id: 'person-2', portrait_state: 'available' };
const dependencies = (overrides = {}) => ({
  person: async () => person,
  documents: async () => [{ document_id: 'document-1', role: 'author' }],
  relationships: async () => [relationship],
  persons: async () => ({ items: [person, { id: 'person-2' }] }),
  portrait: async (id) => ({ url: `/${id}` }),
  ...overrides
});

test('person detail assembles profile data and excludes the current Person from relationship choices', async () => {
  const calls = [];
  const result = await loadPersonDetail('person-1', dependencies({
    portrait: async (...args) => { calls.push(args); return { url: `/${args[0]}` }; }
  }));
  assert.equal(result.person, person);
  assert.deepEqual(result.documents, [{ document_id: 'document-1', role: 'author' }]);
  assert.deepEqual(result.relationships, [relationship]);
  assert.deepEqual(result.persons, [{ id: 'person-2' }]);
  assert.deepEqual(result.relationshipPortraits, { 'person-2': '/person-2' });
  assert.equal(result.portrait, '/person-1');
  assert.deepEqual(calls, [['person-2', 'thumbnail'], ['person-1']]);
});

test('unavailable relationship portraits do not hide profile data', async () => {
  const result = await loadPersonDetail('person-1', dependencies({
    person: async () => ({ ...person, portrait_state: 'created' }),
    portrait: async () => { throw new Error('unavailable'); }
  }));
  assert.deepEqual(result.relationshipPortraits, {});
  assert.equal(result.portrait, '');
});

test('profile request failure propagates without loading dependent data', async () => {
  let loadedDocuments = false;
  await assert.rejects(loadPersonDetail('person-1', dependencies({
    person: async () => { throw new Error('unavailable'); },
    documents: async () => { loadedDocuments = true; return []; }
  })), /unavailable/);
  assert.equal(loadedDocuments, false);
});

test('dependent request failure propagates instead of returning partial profile data', async () => {
  await assert.rejects(loadPersonDetail('person-1', dependencies({
    relationships: async () => { throw new Error('unavailable'); }
  })), /unavailable/);
});
