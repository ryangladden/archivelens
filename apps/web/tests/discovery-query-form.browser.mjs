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
  assisted_entry_enabled: true,
  limits: { max_names_per_role: 12, max_taxonomy_labels_per_kind: 13 }
};
const docIDs = [1, 2, 3, 4].map((number) => `00000000-0000-4000-8000-${String(number).padStart(12, '0')}`);
const spanID = '00000000-0000-4000-8000-000000000011';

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
      person_id: '00000000-0000-4000-8000-000000000021', person_name: 'Ada Example', role: 'author', matched_by: 'name'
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

test('search-first Discovery reviews proposals, keeps manual mode local, and invalidates stale work', { timeout: 120_000 }, async (t) => {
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
      if (holdNextSuggestion) {
        holdNextSuggestion = false;
        suggestionStarted.resolve();
        await heldSuggestion.promise;
      }
      return route.fulfill({ json: proposal(body.query) });
    }
    if (pathname === '/api/v1/discovery/query') {
      const body = route.request().postDataJSON();
      searches.push(body.criteria);
      if (holdNextSearch) {
        holdNextSearch = false;
        searchStarted.resolve();
        await heldSearch.promise;
      }
      return route.fulfill({ json: result(body.criteria) });
    }
    if (pathname.includes('/embeddings/')) embeddingCalls.push(pathname);
    return route.fulfill({ status: 404, json: { error: { code: 'not_found', message: 'Not found.' } } });
  });

  await page.goto(`http://127.0.0.1:${address.port}/discovery`);
  await page.getByRole('heading', { name: 'Find the story in your archive.' }).waitFor();
  const navigation = page.getByRole('link', { name: 'Discovery Search' });
  assert.equal(await navigation.getAttribute('href'), '/discovery');
  assert.equal(await navigation.getAttribute('aria-current'), 'page');
  assert.equal(suggestionBodies.length, 0, 'opening the page must not interpret a query');

  // Manual mode submits only confirmed criteria and never invokes suggestions.
  await page.getByRole('button', { name: 'Manual search' }).click();
  await page.getByRole('button', { name: '+ Add name' }).first().click();
  await page.getByRole('textbox', { name: 'Author name 1' }).fill('Ada');
  await page.getByRole('checkbox', { name: 'joy', exact: true }).first().check();
  const confirmation = page.getByRole('checkbox', { name: /reviewed these criteria and want to search/ });
  const searchButton = page.getByRole('button', { name: /Search documents/ });
  assert.equal(await confirmation.isChecked(), false);
  await confirmation.check();
  const firstSearchResponse = page.waitForResponse((response) => new URL(response.url()).pathname === '/api/v1/discovery/query');
  await searchButton.click();
  await searchStarted.promise;
  await page.getByRole('heading', { name: 'Checking your archive…' }).waitFor();
  assert.equal(await page.locator('.skeleton').count(), 3, 'search shows loading skeleton cards');
  await page.getByRole('textbox', { name: 'Author name 1' }).fill('Changed while checking');
  assert.equal(await confirmation.isChecked(), false, 'editing during search clears confirmation');
  assert.equal(await page.getByRole('heading', { name: 'Documents' }).count(), 0, 'editing during search clears results');
  heldSearch.resolve();
  await firstSearchResponse;
  await page.waitForTimeout(50);
  assert.equal(await page.getByRole('heading', { name: 'Documents' }).count(), 0, 'late search response cannot restore stale results');
  assert.equal(await confirmation.isChecked(), false, 'late search response cannot restore confirmation');
  assert.equal(suggestionBodies.length, 0, 'manual mode makes no interpretation-model calls');

  // A fresh explicit confirmation returns points and checked source links; unknowns never get red Xs.
  await confirmation.check();
  await page.getByRole('button', { name: /Search documents/ }).click();
  await page.getByRole('heading', { name: 'Documents' }).waitFor();
  const matchedCard = page.locator('.card').filter({ hasText: 'Verified matches' });
  const negativeCard = page.locator('.card').filter({ hasText: 'Verified nonmatches' });
  const unknownCard = page.locator('.card').filter({ hasText: 'Unknown evidence' });
  const unrecognizedCard = page.locator('.card').filter({ hasText: 'Unrecognized and missing evidence' });
  assert.equal(await matchedCard.locator('li.positive').count(), 2);
  assert.equal(await negativeCard.locator('li.negative').count(), 2);
  assert.equal(await unknownCard.locator('li.uncertain').count(), 2);
  assert.equal(await unrecognizedCard.locator('li.uncertain').count(), 2);
  assert.match(await matchedCard.locator('.score').innerText(), /35\s*\/\s*35 points/);
  assert.doesNotMatch(await matchedCard.locator('.score').innerText(), /%/);
  assert.equal(await matchedCard.getByRole('link', { name: 'Read this passage →' }).getAttribute('href'),
    `/documents/${docIDs[0]}?search_span=${spanID}`);
  await matchedCard.getByText('Other checked citations').click();
  assert.equal(await matchedCard.getByRole('link', { name: 'Read checked citation →' }).getAttribute('href'),
    `/documents/${docIDs[0]}?search_span=${spanID}`);
  assert.equal(await matchedCard.getByRole('link', { name: 'Open document →' }).getAttribute('href'), `/documents/${docIDs[0]}`);
  assert.equal(suggestionBodies.length, 0);
  assert.deepEqual(embeddingCalls, []);

  // Editing a criterion after results removes the old result and requires reconfirmation.
  await page.getByRole('textbox', { name: 'Author name 1' }).fill('Edited after results');
  assert.equal(await confirmation.isChecked(), false);
  assert.equal(await page.getByRole('heading', { name: 'Documents' }).count(), 0);

  // A late interpretation response for the previous query cannot repopulate the proposal.
  await page.getByRole('button', { name: 'Describe a search' }).click();
  const queryBox = page.getByRole('textbox', { name: 'What would you like to find?' });
  await queryBox.fill('Letters by Ada, with a joyful account; include audio interviews from last year');
  const staleSuggestionResponse = page.waitForResponse((response) => new URL(response.url()).pathname === '/api/v1/discovery/query/suggestions');
  await page.getByRole('button', { name: 'Explore this search →' }).click();
  await suggestionStarted.promise;
  await page.getByRole('heading', { name: 'Finding the shape of your search…' }).waitFor();
  assert.equal(await page.locator('.skeleton').count(), 3, 'suggestion flow shows loading skeletons');
  await queryBox.fill('A newer query');
  heldSuggestion.resolve();
  await staleSuggestionResponse;
  await page.waitForTimeout(50);
  assert.equal(await page.getByText('Proposal only · coverage unverified', { exact: false }).count(), 0,
    'late suggestion response cannot restore an outdated proposal');

  // Review unresolved and unserved output, edit the form, explicitly confirm, then search.
  await page.getByRole('button', { name: 'Explore this search →' }).click();
  await page.getByText('Proposal only · coverage unverified', { exact: false }).waitFor();
  await page.getByText('date · unresolved').waitFor();
  await page.getByText('medium · unserved').waitFor();
  await page.getByText('The requested period needs review.').waitFor();
  await page.getByText('Audio is not served.').waitFor();
  await page.getByText('Model-attributed phrase (unverified)', { exact: false }).waitFor();
  assert.equal(await queryBox.inputValue(), 'A newer query', 'the edited query remains visible beside the proposal');
  await page.getByRole('textbox', { name: 'Author name 1' }).fill('Edited suggestion');
  assert.equal(await confirmation.isChecked(), false, 'editing a suggested criterion requires fresh confirmation');
  await confirmation.check();
  await page.getByRole('button', { name: /Search documents/ }).click();
  await page.getByRole('heading', { name: 'Documents' }).waitFor();
  assert.equal(searches.length, 3);
  assert.deepEqual(searches[2].authors.names, ['Edited suggestion']);
  assert.deepEqual(searches[2].feelings.exact_labels, ['joy']);
  assert.equal(suggestionBodies.length, 2);

  await queryBox.fill('Changed after the confirmed search');
  assert.equal(await confirmation.count(), 0, 'editing the original query returns to the unconfirmed pre-proposal state');
  assert.equal(await page.getByRole('heading', { name: 'Documents' }).count(), 0, 'editing the original query removes stale results');
  assert.deepEqual(embeddingCalls, []);
  assert.deepEqual(pageErrors, []);
});
