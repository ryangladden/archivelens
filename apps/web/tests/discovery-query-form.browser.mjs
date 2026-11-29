import assert from 'node:assert/strict';
import { test } from 'node:test';
import { resolve } from 'node:path';
import { chromium } from 'playwright';
import { createServer } from 'vite';

const user = {
  id: '00000000-0000-4000-8000-000000000001', email: 'test@example.invalid',
  first_name: 'Test', last_name: 'User', role: 'user', password_reset_required: false
};
const options = {
  feelings: ['joy'], themes: ['family_life'], relationships: ['sister'], document_types: ['letter'],
  assisted_entry_enabled: true, limits: { max_names_per_role: 12, max_taxonomy_labels_per_kind: 13 }
};
const docIDs = [1, 2, 3, 4].map((number) => `00000000-0000-4000-8000-${String(number).padStart(12, '0')}`);
const spanID = '00000000-0000-4000-8000-000000000011';
const adaID = '00000000-0000-4000-8000-000000000021';
const graceID = '00000000-0000-4000-8000-000000000022';
const imageURL = 'data:image/gif;base64,R0lGODlhAQABAAD/ACwAAAAAAQABAAACADs=';

function deferred() {
  let resolve;
  const promise = new Promise((done) => { resolve = done; });
  return { promise, resolve };
}

function proposal(query) {
  return {
    proposal_version: 'discovery-query-criteria-proposal-v3', reference_date: '2026-02-03', query,
    criterion_coverage: 'unverified',
    coverage_notice: 'Model suggestions may omit clauses. Compare the original request before confirming.',
    provenance: {
      interpretation: { provider: 'openai', model: 'test-extractor', model_version: 'unavailable', prompt_version: 'discovery-query-extraction-v2' },
      decision: { provider: 'jev', model: 'test-decider', model_version: 'jev-1.2.3', prompt_version: 'discovery-query-decisions-v2' }
    },
    proposed_criteria: {
      authors: { names: ['Ada'], relationship_to_user: '' },
      mentions: { names: [], relationship_to_author: '', relationships_to_user: [] },
      date: { min: '', max: '' },
      feelings: { exact: '', exact_labels: ['joy'], adjacent: [] },
      themes: { exact: '', exact_labels: [], adjacent: [] },
      medium: '', document_type: '', context: ''
    },
    fields: [
      { field: 'authors.names', value: 'Ada', source_phrase: 'written by Ada', status: 'proposed', reason_code: 'model_interpretation' },
      { field: 'feelings.exact_labels', value: 'joy', source_phrase: 'a joyful account', status: 'proposed', reason_code: 'model_taxonomy_proposal' },
      { field: 'date', source_phrase: 'last year', status: 'unresolved', reason_code: 'model_uncertainty', note: 'The requested period needs review.' },
      { field: 'medium', source_phrase: 'audio interviews', status: 'unserved', reason_code: 'model_uncertainty', note: 'Audio is not served.' }
    ],
    inspection: [
      { stage: 'interpretation', provider: 'openai', model: 'test-extractor', model_version: 'unavailable', prompt_version: 'discovery-query-extraction-v2',
        input: { model: 'test-extractor', input: [{ role: 'user', content: JSON.stringify({ query, reference_date: '2026-02-03' }) }] },
        output: { author_names: [{ value: 'Ada', source_phrase: 'written by Ada' }], mentioned_names: [], relationships: [], document_types: [], date: null, semantic_query: '', unresolved: [] } },
      { stage: 'decision_gate', provider: 'jev', model: 'test-decider', model_version: 'jev-1.2.3', prompt_version: 'discovery-query-decisions-v2',
        input: { model: 'test-decider', state: `QUERY:\n${query}`, questions: { theme_intent: {}, emotion_intent: {} } },
        output: { signal_calibration: 'uncalibrated', threshold: 0.5, votes: [{ key: 'theme_intent', status: 'answered', signal: 0.9 }] } }
    ]
  };
}

function result(criteria) {
  const section = {
    score: 15, snippet: 'A checked source passage.', truncated: false,
    segment_id: '00000000-0000-4000-8000-000000000012',
    transcription_version_id: '00000000-0000-4000-8000-000000000013',
    normalization_version_id: '00000000-0000-4000-8000-000000000014',
    segmentation_run_id: '00000000-0000-4000-8000-000000000015',
    first_span_id: spanID, last_span_id: spanID, pages: [2], pages_truncated: false,
    classification_support: [{ criterion: 'feeling', label: 'joy', tier: 'exact' }],
    source_url: `/documents/${docIDs[0]}?search_span=${spanID}`
  };
  const componentSets = [
    { author: { points: 20, possible: 20, status: 'matched' }, feeling: { points: 15, possible: 15, status: 'matched' } },
    { author: { points: 0, possible: 20, status: 'no_verified_match' }, feeling: { points: 0, possible: 15, status: 'no_verified_match' } },
    { author: { points: 0, possible: 20, status: 'unknown' }, feeling: { points: 0, possible: 15, status: 'unknown' } },
    { feeling: { points: 0, possible: 15, status: 'not_assessed' } }
  ];
  const cards = componentSets.map((components, index) => ({
    document_id: docIDs[index], title: ['Verified matches', 'Verified nonmatches', 'Unknown evidence', 'Unrecognized and missing evidence'][index],
    score: index === 0 ? 35 : 0, components,
    people_evidence: index === 0 ? [{ option: 'authors.names', points: 20, people: [{
      person_id: adaID, person_name: 'Ada Example', role: 'author', matched_by: 'name'
    }] }] : [],
    classification_evidence: index === 0 ? [{
      criterion: 'feeling', label: 'joy', tier: 'exact', snippet: 'A checked source passage.', truncated: false,
      segment_id: section.segment_id, transcription_version_id: section.transcription_version_id,
      normalization_version_id: section.normalization_version_id, segmentation_run_id: section.segmentation_run_id,
      classification_run_id: '00000000-0000-4000-8000-000000000016', first_span_id: spanID, last_span_id: spanID,
      pages: [2], pages_truncated: false, source_url: section.source_url
    }] : [],
    matching_sections: index === 0 ? [section] : [], matching_sections_truncated: false,
    source_url: `/documents/${docIDs[index]}`
  }));
  const taxonomySelected = criteria.feelings.exact_labels.length || criteria.feelings.exact || criteria.feelings.adjacent.length ||
    criteria.themes.exact_labels?.length || criteria.themes.exact || criteria.themes.adjacent.length;
  return {
    score_version: 'discovery-score-v1-increment-4', effective_criteria: criteria,
    unserved_criteria: [], possible_points: 35, candidate_limited: false,
    ...(taxonomySelected ? { taxonomy_cohort: {
      result_scope: 'top 20 among currently classified documents', excluded_unclassified_documents: 2,
      excluded_document_count_available: true,
      label_assessments: [{ criterion: 'feeling', label: 'joy', matched_documents: 1, verified_nonmatch_documents: 1, unknown_documents: 2 }]
    } } : {}),
    cards
  };
}

function documentDetails(id, title, index) {
  const ada = { id: adaID, first_name: 'Ada', last_name: 'Example', portrait_state: 'available', gender: 'female' };
  const grace = { id: graceID, first_name: 'Grace', last_name: 'Hopper', portrait_state: 'available', gender: 'female' };
  return {
    id, permission: 'read', title, document_type: 'letter', medium: 'visual', date: '1960-01-02', date_precision: 'day',
    location: '', original_filename: `${title}.jpg`, declared_mime_type: 'image/jpeg', upload_state: 'uploaded',
    artifact_processing_state: 'succeeded', transcription_processing_state: 'succeeded', normalization_processing_state: 'succeeded',
    segmentation_processing_state: 'succeeded', classification_processing_state: 'succeeded', embedding_processing_state: 'succeeded',
    created_at: '2026-02-04T00:00:00Z', authors: index === 0 ? [ada, grace] : [ada], persons: []
  };
}

test('search-first Discovery confirms assisted criteria and keeps edits in its compact sidebar', { timeout: 120_000 }, async (t) => {
  const vite = await createServer({
    configFile: resolve('vite.config.ts'), cacheDir: resolve('node_modules/.vite/discovery-search-first-test'),
    logLevel: 'error', server: { host: '127.0.0.1', port: 0, strictPort: false, hmr: false }
  });
  let browser;
  t.after(async () => { await browser?.close(); await vite.close(); });
  await vite.listen();
  const address = vite.httpServer.address();
  assert.ok(address && typeof address === 'object');
  browser = await chromium.launch({
    ...(process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE ? { executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE } : {})
  });
  const page = await browser.newPage();
  const pageErrors = [];
  const suggestionBodies = [];
  const searches = [];
  const embeddingCalls = [];
  const searchStarted = deferred();
  const heldSearch = deferred();
  const suggestionStarted = deferred();
  const heldSuggestion = deferred();
  let holdNextSearch = true;
  let holdNextSuggestion = true;
  page.on('pageerror', (error) => pageErrors.push(error.message));
  await page.route('**/api/v1/**', async (route) => {
    const { pathname } = new URL(route.request().url());
    if (pathname === '/api/v1/users/me') return route.fulfill({ json: user });
    if (pathname === '/api/v1/discovery/query/options') return route.fulfill({ json: options });
    if (pathname === '/api/v1/discovery/query/suggestions') {
      const body = route.request().postDataJSON();
      suggestionBodies.push(body);
      if (holdNextSuggestion) { holdNextSuggestion = false; suggestionStarted.resolve(); await heldSuggestion.promise; }
      return route.fulfill({ json: proposal(body.query) });
    }
    if (pathname === '/api/v1/discovery/query') {
      const body = route.request().postDataJSON();
      searches.push(body.criteria);
      if (holdNextSearch) { holdNextSearch = false; searchStarted.resolve(); await heldSearch.promise; }
      return route.fulfill({ json: result(body.criteria) });
    }
    const documentMatch = pathname.match(/^\/api\/v1\/documents\/([0-9a-f-]{36})$/i);
    if (documentMatch) {
      const index = docIDs.indexOf(documentMatch[1]);
      if (index >= 0) return route.fulfill({ json: documentDetails(docIDs[index], ['Verified matches', 'Verified nonmatches', 'Unknown evidence', 'Unrecognized and missing evidence'][index], index) });
    }
    if (/^\/api\/v1\/documents\/[0-9a-f-]{36}\/thumbnail$/i.test(pathname)) {
      return route.fulfill({ json: { url: imageURL, expires_at: '2099-01-01T00:00:00Z' } });
    }
    if (/^\/api\/v1\/persons\/[0-9a-f-]{36}\/portrait$/i.test(pathname)) {
      return route.fulfill({ json: { url: imageURL, expires_at: '2099-01-01T00:00:00Z' } });
    }
    if (pathname.includes('/embeddings/')) embeddingCalls.push(pathname);
    return route.fulfill({ status: 404, json: { error: { code: 'not_found', message: 'Not found.' } } });
  });

  await page.goto(`http://127.0.0.1:${address.port}/discovery`);
  await page.getByRole('heading', { name: 'Find documents' }).waitFor();
  const sidebar = page.getByRole('complementary', { name: 'Search criteria' });
  assert.equal(await sidebar.evaluate((element) => getComputedStyle(element).position), 'sticky');
  assert.equal(suggestionBodies.length, 0, 'opening the page must not interpret a query');

  // Manual mode calls only the confirmed-query endpoint; edits cancel a pending response.
  await page.getByRole('button', { name: 'Manual' }).click();
  await sidebar.locator('.criteria-group').first().locator('summary').click();
  await sidebar.getByRole('button', { name: '+ Add author' }).click();
  await sidebar.getByRole('textbox', { name: 'Author name 1' }).fill('Ada');
  await sidebar.locator('.criteria-group').nth(1).locator('summary').click();
  await sidebar.getByRole('checkbox', { name: 'joy', exact: true }).first().check();
  const staleSearchResponse = page.waitForResponse((response) => new URL(response.url()).pathname === '/api/v1/discovery/query');
  await sidebar.getByRole('button', { name: 'Search documents' }).click();
  await searchStarted.promise;
  await page.getByText('Checking current evidence and loading documents…').waitFor();
  assert.equal(await page.locator('.result-skeleton').count(), 3);
  await sidebar.getByRole('textbox', { name: 'Author name 1' }).fill('Changed while checking');
  assert.equal(await sidebar.getByRole('button', { name: 'Confirm and update results' }).count(), 1, 'changed criteria require a fresh explicit search action');
  assert.equal(await page.locator('.results-list').count(), 0, 'editing criteria removes stale results');
  heldSearch.resolve();
  await staleSearchResponse;
  await page.waitForTimeout(50);
  assert.equal(await page.locator('.results-list').count(), 0, 'late search response cannot restore stale results');
  assert.equal(suggestionBodies.length, 0, 'manual mode makes no interpretation calls');

  await sidebar.getByRole('button', { name: 'Confirm and update results' }).click();
  const matchedCard = page.locator('.document-card').filter({ hasText: 'Verified matches' });
  await matchedCard.waitFor();
  await matchedCard.locator('.document-thumbnail').waitFor();
  const negativeCard = page.locator('.document-card').filter({ hasText: 'Verified nonmatches' });
  const unknownCard = page.locator('.document-card').filter({ hasText: 'Unknown evidence' });
  const unrecognizedCard = page.locator('.document-card').filter({ hasText: 'Unrecognized and missing evidence' });
  assert.equal(await matchedCard.locator('li.positive').count(), 2);
  assert.equal(await negativeCard.locator('li.negative').count(), 2);
  assert.equal(await unknownCard.locator('li.uncertain').count(), 2);
  assert.equal(await unrecognizedCard.locator('li.uncertain').count(), 2);
  assert.deepEqual(await matchedCard.locator('.facets li').allTextContents(), ['✓', '✓'], 'result badges show marks without taxonomy labels');
  assert.match(await matchedCard.locator('.facets li').first().getAttribute('aria-label'), /Author: matched/);
  assert.equal(await matchedCard.locator('.evidence-score').innerText(), '100% score');
  assert.match(await matchedCard.locator('.document-date').innerText(), /1960/);
  assert.match(await matchedCard.locator('.author-names').innerText(), /Ada Example, Grace Hopper/);
  assert.equal(await matchedCard.locator('.document-thumbnail').getAttribute('src'), imageURL);
  assert.equal(await matchedCard.locator('.result-pages').innerText(), 'Page 2');
  assert.equal(await matchedCard.getAttribute('href'), `/documents/${docIDs[0]}?search_span=${spanID}`);
  assert.equal(await page.getByText('Checked labels:').count(), 0, 'result cards do not repeat checked taxonomy labels');
  assert.match(await page.getByText(/Scores show the share/).innerText(), /not a probability/);
  assert.equal(suggestionBodies.length, 0);
  assert.deepEqual(embeddingCalls, []);

  // Criteria and natural-language edits live in the sidebar and invalidate old results.
  await sidebar.getByRole('textbox', { name: 'Author name 1' }).fill('Edited after results');
  assert.equal(await page.locator('.results-list').count(), 0);
  await sidebar.getByRole('button', { name: 'Describe' }).click();
  const queryBox = sidebar.getByRole('textbox', { name: 'Describe what you’re looking for' });
  await queryBox.fill('Letters by Ada, with a joyful account; include audio interviews from last year');
  const staleSuggestionResponse = page.waitForResponse((response) => new URL(response.url()).pathname === '/api/v1/discovery/query/suggestions');
  await sidebar.getByRole('button', { name: 'Find documents' }).click();
  await suggestionStarted.promise;
  await page.getByText('Interpreting your request…').waitFor();
  await queryBox.fill('A newer query');
  heldSuggestion.resolve();
  await staleSuggestionResponse;
  await page.waitForTimeout(50);
  assert.equal(await sidebar.getByText('Model notes · coverage unverified').count(), 0, 'late proposal cannot restore stale criteria');
  assert.equal(searches.length, 2, 'stale proposal must not launch a document search');

  // The sidebar shows generated criteria and lets the user search immediately without editing first.
  await sidebar.getByRole('button', { name: 'Find documents' }).click();
  await sidebar.getByText('Model notes · coverage unverified').waitFor();
  assert.equal(searches.length, 2, 'a proposal does not search before explicit confirmation');
  assert.equal(await page.locator('.results-list').count(), 0);
  await sidebar.locator('.proposal-review summary').click();
  await sidebar.getByText('date · unresolved').waitFor();
  await sidebar.getByText('medium · unserved').waitFor();
  await sidebar.getByText('The requested period needs review.').waitFor();
  await sidebar.getByText('Audio is not served.').waitFor();
  assert.equal(await sidebar.getByRole('button', { name: 'Confirm and show documents' }).count(), 1, 'the proposal is not itself confirmation');
  const assistedCard = page.locator('.document-card').filter({ hasText: 'Verified matches' });
  await sidebar.getByRole('button', { name: 'Confirm and show documents' }).click();
  await assistedCard.waitFor();
  assert.equal(searches.length, 3, 'one sidebar action shows documents without requiring a refinement step');
  assert.deepEqual(searches[2].authors.names, ['Ada']);
  assert.deepEqual(searches[2].feelings.exact_labels, ['joy']);
  await sidebar.locator('.criteria-group').first().locator('summary').click();
  await sidebar.getByRole('textbox', { name: 'Author name 1' }).fill('Edited suggestion');
  assert.equal(await page.locator('.results-list').count(), 0, 'sidebar edits invalidate displayed documents');
  await sidebar.getByRole('button', { name: 'Confirm and update results' }).click();
  await page.locator('.document-card').filter({ hasText: 'Verified matches' }).waitFor();
  assert.equal(searches.length, 4);
  assert.deepEqual(searches[3].authors.names, ['Edited suggestion']);

  await queryBox.fill('Changed after the confirmed search');
  assert.equal(await page.locator('.results-list').count(), 0);
  assert.equal(await sidebar.getByRole('button', { name: 'Find documents' }).count(), 1);
  assert.deepEqual(embeddingCalls, []);
  assert.deepEqual(pageErrors, []);
});
