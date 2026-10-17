<script lang="ts">
  import { onDestroy } from 'svelte';
  import PersonModal from './PersonModal.svelte';
  import { associatePersonDocument, formatApiError, getPersonPortrait, listPersons, removePersonDocument, type DocumentPerson, type Person } from './api.ts';

  let { documentId, persons, editable, onRefresh }: {
    documentId: string;
    persons: DocumentPerson[];
    editable: boolean;
    onRefresh: () => Promise<void>;
  } = $props();

  let portraits = $state<Record<string, string>>({});
  let detailsError = $state('');
  let error = $state('');
  let message = $state('');
  let busy = $state(false);
  let addingRole = $state<'author' | 'mention' | null>(null);
  let search = $state('');
  let candidates = $state<Person[]>([]);
  let searchError = $state('');
  let editing = $state(false);
  let showCreate = $state(false);
  let searchTimer: ReturnType<typeof setTimeout> | undefined;
  let searchVersion = 0;
  let detailsVersion = 0;

  const authors = $derived(persons.filter((person) => person.role === 'author'));
  const mentions = $derived(persons.filter((person) => person.role === 'mention'));
  const roleGroups = $derived([
    { role: 'author' as const, heading: 'Authors', items: authors },
    { role: 'mention' as const, heading: 'Mentions', items: mentions }
  ]);
  const availableCandidates = $derived(candidates.filter((person) => !persons.some((linked) => linked.id === person.id)));

  $effect(() => {
    const current = persons;
    const version = ++detailsVersion;
    void loadPortraits(current, version);
  });

  onDestroy(() => { if (searchTimer) clearTimeout(searchTimer); ++searchVersion; ++detailsVersion; });

  async function loadPortraits(items: DocumentPerson[], version: number) {
    const results = await Promise.allSettled(items
      .filter((person) => person.portrait_state === 'available')
      .map(async (person) => [person.id, (await getPersonPortrait(person.id, 'thumbnail')).url] as const));
    if (version !== detailsVersion) return;
    portraits = Object.fromEntries(results
      .filter((result): result is PromiseFulfilledResult<readonly [string, string]> => result.status === 'fulfilled')
      .map((result) => result.value));
    detailsError = results.some((result) => result.status === 'rejected') ? 'Some portraits could not be loaded. Refresh the page to retry.' : '';
  }

  function fullName(person: {first_name: string; last_name: string}) { return `${person.first_name} ${person.last_name}`.trim(); }
  function setSearch(value: string) {
    search = value;
    if (searchTimer) clearTimeout(searchTimer);
    searchTimer = setTimeout(() => void loadCandidates(), 180);
  }
  async function loadCandidates() {
    const version = ++searchVersion;
    searchError = '';
    try {
      const page = await listPersons(1, 20, search);
      if (version === searchVersion) candidates = page.items;
    } catch (reason) {
      if (version === searchVersion) {
        candidates = [];
        searchError = formatApiError(reason, 'Persons could not be searched.');
      }
    }
  }
  function openAdd(role: 'author' | 'mention') {
    if (!editable) return;
    ++searchVersion;
    addingRole = addingRole === role ? null : role;
    search = '';
    candidates = [];
    error = '';
    if (addingRole) void loadCandidates();
  }
  async function addPerson(person: Person) {
    if (!editable || !addingRole || busy) return;
    busy = true; error = ''; message = '';
    let saved = false;
    try {
      await associatePersonDocument(person.id, documentId, addingRole);
      saved = true;
      await onRefresh();
      addingRole = null;
      message = `${fullName(person)} was added.`;
    } catch (reason) {
      error = saved
        ? `Person was added, but the list could not be refreshed. ${formatApiError(reason, 'Reload the document.')}`
        : formatApiError(reason, 'The Person could not be added.');
    } finally { busy = false; }
  }
  async function removePerson(person: DocumentPerson) {
    if (!editable || busy || !confirm(`Remove ${fullName(person)} from this document?`)) return;
    busy = true; error = ''; message = '';
    let removed = false;
    try {
      await removePersonDocument(person.id, documentId);
      removed = true;
      await onRefresh();
      message = `${fullName(person)} was removed.`;
    } catch (reason) {
      error = removed
        ? `Person was removed, but the list could not be refreshed. ${formatApiError(reason, 'Reload the document.')}`
        : formatApiError(reason, 'The Person could not be removed.');
    } finally { busy = false; }
  }
</script>

<section class="document-persons" aria-label="Persons associated with this document">
  <div class="document-persons-header">
    <h3>Persons</h3>
    {#if editable}
      <button type="button" class="persons-edit-toggle" aria-pressed={editing} onclick={() => editing = !editing}>{editing ? 'Done' : 'Edit'}</button>
    {/if}
  </div>
  {#if detailsError}<p class="form-message error" role="alert">{detailsError}</p>{/if}
  {#if error}<p class="form-message error" role="alert">{error}</p>{/if}
  {#if message}<p class="form-message" role="status">{message}</p>{/if}
  {#each roleGroups as { role, heading, items }}
    <div class="person-role-group">
      <h4>{heading}</h4>
      {#if items.length}
        {#each items as person (person.id)}
          <article class="document-person-card">
            <a class="document-person-avatar" href={`/person/${person.id}`} aria-label={`View ${fullName(person)}`}>
              {#if portraits[person.id]}<img src={portraits[person.id]} alt="" />{:else}<span aria-hidden="true">{person.first_name[0]}{person.last_name[0] ?? ''}</span>{/if}
            </a>
            <a class="document-person-name" href={`/person/${person.id}`}>{fullName(person)}</a>
            {#if editable && editing}
              <button class="document-person-remove" type="button" aria-label={`Remove ${fullName(person)} from this document`} title={`Remove ${fullName(person)}`} disabled={busy} onclick={() => void removePerson(person)}>−</button>
            {/if}
          </article>
        {/each}
      {:else}<p class="empty-role">No {heading.toLowerCase()} yet.</p>{/if}
      {#if editable}<button class="add-person-link" type="button" aria-expanded={addingRole === role} onclick={() => openAdd(role)}>+ Add {role}</button>{/if}
      {#if editable && addingRole === role}
        <div class="document-person-add">
          <input type="search" value={search} placeholder="Search Persons" aria-label={`Search Persons to add as ${role}`} oninput={(event) => setSearch(event.currentTarget.value)} />
          {#if searchError}<p class="form-message error" role="alert">{searchError}</p>{/if}
          <div class="document-person-options">{#each availableCandidates as candidate (candidate.id)}<button type="button" disabled={busy} onclick={() => void addPerson(candidate)}>{fullName(candidate)}</button>{/each}</div>
          <button class="create-person-link" type="button" disabled={busy} onclick={() => showCreate = true}>+ Create new Person</button>
        </div>
      {/if}
    </div>
  {/each}
</section>

{#if editable && showCreate}<PersonModal onclose={() => showCreate = false} onsuccess={(_message, person) => { showCreate = false; void addPerson(person); }} />{/if}

<style>
  .document-persons { display: grid; gap: .5rem; margin: .85rem 0 0; }
  .document-persons-header { display: flex; align-items: baseline; gap: .65rem; }
  h3 { margin: 0; color: var(--ink); font-family: Georgia, serif; font-size: 1.15rem; font-weight: 500; }
  h4 { margin: 0 0 .2rem; color: var(--muted); font-size: .68rem; letter-spacing: .02em; }
  .person-role-group { min-width: 0; }
  .document-person-card { display: flex; align-items: center; min-width: 0; gap: .45rem; margin: .2rem 0; padding: .32rem .4rem; border: 1px solid var(--line); border-radius: .45rem; background: var(--paper); }
  .document-person-avatar { flex: 0 0 1.65rem; width: 1.65rem; height: 1.65rem; display: grid; place-items: center; overflow: hidden; border-radius: 50%; background: var(--cream); color: var(--forest-light); font-size: .55rem; font-weight: 800; text-decoration: none; }
  .document-person-avatar img { width: 100%; height: 100%; object-fit: cover; }
  .document-person-name { min-width: 0; flex: 1; color: var(--ink); font-size: .76rem; font-weight: 750; text-decoration: none; overflow-wrap: anywhere; }
  .document-person-name:hover { color: var(--forest-light); text-decoration: underline; }
  .persons-edit-toggle, .add-person-link, .create-person-link { justify-self: start; border: 0; padding: .1rem 0; background: transparent; color: var(--forest-light); font-size: .7rem; font-weight: 700; }
  .persons-edit-toggle:hover, .add-person-link:hover, .create-person-link:hover { text-decoration: underline; }
  .document-person-remove { flex: 0 0 1.35rem; display: grid; place-items: center; width: 1.35rem; height: 1.35rem; border: 1px solid var(--line); border-radius: 50%; padding: 0; background: transparent; color: var(--clay); font-size: 1rem; font-weight: 700; line-height: 1; }
  .document-person-remove:hover { border-color: var(--clay); background: var(--cream); }
  .empty-role { margin: 0 0 .1rem; color: var(--muted); font-size: .7rem; }
  .document-person-add { display: grid; gap: .25rem; margin-top: .25rem; }
  .document-person-add input { width: 100%; padding: .4rem; border: 1px solid var(--line); border-radius: .35rem; background: var(--paper); color: var(--ink); font-size: .7rem; }
  .document-person-options { display: grid; max-height: 9rem; overflow-y: auto; }
  .document-person-options button { border: 0; padding: .3rem .4rem; background: transparent; color: var(--ink); font-size: .72rem; text-align: left; }
  .document-person-options button:hover { background: var(--paper); }
</style>
