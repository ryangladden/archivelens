import assert from 'node:assert/strict';
import { test } from 'node:test';

import { reviewTranscriptionSuggestion, submitTranscriptionCorrection } from '../src/lib/document-suggestion-presenter.ts';
import { ApiError } from '../src/lib/api.ts';

const draft = { spanId: 'span-1', offset: 3, originalText: 'Jon' };
const transcription = { id: 'transcription-1', spans: [] };
const suggestions = [{ id: 'suggestion-1', type: 'transcription_correction', state: 'proposed' }];
const correctionDependencies = (overrides = {}) => ({
  propose: async () => ({ id: 'suggestion-1', state: 'proposed' }),
  update: async () => ({ content: 'John', content_changed: true }),
  getTranscription: async () => transcription,
  getSuggestions: async () => ({ items: suggestions }),
  ...overrides
});

test('presenter submits a reader correction as a proposal and reloads suggestions', async () => {
  let proposal;
  const result = await submitTranscriptionCorrection({
    action: 'suggest', documentId: 'document-1', permission: 'read',
    normalizationVersionId: 'normalization-1', draft, replacement: 'John'
  }, correctionDependencies({
    propose: async (...args) => { proposal = args; return {}; }
  }));

  assert.deepEqual(proposal, ['document-1', {
    normalization_version_id: 'normalization-1', span_id: 'span-1',
    content_offset: 3, original_text: 'Jon', type: 'transcription_correction', suggested_text: 'John'
  }]);
  assert.deepEqual(result, { status: 'saved', suggestions });
});

test('presenter refuses direct text updates without edit permission', async () => {
  let called = false;
  const result = await submitTranscriptionCorrection({
    action: 'update', documentId: 'document-1', permission: 'share',
    normalizationVersionId: 'normalization-1', draft, replacement: 'John'
  }, correctionDependencies({ update: async () => { called = true; } }));

  assert.deepEqual(result, { status: 'ignored' });
  assert.equal(called, false);
});

test('presenter updates transcription and refreshes both visible data sources', async () => {
  const calls = [];
  const result = await submitTranscriptionCorrection({
    action: 'update', documentId: 'document-1', permission: 'own',
    normalizationVersionId: 'normalization-1', draft, replacement: 'John'
  }, correctionDependencies({
    update: async (...args) => { calls.push(['update', ...args]); },
    getTranscription: async (id) => { calls.push(['transcription', id]); return transcription; },
    getSuggestions: async (id) => { calls.push(['suggestions', id]); return { items: suggestions }; }
  }));

  assert.deepEqual(calls, [
    ['update', 'document-1', {
      normalization_version_id: 'normalization-1', span_id: 'span-1',
      content_offset: 3, original_text: 'Jon', replacement_text: 'John'
    }],
    ['transcription', 'document-1'],
    ['suggestions', 'document-1']
  ]);
  assert.deepEqual(result, { status: 'saved', transcription, suggestions });
});

test('presenter distinguishes a saved correction from a failed refresh', async () => {
  const result = await submitTranscriptionCorrection({
    action: 'update', documentId: 'document-1', permission: 'edit',
    normalizationVersionId: 'normalization-1', draft, replacement: 'John'
  }, correctionDependencies({ getSuggestions: async () => { throw new Error('network detail'); } }));

  assert.equal(result.status, 'saved-refresh-failed');
  assert.match(result.message, /change was saved/i);
  assert.doesNotMatch(result.message, /network detail/);
});

test('saved correction refresh failures retain a safe server request ID', async () => {
  const requestId = '00000000-0000-4000-8000-000000000001';
  const result = await submitTranscriptionCorrection({
    action: 'update', documentId: 'document-1', permission: 'edit',
    normalizationVersionId: 'normalization-1', draft, replacement: 'John'
  }, correctionDependencies({ getSuggestions: async () => {
    throw new ApiError('The request could not be completed.', 503, 'internal_error', requestId);
  } }));

  assert.equal(result.status, 'saved-refresh-failed');
  assert.match(result.message, /change was saved/i);
  assert.match(result.message, new RegExp(requestId));
});

test('presenter returns a safe failure when the correction request is rejected', async () => {
  const result = await submitTranscriptionCorrection({
    action: 'suggest', documentId: 'document-1', permission: 'read',
    normalizationVersionId: 'normalization-1', draft, replacement: 'John'
  }, correctionDependencies({ propose: async () => { throw new Error('network detail'); } }));

  assert.equal(result.status, 'failed');
  assert.match(result.message, /suggestion could not be submitted/i);
  assert.doesNotMatch(result.message, /network detail/);
});

test('presenter enforces suggestion review permission and preserves review failures', async () => {
  let called = false;
  const input = {
    documentId: 'document-1', permission: 'read', suggestion: suggestions[0], action: 'accept'
  };
  const denied = await reviewTranscriptionSuggestion(input, {
    review: async () => { called = true; },
    getTranscription: async () => transcription,
    getSuggestions: async () => ({ items: suggestions })
  });
  assert.deepEqual(denied, { status: 'ignored' });
  assert.equal(called, false);

  const failed = await reviewTranscriptionSuggestion({ ...input, permission: 'edit' }, {
    review: async () => { throw new Error('request detail'); },
    getTranscription: async () => transcription,
    getSuggestions: async () => ({ items: suggestions })
  });
  assert.equal(failed.status, 'failed');
  assert.match(failed.message, /could not be reviewed/i);
  assert.doesNotMatch(failed.message, /request detail/);
});

test('presenter reviews an allowed correction and refreshes the document view', async () => {
  const calls = [];
  const result = await reviewTranscriptionSuggestion({
    documentId: 'document-1', permission: 'edit', suggestion: suggestions[0], action: 'change', replacement: 'John'
  }, {
    review: async (...args) => { calls.push(['review', ...args]); },
    getTranscription: async (id) => { calls.push(['transcription', id]); return transcription; },
    getSuggestions: async (id) => { calls.push(['suggestions', id]); return { items: suggestions }; }
  });

  assert.deepEqual(calls, [
    ['review', 'document-1', 'suggestion-1', 'change', 'John'],
    ['transcription', 'document-1'],
    ['suggestions', 'document-1']
  ]);
  assert.deepEqual(result, { status: 'saved', transcription, suggestions });
});

test('saved review refresh failures retain a safe server request ID', async () => {
  const requestId = '00000000-0000-4000-8000-000000000002';
  const result = await reviewTranscriptionSuggestion({
    documentId: 'document-1', permission: 'edit', suggestion: suggestions[0], action: 'accept'
  }, {
    review: async () => {},
    getTranscription: async () => { throw new ApiError('The request could not be completed.', 503, 'internal_error', requestId); },
    getSuggestions: async () => ({ items: suggestions })
  });

  assert.equal(result.status, 'saved-refresh-failed');
  assert.match(result.message, /Review saved/i);
  assert.match(result.message, new RegExp(requestId));
});
