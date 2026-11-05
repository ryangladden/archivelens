import assert from 'node:assert/strict';
import { test } from 'node:test';
import { createServer } from 'vite';

test('inline Person menu offers review for proposed tags and profile for accepted tags', async (t) => {
  const server = await createServer({ server: { middlewareMode: true, hmr: false }, appType: 'custom' });
  t.after(() => server.close());
  const { render } = await server.ssrLoadModule('svelte/server');
  const { default: Menu } = await server.ssrLoadModule('/src/lib/PdfPersonTagMenu.svelte');
  const personId = '00000000-0000-4000-8000-000000000009';
  const props = { documentId: 'doc', onRefresh: async () => {}, onClose: () => {} };
  const proposed = render(Menu, { props: { ...props, suggestion: { id: 'tag', state: 'proposed', original_text: 'Billy', suggested_text: 'Billy' } } }).body;
  assert.match(proposed, /data-viewer-popup/);
  assert.match(proposed, /Tag “Billy”/);
  assert.match(proposed, /Reject suggestion/);
  const accepted = render(Menu, { props: { ...props, suggestion: { id: 'tag', state: 'accepted', original_text: 'Billy', suggested_text: 'Billy', person_id: personId } } }).body;
  assert.match(accepted, new RegExp(`/persons/${personId}`));
  assert.match(accepted, /Change tagged Person/);
  assert.doesNotMatch(accepted, /Reject suggestion/);
});
