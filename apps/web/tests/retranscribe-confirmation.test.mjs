import assert from 'node:assert/strict';
import { test } from 'node:test';
import { createServer } from 'vite';

test('re-transcription warning defaults to keeping recovered lines and explains retained history', async (t) => {
  const server = await createServer({ server: { middlewareMode: true, hmr: false }, appType: 'custom' });
  t.after(() => server.close());
  const { render } = await server.ssrLoadModule('svelte/server');
  const { default: Confirmation } = await server.ssrLoadModule('/src/lib/RetranscribeConfirmation.svelte');
  const html = render(Confirmation, { props: { onCancel: () => {}, onConfirm: () => {} } }).body;
  assert.match(html, /role="alertdialog"[^>]*aria-modal="true"/);
  assert.match(html, /The new transcription will not include any accepted suggestions or edits\./);
  assert.match(html, /Earlier transcriptions, suggestions, and edits remain in history\./);
  assert.match(html, /type="checkbox"[^>]*checked[^>]*> Keep add-a-line changes in the new transcription \(recommended\)/);
  assert.match(html, /Don’t show this warning again/);
});
