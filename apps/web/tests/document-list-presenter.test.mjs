import assert from 'node:assert/strict';
import { test } from 'node:test';

import { documentAuthorSummary, documentStatusLabel, loadDocumentDetails, loadDocumentList } from '../src/lib/document-list-presenter.ts';

const base = { id: 'document-1', upload_state: 'created', artifact_processing_state: 'queued', transcription_processing_state: 'queued', authors: [] };

test('document labels preserve processing-state precedence', () => {
  assert.equal(documentStatusLabel(base), 'Draft');
  assert.equal(documentStatusLabel({ ...base, upload_state: 'pending' }), 'Uploading');
  assert.equal(documentStatusLabel({ ...base, upload_state: 'uploaded' }), 'Processing');
  assert.equal(documentStatusLabel({ ...base, artifact_processing_state: 'succeeded' }), 'Awaiting transcription');
  assert.equal(documentStatusLabel({ ...base, artifact_processing_state: 'succeeded', transcription_processing_state: 'succeeded' }), 'Transcribed');
  assert.equal(documentStatusLabel({ ...base, artifact_processing_state: 'succeeded', transcription_processing_state: 'waiting' }), 'Ready');
  assert.equal(documentStatusLabel({ ...base, artifact_processing_state: 'failed', transcription_processing_state: 'succeeded' }), 'Needs attention');
});

test('author summary preserves empty, single, and multiple labels', () => {
  const ada = { id: 'person-1', first_name: 'Ada', last_name: 'Lovelace' };
  assert.equal(documentAuthorSummary(base), 'No authors assigned');
  assert.equal(documentAuthorSummary({ ...base, authors: [ada] }), 'Ada Lovelace');
  assert.equal(documentAuthorSummary({ ...base, authors: [ada, { ...ada, id: 'person-2' }] }), 'Ada Lovelace and 1 more');
});

test('document list loads thumbnails and each available author portrait once', async () => {
  const calls = [];
  const author = { id: 'person-1', first_name: 'Ada', last_name: 'Lovelace', portrait_state: 'available' };
  const items = [{ ...base, authors: [author] }, { ...base, id: 'document-2', authors: [author] }];
  const page = { items, page: 2, limit: 20, total: 40, total_pages: 2 };
  const result = await loadDocumentList(2, 20, {
    list: async (...args) => { calls.push(['list', ...args]); return page; },
    artifact: async (...args) => { calls.push(['artifact', ...args]); return { url: `/${args[0]}` }; },
    portrait: async (...args) => { calls.push(['portrait', ...args]); return { url: '/portrait' }; }
  });
  assert.equal(result.page, page);
  assert.deepEqual(result.thumbnailUrls, { 'document-1': '/document-1', 'document-2': '/document-2' });
  assert.deepEqual(result.authorPortraitUrls, { 'person-1': '/portrait' });
  assert.deepEqual(calls, [
    ['list', 2, 20], ['artifact', 'document-1', 'thumbnail'], ['artifact', 'document-2', 'thumbnail'],
    ['portrait', 'person-1', 'thumbnail']
  ]);
});

test('missing preview assets do not discard the document list', async () => {
  const page = { items: [base], page: 1, limit: 20, total: 1, total_pages: 1 };
  const result = await loadDocumentList(1, 20, {
    list: async () => page,
    artifact: async () => { throw new Error('unavailable'); },
    portrait: async () => { throw new Error('unavailable'); }
  });
  assert.equal(result.page, page);
  assert.deepEqual(result.thumbnailUrls, {});
});

test('search-result details fetch authorized documents and optional thumbnails and portraits', async () => {
  const calls = [];
  const author = { id: 'person-1', first_name: 'Ada', last_name: 'Lovelace', portrait_state: 'available' };
  const document = { ...base, title: 'A letter', authors: [author] };
  const result = await loadDocumentDetails(['document-1', 'document-1', 'missing'], {
    document: async (id) => {
      calls.push(['document', id]);
      if (id === 'missing') throw new Error('not available');
      return document;
    },
    artifact: async (...args) => { calls.push(['artifact', ...args]); return { url: '/thumbnail' }; },
    portrait: async (...args) => { calls.push(['portrait', ...args]); return { url: '/portrait' }; }
  });
  assert.deepEqual(Object.keys(result.documents), ['document-1']);
  assert.deepEqual(result.missingDocumentIDs, ['missing']);
  assert.deepEqual(result.thumbnailUrls, { 'document-1': '/thumbnail' });
  assert.deepEqual(result.authorPortraitUrls, { 'person-1': '/portrait' });
  assert.deepEqual(calls, [
    ['document', 'document-1'], ['document', 'missing'], ['artifact', 'document-1', 'thumbnail'], ['portrait', 'person-1', 'thumbnail']
  ]);
});

test('a list request failure propagates rather than returning an empty list', async () => {
  await assert.rejects(loadDocumentList(1, 20, {
    list: async () => { throw new Error('list unavailable'); },
    artifact: async () => ({ url: '' }), portrait: async () => ({ url: '' })
  }), /list unavailable/);
});
