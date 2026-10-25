import assert from 'node:assert/strict';
import { test } from 'node:test';

import { canUseOcrSuggestions, failureReference, previewStatus, suggestionAvailability, transcriptionStatus } from '../src/lib/document-viewer-model.ts';
import { queueDocumentRetranscription, refreshViewerPersons } from '../src/lib/document-viewer-presenter.ts';

test('viewer model derives OCR availability and processing messages without DOM state', () => {
  const transcription = { method: 'paddleocr', normalization_version_id: 'version' };
  assert.equal(canUseOcrSuggestions(transcription, '', ''), true);
  assert.equal(canUseOcrSuggestions(transcription, 'pdf-url', ''), false);
  assert.equal(suggestionAvailability(null, '', ''), 'Suggestions will be available after transcription and normalization.');
  assert.equal(suggestionAvailability(transcription, '', ''), '');
  assert.equal(suggestionAvailability(transcription, 'pdf-url', ''), 'Interactive suggestions are available for OCR documents.');
  const document = { id: 'doc', artifact_processing_state: 'failed', transcription_processing_state: 'failed' };
  const jobs = [{ id: 'artifact-job', current_attempt_id: 'attempt', job_type: 'artifacts', state: 'failed' }];
  assert.match(previewStatus(document, jobs, document.id, ''), /artifact-job and attempt ID attempt/);
  assert.match(transcriptionStatus(document, jobs, document.id, ''), /Preview processing failed/);
  assert.equal(failureReference([], 'transcription', 'doc'), 'Give the administrator document ID doc.');
});

test('viewer person refresh fetches both sources before returning new state', async () => {
  const refreshed = await refreshViewerPersons('doc', {
    getDocument: async (id) => ({ id, persons: ['Ada'] }),
    getSuggestions: async (id) => ({ items: [{ id: 'mention', document_id: id }] })
  });
  assert.deepEqual(refreshed, {
    document: { id: 'doc', persons: ['Ada'] },
    suggestions: [{ id: 'mention', document_id: 'doc' }]
  });
});

test('retranscription presenter updates only queued state after a successful submission', async () => {
  const document = { id: 'doc', transcription_processing_state: 'failed' };
  const jobs = [{ id: 'old', current_attempt_id: 'old-attempt', job_type: 'transcription', state: 'failed' },
    { id: 'artifact', current_attempt_id: 'artifact-attempt', job_type: 'artifacts', state: 'succeeded' }];
  const result = await queueDocumentRetranscription(document, jobs, false, async (id, keep) => {
    assert.equal(id, 'doc');
    assert.equal(keep, false);
    return { job_id: 'new', attempt_id: 'new-attempt' };
  });
  assert.equal(result.document.transcription_processing_state, 'queued');
  assert.deepEqual(result.processingJobs.map((job) => job.id), ['artifact', 'new']);
  assert.equal(document.transcription_processing_state, 'failed');
  assert.equal(jobs.length, 2);
  await assert.rejects(queueDocumentRetranscription(document, jobs, true, async () => { throw new Error('failed'); }));
  assert.equal(document.transcription_processing_state, 'failed');
});
