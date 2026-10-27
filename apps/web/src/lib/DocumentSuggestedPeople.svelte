<script lang="ts">
  import { onDestroy } from 'svelte';
  import PersonModal from './PersonModal.svelte';
  import PersonMultiSelect from './PersonMultiSelect.svelte';
  import { createPersonRelationship, getPersonRelationships, listPersons, reviewDocumentSuggestion, type DocumentAuthor, type DocumentPerson, type DocumentSuggestion, type Person, type PersonRelationship } from './api.ts';
  import { addDocumentPerson } from './document-persons-presenter.ts';
  import { canonicalRelationship, matchingAuthorRelationships, nameParts, rankPersonNameMatches, relationshipSuggestions } from './document-person-suggestions.ts';

  let { documentId, authors, persons, suggestions, editable, onRefresh }: {
    documentId: string; authors: DocumentAuthor[]; persons: DocumentPerson[];
    suggestions: DocumentSuggestion[]; editable: boolean; onRefresh: () => Promise<void>;
  } = $props();
  let allPersons = $state<Person[]>([]);
  let authorRelations = $state<Record<string, PersonRelationship[]>>({});
  let loading = $state(false);
  let busy = $state(false);
  let error = $state('');
  let showCreate = $state(false);
  let activePersonSuggestionID = $state('');
  let initialFirstName = $state('');
  let initialLastName = $state('');
  let pendingPerson = $state<Pick<Person, 'id' | 'first_name' | 'last_name'> | null>(null);
  let trackedPersonIDs = new Set<string>();
  let trackedPersonsInitialized = false;
  let selectedAuthors = $state<Record<string, string>>({});
  let version = 0;
  const personSuggestions = $derived(suggestions.filter((item) => item.type === 'person' && item.state === 'proposed'));
  const relationSuggestions = $derived(relationshipSuggestions(suggestions));
  const unlinkedRelations = $derived(relationSuggestions.filter((item) => !matchingAuthors(item).length));

  $effect(() => {
    const authorList = authors;
    const enabled = editable && (personSuggestions.length > 0 || relationSuggestions.length > 0);
    if (enabled) void loadSuggestionContext(authorList);
  });
  $effect(() => {
    const current = persons;
    if (!trackedPersonsInitialized) {
      trackedPersonIDs = new Set(current.map((person) => person.id));
      trackedPersonsInitialized = true;
      return;
    }
    const newlyAdded = current.find((person) => person.role === 'mention' && !trackedPersonIDs.has(person.id));
    trackedPersonIDs = new Set(current.map((person) => person.id));
    if (newlyAdded && unlinkedRelations.length) {
      pendingPerson = newlyAdded;
    }
  });
  onDestroy(() => { version++; });

  async function loadSuggestionContext(authorList: DocumentAuthor[]) {
    const current = ++version;
    loading = true;
    error = '';
    try {
      const first = await listPersons(1, 100);
      const pages = await Promise.all(Array.from({ length: Math.max(0, first.total_pages - 1) }, (_, i) => listPersons(i + 2, 100)));
      const people = [...first.items, ...pages.flatMap((page) => page.items)];
      const rels = await Promise.all(authorList.map(async (author) => {
        try { return [author.id, await getPersonRelationships(author.id)] as const; }
        catch { return [author.id, [] as PersonRelationship[]] as const; }
      }));
      if (current !== version) return;
      allPersons = people;
      authorRelations = Object.fromEntries(rels);
    } catch {
      if (current === version) error = 'Suggested people could not be matched against your accessible Persons.';
    } finally { if (current === version) loading = false; }
  }

  function fullName(person: { first_name: string; last_name: string }) { return `${person.first_name} ${person.last_name}`.trim(); }
  function matchesFor(suggestion: DocumentSuggestion) { return rankPersonNameMatches(suggestion.suggested_text, allPersons); }
  function matchingAuthors(suggestion: DocumentSuggestion) {
    return matchingAuthorRelationships(suggestion.suggested_text, authors, authorRelations);
  }
  function isLinked(personID: string) { return persons.some((person) => person.id === personID); }
  function setPrefill(name: string, suggestionID = '') {
    activePersonSuggestionID = suggestionID;
    const parts = nameParts(name);
    initialFirstName = parts.firstName;
    initialLastName = parts.lastName;
    showCreate = true;
  }
  function afterMention(person: Pick<Person, 'id' | 'first_name' | 'last_name'>) {
    if (unlinkedRelations.length) pendingPerson = person;
  }
  function selectRelationshipPerson(person: Person) {
    if (isLinked(person.id)) pendingPerson = person;
    else void addMention(person, person);
  }
  async function rejectSuggestion(suggestion: DocumentSuggestion) {
    if (!editable || busy) return;
    busy = true;
    error = '';
    try {
      await reviewDocumentSuggestion(documentId, suggestion.id, 'reject');
      await onRefresh();
    } catch (reason) {
      error = reason instanceof Error ? reason.message : 'The suggestion could not be rejected.';
    } finally { busy = false; }
  }

  async function acceptPersonSuggestion(suggestion: DocumentSuggestion, person: Person) {
    if (!editable || busy) return;
    busy = true; error = '';
    try {
      await reviewDocumentSuggestion(documentId, suggestion.id, 'accept_person', undefined, undefined, person.id);
      await onRefresh();
      afterMention(person);
    } catch (reason) { error = reason instanceof Error ? reason.message : 'The person reference could not be accepted.'; }
    finally { busy = false; }
  }
  async function addMention(person: Pick<Person, 'id'>, fullPerson?: Person) {
    if (!editable || busy) return;
    busy = true; error = '';
    try {
      const result = await addDocumentPerson(person.id, documentId, 'mention', onRefresh);
      if (result.status === 'saved') {
        if (fullPerson) afterMention(fullPerson);
        else {
          const known = allPersons.find((item) => item.id === person.id);
          if (known) afterMention(known);
        }
      } else error = result.message;
    } finally { busy = false; }
  }
  async function addSuggestedRelationship(suggestion: DocumentSuggestion) {
    if (!pendingPerson || busy) return;
    const authorID = selectedAuthors[suggestion.id] || (authors.length === 1 ? authors[0].id : '');
    const author = authors.find((item) => item.id === authorID);
    if (!author) { error = 'Choose which author this relationship applies to.'; return; }
    const relationship = canonicalRelationship(suggestion.suggested_text);
    busy = true; error = '';
    try {
      await createPersonRelationship(author.id, pendingPerson.id, relationship);
      pendingPerson = null;
      await onRefresh();
    } catch (reason) { error = reason instanceof Error ? reason.message : 'The relationship could not be added.'; }
    finally { busy = false; }
  }
  function created(person: Person) {
    showCreate = false;
    const suggestion = personSuggestions.find((item) => item.id === activePersonSuggestionID);
    activePersonSuggestionID = '';
    if (suggestion) void acceptPersonSuggestion(suggestion, person);
    else void addMention(person, person);
  }
</script>

{#if editable && (personSuggestions.length || relationSuggestions.length)}
  <details class="suggested-people">
    <summary>Suggested Persons <span>{personSuggestions.length + relationSuggestions.length}</span></summary>
    <div class="suggested-people-menu">
    {#if error}<p class="form-message error" role="alert">{error}</p>{/if}
    {#if loading}<p class="suggestion-hint">Checking your accessible Persons and authors’ relationships…</p>{/if}
    {#each personSuggestions as suggestion (suggestion.id)}
      {@const matches = matchesFor(suggestion)}
      <section class="suggestion-card">
        <div class="suggestion-heading"><strong>{suggestion.suggested_text}</strong><small>Person mentioned in “{suggestion.original_text}”</small></div>
        {#if matches.some((candidate) => isLinked(candidate.id))}<p class="suggestion-hint">Already on this document: {matches.filter((candidate) => isLinked(candidate.id)).map(fullName).join(', ')}</p>{/if}
        <PersonMultiSelect
          label={`Match ${suggestion.suggested_text} to a Person`}
          suggested={matches}
          allOptions={allPersons}
          multiple={false}
          createName={suggestion.suggested_text}
          onselect={(candidate) => void acceptPersonSuggestion(suggestion, candidate)}
          onquickcreate={(name) => setPrefill(name || suggestion.suggested_text, suggestion.id)}
        />
        <div class="suggestion-card-actions"><button class="button quiet" type="button" disabled={busy} onclick={() => void rejectSuggestion(suggestion)}>Reject</button></div>
      </section>
    {/each}
    {#each relationSuggestions as suggestion (suggestion.id)}
      {@const matches = matchingAuthors(suggestion)}
      <section class="suggestion-card">
        <div class="suggestion-heading"><strong>{suggestion.suggested_text}</strong><small>Relationship mentioned in “{suggestion.original_text}”</small></div>
        {#if matches.length}
          <h5>Matching author relationships</h5>
          {#each matches as match (match.relationship.id)}
            <button class="person-choice suggested" type="button" disabled={busy || isLinked(match.relationship.person_id)} onclick={() => void addMention({ id: match.relationship.person_id })}>
              {match.relationship.first_name} {match.relationship.last_name} <span>{isLinked(match.relationship.person_id) ? 'Already on document' : `Suggested · ${fullName(match.author)}’s ${suggestion.suggested_text}`}</span>
            </button>
          {/each}
        {:else}
          <p class="suggestion-hint">No matching relationship was found for the document’s authors. Add a person, then choose whether to connect them.</p>
          <PersonMultiSelect
            label={`Choose a person as ${suggestion.suggested_text}`}
            allOptions={allPersons}
            multiple={false}
            createName={personSuggestions[0]?.suggested_text ?? ''}
            onselect={selectRelationshipPerson}
            onquickcreate={(name) => setPrefill(name || personSuggestions[0]?.suggested_text || '')}
          />
        {/if}
        <div class="suggestion-card-actions"><button class="button quiet" type="button" disabled={busy} onclick={() => void rejectSuggestion(suggestion)}>Reject</button></div>
      </section>
    {/each}
    {#if pendingPerson && unlinkedRelations.length}
      <section class="relationship-prompt" aria-label="Add a relationship">
        <strong>Would you like to add a relationship for {fullName(pendingPerson)}?</strong>
        {#each unlinkedRelations as suggestion (suggestion.id)}
          <div class="relationship-action">
            <span>{suggestion.suggested_text}</span>
            {#if authors.length > 1}
              <select aria-label={`Author for ${suggestion.suggested_text} relationship`} value={selectedAuthors[suggestion.id] ?? ''} onchange={(event) => selectedAuthors[suggestion.id] = event.currentTarget.value}>
                <option value="">Choose an author</option>
                {#each authors as author (author.id)}<option value={author.id}>{fullName(author)}</option>{/each}
              </select>
            {:else if authors.length === 1}<small>For {fullName(authors[0])}</small>
            {:else}<small>Add an author to the document before adding this relationship.</small>{/if}
            <button type="button" disabled={busy || authors.length === 0} onclick={() => void addSuggestedRelationship(suggestion)}>Add relationship</button>
          </div>
        {/each}
        <button class="text-button" type="button" disabled={busy} onclick={() => pendingPerson = null}>Not now</button>
      </section>
    {/if}
    </div>
  </details>
{/if}
{#if showCreate && editable}<PersonModal onclose={() => showCreate = false} {initialFirstName} {initialLastName} onsuccess={(_message, person) => created(person)} />{/if}

<style>
  .suggested-people { position: relative; margin-top: .25rem; border-top: 1px solid var(--line); padding-top: .5rem; }
  .suggested-people > summary { color: var(--forest-light); font-size: .76rem; font-weight: 800; cursor: pointer; }
  .suggested-people > summary span { margin-left: .35rem; color: var(--muted); }
  .suggested-people-menu { position: absolute; z-index: 10; top: calc(100% + .35rem); right: 0; left: 0; max-height: min(28rem, 60vh); overflow-y: auto; padding: .65rem; border: 1px solid var(--line); border-radius: .6rem; background: var(--paper); box-shadow: 0 16px 36px rgba(23, 38, 28, .2); }
  .suggestion-card:first-child, .relationship-prompt:first-child { margin-top: 0; }
  .suggestion-card, .relationship-prompt { display: grid; gap: .3rem; margin-top: .45rem; border: 1px solid var(--line); border-radius: .4rem; padding: .45rem; background: var(--paper); }
  .suggestion-heading { display: grid; gap: .12rem; }
  .suggestion-card-actions { display: flex; justify-content: flex-end; }
  .suggestion-heading strong { color: var(--ink); font-size: .75rem; }
  .suggestion-heading small, .suggestion-hint { color: var(--muted); font-size: .66rem; }
  .suggestion-hint { margin: .2rem 0; line-height: 1.4; }
  h5 { margin: .1rem 0; font-size: .68rem; }
  .person-choice { display: flex; justify-content: space-between; gap: .4rem; width: 100%; border: 0; padding: .3rem; background: transparent; color: var(--ink); font-size: .7rem; text-align: left; cursor: pointer; }
  .person-choice:hover { background: var(--cream); }
  .person-choice span { color: var(--forest-light); font-size: .62rem; font-weight: 700; }
  .person-choice.suggested { border-left: 2px solid var(--forest-light); }
  .text-button { justify-self: start; border: 0; padding: .2rem 0; background: transparent; color: var(--forest-light); font-size: .68rem; font-weight: 700; cursor: pointer; }
  .relationship-prompt { border-color: var(--forest-light); }
  .relationship-prompt > strong { font-size: .72rem; }
  .relationship-action { display: flex; align-items: center; flex-wrap: wrap; gap: .35rem; font-size: .68rem; }
  .relationship-action select, .relationship-action button { font-size: .68rem; }
</style>
