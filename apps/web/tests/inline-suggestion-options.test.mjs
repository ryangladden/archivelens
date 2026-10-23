import assert from 'node:assert/strict';
import { test } from 'node:test';
import { createServer } from 'vite';

test('one transcription suggestion presents its distinct replacement options', async (t) => {
  const server = await createServer({ server: { middlewareMode: true, hmr: false }, appType: 'custom' });
  t.after(() => server.close());
  const { render } = await server.ssrLoadModule('svelte/server');
  const { default: Menu } = await server.ssrLoadModule('/src/lib/InlineSuggestionMenu.svelte');
  const suggestion = {
    id: 'id', span_id: 'span', type: 'transcription_correction', state: 'proposed',
    original_text: 'litle', suggested_text: 'little',
    options: [{ text: 'little', source: 'both' }, { text: 'littler', source: 'llm' }]
  };
  const html = render(Menu, { props: {
    suggestion, canReview: true, busy: false, error: '', left: 0, top: 0,
    onClose: () => {}, onReview: () => {}
  } }).body;
  assert.equal((html.match(/aria-label="Use /g) ?? []).length, 2);
  assert.match(html, /Use little/);
  assert.match(html, /Use littler/);
  assert.match(html, /Original: <q>litle<\/q>/);
});
