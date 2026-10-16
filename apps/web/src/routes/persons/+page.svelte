<script lang="ts">
  import { onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import AppShell from '#lib/AppShell.svelte';
  import UploadModal from '#lib/UploadModal.svelte';
  import PersonModal from '#lib/PersonModal.svelte';
  import { ApiError, currentUser, formatApiError, getPersonPortrait, listPersons, type Person, type User } from '#lib/api.ts';

  let user: User | null = null;
  let persons: Person[] = [];
  let portraits: Record<string,string> = {};
  let page = 1;
  let pageSize: 10 | 20 | 30 | 50 | 75 | 100 = 20;
  let total = 0;
  let totalPages = 0;
  let loading = true;
  let error = '';
  let modalOpen = false;
  let documentModalOpen = false;
  let toast = '';
  let sessionLoading = true;
  let sessionError = '';

  onMount(() => {
    const remembered = Number(localStorage.getItem('archivelens.person-page-size'));
    if ([10,20,30,50,75,100].includes(remembered)) pageSize = remembered as typeof pageSize;
    void loadSession();
  });

  async function loadSession() {
    sessionLoading = true;
    sessionError = '';
    try {
      const sessionUser = await currentUser();
      if (!sessionUser) { await goto('/'); return; }
      user = sessionUser;
      await refresh();
    } catch (reason) {
      sessionError = formatApiError(reason, 'Persons could not be opened.');
    } finally { sessionLoading = false; }
  }

  async function refresh() {
    loading = true; error = '';
    try {
      const result = await listPersons(page,pageSize);
      persons = result.items; page = result.page; total = result.total; totalPages = result.total_pages;
      const results = await Promise.allSettled(persons.filter((person) => person.portrait_state === 'available').map(async (person) => [person.id,(await getPersonPortrait(person.id)).url] as const));
      portraits = Object.fromEntries(results.filter((result): result is PromiseFulfilledResult<readonly [string,string]> => result.status === 'fulfilled').map((result) => result.value));
    } catch (reason) { error = reason instanceof ApiError ? reason.message : 'Persons could not be loaded.'; }
    finally { loading = false; }
  }
  async function setPageSize(event: Event) { pageSize = Number((event.currentTarget as HTMLSelectElement).value) as typeof pageSize; localStorage.setItem('archivelens.person-page-size',String(pageSize)); page=1; await refresh(); }
  function lifeDates(person: Person) {
    const year = (value?: string) => value ? new Date(value).getUTCFullYear() : '';
    const birth = year(person.date_of_birth); const death = year(person.date_of_death);
    if (!birth && !death) return 'Dates unknown';
    return `${birth || '?'}–${death || ''}`;
  }
</script>

<svelte:head><title>Persons · Archive Lens</title></svelte:head>
{#if user}<AppShell {user} active="persons">
  <main class="library">
    <div class="library-heading"><div><p class="eyebrow">Your archive</p><h1>Persons</h1></div><div class="heading-actions"><button class="button quiet" onclick={() => documentModalOpen=true}><span aria-hidden="true">＋</span> Add document</button><button class="button primary" onclick={() => modalOpen=true}><span aria-hidden="true">＋</span> Add Person</button></div></div>
    {#if loading}<div class="person-grid" aria-label="Loading Persons">{#each [1,2,3,4] as item}<div class="person-card skeleton" aria-hidden="true">{item}</div>{/each}</div>
    {:else if error}<section class="empty-state"><p class="eyebrow">Something went wrong</p><h2>We couldn’t open Persons.</h2><p class="muted">{error}</p><button class="button primary" onclick={refresh}>Try again</button></section>
    {:else if persons.length === 0}<section class="empty-state"><div class="empty-person" aria-hidden="true">♙</div><p class="eyebrow">Connect the archive</p><h2>No Persons yet.</h2><p class="muted">Add a Person to associate them with documents as an author or mention.</p><button class="button primary" onclick={() => modalOpen=true}>Add your first Person</button></section>
    {:else}
      <div class="document-meta"><span>{total} {total === 1 ? 'Person' : 'Persons'}</span><div class="list-controls"><label class="page-size">Per page <select bind:value={pageSize} onchange={setPageSize}><option value={10}>10</option><option value={20}>20</option><option value={30}>30</option><option value={50}>50</option><option value={75}>75</option><option value={100}>100</option></select></label><button class="text-button" onclick={refresh}>Refresh</button></div></div>
      <section class="person-grid" aria-label="Persons">{#each persons as person}<button class="person-card person-card-button" type="button" onclick={() => goto(`/person/${person.id}`)}><div class="person-portrait">{#if portraits[person.id]}<img src={portraits[person.id]} alt="Portrait of {person.first_name} {person.last_name}" />{:else}<span aria-hidden="true">{person.first_name[0]}{person.last_name[0] ?? ''}</span>{/if}</div><h2>{person.first_name} {person.last_name}</h2><p>{lifeDates(person)}</p></button>{/each}</section>
      {#if totalPages > 1}<nav class="pagination" aria-label="Person pages"><button class="button quiet" disabled={page<=1} onclick={async()=>{page--;await refresh();}}>Previous</button><span>Page {page} of {totalPages}</span><button class="button quiet" disabled={page>=totalPages} onclick={async()=>{page++;await refresh();}}>Next</button></nav>{/if}
    {/if}
  </main>
  {#if modalOpen}<PersonModal onclose={() => modalOpen=false} onsuccess={(message) => { modalOpen=false; toast=message; refresh(); }} />{/if}
  {#if documentModalOpen}<UploadModal onclose={() => documentModalOpen=false} onsuccess={(message) => { documentModalOpen=false; toast=message; }} />{/if}
  {#if toast}<div class="toast" role="status"><span class="toast-mark">✓</span>{toast}<button type="button" aria-label="Dismiss notification" onclick={() => toast=''}>×</button></div>{/if}
</AppShell>{/if}
{#if !user}
  <main class="library">
    {#if sessionLoading}<p class="muted">Loading Persons…</p>{:else if sessionError}
      <p class="form-message error" role="alert">{sessionError}</p>
      <button class="button primary" type="button" onclick={loadSession}>Try again</button>
    {/if}
  </main>
{/if}
