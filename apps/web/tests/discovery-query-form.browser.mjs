import assert from 'node:assert/strict';
import { test } from 'node:test';
import { resolve } from 'node:path';
import { chromium } from 'playwright';
import { createServer } from 'vite';

const user = {
  id: '00000000-0000-4000-8000-000000000001',
  email: 'test@example.invalid',
  first_name: 'Test',
  last_name: 'User',
  role: 'user',
  password_reset_required: false
};

const queryOptions = {
  feelings: ['joy', 'sadness', 'anxious', 'fear'],
  themes: ['family_life', 'political_civic_life', 'war_military_service'],
  relationships: ['sister'],
  document_types: ['letter'],
  limits: { max_names_per_role: 12, max_taxonomy_labels_per_kind: 13 }
};

test('confirmed Discovery query updates its summary and resets confirmation/results on edits', { timeout: 120_000 }, async (t) => {
  const vite = await createServer({
    configFile: resolve('vite.config.ts'),
    cacheDir: resolve('node_modules/.vite/discovery-query-form-test'),
    logLevel: 'error',
    server: { host: '127.0.0.1', port: 0, strictPort: false, hmr: false }
  });
  let browser;
  t.after(async () => {
    await browser?.close();
    await vite.close();
  });
  await vite.listen();
  const address = vite.httpServer.address();
  assert.ok(address && typeof address === 'object');
  const baseUrl = `http://127.0.0.1:${address.port}`;

  browser = await chromium.launch({
    ...(process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE
      ? { executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE }
      : {})
  });
  const page = await browser.newPage();
  const pageErrors = [];
  const submittedCriteria = [];
  page.on('pageerror', (error) => pageErrors.push(error.message));
  await page.route('**/api/v1/**', async (route) => {
    const { pathname } = new URL(route.request().url());
    if (pathname === '/api/v1/users/me') {
      await route.fulfill({ json: user });
    } else if (pathname === '/api/v1/discovery/status') {
      await route.fulfill({ json: { preview_enabled: false, search_ready: false } });
    } else if (pathname === '/api/v1/discovery/query/options') {
      await route.fulfill({ json: queryOptions });
    } else if (pathname === '/api/v1/discovery/query') {
      const body = route.request().postDataJSON();
      submittedCriteria.push(body.criteria);
      await route.fulfill({ json: {
        score_version: 'discovery-score-v1-increment-4',
        effective_criteria: body.criteria,
        unserved_criteria: [],
        possible_points: 35,
        candidate_limited: false,
        taxonomy_cohort: {
          result_scope: 'top 20 among currently classified documents',
          excluded_unclassified_documents: 0,
          excluded_document_count_available: true,
          label_assessments: [
            { criterion: 'theme', label: 'political_civic_life', matched_documents: 0, verified_nonmatch_documents: 0, unknown_documents: 2 }
          ]
        },
        context_coverage: {
          result_scope: 'top 20 by currently verified evidence',
          missing_embedding_documents: 2,
          missing_embedding_count_available: true
        },
        cards: [{
          document_id: '00000000-0000-4000-8000-000000000002', title: 'Checked test document', score: 15,
          components: { feeling: { points: 15, possible: 15, status: 'matched' } },
          people_evidence: [], classification_evidence: [], matching_sections: [{
            score: 15, snippet: 'A checked passage containing the selected joy label.', truncated: false,
            segment_id: '00000000-0000-4000-8000-000000000003',
            transcription_version_id: '00000000-0000-4000-8000-000000000004',
            normalization_version_id: '00000000-0000-4000-8000-000000000005',
            segmentation_run_id: '00000000-0000-4000-8000-000000000006',
            first_span_id: '00000000-0000-4000-8000-000000000007',
            last_span_id: '00000000-0000-4000-8000-000000000007',
            pages: [], pages_truncated: false,
            classification_support: [{ criterion: 'feeling', label: 'joy', tier: 'exact' }],
            source_url: '/documents/00000000-0000-4000-8000-000000000002?search_span=00000000-0000-4000-8000-000000000007'
          }], matching_sections_truncated: false, source_url: '/documents/00000000-0000-4000-8000-000000000002'
        }]
      } });
    } else {
      await route.fulfill({ status: 404, json: { error: { code: 'not_found', message: 'Not found.' } } });
    }
  });

  await page.goto(`${baseUrl}/discovery/query`);
  await page.getByRole('heading', { name: 'Confirmed Discovery query' }).waitFor();
  const confirmation = page.getByRole('checkbox', { name: 'I confirm these are the criteria I want to search.' });
  const submit = page.getByRole('button', { name: 'Run confirmed query' });
  assert.equal(await confirmation.isDisabled(), true);
  assert.equal(await submit.isDisabled(), true);

  await page.getByRole('textbox', { name: 'Author name 1' }).fill('Alex');
  await page.getByRole('button', { name: 'Add another author name' }).click();
  await page.getByRole('textbox', { name: 'Author name 2' }).fill('alex');
  await page.getByText('Name alternatives must be unique within each role (case-insensitively).').waitFor();
  assert.equal(await confirmation.isDisabled(), true, 'duplicate names should not be confirmable');
  await page.getByRole('textbox', { name: 'Author name 2' }).fill('Casey');
  await page.getByRole('textbox', { name: 'Mentioned Person name 1' }).fill('Sam');
  await page.getByRole('button', { name: 'Add another mentioned Person name' }).click();
  await page.getByRole('textbox', { name: 'Mentioned Person name 2' }).fill('Morgan');
  await page.getByLabel('Describe the passage meaning to check').fill('a family journey');
  await page.getByText('Semantic context: a family journey', { exact: true }).waitFor();
  await page.getByRole('checkbox', { name: 'Exact feeling: joy' }).check();
  await page.getByRole('checkbox', { name: 'Exact feeling: sadness' }).check();
  await page.getByRole('checkbox', { name: 'Adjacent feeling: anxious' }).check();
  assert.equal(await page.getByRole('checkbox', { name: 'Adjacent feeling: joy' }).isDisabled(), true, 'the same label cannot be exact and adjacent');
  await page.getByRole('checkbox', { name: 'Exact theme: family_life' }).check();
  await page.getByRole('checkbox', { name: 'Exact theme: political_civic_life' }).check();
  await page.getByRole('checkbox', { name: 'Adjacent theme: war_military_service' }).check();
  await page.getByText('Exact feelings (any): joy, sadness', { exact: true }).waitFor();
  await page.getByText('Exact themes (any): family_life, political_civic_life', { exact: true }).waitFor();
  assert.equal(await confirmation.isEnabled(), true, 'selection should enable the confirmation checkbox');
  assert.equal(await submit.isDisabled(), true, 'query must remain disabled until confirmation');

  await confirmation.check();
  assert.equal(await submit.isEnabled(), true, 'explicit confirmation should enable submission');
  await submit.click();
  await page.getByRole('heading', { name: 'Checked results' }).waitFor();
  await page.getByText(/2 unknown/).waitFor();
  await page.getByRole('heading', { name: 'Matching sections · up to 3' }).waitFor();
  await page.getByText('Same-segment selected labels: Feeling “joy” (exact)').waitFor();
  await page.getByText('No linked page numbers are available for this segment.').waitFor();
  assert.equal(await page.getByRole('link', { name: 'Open matching section' }).getAttribute('href'),
    '/documents/00000000-0000-4000-8000-000000000002?search_span=00000000-0000-4000-8000-000000000007');
  await page.getByText(/People and metadata remain document-level evidence/).waitFor();
  assert.equal(submittedCriteria.length, 1);
  assert.deepEqual(submittedCriteria[0].authors.names, ['Alex', 'Casey']);
  assert.deepEqual(submittedCriteria[0].mentions.names, ['Sam', 'Morgan']);
  assert.deepEqual(submittedCriteria[0].feelings.exact_labels, ['joy', 'sadness']);
  assert.deepEqual(submittedCriteria[0].feelings.adjacent, ['anxious']);
  assert.deepEqual(submittedCriteria[0].themes.exact_labels, ['family_life', 'political_civic_life']);
  assert.deepEqual(submittedCriteria[0].themes.adjacent, ['war_military_service']);
  assert.equal(submittedCriteria[0].context, 'a family journey');

  await page.getByLabel('Describe the passage meaning to check').fill('another safe test phrase');
  await page.getByText('Semantic context: another safe test phrase', { exact: true }).waitFor();
  assert.equal(await confirmation.isChecked(), false, 'changing a selection must clear confirmation');
  assert.equal(await submit.isDisabled(), true, 'changed criteria require confirmation again');
  assert.equal(await page.getByRole('heading', { name: 'Checked results' }).count(), 0, 'changing a selection must clear prior results');
  assert.deepEqual(pageErrors, []);
});
