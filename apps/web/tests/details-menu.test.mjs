import assert from 'node:assert/strict';
import { test } from 'node:test';
import { createServer } from 'vite';

test('details menu presents its title as the page heading and can be reused without a close action', async (t) => {
  const server = await createServer({ server: { middlewareMode: true, hmr: false }, appType: 'custom' });
  t.after(() => server.close());
  const { render } = await server.ssrLoadModule('svelte/server');
  const { default: DetailsMenu } = await server.ssrLoadModule('/src/lib/DetailsMenu.svelte');

  const documentMenu = render(DetailsMenu, { props: { id: 'document-details', title: 'A family letter', eyebrow: 'Document details', closeable: false } }).body;
  assert.match(documentMenu, /<aside[^>]*aria-label="A family letter"/);
  assert.match(documentMenu, /<h1[^>]*>A family letter/);
  assert.match(documentMenu, /Document details/);
  assert.doesNotMatch(documentMenu, /panel-close/);

  const personMenu = render(DetailsMenu, { props: { id: 'person-details', title: 'Ada Lovelace', eyebrow: 'Person details', closeable: false } }).body;
  assert.match(personMenu, /<h1[^>]*>Ada Lovelace/);
  assert.match(personMenu, /Person details/);
});
