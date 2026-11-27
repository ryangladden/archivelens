<script lang="ts">
  import { onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import AppShell from '#lib/AppShell.svelte';
  import PersonSearchCards from '#lib/PersonSearchCards.svelte';
  import { currentUser, discoveryPreviewStatus, discoveryPlanDiagnostics, discoveryTaxonomies, interpretDiscovery, listPersons,
    assembleDiscoveryReview, searchReviewedPerson, saveDiscoveryReview, listDiscoveryReviews, openDiscoveryReview, deleteDiscoveryReview,
    formatApiError, type Person, type User } from '#lib/api.ts';
  import { buildAssembly, discoveryCategories, fromPreview, fromSaved, newReviewedPerson,
    type DiscoveryCategory, type DiscoveryPreview, type ReviewEditor, type AssemblyStatus, type TaxonomyOptions,
    type ReviewedPerson, type DraftPage, type DiscoveryPlanDiagnostic } from '#lib/discovery-review.ts';
  import type { PersonSearchPage } from '#lib/api.ts';

  const names: Record<DiscoveryCategory, string> = {
    author: 'Who wrote it?', mentioned_people: 'Who is mentioned?', document_type: 'Letters or journals',
    date_or_time: 'When?', medium: 'Format or medium', emotion: 'Feelings', theme: 'Themes',
    semantic_context: 'What is it about?'
  };
  const clarificationText: Record<string, string> = {
    self_identity_unavailable: 'We could not connect “I” to your Person. You can choose yourself below.',
    unsupported_medium: 'This format is not supported yet.',
    unresolved_time_requires_review: 'Please check the time period.',
    date_requires_clarification: 'Please check the date.',
    hard_date_requires_confirmation: 'Please check whether the date must be strict.',
    ambiguous_person: 'More than one Person could fit this name.',
    unresolved_person: 'A Person needs your help.',
    unresolved_relationship: 'Please check the relationship.',
    direction_conflict: 'Please check who the relationship describes.',
    unanchored_document_type: 'Please check the type of document.',
    unanchored_taxonomy_term: 'Please check a feeling or theme.',
    taxonomy_mapping_requires_review: 'Please check a suggested feeling or theme.'
  };
  let user: User | null = null;
  let available = false;
  let diagnosticsAvailable = false;
  let personSearchAvailable = false;
  let personResults: PersonSearchPage | null = null;
  let personResultInput = '';
  let diagnostic: DiscoveryPlanDiagnostic | null = null;
  let diagnosticError = '';
  let diagnosticBusy = false;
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
  let personRole: 'author' | `author:${number}` | number | null = null;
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
      ({ available, diagnostics: diagnosticsAvailable, personSearch: personSearchAvailable } = await discoveryPreviewStatus());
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
  async function inspectPlan() {
    if (!diagnosticsAvailable || diagnosticBusy || busy || !query.trim()) return;
    diagnosticBusy = true; diagnosticError = ''; diagnostic = null;
    const text = query.trim();
    try { const result = await discoveryPlanDiagnostics(text); if (query.trim() === text) diagnostic = result; }
    catch (cause) { if (query.trim() === text) diagnosticError = formatApiError(cause, 'The diagnostic could not be loaded.'); }
    finally { diagnosticBusy = false; }
  }
  async function interpret(event: SubmitEvent) {
    event.preventDefault();
    if (busy || diagnosticBusy || !query.trim()) return;
    busy = true; error = ''; message = ''; reviewed = null;
    diagnostic = null; diagnosticError = '';
    preview = null; editor = null; selectedDraft = '';
    try {
      const text = query.trim();
      preview = await interpretDiscovery(text);
      editor = fromPreview(text, preview);
      message = 'Here’s a starting point. Open each section to keep, change, or skip its suggestion.';
    } catch (cause) { error = formatApiError(cause, 'The query could not be interpreted.'); }
    finally { busy = false; }
  }
  async function searchPerson() {
    if (!editor || !personSearchAvailable || busy) return;
    busy = true; error = ''; message = ''; personResults = null;
    try { const input = buildAssembly(editor); personResultInput = JSON.stringify(input); personResults = await searchReviewedPerson(input); }
    catch (cause) { error = formatApiError(cause, 'Current Person results could not be checked.'); }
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
        message = 'Your private draft is saved. No documents were searched.';
      } else {
        reviewed = await assembleDiscoveryReview(input);
        message = 'Your review is valid. No documents were searched.';
      }
    } catch (cause) { error = formatApiError(cause, 'Review could not be validated. Check each selected category.'); }
    finally { busy = false; }
  }
  async function openDraft(id: string) {
    if (busy) return;
    busy = true; error = ''; message = ''; preview = null; diagnostic = null; diagnosticError = '';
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
    reviewed = null;
  }
  function relationText(person: ReviewedPerson, direction: 'relationship_to_user' | 'relationship_to_author') {
    return person[direction].join(', ');
  }
  function setRelations(person: ReviewedPerson, direction: 'relationship_to_user' | 'relationship_to_author', event: Event) {
    person[direction] = (event.currentTarget as HTMLInputElement).value.split(',').map((part) => part.trim()).filter(Boolean);
    reviewed = null;
  }
  async function findPeople(role: 'author' | `author:${number}` | number) {
    personRole = role; people = []; peopleError = ''; peopleBusy = true;
    try { people = (await listPersons(1, 20, personSearch.trim())).items; }
    catch (cause) { peopleError = formatApiError(cause, 'People could not be loaded.'); }
    finally { peopleBusy = false; }
  }
  function isSelfSuggestion(result: DiscoveryPreview) {
    const author = result.interpretation.author;
    return !!result.interpretation.self_authorship_phrase || /^(i|me|myself|self)$/i.test(author?.name ?? '') ||
      !!author?.relationship_to_user?.some((value) => /^(self|myself|my self)$/i.test(value));
  }
  function proposalHint(category: DiscoveryCategory, result: DiscoveryPreview): string {
    const value = result.interpretation;
    const items: Record<DiscoveryCategory, string> = {
      author: value.self_authorship_phrase ? 'yourself (check below)' : value.author?.name ?? value.author?.relationship_to_user?.join(', ') ?? '',
      mentioned_people: value.mentioned.map((person) => person.name ?? person.relationship_to_user?.join(', ') ?? '').join(', '),
      document_type: value.document_types.join(', '), date_or_time: value.unresolved_time_phrases.join(', ') || [value.date?.after, value.date?.before].filter(Boolean).join(' – '),
      medium: value.unsupported_medium_phrases.join(', '), emotion: value.emotions.map((item) => item.requested_term).join(', '),
      theme: value.themes.map((item) => item.requested_term).join(', '), semantic_context: value.semantic_query
    };
    const hint = items[category];
    return hint.length > 60 ? `${hint.slice(0, 60)}…` : hint;
  }
  function chooseMyPerson() {
    if (!editor || !preview?.author_match?.person_id || !isSelfSuggestion(preview)) return;
    editor.author = { ...newReviewedPerson(), name: preview.author_match.name, person_id: preview.author_match.person_id };
    editor.decisions.author = 'selected';
    reviewed = null;
    message = 'You chose your Person as the author. We’ll check your access again when you save.';
  }
  function useRelatedCandidate(role: 'author' | number) {
    if (!editor || !preview) return;
    const match = role === 'author' ? preview.author_match : preview.mention_matches[role];
    if (!match?.person_id) return;
    const selected = role === 'author' ? (editor.author ??= newReviewedPerson()) : editor.mentioned[role];
    if (!selected) return;
    selected.name = match.name;
    selected.person_id = match.person_id;
    editor.decisions[role === 'author' ? 'author' : 'mentioned_people'] = 'selected';
    reviewed = null;
    message = 'You chose a suggested Person. Access will be checked again when you save; this is not evidence from a document.';
  }
  function choosePerson(person: Person) {
    if (!editor || personRole === null) return;
    const selection = personRole === 'author' ? editor.author : typeof personRole === 'string' ?
      editor.author_alternatives[Number(personRole.slice('author:'.length))] : editor.mentioned[personRole];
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
      <header><p class="eyebrow">Experimental · no document search</p><h1>Review your request</h1>
        <p class="muted">Tell us what you meant. Suggestions are only a starting point; nothing here searches your documents or changes who can see them. Your request may be sent to the configured model providers.</p>
        <p><a class="button" href="/discovery/query">Try confirmed dropdown query (no model calls)</a></p>
      </header>
      {#if !available}
        <p role="status">This review preview is not available right now. Regular document search still works.</p>
        {#if error}<p role="alert" class="form-message error">{error}</p>{/if}
      {:else}
        <form class="review-panel" onsubmit={interpret}>
          <label for="discovery-query">What are you looking for?</label>
          <textarea id="discovery-query" rows="3" maxlength="200" required bind:value={query} oninput={() => { diagnostic = null; diagnosticError = ''; }} placeholder="For example: letters by Ada about politics last year" disabled={busy || diagnosticBusy}></textarea>
          <button class="button primary" type="submit" disabled={busy || diagnosticBusy}>{busy ? 'Reading your request…' : 'Review my request (no search)'}</button>
        </form>
        {#if diagnosticsAvailable}
          <section class="review-panel" aria-label="Development plan diagnostic">
            <h2>Test the automatic plan</h2>
            <p>This makes a fresh model interpretation and checks your current Person scope. Your query may be sent to configured providers; private People and archive documents are not sent to them. It does not retrieve documents, show matches, or authorize search.</p>
            <button type="button" class="button" onclick={inspectPlan} disabled={busy || diagnosticBusy || !query.trim()}>{diagnosticBusy ? 'Checking criteria…' : 'Inspect effective criteria (no search)'}</button>
            {#if diagnosticError}<p role="alert" class="form-message error">{diagnosticError}</p>{/if}
            {#if diagnostic}
              <div role="status" class="review-note"><p><strong>Plan only · not search-ready.</strong> Criterion coverage is unverified. No documents, excerpts, rankings, or ANN candidates were read. Scope checks are a snapshot, not a response-time search grant.</p>
                <p>UTC reference: {diagnostic.reference_date}. Scope {diagnostic.scope_limited ? 'exceeded a bound; do not search a subset' : 'not capped by the Person expansion'}. No result accuracy is claimed.</p>
                <ul>
                  <li>Document types: {diagnostic.document_types.join(' OR ') || 'not requested'}</li>
                  <li>Feelings: {diagnostic.emotions.map((item) => `${item.requested_term} → ${item.label} (${item.match})`).join('; ') || 'not requested'}</li>
                  <li>Themes: {diagnostic.themes.map((item) => `${item.requested_term} → ${item.label} (${item.match})`).join('; ') || 'not requested'}</li>
                  <li>Residual topic: {diagnostic.semantic_query || 'not requested'} (not retrieved)</li>
                  <li>Date: {diagnostic.date ? `${diagnostic.date.after ?? 'any'} to ${diagnostic.date.before ?? 'any'} (${diagnostic.date.hard ? 'strict' : 'soft'}) — not applied` : 'not confirmed'}</li>
                </ul>
                {#if diagnostic.self_author_proposal}
                  <p><strong>Your self designation is recognized:</strong> {diagnostic.self_author_proposal.name}. This is a review-only author proposal, not an automatically selected author or a document match. To confirm authorship, use “Review my request” and choose “Use my Person as author” if offered, or manually select that Person. The review uses a separate interpretation.</p>
                {/if}
                {#if diagnostic.people.length}<h3>Current permitted Person possibilities (not document matches)</h3>
                  {#each diagnostic.people as person}
                    <p><strong>{person.role === 'author' ? 'Author' : `Mention ${person.position + 1}`}</strong>: {person.name || 'relationship only'} · {person.people.length} currently permitted {person.limited ? '(scope capped; incomplete)' : ''}{person.document_dependent ? ' · needs document-specific evidence' : ''}</p>
                    {#if person.people.length}<ul>{#each person.people as candidate (candidate.id)}<li>{candidate.name} ({candidate.matched_by.replaceAll('_', ' ')})</li>{/each}</ul>{/if}
                    {#if person.relationships.length}<ul>{#each person.relationships as relation}<li>“{relation.raw}” → {relation.status === 'proposed' ? 'proposal only' : relation.value || 'unresolved'} ({relation.direction.replaceAll('_', ' ')}, {relation.status})</li>{/each}</ul>{/if}
                  {/each}
                {/if}
                {#if diagnostic.unserved.length}<h3>Unserved or unresolved criteria</h3><ul>{#each diagnostic.unserved as issue}<li>{issue === 'self_authorship_requires_confirmation' ? 'Self designation found; confirm the author in the review before any search.' : issue === 'self_authorship_requires_identity' ? 'Self-authorship is not confirmed from this query and current access.' : issue.replaceAll('_', ' ')}</li>{/each}</ul>{/if}
                <p>Even if no issue is listed, this is not evidence that all intent was found or that a document search is safe to release.</p>
              </div>
            {/if}
          </section>
        {/if}
        {#if !editor && message}<p role="status" class="form-message">{message}</p>{/if}
        {#if !editor && error}<p role="alert" class="form-message error">{error}</p>{/if}
        {#if preview}
          {#if preview.clarifications.length}<section class="review-panel" aria-label="Things to check"><h2>Things to check</h2><ul>{#each preview.clarifications as item}<li>{clarificationText[item.code] ?? 'One suggestion needs another look.'}</li>{/each}</ul></section>{/if}
          <details class="review-panel" aria-label="Model suggestions"><summary>What the model suggested (optional details)</summary>
            <p>These are guesses, not confirmed facts. If a section has no suggestion, you can still add your own choice.</p>
            <ul>{#each preview.review_checklist as item}<li>{names[item.criterion]}: {item.status === 'proposal_present' ? 'a suggestion to check' : 'no suggestion'}</li>{/each}</ul>
            {#if preview.author_relationships?.to_user?.length || preview.mention_relationships?.length}
              <p>Relationship interpretations (not proof of a Person or document match):</p>
              <ul>
                {#each preview.author_relationships?.to_user ?? [] as relation}
                  <li>Author: “{relation.raw}” → {relation.value || 'unresolved'} ({relation.status === 'proposed' ? 'model proposal; not confirmed' : relation.status})</li>
                {/each}
                {#each preview.mention_relationships ?? [] as mention, index}
                  {#each mention.to_user as relation}
                    <li>Mention {index + 1} to you: “{relation.raw}” → {relation.value || 'unresolved'} ({relation.status === 'proposed' ? 'model proposal; not confirmed' : relation.status})</li>
                  {/each}
                  {#each mention.to_author as relation}
                    <li>Mention {index + 1} to author: “{relation.raw}” → {relation.value || 'unresolved'} ({relation.status === 'proposed' ? 'model proposal; not confirmed' : relation.status})</li>
                  {/each}
                {/each}
              </ul>
            {/if}
            {#if preview.resolved_time_suggestions.length}<p>Calendar ideas to check: {preview.resolved_time_suggestions.map((item) => `${item.phrase} → ${item.calendar_period}`).join('; ')}.</p>{/if}
          </details>
        {/if}
        {#if editor}
          <section class="review-panel" aria-label="Your reviewed interpretation">
            <h2>Check what you meant</h2><p>Open a section and choose “Yes,” “No,” or “Not sure.” Only choices you confirm will be saved. You can leave something as “Not sure”; this does not run a search.</p>
            <details class="review-note"><summary>About dates in this review</summary><p>Today’s UTC date for this request is {editor.reference_date}. Re-read your request on a new day to create a new draft. Older drafts keep their original date.</p></details>
            {#each discoveryCategories as category}
              <details class="review-category" open={category === 'author' && !!preview?.author_match?.person_id && isSelfSuggestion(preview)}>
                <summary><strong>{names[category]}{#if preview && proposalHint(category, preview)}<small>Model suggested: {proposalHint(category, preview)}</small>{/if}</strong><span>{editor.decisions[category] === 'selected' ? 'Yes — my choices' : editor.decisions[category] === 'not_requested' ? 'No' : 'Not sure yet'}</span></summary>
                <div class="review-category-body">
                <label>Is this part of your request?
                  <select value={editor.decisions[category]} onchange={(event) => setDecision(category, event)} disabled={busy}>
                    <option value="needs_review">Not sure yet</option>
                    <option value="not_requested">No, leave it out</option>
                    {#if category !== 'medium'}<option value="selected">Yes, use my choices below</option>{/if}
                  </select>
                </label>
                {#if category === 'author' && preview && isSelfSuggestion(preview)}
                  {#if preview.author_match?.person_id}
                    <div class="review-item"><p>You marked <strong>{preview.author_match.name}</strong> as yourself in Persons. If you meant “I wrote this,” you can choose that Person as the author.</p>
                    <button type="button" class="button" onclick={chooseMyPerson} disabled={busy}>Use my Person as author</button></div>
                  {:else}<p>We couldn’t confirm which Person you meant. Choose an accessible Person below if you know who wrote it.</p>{/if}
                {/if}
                {#if category === 'author' && preview?.author_match?.person_id && !isSelfSuggestion(preview) &&
                  preview.interpretation.author?.relationship_to_user?.length === 1 && !preview.interpretation.author?.name}
                  <div class="review-item"><p>Your confirmed Person link suggests <strong>{preview.author_match.name}</strong> for this relationship. It does not confirm who wrote any document.</p>
                    <button type="button" class="button" onclick={() => useRelatedCandidate('author')} disabled={busy}>Choose this Person as author</button></div>
                {/if}
                {#if category === 'author'}
                  <p>The interpreter can propose only one author. If you requested several, choose “Yes, use my choices below” and add each other author yourself; a chosen Person is not evidence that they wrote a document.</p>
                {/if}
                {#if category === 'author' && editor.decisions.author === 'selected' && editor.author}
                  <label>Author name (choose a Person below, or leave blank if you only know a relationship)
                    <input bind:value={editor.author.name} maxlength="160" disabled={busy} />
                  </label>
                  <p>{editor.author.person_id ? `${editor.author.name} selected; we’ll recheck access when you save or reopen.` : 'No Person selected yet.'}</p>
                  <button type="button" class="button" onclick={() => findPeople('author')} disabled={busy}>Choose a Person</button>
                  <button type="button" class="text-button" onclick={() => { if (editor?.author) { editor.author.name = ''; editor.author.person_id = ''; } }} disabled={busy}>Clear Person selection</button>
                  <label>How is the author related to you? (optional; use words like “wife” or “brother,” not “self”)<input value={relationText(editor.author, 'relationship_to_user')} oninput={(event) => setRelations(editor!.author!, 'relationship_to_user', event)} disabled={busy} /></label>
                  {#each editor.author_alternatives as author, index (index)}
                    <div class="review-item">
                      <label>Additional author {index + 2} (either author can match)<input bind:value={author.name} maxlength="160" disabled={busy} /></label>
                      <p>{author.person_id ? 'Selected ID is rechecked on every open.' : 'No Person selected; use a supported relationship only.'}</p>
                      <button class="button" type="button" onclick={() => findPeople(`author:${index}`)} disabled={busy}>Choose accessible Person</button>
                      <button class="text-button" type="button" onclick={() => { author.name = ''; author.person_id = ''; reviewed = null; }} disabled={busy}>Clear Person selection</button>
                      <label>Relationship to you<input value={relationText(author, 'relationship_to_user')} oninput={(event) => setRelations(author, 'relationship_to_user', event)} disabled={busy} /></label>
                      <button class="text-button" type="button" onclick={() => { editor!.author_alternatives.splice(index, 1); personRole = null; reviewed = null; }} disabled={busy}>Remove author</button>
                    </div>
                  {/each}
                  <button class="button" type="button" onclick={() => { editor!.author_alternatives.push(newReviewedPerson()); reviewed = null; }} disabled={busy || editor.author_alternatives.length >= 11}>Add another author or relationship</button>
                  <p>Requested authors are alternatives. A document can match any one; extra confirmed authors only break ties after topical relevance.</p>
                {/if}
                {#if category === 'mentioned_people' && editor.decisions.mentioned_people === 'selected'}
                  {#each editor.mentioned as person, index (index)}
                    <div class="review-item">
                      {#if preview?.mention_matches[index]?.person_id && !preview.interpretation.mentioned[index]?.name &&
                        preview.interpretation.mentioned[index]?.relationship_to_user?.length === 1}
                        <p>Your confirmed Person link suggests {preview.mention_matches[index].name}. This is not a document match.</p>
                        <button type="button" class="button" onclick={() => useRelatedCandidate(index)} disabled={busy}>Choose this Person</button>
                      {/if}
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
                  <label>How did you describe the date?<select bind:value={editor.dateMode} disabled={busy}><option value="absolute">Before or after a date</option><option value="relative">“Last year” or “last month”</option></select></label>
                  {#if editor.dateMode === 'relative'}
                    <label>Copy the exact words you used<input bind:value={editor.date.phrase} maxlength="80" placeholder="last month" disabled={busy} /></label>
                    <p>We can show the calendar period for “last year” or “last month,” but we won’t filter documents here.</p>
                  {:else}
                    <label>Strictly before (YYYY or YYYY-MM-DD)<input bind:value={editor.date.before} maxlength="10" disabled={busy} /></label>
                    <label>Strictly after (YYYY or YYYY-MM-DD)<input bind:value={editor.date.after} maxlength="10" disabled={busy} /></label>
                    <label class="check-row"><input type="checkbox" bind:checked={editor.date.hard} disabled={busy} /> I meant this as a strict date limit (for a future search)</label>
                  {/if}
                {/if}
                {#if category === 'medium' && (editor.decisions.medium === 'needs_review' || editor.decisions.medium === 'not_requested')}
                  {#if editor.medium}
                    <label>Copy the exact words from your request<input bind:value={editor.medium.phrase} maxlength="80" disabled={busy} /></label>
                    <label>What did you mean?<select bind:value={editor.medium.decision} disabled={busy}><option value="unsupported_medium">I asked for an unsupported format; keep this unresolved</option><option value="topic_only">I was describing a topic, not a format</option></select></label>
                    <button type="button" class="text-button" onclick={() => { if (editor) editor.medium = null; }} disabled={busy}>Remove this note</button>
                    <p>If this was a topic, add it under “What is it about?” if you want to keep it. This does not enable audio or other formats.</p>
                  {:else}<button type="button" class="text-button" onclick={() => { if (editor) editor.medium = { phrase: '', decision: 'unsupported_medium' }; }} disabled={busy}>Add a note about an unsupported format</button>{/if}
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
                  <label>What is this about? Use your own words<input bind:value={editor.semantic_query} maxlength="200" disabled={busy} /></label>
                {/if}
                {#if personRole !== null && (category === 'author' && typeof personRole === 'string' || category === 'mentioned_people' && typeof personRole === 'number')}
                  <div class="review-item" role="region" aria-label="Accessible Person picker">
                    <h3>Choose a Person you can access</h3>
                    <label>Search by name<input bind:value={personSearch} maxlength="160" /></label>
                    <button class="button" type="button" onclick={() => findPeople(personRole!)} disabled={peopleBusy}>{peopleBusy ? 'Loading…' : 'Find people'}</button>
                    <button class="text-button" type="button" onclick={() => { personRole = null; people = []; }}>Close</button>
                    {#if peopleError}<p role="alert">{peopleError}</p>{/if}
                    <ul>{#each people as person}<li><button type="button" class="text-button" onclick={() => choosePerson(person)}>{person.first_name} {person.last_name}</button></li>{/each}</ul>
                  </div>
                {/if}
                </div>
              </details>
            {/each}
            <datalist id="discovery-emotions">{#each taxonomies?.emotions ?? [] as label}<option value={label}></option>{/each}</datalist>
            <datalist id="discovery-themes">{#each taxonomies?.themes ?? [] as label}<option value={label}></option>{/each}</datalist>
            <div class="review-actions">
              <button class="button" type="button" onclick={() => validateOrSave(false)} disabled={busy}>Check my choices</button>
              <button class="button primary" type="button" onclick={() => validateOrSave(true)} disabled={busy}>Save my private draft</button>
              {#if personSearchAvailable}<button class="button" type="button" onclick={searchPerson} disabled={busy}>Search one reviewed Person</button>{/if}
            </div>
            {#if message}<p role="status" class="form-message">{message}</p>{/if}
            {#if error}<p role="alert" class="form-message error">{error}</p>{/if}
            {#if personResults && editor && JSON.stringify(buildAssembly(editor)) === personResultInput}
              <PersonSearchCards page={personResults} />
            {/if}
            {#if reviewed}<p role="status">Your choices were checked. {reviewed.needs_review ? 'Some sections still need your attention.' : 'Nothing is left marked “Not sure.”'} We can’t verify that every part of your request was captured, and this review is not a general search approval.{#if reviewed.reviewed_relative_date} Calendar period: {reviewed.reviewed_relative_date.calendar_period}.{/if}</p>{/if}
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
      {#if checking}<p role="status">Checking Discovery availability…</p>{/if}
    </main>
  </AppShell>
{:else if checking}<main class="center-screen"><p>Opening your archive…</p></main>{/if}

<style>
  .discovery-page { max-width: 760px; padding: 2rem clamp(1rem, 3vw, 3rem) 5rem; margin: auto; }
  .discovery-page header { margin-bottom: 1.5rem; }
  .review-panel { border: 1px solid var(--border, #ccd2d9); border-radius: 1rem; padding: 1.25rem; margin: 1.1rem 0; background: var(--surface, #fff); }
  .review-category { border: 1px solid var(--border, #ccd2d9); border-radius: .65rem; margin: .55rem 0; }
  .review-category summary { display: flex; justify-content: space-between; align-items: center; gap: .5rem; cursor: pointer; padding: .8rem 1rem; list-style-position: inside; }
  .review-category summary::before { content: '▸'; color: var(--muted); }
  .review-category[open] summary::before { content: '▾'; }
  .review-category summary strong { flex: 1; display: grid; gap: .25rem; min-width: 0; }
  .review-category summary small { font-size: .72rem; color: var(--muted); font-weight: 400; overflow-wrap: anywhere; }
  .review-category summary span { font-size: .78rem; color: var(--muted); }
  .review-category-body { padding: .1rem 1rem 1rem; border-top: 1px solid var(--border, #ccd2d9); }
  .review-note { margin: .7rem 0; font-size: .85rem; }
  .review-note summary, .review-panel > summary { cursor: pointer; }
  .review-panel label { display: grid; gap: .35rem; margin: .7rem 0; }
  .review-panel input:not([type="checkbox"]), .review-panel select, .review-panel textarea { width: 100%; max-width: 42rem; font: inherit; padding: .55rem; border: 1px solid #83909a; border-radius: .35rem; background: var(--surface, #fff); color: inherit; }
  .review-panel .check-row { display: flex; align-items: center; gap: .5rem; }
  .review-item { border-left: 3px solid #8294a2; padding: .4rem 1rem; margin: .8rem 0; }
  .review-actions { display: flex; gap: .6rem; flex-wrap: wrap; }
  .draft-row { display: flex; align-items: center; gap: .8rem; margin: .5rem 0; }
  .muted { max-width: 65ch; }
</style>
