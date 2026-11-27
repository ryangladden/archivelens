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
  feelings: ['joy', 'sadness'],
  themes: ['family_life'],
  relationships: ['sister'],
  document_types: ['letter']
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
          excluded_document_count_available: true
        },
        context_coverage: {
          result_scope: 'top 20 by currently verified evidence',
          missing_embedding_documents: 2,
          missing_embedding_count_available: true
        },
        cards: []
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

  await page.getByLabel('Describe the passage meaning to check').fill('a family journey');
  await page.getByText('Semantic context: a family journey', { exact: true }).waitFor();
  await page.getByLabel('Exact feeling').selectOption('joy');
  await page.getByText('Exact feeling: joy', { exact: true }).waitFor();
  assert.equal(await confirmation.isEnabled(), true, 'selection should enable the confirmation checkbox');
  assert.equal(await submit.isDisabled(), true, 'query must remain disabled until confirmation');

  await confirmation.check();
  assert.equal(await submit.isEnabled(), true, 'explicit confirmation should enable submission');
  await submit.click();
  await page.getByRole('heading', { name: 'Checked results' }).waitFor();
  assert.equal(submittedCriteria.length, 1);
  assert.equal(submittedCriteria[0].feelings.exact, 'joy');
  assert.equal(submittedCriteria[0].context, 'a family journey');

  await page.getByLabel('Describe the passage meaning to check').fill('another safe test phrase');
  await page.getByText('Semantic context: another safe test phrase', { exact: true }).waitFor();
  assert.equal(await confirmation.isChecked(), false, 'changing a selection must clear confirmation');
  assert.equal(await submit.isDisabled(), true, 'changed criteria require confirmation again');
  assert.equal(await page.getByRole('heading', { name: 'Checked results' }).count(), 0, 'changing a selection must clear prior results');
  assert.deepEqual(pageErrors, []);
});
