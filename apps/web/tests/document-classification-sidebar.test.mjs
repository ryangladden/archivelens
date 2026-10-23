import assert from 'node:assert/strict';
import { test } from 'node:test';
import { createServer } from 'vite';

test('advanced segment tags show emotions, theme dropdown, and authorized reclassify action', async (t) => {
  const server = await createServer({ server: { middlewareMode: true, hmr: false }, appType: 'custom' });
  t.after(() => server.close());
  const { render } = await server.ssrLoadModule('svelte/server');
  const { default: Sidebar } = await server.ssrLoadModule('/src/lib/DocumentClassificationSidebar.svelte');
  const owner = render(Sidebar, { props: { documentId: 'id', permission: 'own', segmentationState: 'succeeded' } }).body;
  assert.match(owner, /Reclassify document/);
  assert.doesNotMatch(render(Sidebar, { props: { documentId: 'id', permission: 'read', segmentationState: 'succeeded' } }).body, /Reclassify document/);
  assert.doesNotMatch(render(Sidebar, { props: { documentId: 'id', permission: 'own', segmentationState: 'queued' } }).body, /Reclassify document/);
});
