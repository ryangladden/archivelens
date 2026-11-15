import assert from 'node:assert/strict';
import { test } from 'node:test';
import { createServer } from 'vite';

const id = '00000000-0000-4000-8000-000000000001';

test('reviewed Person cards render bounded notice, role evidence and safe source action', async (t) => {
  const server = await createServer({ server: { middlewareMode: true, hmr: false }, appType: 'custom' });
  t.after(() => server.close());
  const { render } = await server.ssrLoadModule('svelte/server');
  const { default: Cards } = await server.ssrLoadModule('/src/lib/PersonSearchCards.svelte');
  const page = { scope: 'reviewed_person_first_page', notice: 'Bounded result.', order: 'Equal verified role evidence; deterministic document ID tie-break, not relevance ranking.',
    more_in_bounded_window: true,
    leads: [{ document_id: id, title: 'A <letter>', source_url: `/documents/${id}`, role: 'mention', reason: 'Confirmed permitted mention association' }] };
  const html = render(Cards, { props: { page } }).body;
  assert.match(html, /<article\b[^>]*aria-labelledby=/);
  assert.match(html, /A &lt;letter>/);
  assert.match(html, /Checked mentioned Person role/);
  assert.match(html, /Confirmed permitted mention association/);
  assert.match(html, /further checked matches in this bounded window are not shown/);
  assert.match(html, /href="\/documents\/00000000-0000-4000-8000-000000000001"/);
  assert.match(html, /Open source document/);
  assert.doesNotMatch(html, /snippet|citation|percentage|relationship|#page=/i);
  const noMore = render(Cards, { props: { page: { ...page, more_in_bounded_window: false } } }).body;
  assert.doesNotMatch(noMore, /further checked matches in this bounded window are not shown/);
  const unsafe = render(Cards, { props: { page: { ...page, leads: [{ ...page.leads[0], source_url: 'javascript:alert(1)' }] } } }).body;
  assert.doesNotMatch(unsafe, /href="javascript:/);
  const supported = render(Cards, { props: { page: { ...page, scope: 'reviewed_person_exact_label_first_page',
    leads: [{ ...page.leads[0], exact_label: { kind: 'theme', label: 'family_life', tier: 'exact' },
      snippet: 'Recovered line and second line', pages: [2, 3], source_url: `/documents/${id}#page=2` }] } } }).body;
  assert.match(supported, /Exact theme: family_life/);
  assert.match(supported, /Recovered line and second line/);
  assert.match(supported, /Cited pages: 2, 3/);
  assert.match(supported, /href="\/documents\/00000000-0000-4000-8000-000000000001#page=2"/);
  assert.match(supported, /Open cited source page/);
});
