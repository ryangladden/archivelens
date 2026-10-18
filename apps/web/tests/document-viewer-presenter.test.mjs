import assert from 'node:assert/strict';
import { test } from 'node:test';

import { ApiError } from '../src/lib/api.ts';
import { loadDocumentViewerData } from '../src/lib/document-viewer-presenter.ts';

const document = {
  id: 'document-1', permission: 'edit', declared_mime_type: 'application/pdf',
  artifact_processing_state: 'succeeded', transcription_processing_state: 'succeeded',
  normalization_processing_state: 'succeeded', segmentation_processing_state: 'succeeded'
};
const page = { page_number: 1, url: '/preview/1', expires_at: 'later' };
const transcription = { id: 'transcription-1', normalization_version_id: 'normalization-1', spans: [] };
const suggestion = { id: 'suggestion-1', state: 'proposed' };
const lineDraft = { id: 'draft-1', state: 'ready' };

function dependencies(overrides = {}) {
  return {
    getDocument: async () => document,
    getProcessing: async () => ({ items: [] }),
    getPages: async () => ({ items: [page] }),
    getArtifact: async () => ({ url: '/original', expires_at: 'later' }),
    getTranscription: async () => transcription,
    getSuggestions: async () => ({ items: [suggestion] }),
    getLineDrafts: async () => ({ items: [lineDraft] }),
    ...overrides
  };
}

test('viewer presenter loads only the data required by completed visual processing', async () => {
  const calls = [];
  const result = await loadDocumentViewerData('document-1', dependencies({
    getDocument: async (id) => { calls.push(['document', id]); return document; },
    getPages: async (id) => { calls.push(['pages', id]); return { items: [page] }; },
    getArtifact: async (...args) => { calls.push(['artifact', ...args]); return { url: '/original', expires_at: 'later' }; },
    getTranscription: async (id) => { calls.push(['transcription', id]); return transcription; },
    getSuggestions: async (id) => { calls.push(['suggestions', id]); return { items: [suggestion] }; },
    getLineDrafts: async (id) => { calls.push(['drafts', id]); return { items: [lineDraft] }; }
  }));

  assert.equal(result.document, document);
  assert.deepEqual(result.previewPages, [page]);
  assert.deepEqual(result.suggestions, [suggestion]);
  assert.deepEqual(result.lineOCRDrafts, [lineDraft]);
  assert.equal(result.previewError, '');
  assert.ok(calls.some(([name]) => name === 'pages'));
  assert.ok(calls.some(([name]) => name === 'suggestions'));
  assert.ok(calls.some(([name]) => name === 'drafts'));
  assert.ok(!calls.some((call) => call[0] === 'artifact' && ['continuous_html', 'pdf'].includes(call[2])));
});

test('viewer presenter resolves continuous documents before attempting PDF fallback', async () => {
  const calls = [];
  const result = await loadDocumentViewerData('document-1', dependencies({
    getPages: async () => ({ items: [] }),
    getArtifact: async (_id, kind) => {
      calls.push(kind);
      if (kind === 'continuous_html') return { url: '/continuous', expires_at: 'later' };
      return { url: '/original', expires_at: 'later' };
    },
    getTranscription: async () => null
  }));

  assert.equal(result.continuousHtmlUrl, '/continuous');
  assert.equal(result.pdfUrl, '');
  assert.ok(!calls.includes('pdf'));
});

test('viewer presenter treats missing optional artifacts as absent and surfaces other failures safely', async () => {
  const result = await loadDocumentViewerData('document-1', dependencies({
    getPages: async () => { throw new Error('preview dependency detail'); },
    getArtifact: async (_id, kind) => {
      if (kind === 'original' || kind === 'continuous_html' || kind === 'pdf') throw new ApiError('Not found.', 404);
      throw new Error('unexpected artifact request');
    },
    getTranscription: async () => transcription,
    getSuggestions: async () => { throw new Error('suggestion dependency detail'); },
    getLineDrafts: async () => { throw new Error('draft dependency detail'); }
  }));

  assert.equal(result.previewPages, null);
  assert.match(result.previewError, /could not be loaded/i);
  assert.equal(result.originalSourceError, '');
  assert.equal(result.continuousHtmlUrl, '');
  assert.equal(result.pdfUrl, '');
  assert.match(result.suggestionsError, /could not be loaded/i);
  assert.doesNotMatch(result.suggestionsError, /dependency detail/);
  assert.match(result.lineDraftsError, /could not be loaded/i);
  assert.doesNotMatch(result.lineDraftsError, /dependency detail/);
});

test('viewer presenter surfaces transcription load failures without exposing dependency details', async () => {
  const result = await loadDocumentViewerData('document-1', dependencies({
    getTranscription: async () => { throw new Error('transcription dependency detail'); }
  }));

  assert.equal(result.transcription, null);
  assert.match(result.transcriptionError, /could not be loaded/i);
  assert.doesNotMatch(result.transcriptionError, /dependency detail/);
  assert.deepEqual(result.suggestions, []);
});

test('viewer presenter skips processing details and OCR drafts when their conditions do not apply', async () => {
  const limitedDocument = {
    ...document, permission: 'read', artifact_processing_state: 'pending',
    transcription_processing_state: 'pending', normalization_processing_state: 'pending'
  };
  const calls = [];
  const result = await loadDocumentViewerData('document-1', dependencies({
    getDocument: async () => limitedDocument,
    getProcessing: async () => { calls.push('processing'); return { items: [] }; },
    getPages: async () => { calls.push('pages'); return { items: [] }; },
    getLineDrafts: async () => { calls.push('drafts'); return { items: [] }; }
  }));

  assert.equal(result.document, limitedDocument);
  assert.deepEqual(calls, []);
});

test('viewer presenter loads failure details and records a safe lookup error', async () => {
  const failedDocument = { ...document, artifact_processing_state: 'failed' };
  const result = await loadDocumentViewerData('document-1', dependencies({
    getDocument: async () => failedDocument,
    getProcessing: async () => { throw new Error('job dependency detail'); }
  }));

  assert.deepEqual(result.processingJobs, []);
  assert.match(result.processingLookupError, /job details could not be loaded/i);
  assert.doesNotMatch(result.processingLookupError, /job dependency detail/);
});
