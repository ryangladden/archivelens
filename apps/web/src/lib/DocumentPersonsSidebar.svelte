<script lang="ts">
  import { onDestroy } from 'svelte';
  import PersonModal from './PersonModal.svelte';
  import { formatApiError, getPersonPortrait, listPersons, type DocumentAuthor, type DocumentPerson, type DocumentSuggestion, type Person, type TranscriptionSpan } from './api.ts';
  import { addDocumentPerson, removeDocumentPerson } from './document-persons-presenter.ts';
  import DocumentSuggestedPeople from './DocumentSuggestedPeople.svelte';
  import PersonAvatar from './PersonAvatar.svelte';
  import ToggleSwitch from './ToggleSwitch.svelte';

  let { documentId, persons, documentAuthors = [], editable, reviewable = false, onRefresh, suggestions = [], spans = [], showInlinePersons = true, onToggleInlinePersons, onReference }: {
    documentId: string;
    persons: DocumentPerson[];
    documentAuthors?: DocumentAuthor[];
    suggestions?: DocumentSuggestion[];
    spans?: TranscriptionSpan[];
    editable: boolean;
    reviewable?: boolean;
    onRefresh: () => Promise<void>;
    showInlinePersons?: boolean;
    onToggleInlinePersons?: (show: boolean) => void;
    onReference?: (suggestionId: string) => void;
  } = $props();

  let portraits = $state<Record<string, string>>({});
  let detailsError = $state('');
  let error = $state('');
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
  const mentionReferences = (personID: string) => suggestions.filter((item) => item.type === 'person' && item.state === 'accepted' && item.person_id === personID).map((item) => ({ suggestion: item, span: spans.find((span) => span.id === item.span_id) })).filter((item) => item.span);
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
    busy = true; error = '';
    try {
      const result = await addDocumentPerson(person.id, documentId, addingRole, onRefresh);
      if (result.status === 'saved') addingRole = null;
      else error = result.message;
    } finally { busy = false; }
  }
  async function removePerson(person: DocumentPerson) {
    if (!editable || busy || !confirm(`Remove ${fullName(person)} from this document?`)) return;
    busy = true; error = '';
    try {
      const result = await removeDocumentPerson(person.id, documentId, onRefresh);
      if (result.status === 'failed') error = result.message;
    } finally { busy = false; }
  }
</script>

<section class="document-persons" aria-label="Persons associated with this document">
  <div class="persons-heading"><h3>Persons</h3>{#if editable}<button type="button" class="persons-edit-toggle" aria-pressed={editing} onclick={() => editing = !editing}>{editing ? 'Done' : 'Edit'}</button>{/if}</div>
  <ToggleSwitch label="Show inline Persons tags" checked={showInlinePersons} onchange={(show) => onToggleInlinePersons?.(show)} />
  {#if detailsError}<p class="form-message error" role="alert">{detailsError}</p>{/if}
  {#if error}<p class="form-message error" role="alert">{error}</p>{/if}
  {#each roleGroups as { role, heading, items }}
    <div class="person-role-group">
      <h4>{heading}<span>{items.length}</span></h4>
      {#if items.length}
        <div class="person-associations">
        {#each items as person (person.id)}
          <article class="document-person-card">
            <a class="document-person-avatar" href={`/persons/${person.id}`} aria-label={`View ${fullName(person)}`}>
              <PersonAvatar firstName={person.first_name} lastName={person.last_name} src={portraits[person.id]} size="small" />
            </a>
            <a class="document-person-name" href={`/persons/${person.id}`} title={fullName(person)}>{fullName(person)}</a>
            {#if role === 'mention'}
              {@const references = mentionReferences(person.id)}
              <details class="document-person-references"><summary>{references.length} {references.length === 1 ? 'reference' : 'references'}</summary><ul>{#each references as reference (reference.suggestion.id)}<li><a href={`?person_reference=${encodeURIComponent(reference.suggestion.id)}#page=${reference.span!.page_number}`} onclick={(event) => { if (onReference) { event.preventDefault(); onReference(reference.suggestion.id); } }}><q>{reference.suggestion.original_text}</q> · page {reference.span!.page_number}</a></li>{/each}</ul></details>
            {/if}
            {#if editable && editing}
              <button class="document-person-remove" type="button" aria-label={`Remove ${fullName(person)} from this document`} title={`Remove ${fullName(person)}`} disabled={busy} onclick={() => void removePerson(person)}>−</button>
            {/if}
          </article>
        {/each}
        </div>
      {:else}<p class="empty-role">No {heading.toLowerCase()} yet.</p>{/if}
      {#if editable}<button class="add-person-link" type="button" aria-expanded={addingRole === role} aria-controls={`document-person-add-${role}`} onclick={() => openAdd(role)}>+ Add {role === 'author' ? 'Author' : 'Mention'}</button>{/if}
      {#if editable && addingRole === role}
        <div id={`document-person-add-${role}`} class="document-person-add">
          <input type="search" value={search} placeholder="Search Persons" aria-label={`Search Persons to add as ${role}`} oninput={(event) => setSearch(event.currentTarget.value)} />
          {#if searchError}<p class="form-message error" role="alert">{searchError}</p>{/if}
          <div class="document-person-options">{#each availableCandidates as candidate (candidate.id)}<button type="button" disabled={busy} onclick={() => void addPerson(candidate)}>{fullName(candidate)}</button>{/each}</div>
          <button class="create-person-link" type="button" disabled={busy} onclick={() => showCreate = true}>+ Create new Person</button>
        </div>
      {/if}
    </div>
  {/each}
  <DocumentSuggestedPeople {documentId} authors={documentAuthors} {persons} {suggestions} editable={reviewable} {onRefresh} />
</section>

{#if editable && showCreate}<PersonModal onclose={() => showCreate = false} onsuccess={(_message, person) => { showCreate = false; void addPerson(person); }} />{/if}

<style>
  .document-persons { display: grid; gap: .75rem; margin: 0; }
  .persons-heading { display: flex; align-items: center; justify-content: space-between; gap: .75rem; }
  .persons-heading h3 { margin: 0; color: var(--ink); font-family: Georgia, serif; font-size: 1.15rem; font-weight: 600; }
  h4 { display: flex; align-items: center; gap: .45rem; margin: 0; color: var(--ink); font-size: .8rem; font-weight: 800; letter-spacing: .01em; }
  h4 span { min-width: 1.2rem; padding: .1rem .35rem; border-radius: 99px; background: var(--cream); color: var(--muted); font-size: .62rem; text-align: center; }
  .person-role-group { position: relative; min-width: 0; display: grid; gap: .35rem; padding-top: .65rem; border-top: 1px solid var(--line); }
  .person-associations { display: grid; gap: .3rem; max-height: min(20rem, 45vh); overflow-y: auto; padding-right: .15rem; }
  .document-person-card { display: flex; flex-wrap: wrap; align-items: center; min-width: 0; gap: .45rem; margin: .2rem 0; padding: .32rem .4rem; border: 1px solid var(--line); border-radius: .45rem; background: var(--paper); }
  .document-person-avatar { flex: 0 0 1.65rem; width: 1.65rem; height: 1.65rem; display: grid; place-items: center; overflow: hidden; border-radius: 50%; background: var(--cream); color: var(--forest-light); font-size: .55rem; font-weight: 800; text-decoration: none; }
  .document-person-name { min-width: 0; flex: 1; overflow: hidden; color: var(--ink); font-size: .76rem; font-weight: 750; text-decoration: none; text-overflow: ellipsis; white-space: nowrap; }
  .document-person-name:hover { color: var(--forest-light); text-decoration: underline; }
  .document-person-references { margin-left: auto; font-size: .65rem; color: var(--muted); }
  .document-person-references summary { cursor: pointer; white-space: nowrap; }
  .document-person-references[open] { flex: 0 0 100%; order: 3; margin-left: 0; }
  .document-person-references ul { max-height: 10rem; overflow: auto; margin: .25rem 0; padding: .5rem 1.4rem; border: 1px solid var(--line); border-radius: .4rem; background: var(--paper); }
  .document-person-references a { color: var(--forest-light); }
  .persons-edit-toggle, .add-person-link, .create-person-link { justify-self: start; border: 0; padding: .1rem 0; background: transparent; color: var(--forest-light); font-size: .7rem; font-weight: 700; }
  .persons-edit-toggle { margin-left: auto; }
  .persons-edit-toggle:hover, .add-person-link:hover, .create-person-link:hover { text-decoration: underline; }
  .document-person-remove { flex: 0 0 1.35rem; display: grid; place-items: center; width: 1.35rem; height: 1.35rem; border: 1px solid var(--line); border-radius: 50%; padding: 0; background: transparent; color: var(--clay); font-size: 1rem; font-weight: 700; line-height: 1; }
  .document-person-remove:hover { border-color: var(--clay); background: var(--cream); }
  .empty-role { margin: 0 0 .1rem; color: var(--muted); font-size: .7rem; }
  .document-person-add { position: absolute; z-index: 8; top: calc(100% + .3rem); right: 0; left: 0; display: grid; gap: .45rem; max-height: min(22rem, 55vh); overflow: hidden; padding: .65rem; border: 1px solid var(--line); border-radius: .6rem; background: var(--paper); box-shadow: 0 14px 32px rgba(23, 38, 28, .18); }
  .document-person-add input { width: 100%; padding: .55rem .65rem; border: 1px solid var(--line); border-radius: .4rem; background: var(--cream); color: var(--ink); font-size: .75rem; }
  .document-person-options { display: grid; max-height: 11rem; overflow-y: auto; }
  .document-person-options button { border: 0; padding: .3rem .4rem; background: transparent; color: var(--ink); font-size: .72rem; text-align: left; }
  .document-person-options button:hover { background: var(--paper); }
</style>
