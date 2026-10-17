import assert from 'node:assert/strict';
import { test } from 'node:test';
import { createServer } from 'vite';

test('details-panel correction offers Update only to owners and editors, with a collapsible suggestion list', async (t) => {
  const server = await createServer({ server: { middlewareMode: true, hmr: false }, appType: 'custom' });
  t.after(() => server.close());
  const { render } = await server.ssrLoadModule('svelte/server');
  const { default: Sidebar } = await server.ssrLoadModule('/src/lib/DocumentSuggestionSidebar.svelte');
  const props = {
    suggestions: [], activeId: null,
    draft: { spanId: 'span-1', offset: 0, originalText: 'Jon' },
    availableMessage: '', interactive: true, submitting: false, error: '',
    onSelect: () => {}, onSubmit: () => {}, onCancel: () => {}
  };

  const editor = render(Sidebar, { props: { ...props, canUpdate: true } }).body;
  assert.match(editor, /<details class="suggestion-group[^\"]*" open="">/);
  assert.match(editor, /Transcription Suggestions/);
  assert.match(editor, />Update<\/button>/);
  assert.match(editor, />Suggest<\/button>/);

  const viewer = render(Sidebar, { props: { ...props, canUpdate: false } }).body;
  assert.match(viewer, />Suggest<\/button>/);
  assert.doesNotMatch(viewer, />Update<\/button>/);
});
