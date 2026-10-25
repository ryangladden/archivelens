<script lang="ts">
  import { onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import AppShell from '#lib/AppShell.svelte';
  import SectionNavigation from '#lib/SectionNavigation.svelte';
  import SectionHeading from '#lib/SectionHeading.svelte';
  import PersonRelationshipsPanel from '#lib/PersonRelationshipsPanel.svelte';
  import PersonAvatar from '#lib/PersonAvatar.svelte';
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
    <div class="person-view-layout"><aside class="person-view-menu"><SectionNavigation ariaLabel="Person sections" items={[
      { href: '#overview', label: 'Overview' },
      { href: '#authored', label: 'Authored Documents', count: authored.length },
      { href: '#mentions', label: 'Mentions', count: mentionCount }
    ]} />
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
    </aside>
      <div class="person-view-content"><section id="overview" class="person-profile"><div class="person-profile-photo"><PersonAvatar firstName={person.first_name} lastName={person.last_name} src={portrait} alt="Portrait of {person.first_name} {person.last_name}" size="large" /></div><div><p class="eyebrow">Person</p><h1>{person.first_name} {person.last_name}</h1><dl><div><dt>Born</dt><dd>{formatDate(person.date_of_birth)}</dd></div><div><dt>Died</dt><dd>{formatDate(person.date_of_death)}</dd></div><div><dt>Gender</dt><dd>{person.gender === 'unspecified' ? 'Not specified' : person.gender}</dd></div></dl></div></section>
        <section id="authored" class="person-document-section"><SectionHeading eyebrow="Archive connections" title="Authored Documents" count={authored.length} />{#if authored.length}<div class="linked-document-list">{#each authored as item}<a href={`/documents/${item.document_id}`} ><span class="linked-document-icon">▤</span><strong>{item.title}</strong><span>View document →</span></a>{/each}</div>{:else}<p class="muted">No authored Documents are connected yet.</p>{/if}</section>
        <section id="mentions" class="person-document-section"><SectionHeading eyebrow="Archive connections" title="Mentions" count={mentionCount} />{#if mentions.length}<div class="person-mention-documents">{#each mentions as item}<article class="person-mention-document"><a class="person-mention-document-link" href={`/documents/${item.document_id}`}><span class="linked-document-icon">▤</span><strong>{item.title}</strong><span>{item.mention_count} {item.mention_count === 1 ? 'mention' : 'mentions'}</span></a>{#if item.mentions.length}<details class="person-mention-details"><summary>Show {item.mentions.length} reference snippets</summary><ul>{#each item.mentions as reference (reference.id)}<li><a href={`/documents/${item.document_id}?person_reference=${encodeURIComponent(reference.id)}#page=${reference.page_number}`}><q>{reference.excerpt}</q></a></li>{/each}</ul></details>{:else}<p class="person-mention-empty">No inline occurrences have been marked in this document.</p>{/if}</article>{/each}</div>{:else}<p class="muted">This Person is not mentioned in any Documents yet.</p>{/if}</section>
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
  .person-view-layout { display: grid; grid-template-columns: minmax(15rem, 18rem) minmax(0, 1fr); align-items: start; gap: clamp(1.5rem, 3vw, 3rem); }
  .person-view-menu { min-width: 0; display: grid; align-content: start; gap: 1rem; }
  .person-view-content { min-width: 0; display: grid; gap: 1.25rem; }
  .person-profile { display: grid; grid-template-columns: 10rem minmax(0, 1fr); align-items: center; gap: 1.75rem; padding: 1.5rem; border: 1px solid var(--line); border-radius: .75rem; background: var(--paper); }
  .person-profile-photo { width: 10rem; aspect-ratio: 1; display: grid; place-items: center; overflow: hidden; border-radius: 50%; background: color-mix(in srgb, var(--forest-light) 12%, var(--paper)); color: var(--forest-light); }
  .person-profile h1 { margin: .3rem 0 1.2rem; font-size: clamp(2.4rem, 5vw, 4.25rem); }
  .person-profile dl { display: flex; flex-wrap: wrap; gap: 1.5rem; margin: 0; }
  .person-profile dl div { display: grid; gap: .2rem; }
  .person-profile dt { color: var(--muted); font-size: .62rem; font-weight: 800; letter-spacing: .1em; text-transform: uppercase; }
  .person-profile dd { margin: 0; color: var(--ink); font-size: .85rem; }
  .person-document-section { scroll-margin-top: 1rem; padding: 1.5rem; border: 1px solid var(--line); border-radius: .75rem; background: var(--paper); box-shadow: 0 8px 24px rgba(23, 38, 28, .035); }
  .person-document-section > :global(.section-heading) { margin-bottom: .75rem; }
  .linked-document-list { display: grid; margin-top: 1rem; }
  .linked-document-list a { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; align-items: center; gap: .7rem; padding: .8rem 0; border-top: 1px solid var(--line); color: var(--ink); text-decoration: none; }
  .linked-document-list a > span:last-child { color: var(--muted); font-size: .68rem; }
  .linked-document-icon { color: var(--clay); }
  .person-mention-documents { display: grid; margin-top: 1rem; }
  .person-mention-document { padding: .3rem 0 .6rem; border-top: 1px solid var(--line); }
  .person-mention-document-link { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; align-items: center; gap: .7rem; padding: .55rem 0; color: var(--ink); text-decoration: none; }
  .person-mention-document-link > span:last-child { color: var(--muted); font-size: .68rem; }
  .person-mention-details { padding-left: 1.6rem; color: var(--muted); font-size: .72rem; }
  .person-mention-details summary { cursor: pointer; }
  .person-mention-details ul { display: grid; gap: .35rem; margin: .4rem 0; padding-left: 1rem; }
  .person-mention-details a { color: var(--forest-light); text-decoration: none; }
  .person-mention-details a:hover { text-decoration: underline; }
  .person-mention-empty { margin: .1rem 0 .25rem 1.6rem; color: var(--muted); font-size: .68rem; }

  @media (max-width: 800px) {
    .person-view-layout { grid-template-columns: 1fr; }
    .person-view-menu { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); align-items: start; }
    .person-profile { grid-template-columns: 8rem minmax(0, 1fr); }
    .person-profile-photo { width: 8rem; }
  }

  @media (max-width: 560px) {
    .person-view-menu { grid-template-columns: 1fr; }
    .person-profile { grid-template-columns: 1fr; }
    .person-document-section { padding: 1rem; }
  }
</style>
