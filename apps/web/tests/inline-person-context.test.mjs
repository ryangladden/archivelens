import assert from 'node:assert/strict';
import { test } from 'node:test';
import { createServer } from 'vite';

test('OCR context menu offers Person tagging only to editors while preserving transcription proposals', async (t) => {
  const server = await createServer({ server: { middlewareMode: true, hmr: false }, appType: 'custom' });
  t.after(() => server.close());
  const { render } = await server.ssrLoadModule('svelte/server');
  const { default: Menu } = await server.ssrLoadModule('/src/lib/InlineCorrectionMenu.svelte');
  const props = { originalText: 'Billy', busy: false, error: '', left: 10, top: 10, onClose: () => {}, onSubmit: () => {} };
  const editor = render(Menu, { props: { ...props, canUpdate: true } }).body;
  assert.match(editor, />Tag Person<\/button>/);
  assert.match(editor, /Edit transcription/);
  const reader = render(Menu, { props: { ...props, canUpdate: false } }).body;
  assert.doesNotMatch(reader, />Tag Person<\/button>|>Update<\/button>/);
  assert.match(reader, /Add to suggestions/);
});
