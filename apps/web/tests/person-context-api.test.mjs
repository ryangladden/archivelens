import assert from 'node:assert/strict';
import { test } from 'node:test';
import { ApiError, clearPersonSelf, setPersonRelationshipToYou, setPersonSelf } from '../src/lib/api.ts';

const id = '00000000-0000-4000-8000-000000000001';
test('private self and direct relationship edits use scoped Person routes', async (t) => {
  const calls = [];
  let denied = false;
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    calls.push([path, init.method, init.body && JSON.parse(init.body)]);
    assert.equal(init.credentials, 'include');
    if (denied) return Response.json({ error: { code: 'invalid_person', message: 'Person details are invalid.' } }, { status: 422 });
    return Response.json({ id, is_self: init.method === 'PUT' && path.endsWith('/self'), relationship_to_you: '' });
  });
  assert.equal((await setPersonSelf(id)).is_self, true);
  assert.equal((await clearPersonSelf(id)).is_self, false);
  assert.equal((await setPersonRelationshipToYou(id, '')).relationship_to_you, '');
  assert.deepEqual(calls, [
    [`/api/v1/persons/${id}/self`, 'PUT', undefined],
    [`/api/v1/persons/${id}/self`, 'DELETE', undefined],
    [`/api/v1/persons/${id}/relationship-to-you`, 'PUT', { relationship_to_you: '' }]
  ]);
  denied = true;
  await assert.rejects(setPersonRelationshipToYou(id, 'self'), (error) => error instanceof ApiError && error.status === 422);
});
