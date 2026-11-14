<script lang="ts">
  import { onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import AppShell from '#lib/AppShell.svelte';
  import LibraryPageHeading from '#lib/LibraryPageHeading.svelte';
  import PersonModal from '#lib/PersonModal.svelte';
  import UploadModal from '#lib/UploadModal.svelte';
  import { currentUser, formatApiError, searchDocuments, taxonomySearchOptions, type Document, type ExactSearchResult, type User } from '#lib/api.ts';
  import { documentAuthorSummary, documentStatusLabel, loadDocumentList } from '#lib/document-list-presenter.ts';

  let user: User | null = null;
  let taxonomyAvailable = false;
  let documents: Document[] = [];
  let searchText = '';
  let searchMode: 'exact' | 'semantic' = 'exact';
  let submittedSearch = '';
  let searchResults: ExactSearchResult[] = [];
  let searchPage = 1;
  let searchTotal = 0;
  let searchTotalPages = 0;
  let searchLoading = false;
  let searchError = '';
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
      void taxonomySearchOptions().then(() => { taxonomyAvailable = true; }).catch(() => { taxonomyAvailable = false; });
      await refreshDocuments();
    } catch (reason) {
      sessionError = formatApiError(reason, 'Your archive could not be opened.');
    } finally { sessionLoading = false; }
  }

  async function refreshDocuments() {
    loading = true; error = '';
    try {
      const result = await loadDocumentList(currentPage, pageSize);
      documents = result.page.items;
      currentPage = result.page.page;
      totalDocuments = result.page.total;
      totalPages = result.page.total_pages;
      thumbnailUrls = result.thumbnailUrls;
      authorPortraitUrls = result.authorPortraitUrls;
    }
    catch (err) { error = formatApiError(err, 'Documents could not be loaded.'); }
    finally { loading = false; }
  }

  async function submitSearch(event: SubmitEvent) {
    event.preventDefault();
    const query = searchText.trim();
    if (!query) { clearSearch(); return; }
    submittedSearch = query;
    searchPage = 1;
    await refreshSearch();
  }
  function changeSearchMode() {
    if (submittedSearch) { searchPage = 1; void refreshSearch(); }
  }
  async function refreshSearch() {
    if (!submittedSearch) return;
    searchLoading = true; searchError = '';
    try {
      const result = await searchDocuments(submittedSearch, searchPage, 20, true, searchMode);
      searchResults = result.items;
      searchPage = result.page;
      searchTotal = result.total;
      searchTotalPages = result.total_pages;
    } catch (reason) {
      searchError = formatApiError(reason, 'Text search could not be completed.');
      searchResults = [];
    } finally { searchLoading = false; }
  }
  function clearSearch() { searchText = ''; submittedSearch = ''; searchResults = []; searchPage = 1; searchTotal = 0; searchTotalPages = 0; searchError = ''; }
  async function setSearchPage(page: number) { searchPage = page; await refreshSearch(); }
  function setView(mode: 'cards' | 'list') { viewMode = mode; localStorage.setItem('archivelens.document-view', mode); }
  async function setPage(page: number) { currentPage = page; await refreshDocuments(); }
  async function setPageSize(event: Event) {
    pageSize = Number((event.currentTarget as HTMLSelectElement).value) as typeof pageSize;
    localStorage.setItem('archivelens.document-page-size', String(pageSize));
    currentPage = 1;
    await refreshDocuments();
  }
  function showToast(message: string) { toast = message; if (toastTimer) clearTimeout(toastTimer); toastTimer = setTimeout(() => toast = '', 5000); }
  function formatDate(value: string) { return new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric', year: 'numeric' }).format(new Date(value)); }
</script>

<svelte:head><title>Documents · Archive Lens</title></svelte:head>

{#if user}
  <AppShell {user} active="documents">
    <main class="library">
      <LibraryPageHeading title="Documents">
        <button class="button primary" onclick={() => uploadOpen = true}><span aria-hidden="true">＋</span> Add document</button>
        <button class="button quiet" onclick={() => personOpen = true}><span aria-hidden="true">＋</span> Add Person</button>
      </LibraryPageHeading>
      {#if taxonomyAvailable}<p><a href="/discovery/taxonomy-search">Limited taxonomy-labelled document leads →</a></p>{/if}
      <form class="document-text-search" role="search" onsubmit={submitSearch}>
        <label for="document-text-search">Search documents</label>
        <div class="document-text-search-controls">
          <input id="document-text-search" type="search" bind:value={searchText} maxlength="200" placeholder={searchMode === 'exact' ? 'Search words or phrases…' : 'Describe what you are looking for…'} />
          <select id="document-search-mode" bind:value={searchMode} aria-label="Search mode" onchange={changeSearchMode}><option value="exact">Text + fuzzy</option><option value="semantic">Meaning</option></select>
          <button class="button quiet" type="submit" disabled={!searchText.trim() || searchLoading}>{searchLoading ? 'Searching…' : 'Search'}</button>
          {#if submittedSearch}<button class="text-button" type="button" onclick={clearSearch}>Clear</button>{/if}
        </div>
      </form>
      {#if submittedSearch}
        <section class="exact-search-results" aria-live="polite" aria-label={searchMode === 'semantic' ? 'Semantic search results' : 'Exact text search results'}>
          {#if searchLoading}<p class="muted">{searchMode === 'semantic' ? 'Finding passages with similar meaning…' : 'Searching transcribed documents…'}</p>
          {:else if searchError}<p class="form-message error" role="alert">{searchError}<button class="text-button" type="button" onclick={refreshSearch}>Try again</button></p>
          {:else if searchResults.length === 0}<p class="muted">{searchMode === 'semantic' ? `No semantic matches for “${submittedSearch}”.` : `No exact matches for “${submittedSearch}”. Only documents with completed transcriptions can be searched.`}</p>
          {:else}<p class="search-result-count">{searchMode === 'semantic' ? `Top ${searchResults.length} semantic passages for “${submittedSearch}”` : `${searchTotal} ${searchTotal === 1 ? 'match' : 'matches'} for “${submittedSearch}”`}</p><ol class="exact-search-result-list">{#each searchResults as result (result.segment_id ?? result.span_id)}{@const snippetCharacters = Array.from(result.snippet)}{@const queryLength = Array.from(submittedSearch).length}{@const matchIndex = result.snippet_match_offset}<li><a href={`/documents/${result.document_id}?search_span=${result.span_id}#page=${result.page_number}`}><strong>{result.title}</strong><span class="search-result-page">Page {result.page_number}</span><span class="search-result-type" class:fuzzy={result.match_type === 'fuzzy'} class:semantic={result.match_type === 'semantic'}>{result.match_type === 'exact' ? 'Exact phrase' : result.match_type === 'fuzzy' ? `Fuzzy match · ${Math.round(Math.max(0, Math.min(1, result.similarity)) * 100)}% similar` : `Semantic match · ${Math.round(Math.max(0, Math.min(1, result.similarity)) * 100)}% similar`}</span><span class="search-result-snippet">{#if result.match_type === 'exact'}{snippetCharacters.slice(0, matchIndex).join('')}<mark>{snippetCharacters.slice(matchIndex, matchIndex + queryLength).join('')}</mark>{snippetCharacters.slice(matchIndex + queryLength).join('')}{:else}{result.snippet}{/if}</span></a></li>{/each}</ol>
            {#if searchMode === 'exact' && searchTotalPages > 1}<nav class="pagination" aria-label="Search result pages"><button class="button quiet" type="button" disabled={searchPage <= 1 || searchLoading} onclick={() => setSearchPage(searchPage - 1)}>Previous</button><span>Page {searchPage} of {searchTotalPages}</span><button class="button quiet" type="button" disabled={searchPage >= searchTotalPages || searchLoading} onclick={() => setSearchPage(searchPage + 1)}>Next</button></nav>{/if}
          {/if}
        </section>
      {:else if loading}<div class="document-grid" aria-label="Loading documents">{#each [1, 2, 3] as item}<div class="document-card skeleton" aria-hidden="true">{item}</div>{/each}</div>
      {:else if error}<section class="empty-state"><p class="eyebrow">Something went wrong</p><h2>We couldn’t open your archive.</h2><p class="muted">{error}</p><button class="button primary" onclick={refreshDocuments}>Try again</button></section>
      {:else if documents.length === 0}<section class="empty-state"><div class="empty-frame"><span></span></div><p class="eyebrow">The first page is yours</p><h2>Your archive is ready.</h2><p class="muted">Add a scanned letter or journal page to begin building its story.</p><button class="button primary" onclick={() => uploadOpen = true}>Add your first document</button></section>
      {:else}
        <div class="document-meta"><span>{totalDocuments} {totalDocuments === 1 ? 'document' : 'documents'}</span><div class="list-controls"><label class="page-size">Per page <select bind:value={pageSize} onchange={setPageSize}><option value={10}>10</option><option value={20}>20</option><option value={30}>30</option><option value={50}>50</option><option value={75}>75</option><option value={100}>100</option></select></label><button class:active={viewMode === 'cards'} class="view-toggle" type="button" aria-label="Grid view" title="Grid view" onclick={() => setView('cards')}><svg viewBox="0 0 20 20" aria-hidden="true"><rect x="2" y="2" width="6" height="6" rx="1"/><rect x="12" y="2" width="6" height="6" rx="1"/><rect x="2" y="12" width="6" height="6" rx="1"/><rect x="12" y="12" width="6" height="6" rx="1"/></svg></button><button class:active={viewMode === 'list'} class="view-toggle" type="button" aria-label="List view" title="List view" onclick={() => setView('list')}><svg viewBox="0 0 20 20" aria-hidden="true"><rect x="2" y="3" width="3" height="3" rx=".5"/><rect x="7" y="3" width="11" height="3" rx=".8"/><rect x="2" y="8.5" width="3" height="3" rx=".5"/><rect x="7" y="8.5" width="11" height="3" rx=".8"/><rect x="2" y="14" width="3" height="3" rx=".5"/><rect x="7" y="14" width="11" height="3" rx=".8"/></svg></button><button class="text-button" onclick={refreshDocuments}>Refresh</button></div></div>
        <section class:document-list={viewMode === 'list'} class="document-grid" aria-label="Documents">
          {#each documents as document}<button class="document-card document-card-button" type="button" onclick={() => goto(`/documents/${document.id}`)} aria-label={`Open ${document.title}`}>
            <div class="document-visual">{#if thumbnailUrls[document.id]}<img class="document-thumbnail" src={thumbnailUrls[document.id]} alt="" />{:else}<span class="paper-lines" aria-hidden="true"></span>{/if}<span class:ready={['Ready', 'Transcribed'].includes(documentStatusLabel(document))} class:failed={documentStatusLabel(document) === 'Needs attention'} class="status">{documentStatusLabel(document)}</span></div>
            <div class="document-copy"><p class="document-type">{document.document_type}</p><h2>{document.title}</h2><div class="document-authors"><strong>{(document.authors?.length ?? 0) === 1 ? 'Author' : 'Authors'}</strong><div class="author-summary"><span class="author-avatars">{#each (document.authors ?? []).slice(0, 3) as author}<span class="mini-person-avatar">{#if authorPortraitUrls[author.id]}<img src={authorPortraitUrls[author.id]} alt="" />{:else}{author.first_name[0]}{author.last_name[0] ?? ''}{/if}</span>{/each}</span><span>{documentAuthorSummary(document)}</span></div></div><small>Added {formatDate(document.created_at)}</small></div>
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
