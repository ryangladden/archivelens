<script lang="ts">
  import { onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import AppShell from '#lib/AppShell.svelte';
  import DetailsMenu from '#lib/DetailsMenu.svelte';
  import CollapsibleSection from '#lib/CollapsibleSection.svelte';
  import SectionHeading from '#lib/SectionHeading.svelte';
  import PersonRelationshipsPanel from '#lib/PersonRelationshipsPanel.svelte';
  import PersonAvatar from '#lib/PersonAvatar.svelte';
  import ArchiveDocumentLink from '#lib/ArchiveDocumentLink.svelte';
  import { currentUser, formatApiError, setPersonSelf, clearPersonSelf, setPersonRelationshipToYou, type Person, type PersonDocument, type PersonRelationship, type User } from '#lib/api.ts';
  import { loadPersonDetail } from '#lib/person-detail-presenter.ts';
  import { addPersonRelationship, removePersonRelationship } from '#lib/person-relationship-presenter.ts';
  import { relationshipOptionsForGender } from '#lib/person-relationship-options.ts';
  let user = $state<User | null>(null); let person = $state<Person | null>(null); let documents = $state<PersonDocument[]>([]); let relationships = $state<PersonRelationship[]>([]); let relationshipPortraits = $state<Record<string,string>>({}); let persons = $state<Person[]>([]); let portrait = $state(''); let loading = $state(true); let error = $state(''); let relationshipError = $state(''); let selectedPersonID = $state(''); let selectedRelationship = $state(''); let relationBusy = $state(false); let contextBusy = $state(false); let contextError = $state(''); let relationshipChoice = $state(''); let requestedPersonID = $state(''); let sessionLoading = $state(true); let sessionError = $state(''); let loadVersion = 0;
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
      relationshipChoice = detail.person.relationship_to_you ?? '';
      contextError = '';
      documents = detail.documents;
      relationships = detail.relationships;
      relationshipPortraits = detail.relationshipPortraits;
      persons = detail.persons;
      portrait = detail.portrait;
    }
    catch (reason) { if (version === loadVersion) error = formatApiError(reason, 'This Person could not be loaded.'); }
    finally { if (version === loadVersion) loading = false; }
  }
  async function saveContext(action: 'relationship' | 'self' | 'clear') {
    if (!person) return;
    if (action === 'self' && !confirm('Identify this Person as you? This replaces any other Person you designated as yourself.')) return;
    contextBusy = true;
    contextError = '';
    try {
      const updated = action === 'self' ? await setPersonSelf(person.id) : action === 'clear'
        ? await clearPersonSelf(person.id) : await setPersonRelationshipToYou(person.id, relationshipChoice);
      person = updated;
      relationshipChoice = updated.relationship_to_you ?? '';
    } catch (reason) {
      contextError = formatApiError(reason, 'Your private Person context could not be saved.');
    } finally { contextBusy = false; }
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
    <div class="person-view-layout">
      <DetailsMenu id="person-details" className="person-details-menu" eyebrow="Person details" title={`${person.first_name} ${person.last_name}`.trim()} closeable={false}>
        <div class="person-profile-photo"><PersonAvatar firstName={person.first_name} lastName={person.last_name} src={portrait} alt="Portrait of {person.first_name} {person.last_name}" size="large" /></div>
        <CollapsibleSection id="person-profile-facts" title="Profile">
          <dl class="person-facts"><div><dt>Born</dt><dd>{formatDate(person.date_of_birth)}</dd></div><div><dt>Died</dt><dd>{formatDate(person.date_of_death)}</dd></div><div><dt>Gender</dt><dd>{person.gender === 'unspecified' ? 'Not specified' : person.gender}</dd></div>{#if person.is_self}<div><dt>Identity</dt><dd>This Person is me (private to your account)</dd></div>{/if}{#if person.relationship_to_you}<div><dt>Relationship to you</dt><dd>{person.relationship_to_you.replaceAll('_', ' ')} (your choice)</dd></div>{/if}{#if person.derived_relationship_to_you}<div><dt>Derived relationship to you</dt><dd>{person.derived_relationship_to_you.replaceAll('_', ' ')} (one confirmed Person-to-Person link from your selected self)</dd></div>{/if}{#if person.relationship_to_you && person.derived_relationship_to_you && person.relationship_to_you !== person.derived_relationship_to_you}<div><dt>Conflicting context</dt><dd>Your choice and derived link disagree; neither is silently overwritten.</dd></div>{/if}{#if person.aliases?.length}<div><dt>Names used in documents</dt><dd>{person.aliases.join(', ')}</dd></div>{/if}</dl>
        </CollapsibleSection>
        <section class="person-context-editor" aria-label="Private relationship to you">
          <h3>Relationship to you</h3>
          <p>Private to your account. Derived relationships are shown separately and never written over your choice.</p>
          {#if person.is_self}
            <button type="button" class="button" disabled={contextBusy} onclick={() => saveContext('clear')}>Remove “this is me”</button>
          {:else}
            <label>My choice
              <select bind:value={relationshipChoice} disabled={contextBusy}>
                <option value="">Not specified</option>
                {#each relationshipOptionsForGender(person.gender) as [group, options]}
                  <optgroup label={group}>{#each options as [value, label]}<option value={value}>{label}</option>{/each}</optgroup>
                {/each}
              </select>
            </label>
            <button type="button" class="button" disabled={contextBusy || relationshipChoice === (person.relationship_to_you ?? '')} onclick={() => saveContext('relationship')}>Save relationship to you</button>
            <button type="button" class="button" disabled={contextBusy || !!person.relationship_to_you} onclick={() => saveContext('self')}>This Person is me</button>
            {#if person.relationship_to_you}<p>Clear your direct relationship before designating this Person as yourself.</p>{/if}
          {/if}
          {#if contextError}<p class="form-message error" role="alert">{contextError}</p>{/if}
        </section>
        <PersonRelationshipsPanel
          {persons}
          {relationships}
          portraits={relationshipPortraits}
          options={availableRelationshipOptions}
          busy={relationBusy}
          error={relationshipError}
          bind:selectedPersonID
          bind:selectedRelationship
          onadd={() => void addRelationship()}
          onremove={(relationship) => void removeRelationship(relationship)}
        />
        <nav class="person-section-nav" aria-label="Person document sections">
          <a href="#authored">Authored Documents <span>{authored.length}</span></a>
          <a href="#mentions">Mentions <span>{mentionCount}</span></a>
        </nav>
      </DetailsMenu>
      <div class="person-view-content">
        <section id="authored" class="person-document-section"><SectionHeading eyebrow="Archive connections" title="Authored Documents" count={authored.length} />{#if authored.length}<div class="linked-document-list">{#each authored as item (item.document_id)}<ArchiveDocumentLink href={`/documents/${item.document_id}`} title={item.title} detail="View document →" />{/each}</div>{:else}<p class="muted">No authored Documents are connected yet.</p>{/if}</section>
        <section id="mentions" class="person-document-section"><SectionHeading eyebrow="Archive connections" title="Mentions" count={mentionCount} />{#if mentions.length}<div class="person-mention-documents">{#each mentions as item}<article class="person-mention-document"><ArchiveDocumentLink href={`/documents/${item.document_id}`} title={item.title} detail={`${item.mention_count} ${item.mention_count === 1 ? 'mention' : 'mentions'}`} />{#if item.mentions.length}<details class="person-mention-details"><summary>Show {item.mentions.length} reference snippets</summary><ul>{#each item.mentions as reference (reference.id)}<li><a href={`/documents/${item.document_id}?person_reference=${encodeURIComponent(reference.id)}#page=${reference.page_number}`}><q>{reference.excerpt}</q></a></li>{/each}</ul></details>{:else}<p class="person-mention-empty">No inline occurrences have been marked in this document.</p>{/if}</article>{/each}</div>{:else}<p class="muted">This Person is not mentioned in any Documents yet.</p>{/if}</section>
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

<style>
  .person-view-page { width: min(100% - 2.5rem, 78rem); margin: 0 auto; padding: 2rem 0 5rem; }
  .person-view-layout { display: grid; grid-template-columns: minmax(16rem, 19rem) minmax(0, 1fr); align-items: start; gap: clamp(1.25rem, 2.5vw, 2.5rem); }
  :global(.person-details-menu) { position: sticky; top: 1rem; display: grid; align-content: start; gap: .9rem; max-height: calc(100vh - 2rem); }
  .person-view-content { min-width: 0; display: grid; gap: 1.25rem; }
  .person-profile-photo { width: 8rem; aspect-ratio: 1; display: grid; place-items: center; overflow: hidden; justify-self: center; border-radius: 50%; background: color-mix(in srgb, var(--forest-light) 12%, var(--paper)); color: var(--forest-light); }
  .person-facts { display: grid; gap: .5rem; margin: 0; }
  .person-facts div { display: flex; align-items: baseline; justify-content: space-between; gap: .75rem; padding-bottom: .4rem; border-bottom: 1px solid var(--line); }
  .person-facts dt { color: var(--muted); font-size: .68rem; font-weight: 750; }
  .person-facts dd { margin: 0; color: var(--ink); font-size: .76rem; text-align: right; }
  .person-context-editor { display: grid; gap: .55rem; padding: .75rem 0; border-top: 1px solid var(--line); }
  .person-context-editor h3, .person-context-editor p { margin: 0; }
  .person-context-editor h3 { font-size: .8rem; }
  .person-context-editor p, .person-context-editor label { font-size: .72rem; color: var(--muted); }
  .person-context-editor label { display: grid; gap: .3rem; }
  .person-context-editor select { max-width: 100%; padding: .45rem; }
  .person-section-nav { display: grid; gap: .25rem; padding-top: .65rem; border-top: 1px solid var(--line); }
  .person-section-nav a { display: flex; justify-content: space-between; gap: .5rem; padding: .45rem .5rem; border-radius: .4rem; color: var(--ink); font-size: .75rem; font-weight: 700; text-decoration: none; }
  .person-section-nav a:hover { background: var(--cream); color: var(--forest-light); }
  .person-section-nav span { color: var(--muted); }
  .person-document-section { scroll-margin-top: 1rem; padding: 1.5rem; border: 1px solid var(--line); border-radius: .75rem; background: var(--paper); box-shadow: 0 8px 24px rgba(23, 38, 28, .035); }
  .person-document-section > :global(.section-heading) { margin-bottom: .75rem; }
  .linked-document-list { display: grid; max-height: 32rem; overflow-y: auto; margin-top: 1rem; }
  .person-mention-documents { display: grid; max-height: 36rem; overflow-y: auto; margin-top: 1rem; }
  .person-mention-document { padding: .3rem 0 .6rem; }
  .person-mention-details { padding-left: 1.6rem; color: var(--muted); font-size: .72rem; }
  .person-mention-details summary { cursor: pointer; }
  .person-mention-details ul { display: grid; gap: .35rem; max-height: 12rem; overflow-y: auto; margin: .4rem 0; padding-left: 1rem; }
  .person-mention-details a { color: var(--forest-light); text-decoration: none; }
  .person-mention-details a:hover { text-decoration: underline; }
  .person-mention-empty { margin: .1rem 0 .25rem 1.6rem; color: var(--muted); font-size: .68rem; }

  @media (max-width: 800px) {
    .person-view-layout { grid-template-columns: minmax(0, 1fr); }
    :global(.person-details-menu) { position: static; max-height: none; }
  }

  @media (max-width: 560px) {
    .person-document-section { padding: 1rem; }
  }
</style>
