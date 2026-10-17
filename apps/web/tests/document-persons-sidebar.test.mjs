import assert from 'node:assert/strict';
import { test } from 'node:test';
import { createServer } from 'vite';

test('document Persons stay compact and editing controls respect view access', async (t) => {
  const server = await createServer({ server: { middlewareMode: true, hmr: false }, appType: 'custom' });
  t.after(() => server.close());
  const { render } = await server.ssrLoadModule('svelte/server');
  const { default: Sidebar } = await server.ssrLoadModule('/src/lib/DocumentPersonsSidebar.svelte');
  const persons = [
    { id: '00000000-0000-4000-8000-000000000001', first_name: 'Ada', last_name: 'Lovelace', portrait_state: 'created', role: 'author' },
    { id: '00000000-0000-4000-8000-000000000002', first_name: 'Grace', last_name: 'Hopper', portrait_state: 'created', role: 'mention' }
  ];
  const props = { documentId: '00000000-0000-4000-8000-000000000003', persons, onRefresh: async () => {} };

  const editor = render(Sidebar, { props: { ...props, editable: true } }).body;
  assert.match(editor, /<h3[^>]*>Persons<\/h3>/);
  assert.match(editor, /Authors/);
  assert.match(editor, /Mentions/);
  assert.match(editor, /Ada Lovelace/);
  assert.match(editor, /Grace Hopper/);
  assert.match(editor, /aria-pressed="false">Edit<\/button>/);
  assert.match(editor, /Add author/);
  assert.match(editor, /Add mention/);
  assert.doesNotMatch(editor, /relationship|Remove Ada Lovelace/i);

  const reader = render(Sidebar, { props: { ...props, editable: false } }).body;
  assert.match(reader, /Ada Lovelace/);
  assert.doesNotMatch(reader, />Edit<\/button>|Add author|Add mention|Remove Ada Lovelace/);
});
