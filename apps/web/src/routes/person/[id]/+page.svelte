<script lang="ts">
  import { onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import AppShell from '#lib/AppShell.svelte';
  import { createPersonRelationship, currentUser, deletePersonRelationship, formatApiError, getPerson, getPersonDocuments, getPersonPortrait, getPersonRelationships, listPersons, type Person, type PersonDocument, type PersonRelationship, type User } from '#lib/api.ts';
  import { relationshipRefreshError } from '#lib/person-relationship-errors.ts';
  let user = $state<User | null>(null); let person = $state<Person | null>(null); let documents = $state<PersonDocument[]>([]); let relationships = $state<PersonRelationship[]>([]); let relationshipPortraits = $state<Record<string,string>>({}); let persons = $state<Person[]>([]); let portrait = $state(''); let loading = $state(true); let error = $state(''); let relationshipError = $state(''); let selectedPersonID = $state(''); let selectedRelationship = $state(''); let relationBusy = $state(false); let requestedPersonID = $state(''); let sessionLoading = $state(true); let sessionError = $state(''); let loadVersion = 0;
  const authored = $derived(documents.filter((item) => item.role === 'author'));
  const mentions = $derived(documents.filter((item) => item.role === 'mention'));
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
    try { const loadedPerson = await getPerson(personID); const [documentItems, relationshipItems, people] = await Promise.all([getPersonDocuments(personID), getPersonRelationships(personID), listPersons(1, 100)]); const relatedPortraits = await loadRelationshipPortraits(relationshipItems); let portraitURL = ''; if (loadedPerson.portrait_state === 'available') portraitURL = (await getPersonPortrait(loadedPerson.id)).url; if (version !== loadVersion) return; person = loadedPerson; documents = documentItems; relationships = relationshipItems; relationshipPortraits = relatedPortraits; persons = people.items.filter((item) => item.id !== personID); portrait = portraitURL; }
    catch (reason) { if (version === loadVersion) error = formatApiError(reason, 'This Person could not be loaded.'); }
    finally { if (version === loadVersion) loading = false; }
  }
  async function loadRelationshipPortraits(items: PersonRelationship[]) { const results = await Promise.allSettled(items.filter((item) => item.portrait_state === 'available').map(async (item) => [item.person_id, (await getPersonPortrait(item.person_id, 'thumbnail')).url] as const)); return Object.fromEntries(results.filter((result): result is PromiseFulfilledResult<readonly [string,string]> => result.status === 'fulfilled').map((result) => result.value)); }
  function formatDate(value?: string) { return value ? new Intl.DateTimeFormat(undefined, { dateStyle: 'long', timeZone: 'UTC' }).format(new Date(value)) : 'Unknown'; }
  const relationshipOptions = [
    ['Partners', [['husband','Husband'],['wife','Wife'],['spouse','Spouse'],['partner','Partner'],['fiance','Fiancé'],['fiancee','Fiancée'],['boyfriend','Boyfriend'],['girlfriend','Girlfriend'],['ex_husband','Ex-husband'],['ex_wife','Ex-wife'],['former_spouse','Former spouse'],['ex_partner','Ex-partner']]],
    ['Immediate family', [['mother','Mother'],['father','Father'],['parent','Parent'],['son','Son'],['daughter','Daughter'],['child','Child'],['brother','Brother'],['sister','Sister'],['sibling','Sibling'],['stepmother','Stepmother'],['stepfather','Stepfather'],['stepparent','Stepparent'],['stepson','Stepson'],['stepdaughter','Stepdaughter'],['stepchild','Stepchild'],['half_brother','Half-brother'],['half_sister','Half-sister'],['half_sibling','Half-sibling'],['foster_mother','Foster mother'],['foster_father','Foster father'],['foster_parent','Foster parent'],['foster_son','Foster son'],['foster_daughter','Foster daughter'],['foster_child','Foster child'],['foster_brother','Foster brother'],['foster_sister','Foster sister'],['foster_sibling','Foster sibling'],['adoptive_mother','Adoptive mother'],['adoptive_father','Adoptive father'],['adoptive_parent','Adoptive parent'],['adopted_son','Adopted son'],['adopted_daughter','Adopted daughter'],['adopted_child','Adopted child']]],
    ['Extended family', [['grandmother','Grandmother'],['grandfather','Grandfather'],['grandparent','Grandparent'],['grandson','Grandson'],['granddaughter','Granddaughter'],['grandchild','Grandchild'],['great_grandmother','Great-grandmother'],['great_grandfather','Great-grandfather'],['great_grandparent','Great-grandparent'],['great_grandson','Great-grandson'],['great_granddaughter','Great-granddaughter'],['great_grandchild','Great-grandchild'],['aunt','Aunt'],['uncle','Uncle'],['aunt_or_uncle','Aunt or uncle'],['niece','Niece'],['nephew','Nephew'],['niece_or_nephew','Niece or nephew'],['great_aunt','Great-aunt'],['great_uncle','Great-uncle'],['great_aunt_or_uncle','Great-aunt or uncle'],['great_niece','Great-niece'],['great_nephew','Great-nephew'],['great_niece_or_nephew','Great-niece or nephew'],['cousin','Cousin'],['guardian','Guardian'],['ward','Ward'],['mother_in_law','Mother-in-law'],['father_in_law','Father-in-law'],['parent_in_law','Parent-in-law'],['son_in_law','Son-in-law'],['daughter_in_law','Daughter-in-law'],['child_in_law','Child-in-law'],['brother_in_law','Brother-in-law'],['sister_in_law','Sister-in-law'],['sibling_in_law','Sibling-in-law']]],
    ['Community', [['friend','Friend'],['best_friend','Best friend'],['family_friend','Family friend'],['childhood_friend','Childhood friend'],['acquaintance','Acquaintance'],['roommate','Roommate'],['neighbor','Neighbor'],['coworker','Coworker'],['boss','Boss'],['employee','Employee'],['business_partner','Business partner'],['client','Client'],['service_provider','Service provider'],['teacher','Teacher'],['professor','Professor'],['student','Student'],['classmate','Classmate'],['mentor','Mentor'],['mentee','Mentee'],['coach','Coach'],['athlete','Athlete'],['teammate','Teammate'],['caregiver','Caregiver'],['care_recipient','Care recipient'],['religious_leader','Religious leader'],['congregant','Congregant'],['landlord','Landlord'],['tenant','Tenant']]]
  ] as const;
  async function addRelationship() {
    if (!person || !selectedPersonID || !selectedRelationship) return;
    relationBusy = true;
    relationshipError = '';
    let saved = false;
    try {
      await createPersonRelationship(person.id, selectedPersonID, selectedRelationship);
      saved = true;
      selectedPersonID = '';
      selectedRelationship = '';
      relationships = await getPersonRelationships(person.id);
      relationshipPortraits = await loadRelationshipPortraits(relationships);
    } catch (reason) {
      relationshipError = saved
        ? relationshipRefreshError('save', reason)
        : formatApiError(reason, 'The relationship could not be saved.');
    } finally { relationBusy = false; }
  }

  async function removeRelationship(relationship: PersonRelationship) {
    if (!person || !confirm(`Remove this relationship with ${relationship.first_name} ${relationship.last_name}?`)) return;
    relationBusy = true;
    relationshipError = '';
    let removed = false;
    try {
      await deletePersonRelationship(person.id, relationship.id);
      removed = true;
      relationships = relationships.filter((item) => item.id !== relationship.id);
      relationshipPortraits = Object.fromEntries(Object.entries(relationshipPortraits).filter(([personID]) => personID !== relationship.person_id));
      relationships = await getPersonRelationships(person.id);
      relationshipPortraits = await loadRelationshipPortraits(relationships);
    } catch (reason) {
      relationshipError = removed
        ? relationshipRefreshError('remove', reason)
        : formatApiError(reason, 'The relationship could not be removed.');
    } finally { relationBusy = false; }
  }
</script>
<svelte:head><title>{person ? `${person.first_name} ${person.last_name}`.trim() : 'Person'} · Archive Lens</title></svelte:head>
{#if user}<AppShell {user} active="persons"><main class="person-view-page"><button class="back-link" type="button" onclick={() => goto('/persons')}>← Back to Persons</button>
  {#if loading}<p class="muted">Loading Person…</p>{:else if error}<p class="form-message error" role="alert">{error}</p>{:else if person}
    {#if relationshipError}<p class="form-message error" role="alert">{relationshipError}</p>{/if}
    <div class="person-view-layout"><aside class="person-view-menu"><nav aria-label="Person sections"><a href="#overview">Overview</a><a href="#authored">Authored Documents <span>{authored.length}</span></a><a href="#mentions">Mentions <span>{mentions.length}</span></a></nav><section class="sidebar-relations"><div><strong>Related Persons</strong><span>{relationships.length}</span></div>{#if relationships.length}<ul>{#each relationships as relationship}<li><a href={`/person/${relationship.person_id}`}>{#if relationshipPortraits[relationship.person_id]}<img src={relationshipPortraits[relationship.person_id]} alt="" />{:else}<span class="related-person-avatar" aria-hidden="true">{relationship.first_name[0]}{relationship.last_name[0] ?? ''}</span>{/if}<span class="related-person-copy"><strong>{relationship.first_name} {relationship.last_name}</strong><small>{relationship.relationship.replaceAll('_',' ')}</small></span></a><button class="text-button" type="button" onclick={() => removeRelationship(relationship)} disabled={relationBusy}>Remove</button></li>{/each}</ul>{:else}<p>No related Persons yet.</p>{/if}<form class="sidebar-relation-form" onsubmit={(event) => { event.preventDefault(); addRelationship(); }}><label><span class="field-label">Add related Person</span><select bind:value={selectedPersonID} required><option value="" disabled>Select a Person</option>{#each persons as option}<option value={option.id}>{option.first_name} {option.last_name}</option>{/each}</select></label><label><span class="field-label">This Person is their</span><select bind:value={selectedRelationship} required><option value="" disabled>Select a relationship</option>{#each relationshipOptions as [group, options]}<optgroup label={group}>{#each options as [value, label]}<option {value}>{label}</option>{/each}</optgroup>{/each}</select></label><button class="button primary" type="submit" disabled={relationBusy || !selectedPersonID || !selectedRelationship}>{relationBusy ? 'Saving…' : 'Add related Person'}</button></form></section></aside>
      <div class="person-view-content"><section id="overview" class="person-profile"><div class="person-profile-photo">{#if portrait}<img src={portrait} alt="Portrait of {person.first_name} {person.last_name}" />{:else}<span>{person.first_name[0]}{person.last_name[0] ?? ''}</span>{/if}</div><div><p class="eyebrow">Person</p><h1>{person.first_name} {person.last_name}</h1><dl><div><dt>Born</dt><dd>{formatDate(person.date_of_birth)}</dd></div><div><dt>Died</dt><dd>{formatDate(person.date_of_death)}</dd></div><div><dt>Gender</dt><dd>{person.gender === 'unspecified' ? 'Not specified' : person.gender}</dd></div></dl></div></section>
        <section id="authored" class="person-document-section"><div class="section-heading"><div><p class="eyebrow">Archive connections</p><h2>Authored Documents</h2></div><span>{authored.length}</span></div>{#if authored.length}<div class="linked-document-list">{#each authored as item}<a href={`/document/${item.document_id}`}><span class="linked-document-icon">▤</span><strong>{item.title}</strong><span>View document →</span></a>{/each}</div>{:else}<p class="muted">No authored Documents are connected yet.</p>{/if}</section>
        <section id="mentions" class="person-document-section"><div class="section-heading"><div><p class="eyebrow">Archive connections</p><h2>Mentions</h2></div><span>{mentions.length}</span></div>{#if mentions.length}<div class="linked-document-list">{#each mentions as item}<a href={`/document/${item.document_id}`}><span class="linked-document-icon">▤</span><strong>{item.title}</strong><span>View document →</span></a>{/each}</div>{:else}<p class="muted">This Person is not mentioned in any Documents yet.</p>{/if}</section>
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
