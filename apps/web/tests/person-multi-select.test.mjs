import assert from 'node:assert/strict';
import { test } from 'node:test';
import { createServer } from 'vite';

test('shared Person picker puts suggested matches before the accessible list', async (t) => {
  const server = await createServer({ server: { middlewareMode: true, hmr: false }, appType: 'custom' });
  t.after(() => server.close());
  const { render } = await server.ssrLoadModule('svelte/server');
  const { default: Picker } = await server.ssrLoadModule('/src/lib/PersonMultiSelect.svelte');
  const people = [
    { id: '1', first_name: 'Jane', last_name: 'Smith', portrait_state: 'created' },
    { id: '2', first_name: 'John', last_name: 'Smith', portrait_state: 'created' }
  ];
  const html = render(Picker, { props: {
    label: 'Mentioned person', selected: [], suggested: [people[0]], allOptions: people,
    multiple: false, createName: 'Jane Smith', onselect: () => {}, onquickcreate: () => {}
  } }).body;
  assert.ok(html.indexOf('Suggested matches') < html.indexOf('Jane Smith'));
  assert.ok(html.indexOf('Jane Smith') < html.indexOf('All Persons'));
  assert.ok(html.indexOf('All Persons') < html.indexOf('John Smith'));
  assert.match(html, /Create a new Person/);
});
