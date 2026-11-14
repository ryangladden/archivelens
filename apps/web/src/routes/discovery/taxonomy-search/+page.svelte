<script lang="ts">
  import { onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import AppShell from '#lib/AppShell.svelte';
  import { currentUser, taxonomySearchOptions, searchTaxonomy, formatApiError, type User, type TaxonomySearchPage } from '#lib/api.ts';
  import type { TaxonomyOptions } from '#lib/discovery-review.ts';
  let user: User | null = null;
  let options: TaxonomyOptions | null = null;
  let theme = '';
  let emotion = '';
  let result: TaxonomySearchPage | null = null;
  let error = '';
  let busy = false;
  let loading = true;
  onMount(() => { void initialize(); });
  async function initialize() {
    try {
      user = await currentUser();
      if (!user) { await goto('/'); return; }
      if (user.password_reset_required) { await goto('/account'); return; }
      options = await taxonomySearchOptions();
    } catch (cause) { error = formatApiError(cause, 'Limited taxonomy search is unavailable.'); }
    finally { loading = false; }
  }
  async function run(cursor = '') {
    if (busy || !options || (!cursor && !theme && !emotion)) return;
    busy = true; error = '';
    if (!cursor) result = null;
    try {
      const page = await searchTaxonomy(cursor ? { cursor } : { theme: theme || undefined, emotion: emotion || undefined, page_size: 10 });
      if (page.scope !== 'limited_taxonomy_evidence' || !Array.isArray(page.leads)) throw new Error('Unexpected taxonomy response');
      result = cursor && result ? { ...page, leads: [...result.leads, ...page.leads] } : page;
    } catch (cause) {
      result = null; // never leave a stale lead visible after a failed recheck
      error = formatApiError(cause, 'Current evidence could not be checked. Start a new search.');
    } finally { busy = false; }
  }
</script>
{#if user}
  <AppShell {user} active="documents">
    <main class="library">
      <h1>Limited taxonomy search</h1>
      <p>Find source-linked passages labelled by the current classifier in accessible, completely classified visual documents. This is not natural-language story discovery, semantic relevance, a generated narrative, or an exhaustive archive search.</p>
      {#if options}
        <form onsubmit={(event) => { event.preventDefault(); void run(); }}>
          <label for="taxonomy-theme">Theme</label>
          <select id="taxonomy-theme" bind:value={theme} onchange={() => { result = null; }} disabled={busy}><option value="">Any selected emotion only / none</option>{#each options.themes as label}<option value={label}>{label.replaceAll('_', ' ')}</option>{/each}</select>
          <label for="taxonomy-emotion">Emotion</label>
          <select id="taxonomy-emotion" bind:value={emotion} onchange={() => { result = null; }} disabled={busy}><option value="">Any selected theme only / none</option>{#each options.emotions as label}<option value={label}>{label.replaceAll('_', ' ')}</option>{/each}</select>
          <button type="submit" disabled={busy || (!theme && !emotion)}>Search exact labels</button>
        </form>
        <p>Either selected label can qualify a document. Results are ordered by the number of requested categories supported by one passage; ties use document ID, not a relevance score.</p>
      {/if}
      {#if loading}<p>Loading supported labels…</p>{/if}
      {#if error}<p role="alert">{error}</p>{/if}
      {#if result}
        <p>{result.notice}</p>
        {#if result.leads.length === 0}<p>No checked matches in this limited search.</p>{/if}
        <ol>{#each result.leads as lead (lead.document_id)}
          <li><a href={lead.source_url}><strong>{lead.title}</strong> — open source{lead.pages.length ? ` (page ${lead.pages[0]})` : ''}</a>
            <p>{lead.snippet}</p><p>{lead.support.map((item) => `${item.kind}: ${item.label} (exact; classifier-assigned to this passage)`).join(' · ')}</p>
          </li>
        {/each}</ol>
        {#if result.next_cursor}<button disabled={busy} onclick={() => void run(result?.next_cursor ?? '')}>More checked leads</button>{/if}
      {/if}
    </main>
  </AppShell>
{/if}
