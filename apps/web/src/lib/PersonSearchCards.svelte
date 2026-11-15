<script lang="ts">
  import type { PersonSearchPage } from '#lib/api.ts';
  let { page }: { page: PersonSearchPage } = $props();
  // Only internal document routes for the checked document ID may be links.
  const safeSource = (id: string, url: string, pages?: number[]) =>
    /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(id) &&
    url === (pages?.length ? `/documents/${id}#page=${pages[0]}` : `/documents/${id}`);
</script>

<section aria-label="Person search cards" class="person-results">
  <h3>Checked Person-linked documents</h3>
  <p>{page.notice} {page.order}</p>
  <p role="status">{page.more_in_bounded_window
      ? 'First page only: further checked matches in this bounded window are not shown. There is no next page.'
      : 'First page of this bounded search. No archive-wide completeness is claimed.'}</p>
  {#if page.leads.length === 0}<p>No permitted matches in this bounded search.</p>{/if}
  <ul class="person-cards">
    {#each page.leads as lead (lead.document_id)}
      <li><article class="person-card" aria-labelledby={`person-card-${lead.document_id}`}>
        <h4 id={`person-card-${lead.document_id}`}>{lead.title}</h4>
        <p><strong>Checked {lead.role === 'author' ? 'author' : 'mentioned Person'} role</strong> — {lead.reason}</p>
        {#if lead.exact_label && lead.snippet && lead.pages?.length}
          <p><strong>Exact {lead.exact_label.kind}: {lead.exact_label.label}</strong> — selected passage support</p>
          <blockquote>{lead.snippet}</blockquote>
          <p>Cited {lead.pages.length === 1 ? 'page' : 'pages'}: {lead.pages.join(', ')}</p>
        {/if}
        {#if safeSource(lead.document_id, lead.source_url, lead.pages)}<a href={lead.source_url} aria-label={`Open ${lead.pages?.length ? 'cited page in' : 'source document:'} ${lead.title}`}>Open {lead.pages?.length ? 'cited source page' : 'source document'}</a>{/if}
      </article></li>
    {/each}
  </ul>
</section>

<style>
  .person-results { margin-top: 1.5rem; }
  .person-cards { padding: 0; list-style: none; display: grid; gap: .8rem; }
  .person-card { padding: 1rem; border: 1px solid var(--border, #ccd2d9); border-radius: .6rem; background: var(--surface, #fff); }
  .person-card h4 { margin: 0 0 .5rem; }
  .person-card p { margin: .5rem 0; }
  .person-card a { display: inline-block; margin-top: .5rem; }
</style>
