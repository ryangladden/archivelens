<script lang="ts">
  import { onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import AppShell from '#lib/AppShell.svelte';
  import { currentUser, discoveryPreviewAvailable, discoveryTaxonomies, interpretDiscovery, listPersons,
    assembleDiscoveryReview, saveDiscoveryReview, listDiscoveryReviews, openDiscoveryReview, deleteDiscoveryReview,
    formatApiError, type Person, type User } from '#lib/api.ts';
  import { buildAssembly, discoveryCategories, fromPreview, fromSaved, newReviewedPerson,
    type DiscoveryCategory, type DiscoveryPreview, type ReviewEditor, type AssemblyStatus, type TaxonomyOptions,
    type ReviewedPerson, type DraftPage } from '#lib/discovery-review.ts';

  const names: Record<DiscoveryCategory, string> = {
    author: 'Author', mentioned_people: 'Mentioned people', document_type: 'Document type',
    date_or_time: 'Date or time', medium: 'Medium', emotion: 'Emotion', theme: 'Theme',
    semantic_context: 'Subject or context'
  };
  let user: User | null = null;
  let available = false;
  let checking = true;
  let error = '';
  let message = '';
  let busy = false;
  let query = '';
  let preview: DiscoveryPreview | null = null;
  let editor: ReviewEditor | null = null;
  let reviewed: AssemblyStatus | null = null;
  let taxonomies: TaxonomyOptions | null = null;
  let drafts: DraftPage['drafts'] = [];
  let nextCursor = '';
  let selectedDraft = '';
  let personRole: 'author' | number | null = null;
  let personSearch = '';
  let people: Person[] = [];
  let peopleBusy = false;
  let peopleError = '';

  onMount(() => { void initialize(); });
  async function initialize() {
    try {
      user = await currentUser();
      if (!user) { await goto('/'); return; }
      if (user.password_reset_required) { await goto('/account'); return; }
      available = await discoveryPreviewAvailable();
      if (available) {
        [taxonomies] = await Promise.all([discoveryTaxonomies(), loadDrafts(false)]);
      }
    } catch (cause) { error = formatApiError(cause, 'The Discovery review preview is unavailable.'); }
    finally { checking = false; }
  }
  async function loadDrafts(append: boolean) {
    const result = await listDiscoveryReviews(append ? nextCursor : '');
    drafts = append ? [...drafts, ...result.drafts] : result.drafts;
    nextCursor = result.next_cursor ?? '';
  }
  async function interpret(event: SubmitEvent) {
    event.preventDefault();
    if (busy || !query.trim()) return;
    busy = true; error = ''; message = ''; reviewed = null;
    preview = null; editor = null; selectedDraft = '';
    try {
      const text = query.trim();
      preview = await interpretDiscovery(text);
      editor = fromPreview(text, preview);
      message = 'Check every category. Model proposals are not confirmed choices.';
    } catch (cause) { error = formatApiError(cause, 'The query could not be interpreted.'); }
    finally { busy = false; }
  }
  async function validateOrSave(save: boolean) {
    if (!editor || busy) return;
    busy = true; error = ''; message = ''; reviewed = null;
    try {
      const input = buildAssembly(editor);
      if (save) {
        const result = await saveDiscoveryReview(input);
        reviewed = result.review;
        selectedDraft = result.id;
        await loadDrafts(false);
        message = 'Private review draft saved. This is not a saved search.';
      } else {
        reviewed = await assembleDiscoveryReview(input);
        message = 'Review validated. No search was run or authorized.';
      }
    } catch (cause) { error = formatApiError(cause, 'Review could not be validated. Check each selected category.'); }
    finally { busy = false; }
  }
  async function openDraft(id: string) {
    if (busy) return;
    busy = true; error = ''; message = ''; preview = null;
    try {
      const result = await openDiscoveryReview(id);
      editor = fromSaved(result.input);
      query = result.input.query;
      reviewed = result.review;
      selectedDraft = id;
      message = 'Opened private draft. Person access was checked again; the original UTC reference date was retained.';
    } catch (cause) {
      error = formatApiError(cause, 'This draft could not be opened. A revoked or outdated draft can still be deleted.');
      editor = null; reviewed = null;
    } finally { busy = false; }
  }
  async function removeDraft(id: string) {
    if (busy || !confirm('Delete this private review draft?')) return;
    busy = true; error = ''; message = '';
    try {
      await deleteDiscoveryReview(id);
      if (selectedDraft === id) { editor = null; reviewed = null; selectedDraft = ''; preview = null; }
      await loadDrafts(false);
      message = 'Private review draft deleted.';
    } catch (cause) { error = formatApiError(cause, 'The draft could not be deleted.'); }
    finally { busy = false; }
  }
  function setDecision(category: DiscoveryCategory, event: Event) {
    if (!editor) return;
    editor.decisions[category] = (event.currentTarget as HTMLSelectElement).value as ReviewEditor['decisions'][DiscoveryCategory];
    if (category === 'author' && editor.decisions.author === 'selected' && !editor.author) editor.author = newReviewedPerson();
    if (category === 'date_or_time' && editor.decisions.date_or_time === 'selected' && !editor.date) editor.date = { before: '', after: '', hard: false, phrase: '' };
    if (category === 'medium' && !editor.medium) editor.medium = { phrase: '', decision: 'unsupported_medium' };
    reviewed = null;
  }
  function relationText(person: ReviewedPerson, direction: 'relationship_to_user' | 'relationship_to_author') {
    return person[direction].join(', ');
  }
  function setRelations(person: ReviewedPerson, direction: 'relationship_to_user' | 'relationship_to_author', event: Event) {
    person[direction] = (event.currentTarget as HTMLInputElement).value.split(',').map((part) => part.trim()).filter(Boolean);
    reviewed = null;
  }
  async function findPeople(role: 'author' | number) {
    personRole = role; people = []; peopleError = ''; peopleBusy = true;
    try { people = (await listPersons(1, 20, personSearch.trim())).items; }
    catch (cause) { peopleError = formatApiError(cause, 'People could not be loaded.'); }
    finally { peopleBusy = false; }
  }
  function choosePerson(person: Person) {
    if (!editor || personRole === null) return;
    const selection = personRole === 'author' ? editor.author : editor.mentioned[personRole];
    if (!selection) return;
    selection.name = [person.first_name, person.last_name].filter(Boolean).join(' ');
    selection.person_id = person.id;
    personRole = null; people = []; reviewed = null;
  }
  function addLabel(category: 'emotion' | 'theme') {
    if (!editor) return;
    editor[category === 'emotion' ? 'emotions' : 'themes'].push({ requested_term: '', label: '', match: 'adjacent' });
    reviewed = null;
  }
</script>

<svelte:head><title>Discovery review preview · Archive Lens</title></svelte:head>
{#if user}
  <AppShell {user} active="discovery">
    <main class="discovery-page">
      <header><p class="eyebrow">Experimental · interpretation only</p><h1>Discovery review</h1>
        <p class="muted">See what the model understood, correct it, and save a private draft. This page does not search documents, return matches, or grant access. Your query text may be sent to configured hosted model providers.</p>
      </header>
      {#if !available}
        <p role="status">The operator has not enabled this review preview. Existing document search remains available.</p>
      {:else}
        <form class="review-panel" onsubmit={interpret}>
          <label for="discovery-query">What would you like Discovery to understand?</label>
          <textarea id="discovery-query" rows="3" maxlength="200" required bind:value={query} placeholder="For example: letters by Ada about politics last year" disabled={busy}></textarea>
          <button class="button primary" type="submit" disabled={busy}>{busy ? 'Working…' : 'Interpret query (no search)'}</button>
        </form>
        {#if preview}
          <section class="review-panel" aria-label="Model interpretation">
            <h2>Model proposals — not confirmed</h2>
            <p>Version {preview.interpretation_version}; captured UTC date {preview.reference_date}. A missing proposal does not mean you did not ask for it.</p>
            <ul>{#each preview.review_checklist as item}<li>{names[item.criterion]}: {item.status === 'proposal_present' ? 'proposed' : 'no proposal'}</li>{/each}</ul>
            {#if preview.clarifications.length}<p role="status">Needs clarification: {preview.clarifications.map((item) => item.code.replaceAll('_', ' ')).join(', ')}.</p>{/if}
            {#if preview.resolved_time_suggestions.length}<p>Review-only calendar suggestions: {preview.resolved_time_suggestions.map((item) => `${item.phrase} → ${item.calendar_period}`).join('; ')}.</p>{/if}
          </section>
        {/if}
        {#if editor}
          <section class="review-panel" aria-label="Your reviewed interpretation">
            <h2>Your review</h2><p>Every category needs an explicit choice. “Requested” uses the values below; “Not requested” discards model proposals; “Needs review” records uncertainty. No choice authorizes a search.</p>
            <p>Reference date: <strong>{editor.reference_date} UTC</strong>. To create a new draft on a different UTC day, reinterpret the query. Old drafts retain their reference date when opened.</p>
            {#each discoveryCategories as category}
              <fieldset class="review-category">
                <legend>{names[category]}</legend>
                <label>My decision
                  <select value={editor.decisions[category]} onchange={(event) => setDecision(category, event)} disabled={busy}>
                    <option value="needs_review">Needs review</option>
                    <option value="not_requested">Not requested</option>
                    {#if category !== 'medium'}<option value="selected">Requested — use my choices below</option>{/if}
                  </select>
                </label>
                {#if category === 'author' && editor.decisions.author === 'selected' && editor.author}
                  <label>Author name (choose an accessible Person, or leave name and ID empty for relationship-only intent)
                    <input bind:value={editor.author.name} maxlength="160" disabled={busy} />
                  </label>
                  <p>Selected Person: {editor.author.person_id ? `${editor.author.name} (ID rechecked when saving and opening)` : 'None selected'}</p>
                  <button type="button" class="button" onclick={() => findPeople('author')} disabled={busy}>Choose an accessible Person</button>
                  <button type="button" class="text-button" onclick={() => { if (editor?.author) { editor.author.name = ''; editor.author.person_id = ''; } }} disabled={busy}>Clear Person selection</button>
                  <label>Relationship to you (supported terms, comma-separated)<input value={relationText(editor.author, 'relationship_to_user')} oninput={(event) => setRelations(editor!.author!, 'relationship_to_user', event)} disabled={busy} /></label>
                {/if}
                {#if category === 'mentioned_people' && editor.decisions.mentioned_people === 'selected'}
                  {#each editor.mentioned as person, index (index)}
                    <div class="review-item">
                      <label>Mentioned Person {index + 1}<input bind:value={person.name} maxlength="160" disabled={busy} /></label>
                      <p>{person.person_id ? 'Selected ID is rechecked on every open.' : 'No Person selected; use a supported relationship only.'}</p>
                      <button class="button" type="button" onclick={() => findPeople(index)} disabled={busy}>Choose accessible Person</button>
                      <label>Relationship to you<input value={relationText(person, 'relationship_to_user')} oninput={(event) => setRelations(person, 'relationship_to_user', event)} disabled={busy} /></label>
                      <label>Relationship to author<input value={relationText(person, 'relationship_to_author')} oninput={(event) => setRelations(person, 'relationship_to_author', event)} disabled={busy} /></label>
                      <button class="text-button" type="button" onclick={() => { editor!.mentioned.splice(index, 1); }} disabled={busy}>Remove mention</button>
                    </div>
                  {/each}
                  <button class="button" type="button" onclick={() => editor!.mentioned.push(newReviewedPerson())} disabled={busy || editor.mentioned.length >= 12}>Add mentioned person or relationship</button>
                {/if}
                {#if category === 'document_type' && editor.decisions.document_type === 'selected'}
                  {#each ['letter', 'journal'] as kind}
                    <label class="check-row"><input type="checkbox" checked={editor.document_types.includes(kind)} onchange={(event) => { if (!editor) return; editor.document_types = event.currentTarget.checked ? [...editor.document_types, kind] : editor.document_types.filter((value) => value !== kind); }} disabled={busy} /> {kind}</label>
                  {/each}
                {/if}
                {#if category === 'date_or_time' && editor.decisions.date_or_time === 'selected' && editor.date}
                  <label>Date entry<select bind:value={editor.dateMode} disabled={busy}><option value="absolute">Explicit before/after</option><option value="relative">Quoted last year / last month</option></select></label>
                  {#if editor.dateMode === 'relative'}
                    <label>Exact phrase from your query<input bind:value={editor.date.phrase} maxlength="80" placeholder="last month" disabled={busy} /></label>
                    <p>Only the exact quoted “last year” or “last month” can be derived. The server displays the period; it never applies a filter.</p>
                  {:else}
                    <label>Strictly before (YYYY or YYYY-MM-DD)<input bind:value={editor.date.before} maxlength="10" disabled={busy} /></label>
                    <label>Strictly after (YYYY or YYYY-MM-DD)<input bind:value={editor.date.after} maxlength="10" disabled={busy} /></label>
                    <label class="check-row"><input type="checkbox" bind:checked={editor.date.hard} disabled={busy} /> Hard exclusion requested</label>
                  {/if}
                {/if}
                {#if category === 'medium' && (editor.decisions.medium === 'needs_review' || editor.decisions.medium === 'not_requested') && editor.medium}
                  <label>Exact phrase from the query<input bind:value={editor.medium.phrase} maxlength="80" disabled={busy} /></label>
                  <label>Meaning<select bind:value={editor.medium.decision} disabled={busy}><option value="unsupported_medium">I requested an unsupported medium — keep blocked</option><option value="topic_only">This is a topic, not a medium</option></select></label>
                  <p>A topic-only choice must also be entered under subject/context if you want to preserve it. Neither choice enables audio or other unsupported media.</p>
                {/if}
                {#if (category === 'emotion' && editor.decisions.emotion === 'selected') || (category === 'theme' && editor.decisions.theme === 'selected')}
                  {@const tags = category === 'emotion' ? editor.emotions : editor.themes}
                  {#each tags as tag, index (index)}
                    <div class="review-item"><label>Your requested term<input bind:value={tag.requested_term} maxlength="80" disabled={busy} /></label>
                      <label>Deployed label<input list={category === 'emotion' ? 'discovery-emotions' : 'discovery-themes'} bind:value={tag.label} maxlength="80" disabled={busy} /></label>
                      <label>Mapping<select bind:value={tag.match} disabled={busy}><option value="exact">Exact</option><option value="adjacent">Adjacent / related</option></select></label>
                      <button class="text-button" type="button" onclick={() => { tags.splice(index, 1); }} disabled={busy}>Remove</button>
                    </div>
                  {/each}
                  <button class="button" type="button" onclick={() => addLabel(category as 'emotion' | 'theme')} disabled={busy || tags.length >= (category === 'emotion' ? 12 : 16)}>Add label</button>
                {/if}
                {#if category === 'semantic_context' && editor.decisions.semantic_context === 'selected'}
                  <label>Subject or context<input bind:value={editor.semantic_query} maxlength="200" disabled={busy} /></label>
                {/if}
              </fieldset>
            {/each}
            <datalist id="discovery-emotions">{#each taxonomies?.emotions ?? [] as label}<option value={label}></option>{/each}</datalist>
            <datalist id="discovery-themes">{#each taxonomies?.themes ?? [] as label}<option value={label}></option>{/each}</datalist>
            {#if personRole !== null}
              <div class="review-item" role="region" aria-label="Accessible Person picker">
                <h3>Choose a Person you can access</h3>
                <label>Search by name<input bind:value={personSearch} maxlength="160" /></label>
                <button class="button" type="button" onclick={() => findPeople(personRole!)} disabled={peopleBusy}>{peopleBusy ? 'Loading…' : 'Find people'}</button>
                <button class="text-button" type="button" onclick={() => { personRole = null; people = []; }}>Close</button>
                {#if peopleError}<p role="alert">{peopleError}</p>{/if}
                <ul>{#each people as person}<li><button type="button" class="text-button" onclick={() => choosePerson(person)}>{person.first_name} {person.last_name}</button></li>{/each}</ul>
              </div>
            {/if}
            <div class="review-actions">
              <button class="button" type="button" onclick={() => validateOrSave(false)} disabled={busy}>Validate review (no search)</button>
              <button class="button primary" type="button" onclick={() => validateOrSave(true)} disabled={busy}>Save private draft</button>
            </div>
            {#if reviewed}<p role="status">Review checked: {reviewed.needs_review ? 'some categories remain unresolved' : 'all categories were answered by you'}. Coverage is {reviewed.criterion_coverage}; search ready: no.{#if reviewed.reviewed_relative_date} Calendar period: {reviewed.reviewed_relative_date.calendar_period}.{/if}</p>{/if}
          </section>
        {/if}
        <section class="review-panel" aria-label="Your private review drafts">
          <h2>Private review drafts</h2><p>Drafts are not saved searches. Only you can list them; opening rechecks current Person access and taxonomy.</p>
          {#if drafts.length}<ul>{#each drafts as draft}<li class="draft-row"><span>Created {new Date(draft.created_at).toLocaleString()}</span>
            <button class="text-button" type="button" onclick={() => openDraft(draft.id)} disabled={busy}>Open</button>
            <button class="text-button" type="button" onclick={() => removeDraft(draft.id)} disabled={busy}>Delete</button></li>{/each}</ul>{:else}<p>No drafts yet.</p>{/if}
          {#if nextCursor}<button class="button" type="button" onclick={() => loadDrafts(true)} disabled={busy}>Load more drafts</button>{/if}
        </section>
      {/if}
      {#if message}<p role="status" class="form-message">{message}</p>{/if}
      {#if error}<p role="alert" class="form-message error">{error}</p>{/if}
      {#if checking}<p role="status">Checking Discovery availability…</p>{/if}
    </main>
  </AppShell>
{:else if checking}<main class="center-screen"><p>Opening your archive…</p></main>{/if}

<style>
  .discovery-page { max-width: 960px; padding: 2rem clamp(1rem, 3vw, 3rem) 5rem; margin: auto; }
  .discovery-page header { margin-bottom: 1.5rem; }
  .review-panel { border: 1px solid var(--border, #ccd2d9); border-radius: 1rem; padding: 1.25rem; margin: 1.1rem 0; background: var(--surface, #fff); }
  .review-category { border: 1px solid var(--border, #ccd2d9); border-radius: .65rem; margin: 1rem 0; padding: 1rem; }
  .review-category legend { font-weight: 700; padding: 0 .4rem; }
  .review-panel label { display: grid; gap: .35rem; margin: .7rem 0; }
  .review-panel input:not([type="checkbox"]), .review-panel select, .review-panel textarea { width: 100%; max-width: 42rem; font: inherit; padding: .55rem; border: 1px solid #83909a; border-radius: .35rem; background: var(--surface, #fff); color: inherit; }
  .review-panel .check-row { display: flex; align-items: center; gap: .5rem; }
  .review-item { border-left: 3px solid #8294a2; padding: .4rem 1rem; margin: .8rem 0; }
  .review-actions { display: flex; gap: .6rem; flex-wrap: wrap; }
  .draft-row { display: flex; align-items: center; gap: .8rem; margin: .5rem 0; }
  .muted { max-width: 65ch; }
</style>
