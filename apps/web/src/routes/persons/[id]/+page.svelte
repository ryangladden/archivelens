<script lang="ts">
  import { onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import AppShell from '#lib/AppShell.svelte';
  import { currentUser, formatApiError, type Person, type PersonDocument, type PersonRelationship, type User } from '#lib/api.ts';
  import { loadPersonDetail } from '#lib/person-detail-presenter.ts';
  import { addPersonRelationship, removePersonRelationship } from '#lib/person-relationship-presenter.ts';
  import { relationshipOptionsForGender } from '#lib/person-relationship-options.ts';
  let user = $state<User | null>(null); let person = $state<Person | null>(null); let documents = $state<PersonDocument[]>([]); let relationships = $state<PersonRelationship[]>([]); let relationshipPortraits = $state<Record<string,string>>({}); let persons = $state<Person[]>([]); let portrait = $state(''); let loading = $state(true); let error = $state(''); let relationshipError = $state(''); let selectedPersonID = $state(''); let selectedRelationship = $state(''); let relationBusy = $state(false); let requestedPersonID = $state(''); let sessionLoading = $state(true); let sessionError = $state(''); let loadVersion = 0;
  const selectedPerson = $derived(persons.find((option) => option.id === selectedPersonID));
  const availableRelationshipOptions = $derived(relationshipOptionsForGender(selectedPerson?.gender ?? 'unspecified'));
  const authored = $derived(documents.filter((item) => item.role === 'author'));
  const mentions = $derived(documents.filter((item) => item.role === 'mention' || item.mention_count > 0));
  const mentionCount = $derived(mentions.reduce((total, item) => total + item.mention_count, 0));
  onMount(() => { void loadSession(); });
  async function loadSession() {
    sessionLoading = true;
    sessionError = '';
    try {
      const sessionUser = await currentUser();
      if (!sessionUser) { await goto('/'); return; }
      user = sessionUser;
    } catch (reason) {
      sessionError = formatApiError(reason, 'This Person could not be opened.');
    } finally { sessionLoading = false; }
  }
  $effect(() => { const personID = page.params.id; if (!user || !personID || requestedPersonID === personID) return; void loadPerson(personID); });
  async function loadPerson(personID: string) {
    const version = ++loadVersion; requestedPersonID = personID; loading = true; error = ''; relationshipError = ''; portrait = ''; documents = []; relationships = []; relationshipPortraits = {};
    try {
      const detail = await loadPersonDetail(personID);
      if (version !== loadVersion) return;
      person = detail.person;
      documents = detail.documents;
      relationships = detail.relationships;
      relationshipPortraits = detail.relationshipPortraits;
      persons = detail.persons;
      portrait = detail.portrait;
    }
    catch (reason) { if (version === loadVersion) error = formatApiError(reason, 'This Person could not be loaded.'); }
    finally { if (version === loadVersion) loading = false; }
  }
  function formatDate(value?: string) { return value ? new Intl.DateTimeFormat(undefined, { dateStyle: 'long', timeZone: 'UTC' }).format(new Date(value)) : 'Unknown'; }
  async function addRelationship() {
    if (!person || !selectedPersonID || !selectedRelationship) return;
    relationBusy = true;
    relationshipError = '';
    try {
      const result = await addPersonRelationship(person.id, selectedPersonID, selectedRelationship);
      if (result.status !== 'failed') {
        selectedPersonID = '';
        selectedRelationship = '';
      }
      if (result.status === 'saved') { relationships = result.relationships; relationshipPortraits = result.portraits; }
      else relationshipError = result.message;
    } finally { relationBusy = false; }
  }

  async function removeRelationship(relationship: PersonRelationship) {
    if (!person || !confirm(`Remove this relationship with ${relationship.first_name} ${relationship.last_name}?`)) return;
    relationBusy = true;
    relationshipError = '';
    try {
      const result = await removePersonRelationship(person.id, relationship, relationships, relationshipPortraits);
      if (result.status !== 'failed') {
        relationships = result.relationships;
        relationshipPortraits = result.portraits;
      }
      if (result.status !== 'saved') relationshipError = result.message;
    } finally { relationBusy = false; }
  }
</script>
<svelte:head><title>{person ? `${person.first_name} ${person.last_name}`.trim() : 'Person'} · Archive Lens</title></svelte:head>
{#if user}<AppShell {user} active="persons"><main class="person-view-page"><button class="back-link" type="button" onclick={() => goto('/persons')}>← Back to Persons</button>
  {#if loading}<p class="muted">Loading Person…</p>{:else if error}<p class="form-message error" role="alert">{error}</p>{:else if person}
    {#if relationshipError}<p class="form-message error" role="alert">{relationshipError}</p>{/if}
    <div class="person-view-layout"><aside class="person-view-menu"><nav aria-label="Person sections"><a href="#overview">Overview</a><a href="#authored">Authored Documents <span>{authored.length}</span></a><a href="#mentions">Mentions <span>{mentionCount}</span></a></nav><section class="sidebar-relations"><div><strong>Related Persons</strong><span>{relationships.length}</span></div>{#if relationships.length}<ul>{#each relationships as relationship}<li><a href={`/persons/${relationship.person_id}`}>{#if relationshipPortraits[relationship.person_id]}<img src={relationshipPortraits[relationship.person_id]} alt="" />{:else}<span class="related-person-avatar" aria-hidden="true">{relationship.first_name[0]}{relationship.last_name[0] ?? ''}</span>{/if}<span class="related-person-copy"><strong>{relationship.first_name} {relationship.last_name}</strong><small>{relationship.relationship.replaceAll('_',' ')}</small></span></a><button class="text-button" type="button" onclick={() => removeRelationship(relationship)} disabled={relationBusy}>Remove</button></li>{/each}</ul>{:else}<p>No related Persons yet.</p>{/if}<form class="sidebar-relation-form" onsubmit={(event) => { event.preventDefault(); addRelationship(); }}><label><span class="field-label">Add related Person</span><select bind:value={selectedPersonID} onchange={() => { selectedRelationship = ''; }} required><option value="" disabled>Select a Person</option>{#each persons as option}<option value={option.id}>{option.first_name} {option.last_name}</option>{/each}</select></label><label><span class="field-label">Related Person is this Person's</span><select bind:value={selectedRelationship} required><option value="" disabled>Select a relationship</option>{#each availableRelationshipOptions as [group, options]}<optgroup label={group}>{#each options as [value, label]}<option {value}>{label}</option>{/each}</optgroup>{/each}</select></label><button class="button primary" type="submit" disabled={relationBusy || !selectedPersonID || !selectedRelationship}>{relationBusy ? 'Saving…' : 'Add related Person'}</button></form></section></aside>
      <div class="person-view-content"><section id="overview" class="person-profile"><div class="person-profile-photo">{#if portrait}<img src={portrait} alt="Portrait of {person.first_name} {person.last_name}" />{:else}<span>{person.first_name[0]}{person.last_name[0] ?? ''}</span>{/if}</div><div><p class="eyebrow">Person</p><h1>{person.first_name} {person.last_name}</h1><dl><div><dt>Born</dt><dd>{formatDate(person.date_of_birth)}</dd></div><div><dt>Died</dt><dd>{formatDate(person.date_of_death)}</dd></div><div><dt>Gender</dt><dd>{person.gender === 'unspecified' ? 'Not specified' : person.gender}</dd></div></dl></div></section>
        <section id="authored" class="person-document-section"><div class="section-heading"><div><p class="eyebrow">Archive connections</p><h2>Authored Documents</h2></div><span>{authored.length}</span></div>{#if authored.length}<div class="linked-document-list">{#each authored as item}<a href={`/documents/${item.document_id}`} ><span class="linked-document-icon">▤</span><strong>{item.title}</strong><span>View document →</span></a>{/each}</div>{:else}<p class="muted">No authored Documents are connected yet.</p>{/if}</section>
        <section id="mentions" class="person-document-section"><div class="section-heading"><div><p class="eyebrow">Archive connections</p><h2>Mentions</h2></div><span title="Total marked references">{mentionCount}</span></div>{#if mentions.length}<div class="person-mention-documents">{#each mentions as item}<article class="person-mention-document"><a class="person-mention-document-link" href={`/documents/${item.document_id}`}><span class="linked-document-icon">▤</span><strong>{item.title}</strong><span>{item.mention_count} {item.mention_count === 1 ? 'mention' : 'mentions'}</span></a>{#if item.mentions.length}<details class="person-mention-details"><summary>Show {item.mentions.length} reference snippets</summary><ul>{#each item.mentions as reference (reference.id)}<li><a href={`/documents/${item.document_id}?person_reference=${encodeURIComponent(reference.id)}#page=${reference.page_number}`}><q>{reference.excerpt}</q></a></li>{/each}</ul></details>{:else}<p class="person-mention-empty">No inline occurrences have been marked in this document.</p>{/if}</article>{/each}</div>{:else}<p class="muted">This Person is not mentioned in any Documents yet.</p>{/if}</section>
      </div></div>
  {/if}
</main></AppShell>{/if}
{#if !user}
  <main class="person-view-page">
    {#if sessionLoading}<p class="muted">Loading Person…</p>{:else if sessionError}
      <p class="form-message error" role="alert">{sessionError}</p>
      <button class="button primary" type="button" onclick={loadSession}>Try again</button>
    {/if}
  </main>
{/if}
