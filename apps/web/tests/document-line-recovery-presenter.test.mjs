import assert from 'node:assert/strict';
import { test } from 'node:test';

import { addRecoveredLine, lineDraftReviewStatus, loadLineOCRDrafts, removeLineOCRDraft, requestLineTranscription } from '../src/lib/document-line-recovery-presenter.ts';

const draft = {
  id: 'draft-1', transcription_version_id: 'transcription-1', page_number: 2,
  polygon: [[0.1, 0.2], [0.8, 0.2], [0.8, 0.3], [0.1, 0.3]], state: 'ready', text: 'Recovered line'
};
const points = [[0.8, 0.3], [0.1, 0.2], [0.8, 0.2], [0.1, 0.3]];

test('line presenter loads drafts and maps load failures to a safe message', async () => {
  assert.deepEqual(await loadLineOCRDrafts('document-1', { getDrafts: async () => ({ items: [draft] }), deleteDraft: async () => {} }), {
    status: 'success', drafts: [draft]
  });
  const failed = await loadLineOCRDrafts('document-1', { getDrafts: async () => { throw new Error('dependency detail'); }, deleteDraft: async () => {} });
  assert.equal(failed.status, 'failed');
  assert.match(failed.message, /could not be loaded/i);
  assert.doesNotMatch(failed.message, /dependency detail/);
});

test('line presenter removes a draft from the view model only after delete succeeds', async () => {
  let deleted = false;
  const dependencies = { getDrafts: async () => ({ items: [] }), deleteDraft: async () => { deleted = true; } };
  const result = await removeLineOCRDraft('document-1', 'draft-1', [draft], dependencies);
  assert.equal(deleted, true);
  assert.deepEqual(result, { status: 'success', drafts: [] });

  const failed = await removeLineOCRDraft('document-1', 'draft-1', [draft], {
    ...dependencies, deleteDraft: async () => { throw new Error('dependency detail'); }
  });
  assert.equal(failed.status, 'failed');
  assert.deepEqual(failed.status === 'failed' ? failed.message : '', 'The draft could not be removed.');
});

test('line presenter orders selected corners and rejects a response for a stale transcription', async () => {
  let call;
  const result = await requestLineTranscription({
    documentId: 'document-1', transcriptionId: 'transcription-1', pageNumber: 2, points
  }, { preview: async (...args) => { call = args; return draft; } });

  assert.deepEqual(call, ['document-1', 2, draft.polygon]);
  assert.deepEqual(result, { status: 'success', draft });

  const stale = await requestLineTranscription({
    documentId: 'document-1', transcriptionId: 'new-transcription', pageNumber: 2, points
  }, { preview: async () => draft });
  assert.deepEqual(stale, {
    status: 'failed', message: 'The document changed while this line was being transcribed. Reload the document before continuing.'
  });
  assert.deepEqual(await requestLineTranscription({
    documentId: 'document-1', transcriptionId: 'transcription-1', pageNumber: 2, points: points.slice(0, 3)
  }), { status: 'ignored' });
});

test('line presenter classifies drafts before the view enters review mode', () => {
  assert.equal(lineDraftReviewStatus(draft, 'transcription-1'), 'ready');
  assert.equal(lineDraftReviewStatus({ ...draft, state: 'running' }, 'transcription-1'), 'not-ready');
  assert.equal(lineDraftReviewStatus(draft, 'transcription-2'), 'stale');
});

test('line presenter saves normalized content, preserves the response message, and refreshes document data', async () => {
  const calls = [];
  const document = { id: 'document-1', title: 'Letter' };
  const transcription = { id: 'transcription-1', spans: [] };
  const result = await addRecoveredLine({
    documentId: 'document-1', transcriptionId: 'transcription-1', pageNumber: 2,
    points, content: '  Recovered line  ', afterSpanId: 'span-1', draftId: 'draft-1'
  }, {
    confirm: async (...args) => { calls.push(['confirm', ...args]); return { segmentation_dispatch_deferred: true }; },
    getTranscription: async (id) => { calls.push(['transcription', id]); return transcription; },
    getDocument: async (id) => { calls.push(['document', id]); return document; }
  });

  assert.deepEqual(calls, [
    ['confirm', 'document-1', {
      transcription_version_id: 'transcription-1', page_number: 2, polygon: draft.polygon,
      content: 'Recovered line', after_span_id: 'span-1', draft_id: 'draft-1'
    }],
    ['transcription', 'document-1'], ['document', 'document-1']
  ]);
  assert.deepEqual(result, {
    status: 'success', document, transcription,
    message: 'Line added. Segmentation is queued and will resume when processing is available.'
  });
});

test('line presenter distinguishes a saved line from a failed refresh', async () => {
  const result = await addRecoveredLine({
    documentId: 'document-1', transcriptionId: 'transcription-1', pageNumber: 2,
    points, content: 'Recovered line'
  }, {
    confirm: async () => ({}),
    getTranscription: async () => { throw new Error('private refresh detail'); },
    getDocument: async () => ({ id: 'document-1' })
  });
  assert.equal(result.status, 'saved-refresh-failed');
  assert.match(result.message, /line was saved/i);
  assert.match(result.message, /reload before adding it again/i);
  assert.doesNotMatch(result.message, /private refresh detail/);
});

test('line presenter reports save failures without exposing dependency details', async () => {
  const result = await addRecoveredLine({
    documentId: 'document-1', transcriptionId: 'transcription-1', pageNumber: 2,
    points, content: 'Recovered line'
  }, {
    confirm: async () => { throw new Error('dependency detail'); },
    getTranscription: async () => ({ id: 'transcription-1', spans: [] }),
    getDocument: async () => ({ id: 'document-1' })
  });
  assert.equal(result.status, 'failed');
  assert.equal(result.status === 'failed' ? result.message : '', 'The line could not be added.');
});
