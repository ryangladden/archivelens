import assert from 'node:assert/strict';
import { test } from 'node:test';

import { ApiError, associatePersonDocument, cancelPersonPortrait, changePassword, currentUser, formatApiError, getArtifact, getDocument, getDocumentPages, getDocumentProcessing, getDocumentSuggestions, getPersonPortrait, getRecoveredLineDrafts, getTranscription, listUsers, previewRecoveredLine, proposeDocumentSuggestion, removePersonDocument, reviewDocumentSuggestion, retryAdminJob, retranscribeDocument, setDocumentDate, setDocumentYear, setDocumentLocation, setDocumentType, searchDocuments, searchDiscoveryQuery, discoverySpanSourceHref, suggestDiscoveryCriteria, tagDocumentPerson, updateDocumentText, uploadDocument, uploadPersonPortrait } from '../src/lib/api.ts';
import { portraitRetryError } from '../src/lib/person-modal.ts';
import { relationshipRefreshError } from '../src/lib/person-relationship-errors.ts';

const documentId = '00000000-0000-4000-8000-000000000001';
const jobId = '00000000-0000-4000-8000-000000000002';
const attemptId = '00000000-0000-4000-8000-000000000003';

function assistedInspection(detailCallCount = 7) {
  const call = (stage, batch, batch_count) => ({
    stage, provider: stage === 'interpretation' ? 'openai' : 'jev', model: 'test-model',
    model_version: 'test-version', prompt_version: 'test-prompt', input: {}, output: {},
    ...(batch === undefined ? {} : { batch, batch_count })
  });
  return [call('interpretation'), call('decision_gate'), ...Array.from(
    { length: detailCallCount }, (_, index) => call('decision_labels', index + 1, detailCallCount))];
}

function assistedProposal(inspection) {
  return {
    proposal_version: 'discovery-query-criteria-proposal-v3', reference_date: '2026-02-03',
    query: 'Find documents by Ryan where he is excited and talking about travel',
    criterion_coverage: 'unverified', coverage_notice: 'Review before confirming.',
    provenance: {
      interpretation: { provider: 'openai', model: 'test-model', model_version: 'test-version', prompt_version: 'test-prompt' },
      decision: { provider: 'jev', model: 'test-model', model_version: 'test-version', prompt_version: 'test-prompt' }
    },
    proposed_criteria: {
      authors: { names: ['Ryan'], relationship_to_user: '' },
      mentions: { names: [], relationship_to_author: '', relationships_to_user: [] },
      date: { min: '', max: '' }, feelings: { exact: '', adjacent: [] },
      themes: { exact: '', adjacent: [] }, medium: '', document_type: '', context: ''
    },
    fields: [], inspection
  };
}

function queryResult(sectionOverrides = {}) {
  const firstSpan = '00000000-0000-4000-8000-000000000004';
  const section = {
    score: 15, snippet: 'A checked passage', truncated: false,
    segment_id: '00000000-0000-4000-8000-000000000005',
    transcription_version_id: '00000000-0000-4000-8000-000000000006',
    normalization_version_id: '00000000-0000-4000-8000-000000000007',
    segmentation_run_id: '00000000-0000-4000-8000-000000000008',
    first_span_id: firstSpan, last_span_id: firstSpan, pages: [], pages_truncated: false,
    classification_support: [{ criterion: 'feeling', label: 'joy', tier: 'exact' }],
    source_url: `/documents/${documentId}?search_span=${firstSpan}`,
    ...sectionOverrides
  };
  return {
    score_version: 'discovery-score-v1-increment-4',
    effective_criteria: {
      authors: { names: [], relationship_to_user: '' },
      mentions: { names: [], relationship_to_author: '', relationships_to_user: [] },
      date: { min: '', max: '' }, feelings: { exact: '', adjacent: [] },
      themes: { exact: '', adjacent: [] }, medium: '', document_type: '', context: ''
    },
    unserved_criteria: [], possible_points: 15, candidate_limited: false,
    cards: [{ document_id: documentId, title: 'Checked document', score: 15, components: {},
      people_evidence: [], classification_evidence: [], matching_sections: [section], matching_sections_truncated: false,
      source_url: `/documents/${documentId}` }]
  };
}

test('confirmed query validates bounded matching-section provenance and span navigation', async (t) => {
  const result = queryResult();
  t.mock.method(globalThis, 'fetch', async () => Response.json(result));
  const validated = await searchDiscoveryQuery(result.effective_criteria);
  assert.equal(validated.cards[0].matching_sections[0].pages.length, 0, 'missing page links must remain empty');
  const section = validated.cards[0].matching_sections[0];
  assert.equal(discoverySpanSourceHref(documentId, section.first_span_id, section.source_url), section.source_url);
  assert.equal(discoverySpanSourceHref(documentId, attemptId, section.source_url), null, 'navigation must be bound to its cited span');
  assert.equal(discoverySpanSourceHref(jobId, section.first_span_id, section.source_url), null, 'navigation must stay within its result document');
  assert.equal(discoverySpanSourceHref('javascript:alert(1)', section.first_span_id, section.source_url), null, 'document IDs must be UUIDs');
  assert.equal(discoverySpanSourceHref(documentId, '../../admin', section.source_url), null, 'span anchors must be UUIDs');
});

test('confirmed query rejects unbounded or unsupported matching-section evidence', async (t) => {
  let result = queryResult();
  t.mock.method(globalThis, 'fetch', async () => Response.json(result));
  result.cards[0].matching_sections[0].source_url = `/documents/${documentId}`;
  await assert.rejects(searchDiscoveryQuery(result.effective_criteria), (error) => error instanceof ApiError && error.code === 'invalid_response');
  result = queryResult();
  result.cards[0].matching_sections = Array(4).fill(result.cards[0].matching_sections[0]);
  result.cards[0].matching_sections_truncated = true;
  await assert.rejects(searchDiscoveryQuery(result.effective_criteria), (error) => error instanceof ApiError && error.code === 'invalid_response');
  result = queryResult({ score: 1, classification_support: [], context_support: { similarity: 0.3, points: 1 } });
  await assert.rejects(searchDiscoveryQuery(result.effective_criteria), (error) => error instanceof ApiError && error.code === 'invalid_response');
});

test('assisted suggestions accept nine-call and maximum twelve-call inspections', async (t) => {
  const query = 'Find documents by Ryan where he is excited and talking about travel';
  let proposal = assistedProposal(assistedInspection());
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    assert.equal(path, '/api/v1/discovery/query/suggestions');
    assert.equal(init.method, 'POST');
    assert.equal(init.credentials, 'include');
    assert.deepEqual(JSON.parse(init.body), { query });
    return Response.json(proposal);
  });
  assert.deepEqual(await suggestDiscoveryCriteria(query), proposal);
  proposal = assistedProposal(assistedInspection(10));
  assert.equal(proposal.inspection.length, 12);
  assert.deepEqual(await suggestDiscoveryCriteria(query), proposal);
});

test('assisted suggestions still reject inspection call counts above the server limit', async (t) => {
  t.mock.method(globalThis, 'fetch', async () => Response.json(assistedProposal(assistedInspection(11))));
  await assert.rejects(suggestDiscoveryCriteria('A query'), (error) =>
    error instanceof ApiError && error.status === 200 && error.code === 'invalid_response');
});

test('assisted suggestions reject inspections above the Go response-size limit', async (t) => {
  const inspection = assistedInspection();
  inspection[0].output.padding = 'x'.repeat(384 * 1024);
  t.mock.method(globalThis, 'fetch', async () => Response.json(assistedProposal(inspection)));
  await assert.rejects(suggestDiscoveryCriteria('A query'), (error) =>
    error instanceof ApiError && error.status === 200 && error.code === 'invalid_response');
});

test('re-transcription sends the recovered-line choice and accepts only its durable job', async (t) => {
  const job = { job_id: jobId, attempt_id: attemptId, document_id: documentId, job_type: 'transcription' };
  let response = Response.json({ job }, { status: 202 });
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    assert.equal(path, `/api/v1/documents/${documentId}/retranscribe`);
    assert.equal(init.method, 'POST');
    assert.equal(init.credentials, 'include');
    assert.deepEqual(JSON.parse(init.body), { keep_recovered_lines: false });
    return response;
  });
  assert.deepEqual(await retranscribeDocument(documentId, false), job);
  response = Response.json({ job, error: { code: 'queue_unavailable', message: 'Job is durable.' } }, { status: 503 });
  assert.deepEqual(await retranscribeDocument(documentId, false), job);
  response = Response.json({ job: { ...job, document_id: attemptId }, error: { code: 'queue_unavailable', message: 'Job is durable.' } }, { status: 503 });
  await assert.rejects(retranscribeDocument(documentId, false), (error) => error instanceof ApiError && error.code === 'queue_unavailable');
  response = Response.json({ job: { ...job, job_id: 'invalid' } }, { status: 202 });
  await assert.rejects(retranscribeDocument(documentId, false), (error) => error instanceof ApiError && error.code === 'invalid_response');
});

test('exact text search submits the query and pagination to the protected search endpoint', async (t) => {
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    assert.equal(path, '/api/v1/search');
    assert.equal(init.method, 'POST');
    assert.equal(init.credentials, 'include');
    assert.deepEqual(JSON.parse(init.body), { mode: 'exact', query: 'Dear Ada', fuzzy: true, page: 2, limit: 20 });
    return Response.json({ items: [], page: 2, limit: 20, total: 0, total_pages: 0 });
  });
  const result = await searchDocuments('Dear Ada', 2);
  assert.equal(result.page, 2);
});

test('semantic search submits a separate mode to the protected search endpoint', async (t) => {
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    assert.equal(path, '/api/v1/search');
    assert.equal(init.method, 'POST');
    assert.equal(init.credentials, 'include');
    assert.deepEqual(JSON.parse(init.body), { mode: 'semantic', query: 'a family journey', fuzzy: true, page: 1, limit: 20 });
    return Response.json({ items: [], page: 1, limit: 20, total: 0, total_pages: 0 });
  });
  const result = await searchDocuments('a family journey', 1, 20, true, 'semantic');
  assert.equal(result.page, 1);
});

test('document date update sends only the date and reports permission denial', async (t) => {
  let allowed = true;
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    assert.equal(path, `/api/v1/documents/${documentId}`);
    assert.equal(init.method, 'PATCH');
    assert.equal(init.credentials, 'include');
    assert.deepEqual(JSON.parse(init.body), { date: '1942-03-17' });
    return allowed ? new Response(null, { status: 204 })
      : Response.json({ error: { code: 'not_found', message: 'Document not found.' } }, { status: 404 });
  });
  assert.equal(await setDocumentDate(documentId, '1942-03-17'), undefined);
  allowed = false;
  await assert.rejects(setDocumentDate(documentId, '1942-03-17'), (error) => error instanceof ApiError && error.status === 404);
});

test('explicit document year submits precision and does not imply a day', async (t) => {
  t.mock.method(globalThis,'fetch',async (path,init)=>{
    assert.equal(path,`/api/v1/documents/${documentId}`);
    assert.equal(init.method,'PATCH');
    assert.deepEqual(JSON.parse(init.body),{date:'1942',date_precision:'year'});
    return new Response(null,{status:204});
  });
  await setDocumentYear(documentId,'1942');
});

test('document type update sends only the selected type', async (t) => {
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    assert.equal(path, `/api/v1/documents/${documentId}`);
    assert.equal(init.method, 'PATCH');
    assert.deepEqual(JSON.parse(init.body), { document_type: 'journal' });
    return new Response(null, { status: 204 });
  });
  await setDocumentType(documentId, 'journal');
});

test('document location update sends only the location and reports permission denial', async (t) => {
  let allowed = true;
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    assert.equal(path, `/api/v1/documents/${documentId}`);
    assert.equal(init.method, 'PATCH');
    assert.equal(init.credentials, 'include');
    assert.deepEqual(JSON.parse(init.body), { location: 'Denver' });
    return allowed ? new Response(null, { status: 204 })
      : Response.json({ error: { code: 'not_found', message: 'Document not found.' } }, { status: 404 });
  });
  assert.equal(await setDocumentLocation(documentId, 'Denver'), undefined);
  allowed = false;
  await assert.rejects(setDocumentLocation(documentId, 'Denver'), (error) => error instanceof ApiError && error.status === 404);
});

test('document person associations are read from the authorized document response', async (t) => {
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    assert.equal(path, `/api/v1/documents/${documentId}`);
    assert.equal(init.credentials, 'include');
    return Response.json({ id: documentId, persons: [{ id: jobId, role: 'author', first_name: 'Ada', last_name: 'Lovelace' }] });
  });
  assert.deepEqual((await getDocument(documentId)).persons.map((person) => person.role), ['author']);
});

test('document person edits propagate forbidden responses without claiming success', async (t) => {
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    assert.equal(path, `/api/v1/persons/${jobId}/documents/${documentId}`);
    assert.equal(init.credentials, 'include');
    assert.ok(['PUT', 'DELETE'].includes(init.method));
    return Response.json({ error: { code: 'forbidden', message: 'Access denied.' } }, { status: 403 });
  });
  await assert.rejects(associatePersonDocument(jobId, documentId, 'author'), (error) => error instanceof ApiError && error.status === 403);
  await assert.rejects(removePersonDocument(jobId, documentId), (error) => error instanceof ApiError && error.status === 403);
});

test('reader corrections are submitted as pending proposals', async (t) => {
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    assert.equal(path, `/api/v1/documents/${documentId}/suggestions`);
    assert.equal(init.method, 'POST');
    assert.equal(init.credentials, 'include');
    assert.deepEqual(JSON.parse(init.body), {
      normalization_version_id: attemptId, span_id: jobId, type: 'transcription_correction',
      content_offset: 2, original_text: 'Jon', suggested_text: 'John'
    });
    return Response.json({ id: jobId, state: 'proposed' }, { status: 201 });
  });
  const result = await proposeDocumentSuggestion(documentId, {
    normalization_version_id: attemptId, span_id: jobId, type: 'transcription_correction',
    content_offset: 2, original_text: 'Jon', suggested_text: 'John'
  });
  assert.equal(result.state, 'proposed');
});

test('suggestion review sends only the selected decision', async (t) => {
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    assert.equal(path, `/api/v1/documents/${documentId}/suggestions/${jobId}`);
    assert.equal(init.method, 'PATCH');
    assert.deepEqual(JSON.parse(init.body), { action: 'change', replacement_text: 'Jane' });
    return Response.json({ suggestion_id: jobId, state: 'rejected', content: 'Jane', content_changed: true });
  });
  const result = await reviewDocumentSuggestion(documentId, jobId, 'change', 'Jane');
  assert.equal(result.content, 'Jane');
});

test('accepting a person occurrence links the selected person without changing transcription text', async (t) => {
  const personId = '00000000-0000-4000-8000-000000000004';
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    assert.equal(path, `/api/v1/documents/${documentId}/suggestions/${jobId}`);
    assert.equal(init.method, 'PATCH');
    assert.deepEqual(JSON.parse(init.body), { action: 'accept_person', person_id: personId });
    return Response.json({ suggestion_id: jobId, state: 'accepted', content: 'Ada wrote this', content_changed: false });
  });
  await reviewDocumentSuggestion(documentId, jobId, 'accept_person', undefined, undefined, personId);
});

test('a selected handwritten or PDF name creates an accepted anchored Person tag', async (t) => {
  const personId = '00000000-0000-4000-8000-000000000004';
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    assert.equal(path, `/api/v1/documents/${documentId}/suggestions`);
    assert.equal(init.method, 'POST');
    assert.deepEqual(JSON.parse(init.body), {
      normalization_version_id: attemptId, span_id: jobId, content_offset: 5,
      original_text: 'Billy', suggested_text: 'Billy', type: 'person', person_id: personId
    });
    return Response.json({ id: jobId, state: 'accepted' }, { status: 201 });
  });
  assert.equal((await tagDocumentPerson(documentId, { normalization_version_id: attemptId, span_id: jobId, content_offset: 5, original_text: 'Billy' }, personId)).state, 'accepted');
});

test('changing an accepted Person tag sends the replacement Person decision', async (t) => {
  const personId = '00000000-0000-4000-8000-000000000005';
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    assert.equal(path, `/api/v1/documents/${documentId}/suggestions/${jobId}`);
    assert.equal(init.method, 'PATCH');
    assert.deepEqual(JSON.parse(init.body), { action: 'change_person', person_id: personId });
    return Response.json({ suggestion_id: jobId, state: 'accepted', content: 'Billy Brown', content_changed: false });
  });
  await reviewDocumentSuggestion(documentId, jobId, 'change_person', undefined, undefined, personId);
});

test('accepting an alternative sends exactly the selected stored option', async (t) => {
  t.mock.method(globalThis, 'fetch', async (_path, init) => {
    assert.deepEqual(JSON.parse(init.body), { action: 'accept', option_text: 'little' });
    return Response.json({ suggestion_id: jobId, state: 'accepted', content: 'little', content_changed: true });
  });
  await reviewDocumentSuggestion(documentId, jobId, 'accept', undefined, 'little');
});

test('direct text update uses its own endpoint without creating a suggestion', async (t) => {
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    assert.equal(path, `/api/v1/documents/${documentId}/text-edits`);
    assert.equal(init.method, 'POST');
    assert.equal(init.credentials, 'include');
    assert.deepEqual(JSON.parse(init.body), {
      normalization_version_id: attemptId, span_id: jobId, content_offset: 2,
      original_text: 'Jon', replacement_text: 'John'
    });
    return Response.json({ content: 'John', content_changed: true });
  });
  const result = await updateDocumentText(documentId, {
    normalization_version_id: attemptId, span_id: jobId, content_offset: 2,
    original_text: 'Jon', replacement_text: 'John'
  });
  assert.equal(result.content_changed, true);
});

test('portrait retry requires a new crop after the cropper is cancelled', () => {
  const personWithPortrait = { portrait_filename: 'portrait.webp' };
  const personWithoutPortrait = { portrait_filename: '' };

  assert.equal(portraitRetryError(personWithPortrait, undefined),
    'Choose and crop a portrait to retry, or keep the Person without a portrait.');
  assert.equal(portraitRetryError(personWithPortrait, new File(['portrait'], 'portrait.webp')), undefined);
  assert.equal(portraitRetryError(personWithoutPortrait, undefined), undefined);
  assert.equal(portraitRetryError(null, undefined), undefined);
});

test('upload error text includes a valid server request ID without exposing unrelated errors', () => {
  const fallback = 'The upload could not be completed.';
  assert.equal(formatApiError(new ApiError('Try again later.', 503, 'queue_unavailable', jobId), fallback),
    `Try again later. (Request ID: ${jobId})`);
  assert.equal(formatApiError(new ApiError('Try again later.', 503, 'queue_unavailable'), fallback), 'Try again later.');
  assert.equal(formatApiError(new ApiError('Try again later.', 503, 'queue_unavailable', 'not-a-uuid'), fallback), 'Try again later.');
  assert.equal(formatApiError(new Error('Private transport detail'), fallback), fallback);
});

test('API errors retain the server code and request ID', async (t) => {
  t.mock.method(globalThis, 'fetch', async () => Response.json({
    error: { code: 'forbidden', message: 'Administrator access is required.', request_id: 'request-123' }
  }, { status: 403 }));

  await assert.rejects(listUsers(), (error) => {
    assert.ok(error instanceof ApiError);
    assert.equal(error.status, 403);
    assert.equal(error.code, 'forbidden');
    assert.equal(error.requestId, 'request-123');
    assert.equal(error.message, 'Administrator access is required.');
    return true;
  });
});

test('account lookup distinguishes an expired session from a service failure', async (t) => {
  let status = 401;
  t.mock.method(globalThis, 'fetch', async () => Response.json({
    error: { code: status === 401 ? 'unauthorized' : 'internal_error', message: 'The request could not be completed.', request_id: jobId }
  }, { status }));

  assert.equal(await currentUser(), null);
  status = 503;
  await assert.rejects(currentUser(), (reason) => {
    assert.ok(reason instanceof ApiError);
    assert.equal(reason.status, 503);
    assert.equal(formatApiError(reason, 'Your account could not be loaded.'),
      `The request could not be completed. (Request ID: ${jobId})`);
    return true;
  });
});

test('admin job retry errors retain a displayable request ID', async (t) => {
  t.mock.method(globalThis, 'fetch', async () => Response.json({
    error: { code: 'queue_unavailable', message: 'The job could not be queued.', request_id: attemptId }
  }, { status: 503 }));

  await assert.rejects(retryAdminJob(jobId), (reason) => {
    assert.equal(formatApiError(reason, 'The job could not be retried.'),
      `The job could not be queued. (Request ID: ${attemptId})`);
    return true;
  });
});

test('password change errors keep the server request ID without exposing passwords', async (t) => {
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    assert.equal(path, '/api/v1/users/me/password');
    assert.equal(init.method, 'POST');
    assert.equal(init.credentials, 'include');
    return Response.json({
      error: { code: 'internal_error', message: 'The password could not be changed.', request_id: attemptId }
    }, { status: 500 });
  });

  await assert.rejects(changePassword('old-private-password', 'new-private-password'), (reason) => {
    const displayed = formatApiError(reason, 'Your password could not be changed.');
    assert.equal(displayed, `The password could not be changed. (Request ID: ${attemptId})`);
    assert.ok(!displayed.includes('old-private-password'));
    assert.ok(!displayed.includes('new-private-password'));
    return true;
  });
});

test('relationship refresh errors make successful mutations clear', () => {
  const requestId = '00000000-0000-4000-8000-000000000004';
  const refreshError = new ApiError('The request could not be completed.', 500, 'internal_error', requestId);

  assert.equal(relationshipRefreshError('save', refreshError),
    `The relationship was saved, but the list could not be refreshed. The request could not be completed. (Request ID: ${requestId})`);
  assert.equal(relationshipRefreshError('remove', new Error('private transport detail')),
    'The relationship was removed, but the list could not be refreshed. Reload the page to see the latest relationships.');
});

test('malformed JSON error bodies use a safe fallback', async (t) => {
  t.mock.method(globalThis, 'fetch', async () => Response.json(null, { status: 503 }));

  await assert.rejects(listUsers(), (error) => {
    assert.ok(error instanceof ApiError);
    assert.equal(error.status, 503);
    assert.equal(error.code, 'request_failed');
    assert.equal(error.message, 'The request could not be completed.');
    return true;
  });
});

test('malformed API errors retain a validated header request ID', async (t) => {
  t.mock.method(globalThis, 'fetch', async () => new Response('private upstream response', { status: 503, headers: { 'X-Request-ID': jobId } }));
  await assert.rejects(listUsers(), (error) => {
    assert.equal(formatApiError(error, 'Fallback'), `The request could not be completed. (Request ID: ${jobId})`);
    assert.ok(!error.message.includes('private upstream response'));
    return true;
  });
});

test('invalid body request ID falls back to a valid response header', async (t) => {
  t.mock.method(globalThis, 'fetch', async () => Response.json({ error: { request_id: 'invalid-body-id' } }, { status: 500, headers: { 'X-Request-ID': jobId } }));
  await assert.rejects(listUsers(), (error) => {
    assert.equal(error.requestId, jobId);
    return true;
  });
});

test('document processing lookup uses the existing authorized jobs endpoint', async (t) => {
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    assert.equal(path, `/api/v1/documents/${documentId}/processing`);
    assert.equal(init.credentials, 'include');
    return Response.json({ items: [{ id: jobId, current_attempt_id: attemptId, job_type: 'artifacts', state: 'failed' }] });
  });
  assert.equal((await getDocumentProcessing(documentId)).items[0].id, jobId);
});

test('malformed successful JSON becomes a safe API error', async (t) => {
  t.mock.method(globalThis, 'fetch', async () => new Response('private upstream response', {
    status: 200,
    headers: { 'Content-Type': 'application/json' }
  }));

  await assert.rejects(listUsers(), (error) => {
    assert.ok(error instanceof ApiError);
    assert.equal(error.status, 200);
    assert.equal(error.code, 'invalid_response');
    assert.equal(error.message, 'The server returned an invalid response.');
    assert.equal(formatApiError(error, 'Fallback'), error.message);
    assert.ok(!error.message.includes('private upstream response'));
    return true;
  });
});

test('invalid successful JSON retains a validated header request ID', async (t) => {
  t.mock.method(globalThis, 'fetch', async () => new Response('not json', { status: 200, headers: { 'X-Request-ID': jobId } }));
  await assert.rejects(listUsers(), (error) => {
    assert.equal(error.requestId, jobId);
    return true;
  });
});

test('storage rejection includes the document support reference', async (t) => {
  let calls = 0;
  t.mock.method(globalThis, 'fetch', async () => {
    calls += 1;
    return calls === 1 ? Response.json({ items: [{ page_number: 1, url: 'http://storage/item', method: 'PUT', headers: {} }] }) : new Response('', { status: 503 });
  });
  await assert.rejects(uploadDocument({ id: documentId }, [new File(['item'], 'page.png')]), (error) => {
    assert.equal(error.code, 'storage_upload_failed');
    assert.ok(error.message.includes(documentId));
    return true;
  });
});

test('successful no-content responses do not require JSON', async (t) => {
  t.mock.method(globalThis, 'fetch', async () => new Response(null, { status: 204 }));
  assert.equal(await retryAdminJob(jobId), undefined);
});

test('upload completion retains a 503 error envelope after checking for a durable job', async (t) => {
  let calls = 0;
  t.mock.method(globalThis, 'fetch', async () => {
    calls += 1;
    return calls === 1
      ? Response.json({ items: [] })
      : Response.json({ error: { code: 'queue_unavailable', message: 'Try again later.', request_id: 'request-456' } }, { status: 503 });
  });

  await assert.rejects(uploadDocument({ id: 'document' }, []), (error) => {
    assert.ok(error instanceof ApiError);
    assert.equal(error.code, 'queue_unavailable');
    assert.equal(error.message, 'Try again later.');
    assert.equal(error.requestId, 'request-456');
    return true;
  });
  assert.equal(calls, 2);
});

test('lost document upload confirmation keeps a support reference without transport details', async (t) => {
  t.mock.method(globalThis, 'fetch', async (path) => {
    if (path === `/api/v1/documents/${documentId}/upload`) return Response.json({ items: [] });
    if (path === `/api/v1/documents/${documentId}/upload-complete`) throw new Error('private transport detail');
    throw new Error('unexpected request');
  });

  await assert.rejects(uploadDocument({ id: documentId }, []), (reason) => {
    assert.ok(reason instanceof ApiError);
    assert.equal(reason.code, 'upload_confirmation_unknown');
    assert.ok(reason.message.includes(documentId));
    assert.ok(!reason.message.includes('private transport detail'));
    return true;
  });
});

test('document upload preparation distinguishes transport failure from a server response', async (t) => {
  let responded = false;
  t.mock.method(globalThis, 'fetch', async () => {
    if (!responded) throw new Error('private transport detail');
    return Response.json({ error: { code: 'internal_error', message: 'Preparation failed.', request_id: jobId } }, { status: 500 });
  });

  await assert.rejects(uploadDocument({ id: documentId }, []), (reason) => {
    assert.equal(reason.code, 'upload_preparation_unknown');
    assert.ok(reason.message.includes(documentId));
    assert.ok(!reason.message.includes('private transport detail'));
    return true;
  });
  responded = true;
  await assert.rejects(uploadDocument({ id: documentId }, []), (reason) => {
    assert.equal(reason.code, 'internal_error');
    assert.equal(reason.requestId, jobId);
    return true;
  });
});

test('upload completion still accepts a 503 with a durable job', async (t) => {
  let calls = 0;
  t.mock.method(globalThis, 'fetch', async () => {
    calls += 1;
    return calls === 1
      ? Response.json({ items: [] })
      : Response.json({
          error: { code: 'queue_unavailable' },
          job: { id: jobId, current_attempt_id: attemptId, document_id: documentId, job_type: 'artifacts' }
        }, { status: 503 });
  });

  await uploadDocument({ id: documentId }, []);
  assert.equal(calls, 2);
});

test('upload completion rejects a malformed durable-job marker', async (t) => {
  let calls = 0;
  t.mock.method(globalThis, 'fetch', async () => {
    calls += 1;
    return calls === 1
      ? Response.json({ items: [] })
      : Response.json({ error: { code: 'queue_unavailable', request_id: 'request-789' }, job: true }, { status: 503 });
  });

  await assert.rejects(uploadDocument({ id: documentId }, []), (error) => {
    assert.ok(error instanceof ApiError);
    assert.equal(error.status, 503);
    assert.equal(error.code, 'queue_unavailable');
    assert.equal(error.requestId, 'request-789');
    return true;
  });
  assert.equal(calls, 2);
});

test('upload completion rejects a durable job for another document', async (t) => {
  let calls = 0;
  t.mock.method(globalThis, 'fetch', async () => {
    calls += 1;
    return calls === 1
      ? Response.json({ items: [] })
      : Response.json({
          error: { code: 'queue_unavailable' },
          job: { id: jobId, current_attempt_id: attemptId, document_id: jobId, job_type: 'artifacts' }
        }, { status: 503 });
  });

  await assert.rejects(uploadDocument({ id: documentId }, []), (error) => {
    assert.ok(error instanceof ApiError);
    assert.equal(error.status, 503);
    return true;
  });
  assert.equal(calls, 2);
});

test('portrait upload can be retried for the same Person after storage failure', async (t) => {
  const personId = documentId;
  const calls = [];
  let fullUploads = 0;
  t.mock.method(globalThis, 'fetch', async (url) => {
    calls.push(url);
    if (url === `/api/v1/persons/${personId}/portrait-upload`) {
      return Response.json({ url: '/portrait', thumbnail_url: '/thumbnail', method: 'PUT', headers: {} });
    }
    if (url === '/portrait') return new Response(null, { status: ++fullUploads === 1 ? 503 : 200 });
    if (url === '/thumbnail') return new Response(null, { status: 200 });
    if (url === `/api/v1/persons/${personId}/portrait-upload-complete`) return new Response(null, { status: 204 });
    throw new Error(`Unexpected request: ${url}`);
  });

  const person = { id: personId };
  const portrait = new Blob(['portrait']);
  const thumbnail = new Blob(['thumbnail']);
  await assert.rejects(uploadPersonPortrait(person, portrait, thumbnail), (reason) => {
    assert.ok(reason instanceof ApiError);
    assert.equal(reason.code, 'storage_upload_failed');
    return true;
  });
  await uploadPersonPortrait(person, portrait, thumbnail);
  assert.equal(calls.filter((url) => url === `/api/v1/persons/${personId}/portrait-upload`).length, 2);
  assert.equal(calls.filter((url) => url === `/api/v1/persons/${personId}/portrait-upload-complete`).length, 1);
});

test('portrait confirmation failures keep the person ID or server request ID', async (t) => {
  let serverResponded = false;
  t.mock.method(globalThis, 'fetch', async (path) => {
    if (path === `/api/v1/persons/${documentId}/portrait-upload`) {
      return Response.json({ url: '/portrait', thumbnail_url: '/thumbnail', method: 'PUT', headers: {} });
    }
    if (path === '/portrait' || path === '/thumbnail') return new Response(null, { status: 200 });
    if (path === `/api/v1/persons/${documentId}/portrait-upload-complete`) {
      if (!serverResponded) throw new Error('private transport detail');
      return Response.json({ error: { code: 'internal_error', message: 'Confirmation failed.', request_id: jobId } }, { status: 500 });
    }
    throw new Error('unexpected request');
  });
  const person = { id: documentId };
  const portrait = new Blob(['portrait']);

  await assert.rejects(uploadPersonPortrait(person, portrait, portrait), (reason) => {
    assert.equal(reason.code, 'upload_confirmation_unknown');
    assert.ok(reason.message.includes(documentId));
    assert.ok(!reason.message.includes('private transport detail'));
    return true;
  });
  serverResponded = true;
  await assert.rejects(uploadPersonPortrait(person, portrait, portrait), (reason) => {
    assert.equal(reason.code, 'internal_error');
    assert.equal(reason.requestId, jobId);
    return true;
  });
});

test('portrait upload preparation keeps the person ID when the request never reaches the server', async (t) => {
  t.mock.method(globalThis, 'fetch', async () => { throw new Error('private transport detail'); });
  await assert.rejects(uploadPersonPortrait({ id: documentId }, new Blob(['portrait']), new Blob(['thumbnail'])), (reason) => {
    assert.equal(reason.code, 'upload_preparation_unknown');
    assert.ok(reason.message.includes(documentId));
    assert.ok(!reason.message.includes('private transport detail'));
    return true;
  });
});

test('keeping a Person cancels the unfinished portrait with the authenticated API', async (t) => {
  let called = false;
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    assert.equal(path, `/api/v1/persons/${documentId}/portrait-upload`);
    assert.equal(init.method, 'DELETE');
    assert.equal(init.credentials, 'include');
    called = true;
    return Response.json({ id: documentId, portrait_state: 'created', portrait_filename: '' });
  });

  const person = await cancelPersonPortrait(documentId);
  assert.ok(called);
  assert.equal(person.id, documentId);
  assert.equal(person.portrait_state, 'created');
  assert.equal(person.portrait_filename, '');
});

test('malformed document upload preparation fails before contacting object storage', async (t) => {
  let calls = 0;
  t.mock.method(globalThis, 'fetch', async () => {
    calls++;
    return Response.json({ items: [{ page_number: 1, url: 'https://storage/private', method: 'PUT', headers: { 'Content-Type': 42 } }] },
      { headers: { 'X-Request-ID': jobId } });
  });
  await assert.rejects(uploadDocument({ id: documentId }, [new File(['image'], 'page.png')]), (reason) => {
    assert.equal(reason.code, 'invalid_response');
    assert.equal(reason.requestId, jobId);
    assert.equal(formatApiError(reason, 'Fallback'), `The server returned an invalid response. (Request ID: ${jobId})`);
    assert.ok(!reason.message.includes('https://storage/private'));
    return true;
  });
  assert.equal(calls, 1);
});

test('document upload rejects reordered, duplicate, missing, and extra prepared pages before storage', async (t) => {
  const cases = [[2, 1], [1, 1], [1, 3], [1], [1, 2, 3]];
  for (const pages of cases) {
    let calls = 0;
    const mock = t.mock.method(globalThis, 'fetch', async () => {
      calls++;
      return Response.json({ items: pages.map((page_number) => ({ page_number, url: 'https://storage/private', method: 'PUT', headers: {} })) });
    });
    await assert.rejects(uploadDocument({ id: documentId }, [new File(['one'], 'one.png'), new File(['two'], 'two.png')]),
      (reason) => reason instanceof ApiError && reason.code === 'upload_mismatch');
    assert.equal(calls, 1, `storage was contacted for pages ${pages}`);
    mock.mock.restore();
  }
});

test('malformed portrait upload preparation fails before uploading either image', async (t) => {
  let calls = 0;
  t.mock.method(globalThis, 'fetch', async () => {
    calls++;
    return Response.json({ url: '/portrait', thumbnail_url: '/thumbnail', method: 'PUT', headers: ['invalid'] });
  });
  await assert.rejects(uploadPersonPortrait({ id: documentId }, new Blob(['portrait']), new Blob(['thumbnail'])),
    (reason) => reason instanceof ApiError && reason.code === 'invalid_response');
  assert.equal(calls, 1);
});

test('preview and portrait responses require their signed URL shape', async (t) => {
  let body = { items: [{ page_number: 'one', url: '/preview', expires_at: 'soon' }] };
  t.mock.method(globalThis, 'fetch', async () => Response.json(body));
  await assert.rejects(getDocumentPages(documentId), (reason) => reason instanceof ApiError && reason.code === 'invalid_response');
  body = { url: '', expires_at: 'soon' };
  await assert.rejects(getArtifact(documentId, 'thumbnail'), (reason) => reason instanceof ApiError && reason.code === 'invalid_response');
  await assert.rejects(getPersonPortrait(documentId), (reason) => reason instanceof ApiError && reason.code === 'invalid_response');
  body = { items: [{ page_number: 1, url: '/preview', expires_at: 'soon' }] };
  assert.equal((await getDocumentPages(documentId)).items[0].url, '/preview');
});

test('required signed-resource responses reject an unexpected no-content success', async (t) => {
  t.mock.method(globalThis, 'fetch', async () => new Response(null, { status: 204, headers: { 'X-Request-ID': jobId } }));
  await assert.rejects(getArtifact(documentId, 'thumbnail'), (reason) =>
    reason instanceof ApiError && reason.code === 'invalid_response' && reason.requestId === jobId);
});

test('transcription responses require usable spans while preserving valid output', async (t) => {
  const span = {
    id: jobId, ordinal: 1, span_type: 'visual_line', original_transcription: 'Jon', content: 'Jon', page_number: 1
  };
  const body = {
    id: attemptId, method: 'paddleocr', provider_type: 'paddleocr', model: 'model',
    model_version: '1', configuration_version: '1', status: 'succeeded', spans: [span]
  };
  let response = body;
  t.mock.method(globalThis, 'fetch', async () => Response.json(response, { headers: { 'X-Request-ID': jobId } }));
  assert.deepEqual((await getTranscription(documentId)).spans, [span]);

  response = { ...body, spans: [{ ...span, content: null }] };
  await assert.rejects(getTranscription(documentId), (reason) =>
    reason instanceof ApiError && reason.code === 'invalid_response' && reason.requestId === jobId);
});

test('suggestion responses reject malformed offsets before rendering inline text', async (t) => {
  const suggestion = {
    id: jobId, span_id: attemptId, type: 'transcription_correction', source: 'machine',
    source_offset: null, source_length: null, content_offset: 0, content_length: 3,
    original_text: 'Jon', suggested_text: 'John', confidence: null, state: 'proposed'
  };
  let response = { items: [suggestion] };
  t.mock.method(globalThis, 'fetch', async () => Response.json(response));
  assert.deepEqual((await getDocumentSuggestions(documentId)).items, [suggestion]);

  response = { items: [{ ...suggestion, content_offset: 'zero' }] };
  await assert.rejects(getDocumentSuggestions(documentId), (reason) =>
    reason instanceof ApiError && reason.code === 'invalid_response');
});

test('line draft endpoints validate geometry and state before presenting drafts', async (t) => {
  const polygon = [[0.1, 0.1], [0.9, 0.1], [0.9, 0.2], [0.1, 0.2]];
  const draft = { id: jobId, transcription_version_id: attemptId, page_number: 1, polygon, state: 'ready', text: 'A line' };
  let body = { items: [draft] };
  t.mock.method(globalThis, 'fetch', async (path) => Response.json(path.endsWith('/preview') ? draft : body,
    { headers: { 'X-Request-ID': documentId } }));

  assert.deepEqual((await getRecoveredLineDrafts(documentId)).items, [draft]);
  assert.deepEqual(await previewRecoveredLine(documentId, 1, polygon), draft);

  body = { items: [{ ...draft, polygon: [[0, 0], [1, 0], [1, 'bad'], [0, 1]] }] };
  await assert.rejects(getRecoveredLineDrafts(documentId), (reason) =>
    reason instanceof ApiError && reason.code === 'invalid_response' && reason.requestId === documentId);
});

test('line preview rejects an incomplete successful response', async (t) => {
  t.mock.method(globalThis, 'fetch', async () => Response.json({ id: jobId, state: 'ready' }));
  await assert.rejects(previewRecoveredLine(documentId, 1, [[0, 0], [1, 0], [1, 1], [0, 1]]), (reason) =>
    reason instanceof ApiError && reason.code === 'invalid_response');
});
