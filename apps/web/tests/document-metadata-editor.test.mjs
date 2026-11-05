import assert from 'node:assert/strict';
import { test } from 'node:test';
import { createServer } from 'vite';

const document = {
  id: '00000000-0000-4000-8000-000000000001',
  title: 'A family letter',
  document_type: 'letter',
  date: undefined,
  location: undefined
};

test('metadata editor shows editable missing values and plain read-only placeholders', async (t) => {
  const server = await createServer({ server: { middlewareMode: true, hmr: false }, appType: 'custom' });
  t.after(() => server.close());
  const { render } = await server.ssrLoadModule('svelte/server');
  const { default: MetadataEditor } = await server.ssrLoadModule('/src/lib/DocumentMetadataEditor.svelte');

  const editable = render(MetadataEditor, { props: { document, canEdit: true, onDocumentChange: () => {} } }).body;
  assert.match(editable, /Letter or correspondence/);
  assert.doesNotMatch(editable, /<h1|A family letter/);
  assert.match(editable, />Edit<\/button>/);
  assert.doesNotMatch(editable, />Add a date<\/button>|>Add Location<\/button>/);
  assert.doesNotMatch(editable, /Your access/);
  assert.doesNotMatch(editable, /Suggest Date|Suggest Location/);

  const readOnly = render(MetadataEditor, { props: { document, canEdit: false, onDocumentChange: () => {} } }).body;
  assert.match(readOnly, /Not specified/);
  assert.doesNotMatch(readOnly, /Suggest Date|Suggest Location|<button|Your access/);
});

test('metadata editor presents saved values without edit controls', async (t) => {
  const server = await createServer({ server: { middlewareMode: true, hmr: false }, appType: 'custom' });
  t.after(() => server.close());
  const { render } = await server.ssrLoadModule('svelte/server');
  const { default: MetadataEditor } = await server.ssrLoadModule('/src/lib/DocumentMetadataEditor.svelte');

  const html = render(MetadataEditor, {
    props: {
      document: { ...document, date: '1960-01-02', location: 'Denver, Colorado' },
      canEdit: true,
      onDocumentChange: () => {}
    }
  }).body;
  assert.match(html, /Jan 2, 1960/);
  assert.match(html, /Denver, Colorado/);
  assert.match(html, />Edit<\/button>/);
  assert.match(html, />Letter or correspondence<\/dd>/);
  assert.doesNotMatch(html, /Add a date|Add Location|Your access/);
});
