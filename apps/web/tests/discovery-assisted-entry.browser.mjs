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
  feelings: ['joy'], themes: ['family_life'], relationships: ['sister'], document_types: ['letter'],
  assisted_entry_enabled: true, limits: { max_names_per_role: 12, max_taxonomy_labels_per_kind: 13 }
};

test('legacy Discovery query links permanently redirect to search-first Discovery', { timeout: 120_000 }, async (t) => {
  const vite = await createServer({
    configFile: resolve('vite.config.ts'), cacheDir: resolve('node_modules/.vite/discovery-legacy-route-test'),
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
  const legacyStatuses = [];
  const suggestionCalls = [];
  page.on('response', (response) => {
    if (new URL(response.url()).pathname === '/discovery/query') legacyStatuses.push(response.status());
  });
  await page.route('**/api/v1/**', async (route) => {
    const { pathname } = new URL(route.request().url());
    if (pathname === '/api/v1/users/me') return route.fulfill({ json: user });
    if (pathname === '/api/v1/discovery/query/options') return route.fulfill({ json: options });
    if (pathname === '/api/v1/discovery/query/suggestions') suggestionCalls.push(route.request().postDataJSON());
    return route.fulfill({ status: 404, json: { error: { code: 'not_found', message: 'Not found.' } } });
  });

  await page.goto(`http://127.0.0.1:${address.port}/discovery/query`);
  await page.getByRole('heading', { name: 'Find the story in your archive.' }).waitFor();
  assert.equal(new URL(page.url()).pathname, '/discovery');
  assert.deepEqual(legacyStatuses, [308]);
  assert.deepEqual(suggestionCalls, [], 'redirecting a legacy link must not trigger interpretation');
  assert.equal(await page.getByRole('link', { name: 'Discovery Search' }).getAttribute('href'), '/discovery');
});
