import assert from 'node:assert/strict';
import { test } from 'node:test';
import { resolve } from 'node:path';
import { chromium } from 'playwright';
import { createServer } from 'vite';

const user = {
  id: '00000000-0000-4000-8000-000000000011', email: 'test@example.invalid',
  first_name: 'Test', last_name: 'User', role: 'user', password_reset_required: false
};
const options = {
  feelings: ['sadness'], themes: ['political_civic_life'], relationships: ['sister'], document_types: ['letter'],
  assisted_entry_enabled: true,
  limits: { max_names_per_role: 12, max_taxonomy_labels_per_kind: 13 }
};

function proposal(query) {
  return {
    proposal_version: 'discovery-query-criteria-proposal-v3', reference_date: '2026-02-03', query,
    criterion_coverage: 'unverified',
    coverage_notice: 'Model suggestions may omit clauses. Compare the original query before confirming.',
    provenance: {
      interpretation: { provider: 'openai', model: 'test-extractor', model_version: 'unavailable', prompt_version: 'discovery-query-extraction-v2' },
      decision: { provider: 'jev', model: 'test-decider', model_version: 'jev-1.2.3', prompt_version: 'discovery-query-decisions-v2' }
    },
    proposed_criteria: {
      authors: { names: ['Ada'], relationship_to_user: '' },
      mentions: { names: [], relationship_to_author: '', relationships_to_user: [] },
      date: { min: '', max: '' },
      feelings: { exact: '', exact_labels: [], adjacent: [] },
      themes: { exact: '', exact_labels: ['political_civic_life'], adjacent: [] },
      medium: '', document_type: 'letter', context: ''
    },
    fields: [
      { field: 'authors.names', value: 'Ada', source_phrase: 'by Ada', status: 'proposed', reason_code: 'model_interpretation' },
      { field: 'themes.exact_labels', value: 'political_civic_life', status: 'proposed', reason_code: 'model_taxonomy_proposal' },
      { field: 'date', source_phrase: 'last year', status: 'unresolved', reason_code: 'model_uncertainty', note: 'The calendar period needs review.' },
      { field: 'medium', source_phrase: 'audio', status: 'unserved', reason_code: 'model_uncertainty', note: 'Audio is not served.' }
    ],
    inspection: [
      { stage: 'interpretation', provider: 'openai', model: 'test-extractor', model_version: 'unavailable', prompt_version: 'discovery-query-extraction-v2',
        input: { model: 'test-extractor', input: [{ role: 'user', content: JSON.stringify({ query, reference_date: '2026-02-03' }) }] },
        output: { author_names: [{ value: 'Ada', source_phrase: 'by Ada' }], mentioned_names: [], relationships: [], document_types: [], date: null, semantic_query: '', unresolved: [] } },
      { stage: 'decision_gate', provider: 'jev', model: 'test-decider', model_version: 'jev-1.2.3', prompt_version: 'discovery-query-decisions-v2',
        input: { model: 'test-decider', state: `QUERY:\n${query}`, questions: { theme_intent: {}, emotion_intent: {} } },
        output: { signal_calibration: 'uncalibrated', threshold: 0.5, votes: [{ key: 'theme_intent', status: 'answered', signal: 0.9 }] } },
      { stage: 'decision_labels', batch: 1, batch_count: 1, provider: 'jev', model: 'test-decider', model_version: 'jev-1.2.3', prompt_version: 'discovery-query-decisions-v2',
        input: { model: 'test-decider', state: `QUERY:\n${query}`, questions: { political_civic_life: {} } },
        output: { signal_calibration: 'uncalibrated', threshold: 0.6, votes: [{ key: 'political_civic_life', status: 'answered', signal: 0.92 }] } }
    ]
  };
}

test('assisted entry is deliberate, selective, inspectable, and never searches before confirmation', { timeout: 120_000 }, async (t) => {
  const vite = await createServer({
    configFile: resolve('vite.config.ts'), cacheDir: resolve('node_modules/.vite/discovery-assisted-entry-test'),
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
  const embeddings = [];
  let suggestionAttempts = 0;
  page.on('pageerror', (error) => pageErrors.push(error.message));
  await page.route('**/api/v1/**', async (route) => {
    const { pathname } = new URL(route.request().url());
    if (pathname === '/api/v1/users/me') return route.fulfill({ json: user });
    if (pathname === '/api/v1/discovery/query/options') return route.fulfill({ json: options });
    if (pathname === '/api/v1/discovery/query/suggestions') {
      const body = route.request().postDataJSON();
      suggestionBodies.push(body);
      suggestionAttempts++;
      if (suggestionAttempts === 1) return route.fulfill({ json: proposal(body.query) });
      return route.fulfill({ status: 503, json: { error: { code: 'discovery_suggestions_unavailable', message: 'Suggestions unavailable.', request_id: '123e4567-e89b-42d3-a456-426614174000' } } });
    }
    if (pathname === '/api/v1/discovery/query') {
      searches.push(route.request().postDataJSON());
      const body = route.request().postDataJSON();
      return route.fulfill({ json: {
        score_version: 'discovery-score-v1-increment-4', effective_criteria: body.criteria,
        unserved_criteria: [], possible_points: 35, candidate_limited: false, cards: []
      } });
    }
    if (pathname.includes('/embeddings/')) embeddings.push(pathname);
    return route.fulfill({ status: 404, json: { error: { code: 'not_found', message: 'Not found.' } } });
  });

  await page.goto(`http://127.0.0.1:${address.port}/discovery/query`);
  await page.getByRole('heading', { name: 'Describe what you want to find' }).waitFor();
  assert.equal(await page.getByRole('button', { name: 'Generate suggestions' }).count(), 1);
  assert.equal(suggestionBodies.length, 0, 'page load must not call providers');
  assert.equal(searches.length, 0, 'page load must not search');

  await page.getByRole('button', { name: 'Manual Search' }).click();
  await page.getByRole('heading', { name: 'Choose criteria' }).waitFor();
  await page.getByRole('textbox', { name: 'Author name 1' }).fill('Manual Author');
  assert.equal(suggestionBodies.length, 0, 'manual mode must have zero model calls');
  await page.getByRole('button', { name: 'Assisted Search' }).click();
  await page.getByRole('textbox', { name: 'Your request' }).fill('Letters by Ada about politics from last year; include audio interviews');
  assert.equal(searches.length, 0);

  await page.getByRole('button', { name: 'Generate suggestions' }).click();
  await page.getByText('Original query sent').waitFor();
  assert.deepEqual(suggestionBodies, [{ query: 'Letters by Ada about politics from last year; include audio interviews' }]);
  assert.equal(searches.length, 0, 'suggestion generation must not call the query endpoint');
  assert.deepEqual(embeddings, [], 'suggestion generation must not embed');
  await page.getByText('Model suggestions may omit clauses.', { exact: false }).waitFor();
  await page.getByText('Inclusive date range · unresolved', { exact: true }).waitFor();
  await page.getByText('Audio is not served.', { exact: false }).waitFor();
  await page.getByText(/Model input and output · 3 bounded calls/).click();
  await page.getByText('Exact model input payload').first().waitFor();
  await page.getByText('Bounded parsed output').first().waitFor();
  const inspectedBatch = await page.locator('.inspection-call').nth(2).innerText();
  assert.match(inspectedBatch, /decision labels/);
  assert.match(inspectedBatch, /batch 1 of 1/);
  assert.equal(await page.getByRole('textbox', { name: 'Author name 1' }).inputValue(), 'Manual Author', 'proposal generation must not auto-apply');

  await page.getByRole('checkbox', { name: 'Select to apply' }).nth(0).check();
  await page.getByRole('checkbox', { name: 'Select to apply' }).nth(1).check();
  await page.getByRole('button', { name: 'Apply selected suggestions to the editable form' }).click();
  assert.equal(await page.getByRole('textbox', { name: 'Author name 1' }).inputValue(), 'Manual Author');
  assert.equal(await page.getByRole('textbox', { name: 'Author name 2' }).inputValue(), 'Ada', 'manual author value should be preserved');
  assert.equal(await page.getByRole('checkbox', { name: 'Exact theme: political_civic_life' }).isChecked(), true);
  const confirmation = page.getByRole('checkbox', { name: 'I confirm these are the criteria I want to search.' });
  const submit = page.getByRole('button', { name: 'Run confirmed query' });
  assert.equal(await confirmation.isChecked(), false, 'applying suggestions never confirms');
  assert.equal(await submit.isDisabled(), true, 'search cannot run before explicit confirmation');
  assert.equal(searches.length, 0);

  await confirmation.check();
  await submit.click();
  await page.getByRole('heading', { name: 'Checked results' }).waitFor();
  assert.equal(searches.length, 1);
  assert.deepEqual(searches[0].criteria.authors.names, ['Manual Author', 'Ada']);
  assert.deepEqual(searches[0].criteria.themes.exact_labels, ['political_civic_life']);

  await page.getByRole('textbox', { name: 'Author name 1' }).fill('Changed manually');
  assert.equal(await confirmation.isChecked(), false, 'editing criteria after results clears confirmation');
  assert.equal(await page.getByRole('heading', { name: 'Checked results' }).count(), 0, 'editing criteria clears old results');
  await page.getByRole('button', { name: 'Assisted Search' }).click();
  await page.getByRole('textbox', { name: 'Your request' }).fill('A different query with unsupported video');
  await page.getByRole('button', { name: 'Generate suggestions' }).click();
  await page.getByText(/Request ID: 123e4567-e89b-42d3-a456-426614174000/).waitFor();
  assert.equal(await page.getByRole('textbox', { name: 'Author name 1' }).inputValue(), 'Changed manually', 'assistant failure preserves manual edits');
  assert.equal(searches.length, 1, 'assistant failure must not search');
  assert.equal(suggestionBodies.length, 2);
  assert.deepEqual(embeddings, []);
  assert.deepEqual(pageErrors, []);
});
