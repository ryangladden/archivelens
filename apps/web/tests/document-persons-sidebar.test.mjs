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
  const suggestions = [{ id: '00000000-0000-4000-8000-000000000004', type: 'person', state: 'proposed', original_text: 'A. Lovelace', suggested_text: 'Ada Lovelace' }];
  const props = { documentId: '00000000-0000-4000-8000-000000000003', persons, suggestions, onRefresh: async () => {} };

  const editor = render(Sidebar, { props: { ...props, editable: true, reviewable: true } }).body;
  assert.match(editor, /<h3[^>]*>Persons<\/h3>/);
  assert.doesNotMatch(editor, /id="document-persons-content"|aria-controls="document-persons-content"/);
  assert.match(editor, /Authors/);
  assert.match(editor, /Mentions/);
  assert.match(editor, /Ada Lovelace/);
  assert.match(editor, /Grace Hopper/);
  assert.match(editor, /aria-pressed="false">Edit<\/button>/);
  assert.match(editor, /\+ Add Author/);
  assert.match(editor, /\+ Add Mention/);
  assert.match(editor, /Suggested Persons/);
  assert.match(editor, />Reject<\/button>/);
  assert.match(editor, /Person mentioned in/);
  assert.match(editor, /title="Ada Lovelace"/);
  assert.doesNotMatch(editor, /Remove Ada Lovelace/i);

  const reader = render(Sidebar, { props: { ...props, editable: false } }).body;
  assert.match(reader, /Ada Lovelace/);
  assert.doesNotMatch(reader, />Edit<\/button>|Add Author|Add Mention|>Reject<\/button>|Remove Ada Lovelace/);

  const referenceID = '00000000-0000-4000-8000-000000000006';
  const referenced = render(Sidebar, { props: { ...props, editable: false,
    spans: [{ id: 'line-1', page_number: 2 }],
    suggestions: [
      { id: referenceID, span_id: 'line-1', type: 'person', state: 'accepted', person_id: persons[1].id, original_text: 'Grace' },
      { id: 'rejected', span_id: 'line-1', type: 'person', state: 'rejected', person_id: persons[1].id, original_text: 'Other' }
    ] } }).body;
  assert.match(referenced, /1 reference/);
  assert.match(referenced, new RegExp(`person_reference=${referenceID}#page=2`));
  assert.doesNotMatch(referenced, /person_reference=rejected/);

  const shared = render(Sidebar, { props: { ...props, editable: true, reviewable: false } }).body;
  assert.match(shared, /\+ Add Author/);
  assert.doesNotMatch(shared, /Suggested Persons/);
});
