import assert from 'node:assert/strict';
import { test } from 'node:test';
import { buildAssembly, discoveryCategories, fromPreview, fromSaved, newReviewedPerson } from '../src/lib/discovery-review.ts';
import { ApiError, discoveryPreviewAvailable, discoveryPreviewStatus, discoveryPlanDiagnostics, searchReviewedPerson, interpretDiscovery, saveDiscoveryReview, listDiscoveryReviews, openDiscoveryReview, getDiscoveryQueryOptions, searchDiscoveryQuery } from '../src/lib/api.ts';

const personId = '00000000-0000-4000-8000-000000000001';
const draftId = '00000000-0000-4000-8000-000000000002';
function preview() {
  return {
    interpretation_version: 'discovery-interpretation-v7', reference_date: '2026-11-06',
    criterion_coverage: 'unverified', search_ready: false,
    review_checklist: discoveryCategories.map((criterion) => ({ criterion, status: 'proposal_present' })),
    clarifications: [], resolved_time_suggestions: [{ phrase: 'last month', calendar_period: '2026-10' }],
    author_match: { name: 'Ada', status: 'resolved', person_id: personId }, mention_matches: [],
    interpretation: {
      author: { name: 'Ada', relationship_to_user: ['my sister'] }, mentioned: [],
      document_types: ['letter'], date: null, emotions: [{ requested_term: 'politics', label: 'angry', match: 'exact', reason: 'unsafe' }],
      themes: [], unsupported_medium_phrases: ['audio'], unresolved_time_phrases: [],
      self_authorship_phrase: null, semantic_query: 'moving'
    }
  };
}

test('model proposals never become selected criteria without an explicit reviewer choice', () => {
  const editor = fromPreview('letters from Ada about audio', preview());
  assert.deepEqual(Object.values(editor.decisions), Array(8).fill('needs_review'));
  assert.deepEqual(buildAssembly(editor).document_types, []);
  assert.equal(buildAssembly(editor).author, null);
  assert.deepEqual(buildAssembly(editor).emotions, []);
  assert.equal(buildAssembly(editor).semantic_query, '');
  assert.equal(buildAssembly(editor).medium?.decision, 'unsupported_medium');
  editor.decisions.author = 'selected';
  assert.equal(editor.author.person_id, '');
  assert.throws(() => buildAssembly(editor), /Choose an accessible Person/);
  editor.author.person_id = personId; // user explicitly chose this candidate
  editor.decisions.document_type = 'selected';
  editor.decisions.date_or_time = 'selected';
  editor.date = { before: '', after: '', hard: null, phrase: 'last month' };
  editor.dateMode = 'relative';
  const reviewed = buildAssembly(editor);
  assert.equal(reviewed.author.person_id, personId);
  assert.deepEqual(reviewed.document_types, ['letter']);
  assert.deepEqual(reviewed.date, { before: '', after: '', hard: null, phrase: 'last month' });
  assert.equal(reviewed.emotions.length, 0);
  assert.equal(reviewed.confirm_user_review, true);
  assert.deepEqual(reviewed.decisions.map((choice) => choice.criterion), discoveryCategories);
  editor.decisions.medium = 'selected';
  assert.throws(() => buildAssembly(editor), /Unsupported media/);
});

test('additional authors are explicit OR choices, preserved in drafts and never inferred from proposals', () => {
  const editor = fromPreview('letters by Ada or Bea mentioning Cy', preview());
  assert.deepEqual(editor.author_alternatives, []);
  editor.decisions.author = 'selected';
  editor.author.person_id = personId;
  assert.equal('author_alternatives' in buildAssembly(editor), false); // older review bodies remain valid
  editor.author_alternatives.push({ ...newReviewedPerson(), name: 'Bea' });
  assert.throws(() => buildAssembly(editor), /Choose an accessible Person/);
  editor.author_alternatives[0].person_id = draftId;
  const built = buildAssembly(editor);
  assert.deepEqual(built.author_alternatives.map((person) => person.person_id), [draftId]);
  assert.deepEqual(fromSaved(built).author_alternatives, built.author_alternatives);
  assert.deepEqual(fromSaved({ ...built, author_alternatives: undefined }).author_alternatives, []);
  editor.decisions.mentioned_people = 'selected';
  editor.mentioned.push({ ...newReviewedPerson(), name: 'Cy', person_id: draftId });
  assert.throws(() => buildAssembly(editor), /only once/);
  editor.mentioned[0].person_id = '00000000-0000-4000-8000-000000000003';
  assert.equal(buildAssembly(editor).mentioned.length, 1);
  editor.decisions.author = 'not_requested';
  assert.equal('author_alternatives' in buildAssembly(editor), false);
});

test('self proposal stays unselected until the reviewer chooses their Person', () => {
  const proposal = preview();
  proposal.interpretation.author = { name: 'me', relationship_to_user: ['self'] };
  proposal.interpretation.self_authorship_phrase = 'I wrote';
  proposal.author_match = { name: 'Ryan Gladden', status: 'resolved', person_id: personId };
  const editor = fromPreview('letters I wrote', proposal);
  assert.equal(editor.decisions.author, 'needs_review');
  assert.deepEqual(editor.author, newReviewedPerson());
  assert.equal(buildAssembly(editor).author, null);
  editor.decisions.author = 'selected';
  editor.author.name = 'Ryan Gladden';
  editor.author.person_id = personId; // an explicit click on “Use my Person”
  assert.equal(buildAssembly(editor).author.name, 'Ryan Gladden');
  editor.author.relationship_to_user = ['self'];
  assert.throws(() => buildAssembly(editor), /not a relationship/);
});

test('a relationship-derived candidate stays unselected until a reviewer chooses it', () => {
  const proposal = preview();
  proposal.interpretation.author = { name: null, relationship_to_user: ['my wife'] };
  proposal.author_match = { name: 'Ada Smith', status: 'resolved', person_id: personId };
  const editor = fromPreview('letters from my wife', proposal);
  assert.equal(editor.author.person_id, '');
  assert.equal(buildAssembly(editor).author, null);
  editor.decisions.author = 'selected';
  assert.equal(buildAssembly(editor).author.person_id, ''); // relationship-only intent is valid
  editor.author.name = 'Ada Smith';
  editor.author.person_id = personId; // deliberate user choice, still not document evidence
  assert.equal(buildAssembly(editor).author.person_id, personId);
  assert.deepEqual(buildAssembly(editor).author.relationship_to_user, ['my wife']);
});

test('an absent medium note is not submitted; an empty correction gets a useful error', () => {
  const proposal = preview();
  proposal.interpretation.unsupported_medium_phrases = [];
  const editor = fromPreview('letters by Ada', proposal);
  editor.decisions.medium = 'not_requested';
  assert.equal(buildAssembly(editor).medium, null);
  editor.medium = { phrase: '', decision: 'topic_only' };
  assert.throws(() => buildAssembly(editor), /exact words/);
  editor.medium.phrase = 'letters';
  assert.equal(buildAssembly(editor).medium.decision, 'topic_only');
});

test('reviewed relationship-only intent keeps name and ID absent', () => {
  const editor = fromPreview('letters from a family member', preview());
  editor.decisions.author = 'selected';
  editor.author = { ...newReviewedPerson(), relationship_to_user: ['family member'] };
  assert.equal(buildAssembly(editor).author.person_id, '');
  assert.equal(buildAssembly(editor).author.name, '');
  editor.decisions.author = 'needs_review';
  assert.equal(buildAssembly(editor).author, null);
  const saved = buildAssembly(editor);
  assert.equal(fromSaved(saved).decisions.author, 'needs_review');
});

test('Discovery API remains review-only and a disabled preview is not a search fallback', async (t) => {
  let enabled = false;
  const paths = [];
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    paths.push(path);
    assert.equal(init.credentials, 'include');
    if (path === '/api/v1/discovery/status') return enabled
      ? Response.json({ preview_enabled: true, search_ready: false })
      : Response.json({ error: { code: 'not_found', message: 'Not found.' } }, { status: 404 });
    if (path === '/api/v1/discovery/interpret') {
      assert.deepEqual(JSON.parse(init.body), { query: 'letters from Ada' });
      return Response.json(preview());
    }
    if (path === '/api/v1/discovery/reviews' && init.method === 'POST') {
      assert.equal(JSON.parse(init.body).confirm_user_review, true);
      return Response.json({ id: draftId, review: { needs_review: true, criterion_coverage: 'unverified', search_ready: false } }, { status: 201 });
    }
    if (path === '/api/v1/discovery/reviews?limit=20') return Response.json({ drafts: [{ id: draftId, created_at: '2026-11-06T12:00:00Z' }] });
    if (path === `/api/v1/discovery/reviews/${draftId}`) return Response.json({ id: draftId, input: buildAssembly(fromPreview('letters from Ada', preview())), review: { search_ready: false } });
    throw new Error('Unexpected route');
  });
  assert.equal(await discoveryPreviewAvailable(), false);
  enabled = true;
  assert.equal(await discoveryPreviewAvailable(), true);
  const interpretation = await interpretDiscovery('letters from Ada');
  const input = buildAssembly(fromPreview('letters from Ada', interpretation));
  assert.equal((await saveDiscoveryReview(input)).review.search_ready, false);
  assert.equal((await listDiscoveryReviews()).drafts[0].id, draftId);
  assert.equal((await openDiscoveryReview(draftId)).id, draftId);
  assert.equal(paths.includes('/api/v1/search'), false);
});

test('gated plan diagnostics validate no-search shape before showing current permitted People', async (t) => {
  let invalid = false;
  let self = false;
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    if (path === '/api/v1/discovery/status') return Response.json({ preview_enabled: true, plan_diagnostics_enabled: true, search_ready: false });
    assert.equal(path, '/api/v1/discovery/plan-diagnostics');
    assert.deepEqual(JSON.parse(init.body), { query: 'mentioning Ada' });
    const body = { version: 'discovery-plan-diagnostic-v1', reference_date: '2026-11-06',
      document_types: [], emotions: [], themes: [], semantic_query: '', date: null,
      self_author_proposal: self ? { id: draftId, name: 'Ada Example', matched_by: 'self_designation' } : null,
      people: [{ role: 'mentioned', position: 0, name: 'Ada', name_status: 'quoted', limited: false, document_dependent: false,
        people: [{ id: draftId, name: 'Ada Example', matched_by: 'private_alias' }], relationships: [] }],
      scope_limited: false, unserved: [], criterion_coverage: 'unverified', search_ready: false, document_retrieval_ran: false };
    if (invalid) body.document_retrieval_ran = true;
    return Response.json(body);
  });
  assert.deepEqual(await discoveryPreviewStatus(), { available: true, diagnostics: true, personSearch: false });
  assert.equal((await discoveryPlanDiagnostics('mentioning Ada')).people[0].people[0].name, 'Ada Example');
  self = true;
  assert.equal((await discoveryPlanDiagnostics('mentioning Ada')).self_author_proposal?.matched_by, 'self_designation');
  invalid = true;
  await assert.rejects(discoveryPlanDiagnostics('mentioning Ada'), (error) => error instanceof ApiError && error.code === 'invalid_response');
});

test('reviewed Person request uses its own gated endpoint and document-only card navigation', async (t) => {
  const input = { query: 'by Ada', decisions: discoveryCategories.map((criterion) => ({ criterion, status: criterion === 'author' ? 'selected' : 'not_requested' })) };
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    assert.equal(path, '/api/v1/discovery/person-search');
    assert.equal(init.method, 'POST');
    assert.deepEqual(JSON.parse(init.body), input);
    return Response.json({ scope: 'reviewed_person_first_page', notice: 'Limited', order: 'Deterministic ID', more_in_bounded_window: true,
      leads: [{ document_id: draftId, title: 'A letter', source_url: `/documents/${draftId}`, role: 'author', reason: 'Confirmed author association' }] });
  });
  const page = await searchReviewedPerson(input);
  assert.equal(new URL(page.leads[0].source_url, 'http://localhost').pathname, `/documents/${draftId}`);
  assert.equal(page.more_in_bounded_window, true);
  assert.equal(page.leads[0].snippet, undefined);
  assert.equal(page.leads[0].pages, undefined);
});

test('Person result without bounded-more proof or a safe document link is rejected', async (t) => {
  let page = { scope: 'reviewed_person_first_page', notice: 'Limited', order: 'ID tie-break', leads: [] };
  t.mock.method(globalThis, 'fetch', async () => Response.json(page));
  await assert.rejects(searchReviewedPerson({}), (error) => error instanceof ApiError && error.code === 'invalid_response');
  page = { ...page, more_in_bounded_window: true, leads: [{ document_id: draftId, title: 'Source', source_url: 'javascript:alert(1)', role: 'author', reason: 'Checked' }] };
  await assert.rejects(searchReviewedPerson({}), (error) => error instanceof ApiError && error.code === 'invalid_response');
});

test('checked Person plus exact label API requires passage and cited source URL', async (t) => {
  let source = `/documents/${draftId}#page=2`;
  t.mock.method(globalThis, 'fetch', async () => Response.json({ scope: 'reviewed_person_exact_label_first_page', notice: 'Bounded',
    order: 'Equal verified support, ID tie-break', more_in_bounded_window: false,
    leads: [{ document_id: draftId, title: 'A source', role: 'mention', reason: 'Checked',
      exact_label: { kind: 'emotion', label: 'joy', tier: 'exact' }, snippet: 'Checked passage', pages: [2], source_url: source }] }));
  assert.equal((await searchReviewedPerson({})).leads[0].source_url, source);
  source = `/documents/${draftId}#page=9`;
  await assert.rejects(searchReviewedPerson({}), (error) => error instanceof ApiError && error.code === 'invalid_response');
});

test('confirmed Discovery query uses only reviewed dropdown criteria and validates checked results', async (t) => {
  const paths = [];
  const criteria = {
    authors: { names: ['Ada'], relationship_to_user: '' },
    mentions: { names: [], relationship_to_author: '', relationships_to_user: [] },
    date: { min: '', max: '' }, feelings: { exact: '', exact_labels: ['joy', 'excited'], adjacent: [] },
    themes: { exact: '', adjacent: [] }, medium: '', document_type: 'letter', context: ''
  };
  const response = { score_version: 'discovery-score-v1-increment-4', effective_criteria: criteria, unserved_criteria: [],
    possible_points: 45, candidate_limited: false,
    taxonomy_cohort: { result_scope: 'top 20 among currently classified documents', excluded_unclassified_documents: 2, excluded_document_count_available: true,
      label_assessments: [
        { criterion: 'feeling', label: 'joy', matched_documents: 1, verified_nonmatch_documents: 0, unknown_documents: 0 },
        { criterion: 'feeling', label: 'excited', matched_documents: 0, verified_nonmatch_documents: 0, unknown_documents: 2 },
      ] },
    cards: [{ document_id: draftId, title: 'Checked source', score: 30,
      components: { feeling: { points: 15, possible: 15, status: 'matched' } },
      people_evidence: [{ option: 'authors.names', points: 20, people: [{ person_id: personId, person_name: 'Ada Example', role: 'author', matched_by: 'name' }] }],
      classification_assessments: [{ criterion: 'feeling', label: 'joy', status: 'matched' }, { criterion: 'feeling', label: 'excited', status: 'unknown' }],
      classification_evidence: [{ criterion: 'feeling', label: 'joy', tier: 'exact', snippet: 'Checked passage', truncated: false,
        segment_id: personId, transcription_version_id: personId, normalization_version_id: personId,
        segmentation_run_id: personId, classification_run_id: personId, first_span_id: personId, last_span_id: personId,
        pages: [2], pages_truncated: false, source_url: `/documents/${draftId}?search_span=${personId}` }],
      matching_sections: [], matching_sections_truncated: false, source_url: `/documents/${draftId}` }]
  };
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    paths.push(path);
    assert.equal(init.credentials, 'include');
    if (path === '/api/v1/discovery/query/options') return Response.json({ feelings: ['joy'], themes: ['family_life'], relationships: ['sister'], document_types: ['journal', 'letter'] });
    if (path === '/api/v1/discovery/query') {
      assert.equal(init.method, 'POST');
      assert.deepEqual(JSON.parse(init.body), { version: 'discovery-query-v1', criteria });
      return Response.json(response);
    }
    throw new Error('Unexpected route');
  });
  assert.deepEqual((await getDiscoveryQueryOptions()).feelings, ['joy']);
  const result = await searchDiscoveryQuery(criteria);
  assert.equal(result.taxonomy_cohort.result_scope, 'top 20 among currently classified documents');
  assert.equal(result.cards[0].classification_evidence[0].snippet, 'Checked passage');
  assert.equal(result.cards[0].classification_assessments[1].status, 'unknown');
  assert.equal(result.taxonomy_cohort.label_assessments[1].unknown_documents, 2);
  response.cards[0].source_url = 'javascript:alert(1)';
  await assert.rejects(searchDiscoveryQuery(criteria), (error) => error instanceof ApiError && error.code === 'invalid_response');
  assert.equal(paths.includes('/api/v1/discovery/interpret'), false);
  assert.equal(paths.includes('/api/v1/discovery/plan-diagnostics'), false);
});

test('confirmed Discovery query stays unavailable when the gated options route is absent', async (t) => {
  t.mock.method(globalThis, 'fetch', async () => Response.json({ error: { code: 'not_found', message: 'Not found.' } }, { status: 404 }));
  await assert.rejects(getDiscoveryQueryOptions(), (error) => error instanceof ApiError && error.status === 404);
});

test('confirmed Discovery query rejects unsafe source navigation or unavailable cohort counts', async (t) => {
  const criteria = { authors: { names: [], relationship_to_user: '' }, mentions: { names: [], relationship_to_author: '', relationships_to_user: [] },
    date: { min: '', max: '' }, feelings: { exact: 'joy', adjacent: [] }, themes: { exact: '', adjacent: [] }, medium: '', document_type: '', context: '' };
  const response = { score_version: 'v1', effective_criteria: criteria, unserved_criteria: [], possible_points: 15, candidate_limited: false,
    taxonomy_cohort: { result_scope: 'top 20 among currently classified documents', excluded_unclassified_documents: null, excluded_document_count_available: false }, cards: [] };
  t.mock.method(globalThis, 'fetch', async () => Response.json(response));
  assert.equal((await searchDiscoveryQuery(criteria)).taxonomy_cohort.excluded_unclassified_documents, null);
  response.taxonomy_cohort.excluded_document_count_available = true;
  await assert.rejects(searchDiscoveryQuery(criteria), (error) => error instanceof ApiError && error.code === 'invalid_response');
});

test('opening a revoked private draft reports the server conflict without disclosing its input', async (t) => {
  t.mock.method(globalThis, 'fetch', async () => Response.json({ error: {
    code: 'discovery_review_requires_refresh', message: 'Discovery review draft needs fresh review.'
  } }, { status: 409 }));
  await assert.rejects(openDiscoveryReview(draftId), (error) => error instanceof ApiError && error.status === 409 && error.code === 'discovery_review_requires_refresh');
});
