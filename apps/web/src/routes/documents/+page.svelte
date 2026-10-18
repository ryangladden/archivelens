<script lang="ts">
  import { onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import AppShell from '#lib/AppShell.svelte';
  import LibraryPageHeading from '#lib/LibraryPageHeading.svelte';
  import PersonModal from '#lib/PersonModal.svelte';
  import UploadModal from '#lib/UploadModal.svelte';
  import { currentUser, formatApiError, getArtifact, getPersonPortrait, listDocuments, type Document, type User } from '#lib/api.ts';

  let user: User | null = null;
  let documents: Document[] = [];
  let currentPage = 1;
  let pageSize: 10 | 20 | 30 | 50 | 75 | 100 = 20;
  let totalDocuments = 0;
  let totalPages = 0;
  let thumbnailUrls: Record<string, string> = {};
  let authorPortraitUrls: Record<string, string> = {};
  let loading = true;
  let error = '';
  let uploadOpen = false;
  let personOpen = false;
  let viewMode: 'cards' | 'list' = 'cards';
  let toast = '';
  let toastTimer: ReturnType<typeof setTimeout> | undefined;
  let sessionLoading = true;
  let sessionError = '';

  onMount(() => {
    viewMode = (localStorage.getItem('archivelens.document-view') as 'cards' | 'list') || 'cards';
    const rememberedPageSize = Number(localStorage.getItem('archivelens.document-page-size'));
    if ([10, 20, 30, 50, 75, 100].includes(rememberedPageSize)) pageSize = rememberedPageSize as typeof pageSize;
    void loadSession();
  });

  async function loadSession() {
    sessionLoading = true;
    sessionError = '';
    try {
      const sessionUser = await currentUser();
      if (!sessionUser) { await goto('/'); return; }
      user = sessionUser;
      await refreshDocuments();
    } catch (reason) {
      sessionError = formatApiError(reason, 'Your archive could not be opened.');
    } finally { sessionLoading = false; }
  }

  async function refreshDocuments() {
    loading = true; error = '';
    try {
      const result = await listDocuments(currentPage, pageSize);
      documents = result.items;
      currentPage = result.page;
      totalDocuments = result.total;
      totalPages = result.total_pages;
      const results = await Promise.allSettled(documents.map(async (document) => [document.id, (await getArtifact(document.id, 'thumbnail')).url] as const));
      thumbnailUrls = Object.fromEntries(results.filter((result): result is PromiseFulfilledResult<readonly [string, string]> => result.status === 'fulfilled').map((result) => result.value));
      const authors = documents.flatMap((document) => document.authors ?? []).filter((author) => author.portrait_state === 'available');
      const uniqueAuthors = [...new Map(authors.map((author) => [author.id, author])).values()];
      const portraitResults = await Promise.allSettled(uniqueAuthors.map(async (author) => [author.id, (await getPersonPortrait(author.id, 'thumbnail')).url] as const));
      authorPortraitUrls = Object.fromEntries(portraitResults.filter((result): result is PromiseFulfilledResult<readonly [string, string]> => result.status === 'fulfilled').map((result) => result.value));
    }
    catch (err) { error = formatApiError(err, 'Documents could not be loaded.'); }
    finally { loading = false; }
  }

  function setView(mode: 'cards' | 'list') { viewMode = mode; localStorage.setItem('archivelens.document-view', mode); }
  async function setPage(page: number) { currentPage = page; await refreshDocuments(); }
  async function setPageSize(event: Event) {
    pageSize = Number((event.currentTarget as HTMLSelectElement).value) as typeof pageSize;
    localStorage.setItem('archivelens.document-page-size', String(pageSize));
    currentPage = 1;
    await refreshDocuments();
  }
  function showToast(message: string) { toast = message; if (toastTimer) clearTimeout(toastTimer); toastTimer = setTimeout(() => toast = '', 5000); }
  function statusLabel(document: Document) {
    if (document.artifact_processing_state === 'failed' || document.transcription_processing_state === 'failed') return 'Needs attention';
    if (document.artifact_processing_state === 'succeeded' && ['queued', 'processing'].includes(document.transcription_processing_state)) return 'Awaiting transcription';
    if (document.artifact_processing_state === 'succeeded' && document.transcription_processing_state === 'succeeded') return 'Transcribed';
    if (document.artifact_processing_state === 'succeeded') return 'Ready';
    if (document.upload_state === 'uploaded') return 'Processing';
    if (document.upload_state === 'pending') return 'Uploading';
    return 'Draft';
  }
  function formatDate(value: string) { return new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric', year: 'numeric' }).format(new Date(value)); }
  function authorName(author: Document['authors'][number]) { return `${author.first_name} ${author.last_name}`.trim(); }
  function authorSummary(document: Document) {
    const authors = document.authors ?? [];
    if (!authors.length) return 'No authors assigned';
    return authors.length === 1 ? authorName(authors[0]) : `${authorName(authors[0])} and ${authors.length - 1} more`;
  }
</script>

<svelte:head><title>Documents · Archive Lens</title></svelte:head>

{#if user}
  <AppShell {user} active="documents">
    <main class="library">
      <LibraryPageHeading title="Documents">
        <button class="button primary" onclick={() => uploadOpen = true}><span aria-hidden="true">＋</span> Add document</button>
        <button class="button quiet" onclick={() => personOpen = true}><span aria-hidden="true">＋</span> Add Person</button>
      </LibraryPageHeading>
      {#if loading}<div class="document-grid" aria-label="Loading documents">{#each [1, 2, 3] as item}<div class="document-card skeleton" aria-hidden="true">{item}</div>{/each}</div>
      {:else if error}<section class="empty-state"><p class="eyebrow">Something went wrong</p><h2>We couldn’t open your archive.</h2><p class="muted">{error}</p><button class="button primary" onclick={refreshDocuments}>Try again</button></section>
      {:else if documents.length === 0}<section class="empty-state"><div class="empty-frame"><span></span></div><p class="eyebrow">The first page is yours</p><h2>Your archive is ready.</h2><p class="muted">Add a scanned letter or journal page to begin building its story.</p><button class="button primary" onclick={() => uploadOpen = true}>Add your first document</button></section>
      {:else}
        <div class="document-meta"><span>{totalDocuments} {totalDocuments === 1 ? 'document' : 'documents'}</span><div class="list-controls"><label class="page-size">Per page <select bind:value={pageSize} onchange={setPageSize}><option value={10}>10</option><option value={20}>20</option><option value={30}>30</option><option value={50}>50</option><option value={75}>75</option><option value={100}>100</option></select></label><button class:active={viewMode === 'cards'} class="view-toggle" type="button" aria-label="Grid view" title="Grid view" onclick={() => setView('cards')}><svg viewBox="0 0 20 20" aria-hidden="true"><rect x="2" y="2" width="6" height="6" rx="1"/><rect x="12" y="2" width="6" height="6" rx="1"/><rect x="2" y="12" width="6" height="6" rx="1"/><rect x="12" y="12" width="6" height="6" rx="1"/></svg></button><button class:active={viewMode === 'list'} class="view-toggle" type="button" aria-label="List view" title="List view" onclick={() => setView('list')}><svg viewBox="0 0 20 20" aria-hidden="true"><rect x="2" y="3" width="3" height="3" rx=".5"/><rect x="7" y="3" width="11" height="3" rx=".8"/><rect x="2" y="8.5" width="3" height="3" rx=".5"/><rect x="7" y="8.5" width="11" height="3" rx=".8"/><rect x="2" y="14" width="3" height="3" rx=".5"/><rect x="7" y="14" width="11" height="3" rx=".8"/></svg></button><button class="text-button" onclick={refreshDocuments}>Refresh</button></div></div>
        <section class:document-list={viewMode === 'list'} class="document-grid" aria-label="Documents">
          {#each documents as document}<button class="document-card document-card-button" type="button" onclick={() => goto(`/document/${document.id}`)} aria-label={`Open ${document.title}`}>
            <div class="document-visual">{#if thumbnailUrls[document.id]}<img class="document-thumbnail" src={thumbnailUrls[document.id]} alt="" />{:else}<span class="paper-lines" aria-hidden="true"></span>{/if}<span class:ready={['Ready', 'Transcribed'].includes(statusLabel(document))} class:failed={statusLabel(document) === 'Needs attention'} class="status">{statusLabel(document)}</span></div>
            <div class="document-copy"><p class="document-type">{document.document_type}</p><h2>{document.title}</h2><div class="document-authors"><strong>{(document.authors?.length ?? 0) === 1 ? 'Author' : 'Authors'}</strong><div class="author-summary"><span class="author-avatars">{#each (document.authors ?? []).slice(0, 3) as author}<span class="mini-person-avatar">{#if authorPortraitUrls[author.id]}<img src={authorPortraitUrls[author.id]} alt="" />{:else}{author.first_name[0]}{author.last_name[0] ?? ''}{/if}</span>{/each}</span><span>{authorSummary(document)}</span></div></div><small>Added {formatDate(document.created_at)}</small></div>
          </button>{/each}
        </section>
        {#if totalPages > 1}<nav class="pagination" aria-label="Document pages"><button class="button quiet" type="button" disabled={currentPage <= 1} onclick={() => setPage(currentPage - 1)}>Previous</button><span>Page {currentPage} of {totalPages}</span><button class="button quiet" type="button" disabled={currentPage >= totalPages} onclick={() => setPage(currentPage + 1)}>Next</button></nav>{/if}
      {/if}
    </main>
    {#if uploadOpen}<UploadModal onclose={() => uploadOpen = false} onsuccess={(message) => { uploadOpen = false; showToast(message); refreshDocuments(); }} />{/if}
    {#if personOpen}<PersonModal onclose={() => personOpen = false} onsuccess={(message) => { personOpen = false; showToast(message); }} />{/if}
    {#if toast}<div class="toast" role="status"><span class="toast-mark">✓</span>{toast}<button type="button" aria-label="Dismiss notification" onclick={() => toast = ''}>×</button></div>{/if}
  </AppShell>
{/if}
{#if !user}
  <main class={sessionLoading ? 'center-screen' : 'library'}>
    {#if sessionLoading}<div class="brand-mark" aria-hidden="true"><span></span></div><p class="eyebrow">Opening your archive</p><div class="loading-line"><span></span></div>{:else if sessionError}
      <p class="form-message error" role="alert">{sessionError}</p>
      <button class="button primary" type="button" onclick={loadSession}>Try again</button>
    {/if}
  </main>
{/if}
