import assert from 'node:assert/strict';
import { test } from 'node:test';

import { addDocumentPerson, removeDocumentPerson } from '../src/lib/document-persons-presenter.ts';

test('adding a document Person saves before refreshing', async () => {
  const calls = [];
  const result = await addDocumentPerson('person-1', 'document-1', 'author',
    async () => { calls.push('refresh'); },
    async (...args) => { calls.push(args); });

  assert.deepEqual(result, { status: 'saved' });
  assert.deepEqual(calls, [['person-1', 'document-1', 'author'], 'refresh']);
});

test('a failed association does not refresh or expose dependency details', async () => {
  let refreshed = false;
  const result = await addDocumentPerson('person-1', 'document-1', 'mention',
    async () => { refreshed = true; },
    async () => { throw new Error('private dependency detail'); });

  assert.equal(result.status, 'failed');
  assert.match(result.message, /could not be added/i);
  assert.doesNotMatch(result.message, /private dependency detail/);
  assert.equal(refreshed, false);
});

test('a successful association reports a separate refresh failure', async () => {
  const result = await addDocumentPerson('person-1', 'document-1', 'author',
    async () => { throw new Error('private dependency detail'); },
    async () => {});

  assert.equal(result.status, 'failed');
  assert.match(result.message, /Person was added, but the list could not be refreshed/);
  assert.doesNotMatch(result.message, /private dependency detail/);
});

test('removing a document Person saves before refreshing', async () => {
  const calls = [];
  const result = await removeDocumentPerson('person-1', 'document-1',
    async () => { calls.push('refresh'); },
    async (...args) => { calls.push(args); });

  assert.deepEqual(result, { status: 'saved' });
  assert.deepEqual(calls, [['person-1', 'document-1'], 'refresh']);
});

test('a failed removal does not refresh; a failed refresh does not report removal failure', async () => {
  let refreshed = false;
  const failed = await removeDocumentPerson('person-1', 'document-1',
    async () => { refreshed = true; },
    async () => { throw new Error('private dependency detail'); });
  assert.equal(failed.status, 'failed');
  assert.match(failed.message, /could not be removed/i);
  assert.equal(refreshed, false);

  const stale = await removeDocumentPerson('person-1', 'document-1',
    async () => { throw new Error('private dependency detail'); },
    async () => {});
  assert.equal(stale.status, 'failed');
  assert.match(stale.message, /Person was removed, but the list could not be refreshed/);
  assert.doesNotMatch(stale.message, /private dependency detail/);
});
