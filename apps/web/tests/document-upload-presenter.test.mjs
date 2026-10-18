import assert from 'node:assert/strict';
import { test } from 'node:test';

import { fileMIME, relativeName, selectUploadFiles, submitDocumentUpload } from '../src/lib/document-upload-presenter.ts';

const image = new File(['image'], 'page-2.jpg', { type: 'application/octet-stream' });
const document = { id: 'document-1', title: 'Letter' };
const input = { files: [image], title: 'Letter', documentType: 'letter', date: '', location: '  Denver  ', authors: [], mentions: [] };
const dependencies = (overrides = {}) => ({ create: async () => document, associate: async () => {}, upload: async () => {}, ...overrides });

test('upload selection preserves supported files and natural folder ordering', () => {
  const first = new File(['image'], 'page-10.jpg');
  const selected = selectUploadFiles([first, image], true);
  assert.deepEqual(selected.files, [image, first]);
  assert.equal(selected.error, '');
  assert.equal(fileMIME(image), 'image/jpeg');
  assert.equal(relativeName(image), 'page-2.jpg');
});

test('upload selection rejects unsupported, mixed, oversized and excessive files', () => {
  assert.match(selectUploadFiles([new File(['x'], 'bad.exe')]).error, /No supported/);
  assert.match(selectUploadFiles([image, new File(['pdf'], 'file.pdf')]).error, /one PDF or typed document/i);
  assert.match(selectUploadFiles(Array(101).fill(image)).error, /at most 100/i);
  assert.match(selectUploadFiles([new File([new Uint8Array(16 * 1024 * 1024 + 1)], 'text.md')]).error, /16 MB/i);
  const hugeImage = { name: 'huge.jpg', size: 250 * 1024 * 1024 + 1, type: 'image/jpeg' };
  assert.match(selectUploadFiles([hugeImage]).error, /250 MB/i);
});

test('upload workflow creates, associates, then uploads with the same payload and progress', async () => {
  const calls = [];
  const steps = [];
  const result = await submitDocumentUpload({ ...input, authors: [{ id: 'person-1' }], mentions: [{ id: 'person-2' }] },
    (step) => steps.push(step), dependencies({
      create: async (payload) => { calls.push(['create', payload]); return document; },
      associate: async (...args) => { calls.push(['associate', ...args]); },
      upload: async (...args) => { calls.push(['upload', ...args]); }
    }));

  assert.deepEqual(result, { status: 'uploaded', document, message: 'Letter was uploaded and queued for processing.' });
  assert.deepEqual(steps, ['Creating document record…', 'Connecting Persons…', 'Uploading source…']);
  assert.deepEqual(calls[0], ['create', {
    title: 'Letter', document_type: 'letter', medium: 'visual', date: undefined, location: 'Denver',
    original_filename: 'page-2.jpg', declared_mime_type: 'image/jpeg',
    sources: [{ filename: 'page-2.jpg', declared_mime_type: 'image/jpeg' }]
  }]);
  assert.deepEqual(calls.slice(1), [
    ['associate', 'person-1', 'document-1', 'author'], ['associate', 'person-2', 'document-1', 'mention'],
    ['upload', document, [image]]
  ]);
});

test('upload workflow rejects empty input before creating a document', async () => {
  let created = false;
  const result = await submitDocumentUpload({ ...input, files: [] }, () => {}, dependencies({ create: async () => { created = true; return document; } }));
  assert.equal(result.status, 'failed');
  assert.match(result.message, /Choose a document/i);
  assert.equal(created, false);
});

test('association failure prevents upload and returns a safe error', async () => {
  let uploaded = false;
  const result = await submitDocumentUpload({ ...input, authors: [{ id: 'person-1' }] }, () => {}, dependencies({
    associate: async () => { throw new Error('private detail'); },
    upload: async () => { uploaded = true; }
  }));
  assert.equal(result.status, 'failed');
  assert.match(result.message, /could not be completed/i);
  assert.doesNotMatch(result.message, /private detail/);
  assert.equal(uploaded, false);
});

test('upload failure does not report success', async () => {
  const result = await submitDocumentUpload(input, () => {}, dependencies({ upload: async () => { throw new Error('private detail'); } }));
  assert.equal(result.status, 'failed');
  assert.doesNotMatch(result.message, /private detail/);
});
