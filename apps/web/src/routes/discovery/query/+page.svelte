<script lang="ts">
  import { onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import AppShell from '#lib/AppShell.svelte';
  import { currentUser, formatApiError, getDiscoveryQueryOptions, searchDiscoveryQuery,
    type DiscoveryQueryCard, type DiscoveryQueryCriteria, type DiscoveryQueryOptions, type DiscoveryQueryResult,
    type User, ApiError } from '#lib/api.ts';

  let user: User | null = null;
  let options: DiscoveryQueryOptions | null = null;
  let checking = true;
  let available = false;
  let busy = false;
  let confirmed = false;
  let error = '';
  let result: DiscoveryQueryResult | null = null;
  let authorName = '';
  let authorRelationship = '';
  let mentionName = '';
  let mentionToUser = '';
  let mentionToAuthor = '';
  let minDate = '';
  let maxDate = '';
  let feelingExact = '';
  let feelingAdjacent = '';
  let themeExact = '';
  let themeAdjacent = '';
  let documentType = '';
  let contextText = '';

  onMount(() => { void initialize(); });
  async function initialize() {
    try {
      user = await currentUser();
      if (!user) { await goto('/'); return; }
      if (user.password_reset_required) { await goto('/account'); return; }
      options = await getDiscoveryQueryOptions();
      available = true;
    } catch (cause) {
      if (cause instanceof ApiError && cause.status === 404) {
        available = false;
      } else {
        error = formatApiError(cause, 'The confirmed Discovery query is unavailable.');
      }
    } finally { checking = false; }
  }

  function resetConfirmation() {
    confirmed = false;
    result = null;
    error = '';
  }
  function selectionSummary(value: DiscoveryQueryCriteria): string[] {
    const selected: string[] = [];
    if (value.authors.names.length) selected.push(`Author name: ${value.authors.names.join(', ')}`);
    if (value.authors.relationship_to_user) selected.push(`Author relationship to you: ${value.authors.relationship_to_user}`);
    if (value.mentions.names.length) selected.push(`Mentioned Person: ${value.mentions.names.join(', ')}`);
    if (value.mentions.relationships_to_user.length) selected.push(`Mentioned Person relationship to you: ${value.mentions.relationships_to_user.join(', ')}`);
    if (value.mentions.relationship_to_author) selected.push(`Mentioned Person relationship to author: ${value.mentions.relationship_to_author}`);
    if (value.date.min || value.date.max) selected.push(`Inclusive date range: ${value.date.min || 'any'} through ${value.date.max || 'any'}`);
    if (value.feelings.exact) selected.push(`Exact feeling: ${value.feelings.exact}`);
    if (value.feelings.adjacent.length) selected.push(`Adjacent feeling: ${value.feelings.adjacent.join(', ')}`);
    if (value.themes.exact) selected.push(`Exact theme: ${value.themes.exact}`);
    if (value.themes.adjacent.length) selected.push(`Adjacent theme: ${value.themes.adjacent.join(', ')}`);
    if (value.document_type) selected.push(`Document type: ${value.document_type}`);
    if (value.context) selected.push(`Semantic context: ${value.context}`);
    return selected;
  }
  $: draftCriteria = {
    authors: { names: authorName.trim() ? [authorName.trim()] : [], relationship_to_user: authorRelationship },
    mentions: { names: mentionName.trim() ? [mentionName.trim()] : [], relationship_to_author: mentionToAuthor, relationships_to_user: mentionToUser ? [mentionToUser] : [] },
    date: { min: minDate.trim(), max: maxDate.trim() },
    feelings: { exact: feelingExact, adjacent: feelingAdjacent ? [feelingAdjacent] : [] },
    themes: { exact: themeExact, adjacent: themeAdjacent ? [themeAdjacent] : [] },
    medium: '', document_type: documentType, context: contextText.trim()
  } satisfies DiscoveryQueryCriteria;
  $: draftSummary = selectionSummary(draftCriteria);
  $: taxonomyConflict = (draftCriteria.feelings.exact !== '' && draftCriteria.feelings.exact === draftCriteria.feelings.adjacent[0]) ||
    (draftCriteria.themes.exact !== '' && draftCriteria.themes.exact === draftCriteria.themes.adjacent[0]);
  $: canSubmit = available && !busy && confirmed && draftSummary.length > 0 && !taxonomyConflict;

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    if (!canSubmit) return;
    busy = true; error = ''; result = null;
    try { result = await searchDiscoveryQuery(draftCriteria); }
    catch (cause) { error = formatApiError(cause, 'The query could not be checked. No results were displayed.'); }
    finally { busy = false; }
  }

  function componentName(key: string): string {
    return ({ author: 'Authors', mention: 'Mentions', date: 'Date', feeling: 'Feeling', theme: 'Theme', document_type: 'Document type', medium: 'Medium', context: 'Context' } as Record<string, string>)[key] ?? key.replaceAll('_', ' ');
  }
  function citationHref(card: DiscoveryQueryCard, evidence: DiscoveryQueryCard['classification_evidence'][number]): string | null {
    const expected = `/documents/${card.document_id}?search_span=${evidence.first_span_id}`;
    return evidence.source_url === expected ? evidence.source_url : null;
  }
  function sourceHref(card: DiscoveryQueryCard): string | null {
    const expected = `/documents/${card.document_id}`;
    return card.source_url === expected ? card.source_url : null;
  }
</script>

<svelte:head><title>Confirmed Discovery query · Archive Lens</title></svelte:head>
{#if user}
  <AppShell {user} active="discovery">
    <main class="query-page">
      <header>
        <p class="eyebrow">Confirmed query · context uses one authenticated embedding request</p>
        <h1>Confirmed Discovery query</h1>
        <p class="muted">Choose only criteria this query version checks. Review the exact selections and explicitly confirm before sending them. Names are search text, not confirmed identity; the server checks current permissions and evidence.</p>
      </header>
      {#if checking}<p role="status">Checking query availability…</p>
      {:else if !available}<section class="notice" role="status"><h2>Search unavailable</h2><p>The confirmed-query API is not enabled in this environment. This page will not submit a query while the API flag is off. Existing search and development pilots are separate.</p>{#if error}<p role="alert">{error}</p>{/if}</section>
      {:else}
        <form class="panel" onsubmit={submit}>
          <h2>Choose criteria</h2>
          <fieldset disabled={busy}>
            <legend>People (each selected option is checked independently)</legend>
            <label>Author name<input maxlength="160" bind:value={authorName} oninput={resetConfirmation} autocomplete="off" /></label>
            <label>Author’s relationship to you<select bind:value={authorRelationship} onchange={resetConfirmation}><option value="">Not selected</option>{#each options?.relationships ?? [] as relation}<option value={relation}>{relation.replaceAll('_', ' ')}</option>{/each}</select></label>
            <label>Mentioned Person name<input maxlength="160" bind:value={mentionName} oninput={resetConfirmation} autocomplete="off" /></label>
            <label>Mentioned Person’s relationship to you<select bind:value={mentionToUser} onchange={resetConfirmation}><option value="">Not selected</option>{#each options?.relationships ?? [] as relation}<option value={relation}>{relation.replaceAll('_', ' ')}</option>{/each}</select></label>
            <label>Mentioned Person’s relationship to an author<select bind:value={mentionToAuthor} onchange={resetConfirmation}><option value="">Not selected</option>{#each options?.relationships ?? [] as relation}<option value={relation}>{relation.replaceAll('_', ' ')}</option>{/each}</select></label>
            <p class="hint">Names and relationship selections are independent. Results show only currently permission-checked Person evidence.</p>
          </fieldset>
          <fieldset disabled={busy}>
            <legend>Document metadata</legend>
            <label>Document type<select bind:value={documentType} onchange={resetConfirmation}><option value="">Not selected</option>{#each options?.document_types ?? [] as kind}<option value={kind}>{kind}</option>{/each}</select></label>
            <div class="date-grid"><label>From (inclusive; YYYY or YYYY-MM-DD)<input bind:value={minDate} maxlength="10" placeholder="2020" oninput={resetConfirmation} /></label>
              <label>Through (inclusive; YYYY or YYYY-MM-DD)<input bind:value={maxDate} maxlength="10" placeholder="2024-12-31" oninput={resetConfirmation} /></label></div>
          </fieldset>
          <fieldset disabled={busy}>
            <legend>Semantic context</legend>
            <label>Describe the passage meaning to check<textarea bind:value={contextText} maxlength="512" rows="4" oninput={resetConfirmation} autocomplete="off"></textarea></label>
            <p class="hint">The exact text is sent to the authenticated embedding worker once per search. It is not interpreted as a query plan. Context matches require checked current evidence.</p>
          </fieldset>
          <fieldset disabled={busy}>
            <legend>Current classification labels</legend>
            <div class="label-grid">
              <label>Exact feeling<select bind:value={feelingExact} onchange={resetConfirmation}><option value="">Not selected</option>{#each options?.feelings ?? [] as label}<option value={label} disabled={label === feelingAdjacent}>{label.replaceAll('_', ' ')}</option>{/each}</select></label>
              <label>Adjacent feeling<select bind:value={feelingAdjacent} onchange={resetConfirmation}><option value="">Not selected</option>{#each options?.feelings ?? [] as label}<option value={label} disabled={label === feelingExact}>{label.replaceAll('_', ' ')}</option>{/each}</select></label>
              <label>Exact theme<select bind:value={themeExact} onchange={resetConfirmation}><option value="">Not selected</option>{#each options?.themes ?? [] as label}<option value={label} disabled={label === themeAdjacent}>{label.replaceAll('_', ' ')}</option>{/each}</select></label>
              <label>Adjacent theme<select bind:value={themeAdjacent} onchange={resetConfirmation}><option value="">Not selected</option>{#each options?.themes ?? [] as label}<option value={label} disabled={label === themeExact}>{label.replaceAll('_', ' ')}</option>{/each}</select></label>
            </div>
            <p class="hint">Adjacent selections are checked directly, not expanded to other labels. Exact support scores above adjacent support.</p>
          </fieldset>
          <section aria-labelledby="confirmation-heading" class="confirmation">
            <h2 id="confirmation-heading">Confirm before searching</h2>
            {#if draftSummary.length}<ul>{#each draftSummary as item}<li>{item}</li>{/each}</ul>{:else}<p>Select at least one criterion.</p>{/if}
            {#if taxonomyConflict}<p role="alert">Choose different labels for exact and adjacent selections.</p>{/if}
            <label class="confirm-row"><input type="checkbox" bind:checked={confirmed} disabled={busy || draftSummary.length === 0 || taxonomyConflict} /> I confirm these are the criteria I want to search.</label>
            <button class="button primary" type="submit" disabled={!canSubmit}>{busy ? 'Checking current evidence…' : 'Run confirmed query'}</button>
          </section>
          <details class="notice"><summary>Not served by this query</summary><p>Medium (including audio) and audio document type are not searched. Context search uses one query-embedding worker call; it does not use Discovery interpretation.</p></details>
        </form>
        {#if error}<p role="alert" class="error">{error}</p>{/if}
        {#if result}
          <section class="panel results" aria-label="Confirmed query results">
            <h2>Checked results</h2>
            <p>Effective criteria ({result.score_version}):</p>
            {#if selectionSummary(result.effective_criteria).length}<ul>{#each selectionSummary(result.effective_criteria) as item}<li>{item}</li>{/each}</ul>{:else}<p>No serviceable effective criteria were returned.</p>{/if}
            {#if result.unserved_criteria.length}<div class="notice"><h3>Not searched</h3><ul>{#each result.unserved_criteria as item}<li>{componentName(item.criterion)} is not served by this version.</li>{/each}</ul></div>{/if}
            {#if result.context_coverage}
              <div class="notice" role="status"><p>Context scope: <strong>{result.context_coverage.result_scope}</strong>.</p>
                {#if result.context_coverage.missing_embedding_count_available && result.context_coverage.missing_embedding_documents !== null}
                  <p>{result.context_coverage.missing_embedding_documents} permitted uploaded visual documents in this context scope have no usable current embedding{#if result.taxonomy_cohort} within the currently classified cohort{/if}.</p>
                  {#if result.context_coverage.missing_embedding_documents > 0}<p>Embedding coverage is incomplete; an empty result is not an archive-wide no-match.</p>{/if}
                {:else}<p>Missing-embedding count unavailable because the complete context census or evidence set exceeded its work bound.</p>{/if}
              </div>
            {/if}
            {#if result.taxonomy_cohort}
              <div class="notice" role="status"><p>Scope: <strong>{result.taxonomy_cohort.result_scope}</strong>.</p>
                {#if result.taxonomy_cohort.excluded_document_count_available && result.taxonomy_cohort.excluded_unclassified_documents !== null}
                  <p>{result.taxonomy_cohort.excluded_unclassified_documents} permitted uploaded documents are outside this classified cohort.</p>
                {:else}<p>Excluded-document count unavailable; the complete cohort census exceeded its work bound.</p>{/if}
                <p>An empty result applies only to this classified cohort; it does not establish that no match exists elsewhere in the archive.</p>
              </div>
            {/if}
            {#if result.candidate_limited}<p role="status" class="notice">The eligible set exceeded its configured work bound; no partial top 20 is presented.</p>{/if}
            {#if result.cards.length === 0}<p role="status">No checked cards were returned for these criteria.</p>{/if}
            <ol class="cards">
              {#each result.cards as card (card.document_id)}
                <li><article class="card">
                  <h3>{card.title}</h3><p><strong>{card.score} / {result.possible_points} points</strong></p>
                  <h4>Score reasons</h4><ul class="reasons">{#each Object.entries(card.components) as [key, component]}<li><strong>{componentName(key)}:</strong> {component.points} / {component.possible} · {component.status.replaceAll('_', ' ')}</li>{/each}</ul>
                  {#if card.people_evidence.length}<h4>Checked Person evidence</h4><ul>{#each card.people_evidence as evidence}<li>{componentName(evidence.option)}: {evidence.people.map((person) => person.person_name).join(', ')}{#if evidence.people.some((person) => person.relationship)} ({evidence.people.filter((person) => person.relationship).map((person) => person.relationship).join(', ')}){/if}</li>{/each}</ul>{/if}
                  {#if card.context_evidence}
                    <h4>Checked context evidence</h4>
                    <div class="citation"><p><strong>Context: {card.components.context?.points ?? card.context_evidence.points} / {card.components.context?.possible ?? 20} points</strong></p>
                      <p>Raw cosine similarity: {card.context_evidence.similarity.toFixed(3)} (uncalibrated; not a relevance percentage).</p>
                      <blockquote>{card.context_evidence.snippet}{#if card.context_evidence.truncated}…{/if}</blockquote>
                      {#if card.context_evidence.pages.length}<p>Cited pages: {card.context_evidence.pages.join(', ')}{#if card.context_evidence.pages_truncated} (list truncated){/if}</p>{/if}
                      <a href={card.context_evidence.source_url}>Open checked context passage</a>
                    </div>
                  {/if}
                  {#if card.classification_evidence.length}<h4>Checked classification citations</h4>
                    {#each card.classification_evidence as evidence}
                      <div class="citation"><p><strong>{componentName(evidence.criterion)} · {evidence.tier} · {evidence.label.replaceAll('_', ' ')}</strong></p>
                        <blockquote>{evidence.snippet}{#if evidence.truncated}…{/if}</blockquote>
                        {#if evidence.pages.length}<p>Cited pages: {evidence.pages.join(', ')}{#if evidence.pages_truncated} (list truncated){/if}</p>{/if}
                        {#if citationHref(card, evidence)}<a href={citationHref(card, evidence)!}>Open checked cited passage</a>{/if}
                      </div>
                    {/each}
                  {/if}
                  {#if sourceHref(card)}<a href={sourceHref(card)!}>Open source document</a>{/if}
                </article></li>
              {/each}
            </ol>
          </section>
        {/if}
      {/if}
    </main>
  </AppShell>
{:else if checking}<main class="center-screen"><p>Opening your archive…</p></main>{/if}

<style>
  .query-page { max-width: 900px; padding: 2rem clamp(1rem, 3vw, 3rem) 5rem; margin: auto; }
  header { margin-bottom: 1.5rem; }
  .muted, .hint { max-width: 70ch; color: var(--muted, #515d68); }
  .panel, .notice { border: 1px solid var(--border, #ccd2d9); border-radius: .8rem; padding: 1.1rem; margin: 1rem 0; background: var(--surface, #fff); }
  fieldset { border: 1px solid var(--border, #ccd2d9); border-radius: .6rem; margin: .8rem 0; padding: .8rem 1rem; display: grid; gap: .65rem; }
  legend { font-weight: 650; padding: 0 .3rem; }
  label { display: grid; gap: .3rem; }
  input:not([type="checkbox"]), select, textarea { width: 100%; max-width: 38rem; min-height: 2.5rem; padding: .45rem .55rem; border: 1px solid #83909a; border-radius: .35rem; color: inherit; background: var(--surface, #fff); font: inherit; }
  textarea { resize: vertical; }
  .date-grid, .label-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: .75rem; }
  .confirmation { border-top: 1px solid var(--border, #ccd2d9); margin-top: 1rem; padding-top: .7rem; }
  .confirm-row { display: flex; align-items: flex-start; gap: .5rem; margin: 1rem 0; }
  .confirm-row input { margin-top: .25rem; }
  .error { color: #8b1b1b; }
  .cards { padding-left: 1.4rem; display: grid; gap: 1rem; }
  .card { border: 1px solid var(--border, #ccd2d9); border-radius: .65rem; padding: 1rem; }
  .card h3 { margin-top: 0; }
  .reasons { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: .3rem 1rem; }
  .citation { border-left: 3px solid #8294a2; padding: .2rem 1rem; margin: .8rem 0; }
  blockquote { margin: .4rem 0; white-space: pre-wrap; overflow-wrap: anywhere; }
  @media (max-width: 520px) { .panel { padding: .8rem; } .cards { padding-left: 1.1rem; } }
</style>
