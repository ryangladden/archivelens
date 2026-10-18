import assert from 'node:assert/strict';
import { test } from 'node:test';
import { createServer } from 'vite';

test('library heading keeps page actions in their supplied order', async (t) => {
  const server = await createServer({ server: { middlewareMode: true, hmr: false }, appType: 'custom' });
  t.after(() => server.close());
  const { render } = await server.ssrLoadModule('svelte/server');
  const { createRawSnippet } = await server.ssrLoadModule('svelte');
  const { default: LibraryPageHeading } = await server.ssrLoadModule('/src/lib/LibraryPageHeading.svelte');
  const actions = createRawSnippet(() => ({
    render: () => '<button class="button quiet">Add document</button><button class="button primary">Add Person</button>'
  }));

  const html = render(LibraryPageHeading, { props: { title: 'Persons', children: actions } }).body;
  assert.match(html, /<p class="eyebrow">Your archive<\/p>\s*<h1>Persons<\/h1>/);
  assert.match(html, /class="heading-actions"[^>]*>.*Add document.*Add Person/s);
  assert.ok(html.indexOf('Add document') < html.indexOf('Add Person'));
});
