<script lang="ts">
  import { onDestroy } from 'svelte';
  import PersonModal from './PersonModal.svelte';
  import { relationshipOptions } from './person-relationship-options.ts';
  import { associatePersonDocument, createPersonRelationship, formatApiError, getPersonPortrait, getPersonRelationships, listPersons, removePersonDocument, type DocumentPerson, type Person, type PersonRelationship } from './api.ts';

  let { documentId, persons, editable, onRefresh }: {
    documentId: string;
    persons: DocumentPerson[];
    editable: boolean;
    onRefresh: () => Promise<void>;
  } = $props();

  let portraits = $state<Record<string, string>>({});
  let relationships = $state<Record<string, PersonRelationship[]>>({});
  let detailsError = $state('');
  let error = $state('');
  let message = $state('');
  let busy = $state(false);
  let addingRole = $state<'author' | 'mention' | null>(null);
  let search = $state('');
  let candidates = $state<Person[]>([]);
  let searchError = $state('');
  let editingId = $state('');
  let editingRelationships = $state(false);
  let relatedId = $state('');
  let relationship = $state('');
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
  const availableCandidates = $derived(candidates.filter((person) => person.id !== editingId && (!addingRole || !persons.some((linked) => linked.id === person.id))));

  $effect(() => {
    const current = persons;
    const version = ++detailsVersion;
    void loadDetails(current, version);
  });

  onDestroy(() => { if (searchTimer) clearTimeout(searchTimer); ++searchVersion; ++detailsVersion; });

  async function loadDetails(items: DocumentPerson[], version: number) {
    const results = await Promise.all(items.map(async (person) => {
      const [portrait, related] = await Promise.allSettled([
        person.portrait_state === 'available' ? getPersonPortrait(person.id, 'thumbnail') : Promise.resolve({ url: '' }),
        getPersonRelationships(person.id)
      ]);
      return { id: person.id, portrait: portrait.status === 'fulfilled' ? portrait.value.url : '',
        relationships: related.status === 'fulfilled' ? related.value : [],
        failed: portrait.status === 'rejected' || related.status === 'rejected' };
    }));
    if (version !== detailsVersion) return;
    portraits = Object.fromEntries(results.map((result) => [result.id, result.portrait]));
    relationships = Object.fromEntries(results.map((result) => [result.id, result.relationships]));
    detailsError = results.some((result) => result.failed) ? 'Some Person details could not be loaded. Refresh the page to retry.' : '';
  }

  function fullName(person: {first_name: string; last_name: string}) { return `${person.first_name} ${person.last_name}`.trim(); }
  function relationshipLabel(value: string) {
    for (const [, options] of relationshipOptions) {
      const match = options.find(([key]) => key === value);
      if (match) return match[1];
    }
    return value.replaceAll('_', ' ');
  }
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
    ++searchVersion;
    addingRole = addingRole === role ? null : role;
    editingId = '';
    editingRelationships = false;
    search = '';
    candidates = [];
    error = '';
    if (addingRole) void loadCandidates();
  }
  async function addPerson(person: Person) {
    if (!addingRole || busy) return;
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
    if (busy || !confirm(`Remove ${fullName(person)} from this document?`)) return;
    busy = true; error = ''; message = '';
    let removed = false;
    try {
      await removePersonDocument(person.id, documentId);
      removed = true;
      await onRefresh();
      editingId = '';
      message = `${fullName(person)} was removed.`;
    } catch (reason) {
      error = removed
        ? `Person was removed, but the list could not be refreshed. ${formatApiError(reason, 'Reload the document.')}`
        : formatApiError(reason, 'The Person could not be removed.');
    } finally { busy = false; }
  }
  function openEdit(personId: string) {
    ++searchVersion;
    editingId = editingId === personId ? '' : personId;
    editingRelationships = false;
    addingRole = null;
    search = '';
    candidates = [];
    relatedId = '';
    relationship = '';
    error = '';
  }
  function editRelationship(item: PersonRelationship) {
    relatedId = item.person_id;
    relationship = item.relationship;
    search = fullName(item);
    void loadCandidates();
    editingRelationships = true;
  }
  async function saveRelationship() {
    if (!editingId || !relatedId || !relationship || busy) return;
    busy = true; error = ''; message = '';
    let saved = false;
    try {
      await createPersonRelationship(editingId, relatedId, relationship);
      saved = true;
      relationships = { ...relationships, [editingId]: await getPersonRelationships(editingId) };
      relatedId = '';
      relationship = '';
      editingRelationships = false;
      message = 'Relationship saved.';
    } catch (reason) {
      error = saved
        ? `Relationship was saved, but the list could not be refreshed. ${formatApiError(reason, 'Reload the document.')}`
        : formatApiError(reason, 'The relationship could not be saved.');
    } finally { busy = false; }
  }
</script>

<section class="document-persons" aria-label="Persons associated with this document">
  <h3>Persons</h3>
  {#if detailsError}<p class="form-message error" role="alert">{detailsError}</p>{/if}
  {#if error}<p class="form-message error" role="alert">{error}</p>{/if}
  {#if message}<p class="form-message" role="status">{message}</p>{/if}
  {#each roleGroups as { role, heading, items }}
    <div class="person-role-group">
      <h4>{heading}</h4>
      {#if items.length}
        {#each items as person (person.id)}
          <article class="document-person-card">
            <div class="document-person-main">
              <a class="document-person-avatar" href={`/person/${person.id}`} aria-label={`View ${fullName(person)}`}>
                {#if portraits[person.id]}<img src={portraits[person.id]} alt="" />{:else}<span aria-hidden="true">{person.first_name[0]}{person.last_name[0] ?? ''}</span>{/if}
              </a>
              <div class="document-person-copy"><a href={`/person/${person.id}`}>{fullName(person)}</a><small>{role === 'author' ? 'Author' : 'Mention'}{#if relationships[person.id]?.length} · {relationshipLabel(relationships[person.id][0].relationship)} of {fullName(relationships[person.id][0])}{#if relationships[person.id].length > 1} +{relationships[person.id].length - 1}{/if}{/if}</small></div>
            </div>
            {#if editable}<button class="document-person-edit" type="button" aria-expanded={editingId === person.id} onclick={() => openEdit(person.id)}>Edit</button>{/if}
            {#if editingId === person.id}
              <div class="document-person-edit-panel">
                <button type="button" onclick={() => { editingRelationships = !editingRelationships; relatedId = ''; relationship = ''; if (editingRelationships) void loadCandidates(); }}>Add or modify relationship</button>
                <button type="button" class="remove" disabled={busy} onclick={() => void removePerson(person)}>Remove from document</button>
                {#if editingRelationships}
                  {#if relationships[person.id]?.length}<div class="existing-relationships">{#each relationships[person.id] as item (item.id)}<button type="button" onclick={() => editRelationship(item)}>{fullName(item)} · {relationshipLabel(item.relationship)} <span>Edit</span></button>{/each}</div>{/if}
                  <form onsubmit={(event) => { event.preventDefault(); void saveRelationship(); }}>
                    <label>Related Person<input type="search" value={search} placeholder="Search Persons" oninput={(event) => setSearch(event.currentTarget.value)} /></label>
                    {#if searchError}<p class="form-message error" role="alert">{searchError}</p>{/if}
                    <select aria-label="Related Person" bind:value={relatedId} required><option value="" disabled>Select a Person</option>{#if relatedId && !availableCandidates.some((candidate) => candidate.id === relatedId)}<option value={relatedId}>{fullName(relationships[person.id]?.find((item) => item.person_id === relatedId) ?? { first_name: 'Selected Person', last_name: '' })}</option>{/if}{#each availableCandidates as candidate}<option value={candidate.id}>{fullName(candidate)}</option>{/each}</select>
                    <label>Relationship<select bind:value={relationship} required><option value="" disabled>Select relationship</option>{#each relationshipOptions as [group, options]}<optgroup label={group}>{#each options as [value, label]}<option {value}>{label}</option>{/each}</optgroup>{/each}</select></label>
                    <button type="submit" disabled={busy || !relatedId || !relationship}>{busy ? 'Saving…' : 'Save relationship'}</button>
                  </form>
                {/if}
              </div>
            {/if}
          </article>
        {/each}
      {:else}<p class="empty-role">No {heading.toLowerCase()} yet.</p>{/if}
      {#if editable}<button class="add-person-link" type="button" aria-expanded={addingRole === role} onclick={() => openAdd(role)}>+ Add {role}</button>{/if}
      {#if addingRole === role}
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

{#if showCreate}<PersonModal onclose={() => showCreate = false} onsuccess={(_message, person) => { showCreate = false; void addPerson(person); }} />{/if}

<style>
  .document-persons { display: grid; gap: .8rem; margin: 1.1rem 0 0; }
  h3 { margin: 0; color: var(--ink); font-family: Georgia, serif; font-size: 1.15rem; font-weight: 500; }
  h4 { margin: 0 0 .4rem; color: var(--ink); font-size: .78rem; }
  .person-role-group { min-width: 0; }
  .document-person-card { display: grid; gap: .4rem; margin: .35rem 0; padding: .55rem; border: 1px solid var(--line); border-radius: .55rem; background: var(--paper); }
  .document-person-main { display: flex; align-items: center; min-width: 0; gap: .5rem; }
  .document-person-avatar { flex: 0 0 2rem; width: 2rem; height: 2rem; display: grid; place-items: center; overflow: hidden; border-radius: 50%; background: var(--cream); color: var(--forest-light); font-size: .68rem; font-weight: 800; text-decoration: none; }
  .document-person-avatar img { width: 100%; height: 100%; object-fit: cover; }
  .document-person-copy { min-width: 0; display: grid; gap: .1rem; }
  .document-person-copy a { color: var(--ink); font-size: .77rem; font-weight: 750; text-decoration: none; overflow-wrap: anywhere; }
  .document-person-copy a:hover { color: var(--forest-light); text-decoration: underline; }
  .document-person-copy small { color: var(--muted); font-size: .67rem; line-height: 1.3; overflow-wrap: anywhere; }
  .document-person-edit, .add-person-link, .create-person-link { justify-self: start; border: 0; padding: .15rem 0; background: transparent; color: var(--forest-light); font-size: .7rem; font-weight: 700; }
  .document-person-edit { justify-self: end; }
  .document-person-edit-panel { display: grid; gap: .35rem; border-top: 1px solid var(--line); padding-top: .4rem; }
  .document-person-edit-panel > button, .existing-relationships button { width: 100%; border: 0; padding: .28rem; background: transparent; color: var(--ink); font-size: .7rem; text-align: left; }
  .document-person-edit-panel > button:hover, .existing-relationships button:hover { background: var(--cream); }
  .document-person-edit-panel .remove { color: var(--clay); }
  .document-person-edit-panel form { display: grid; gap: .35rem; }
  .document-person-edit-panel label { display: grid; gap: .2rem; font-size: .68rem; color: var(--muted); }
  .document-person-edit-panel input, .document-person-edit-panel select, .document-person-add input { width: 100%; padding: .4rem; border: 1px solid var(--line); border-radius: .35rem; background: var(--paper); color: var(--ink); font-size: .7rem; }
  .document-person-edit-panel form button { border: 1px solid var(--line); border-radius: .35rem; padding: .4rem; background: var(--paper); color: var(--ink); font-size: .7rem; }
  .existing-relationships { display: grid; gap: .2rem; }
  .existing-relationships span { color: var(--forest-light); }
  .empty-role { margin: 0 0 .25rem; color: var(--muted); font-size: .7rem; }
  .document-person-add { display: grid; gap: .35rem; margin-top: .35rem; }
  .document-person-options { display: grid; max-height: 9rem; overflow-y: auto; }
  .document-person-options button { border: 0; padding: .4rem; background: transparent; color: var(--ink); font-size: .72rem; text-align: left; }
  .document-person-options button:hover { background: var(--paper); }
</style>
