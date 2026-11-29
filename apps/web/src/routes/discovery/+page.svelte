<script lang="ts">
  import { onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import AppShell from '#lib/AppShell.svelte';
  import { discoveryFacetState } from '#lib/discovery-search-view.ts';
  import { currentUser, getDiscoveryQueryOptions, suggestDiscoveryCriteria, searchDiscoveryQuery, formatApiError,
    discoverySpanSourceHref, type User, type DiscoveryQueryCriteria, type DiscoveryQueryOptions,
    type AssistedCriteriaProposal, type DiscoveryQueryResult, type DiscoveryQueryCard } from '#lib/api.ts';

  function emptyCriteria(): DiscoveryQueryCriteria {
    return { authors: { names: [], relationship_to_user: '' }, mentions: { names: [], relationship_to_author: '', relationships_to_user: [] },
      date: { min: '', max: '' }, feelings: { exact: '', exact_labels: [], adjacent: [] }, themes: { exact: '', exact_labels: [], adjacent: [] },
      medium: '', document_type: '', context: '' };
  }
  let user: User | null = null;
  let options: DiscoveryQueryOptions | null = null;
  let loading = true;
  let query = '';
  let criteria = emptyCriteria();
  let proposal: AssistedCriteriaProposal | null = null;
  let results: DiscoveryQueryResult | null = null;
  let stage: 'idle' | 'suggesting' | 'review' | 'searching' | 'done' = 'idle';
  let manual = false;
  let confirmed = false;
  let error = '';
  let requestSerial = 0;

  onMount(() => { void initialize(); });
  async function initialize() {
    try {
      user = await currentUser();
      if (!user) { await goto('/'); return; }
      if (user.password_reset_required) { await goto('/account'); return; }
      options = await getDiscoveryQueryOptions();
      manual = !options.assisted_entry_enabled;
    } catch (cause) { error = formatApiError(cause, 'Search is unavailable.'); }
    finally { loading = false; }
  }
  function invalidate() {
    requestSerial++;
    results = null;
    confirmed = false;
    error = '';
    if (stage === 'done' || stage === 'searching') stage = 'review';
  }
  function queryChanged() {
    invalidate();
    proposal = null;
    if (!manual) { criteria = emptyCriteria(); stage = 'idle'; }
  }
  function setMode(value: boolean) {
    invalidate();
    manual = value;
    proposal = null;
    criteria = emptyCriteria();
    stage = value ? 'review' : 'idle';
  }
  async function suggest(event: SubmitEvent) {
    event.preventDefault();
    if (!options?.assisted_entry_enabled || !query.trim() || Array.from(query).length > 200 || stage === 'suggesting') return;
    const ticket = ++requestSerial;
    error = ''; results = null; proposal = null; confirmed = false; criteria = emptyCriteria(); stage = 'suggesting';
    try {
      const next = await suggestDiscoveryCriteria(query);
      if (ticket !== requestSerial) return;
      proposal = next;
      criteria = structuredClone(next.proposed_criteria);
      stage = 'review';
    } catch (cause) {
      if (ticket !== requestSerial) return;
      error = formatApiError(cause, 'Could not prepare your search. Try again or use manual search.'); stage = 'idle';
    }
  }
  function selectedLabels(kind: 'feelings' | 'themes', tier: 'exact' | 'adjacent') {
    return tier === 'exact' ? (criteria[kind].exact_labels ?? []) : criteria[kind].adjacent;
  }
  function toggleLabel(kind: 'feelings' | 'themes', tier: 'exact' | 'adjacent', label: string) {
    const selected = selectedLabels(kind, tier);
    const other = selectedLabels(kind, tier === 'exact' ? 'adjacent' : 'exact');
    const limit = options?.limits?.max_taxonomy_labels_per_kind ?? 13;
    if (!selected.includes(label) && (other.includes(label) || selected.length + other.length >= limit)) return;
    const next = selected.includes(label) ? selected.filter((item) => item !== label) : [...selected, label];
    if (tier === 'exact') criteria[kind].exact_labels = next;
    else criteria[kind].adjacent = next;
    criteria = criteria;
    invalidate();
  }
  function addName(role: 'authors' | 'mentions') {
    if (criteria[role].names.length >= (options?.limits?.max_names_per_role ?? 12)) return;
    criteria[role].names = [...criteria[role].names, '']; criteria = criteria; invalidate();
  }
  function updateName(role: 'authors' | 'mentions', index: number, value: string) {
    criteria[role].names = criteria[role].names.map((item, position) => position === index ? value : item);
    criteria = criteria; invalidate();
  }
  function removeName(role: 'authors' | 'mentions', index: number) {
    criteria[role].names = criteria[role].names.filter((_, position) => position !== index);
    criteria = criteria; invalidate();
  }
  $: summary = [
    criteria.authors.names.filter(Boolean).length && `Authors: ${criteria.authors.names.filter(Boolean).join(' or ')}`,
    criteria.authors.relationship_to_user && `Author relationship: ${criteria.authors.relationship_to_user.replaceAll('_', ' ')}`,
    criteria.mentions.names.filter(Boolean).length && `Mentions: ${criteria.mentions.names.filter(Boolean).join(' or ')}`,
    criteria.mentions.relationships_to_user.length && `Mention relationship to you: ${criteria.mentions.relationships_to_user.join(', ')}`,
    criteria.mentions.relationship_to_author && `Mention relationship to author: ${criteria.mentions.relationship_to_author}`,
    criteria.document_type && `Type: ${criteria.document_type}`,
    (criteria.date.min || criteria.date.max) && `Date: ${criteria.date.min || 'any'} – ${criteria.date.max || 'any'}`,
    selectedLabels('feelings', 'exact').length && `Feelings: ${selectedLabels('feelings', 'exact').join(', ')}`,
    criteria.feelings.adjacent.length && `Adjacent feelings: ${criteria.feelings.adjacent.join(', ')}`,
    selectedLabels('themes', 'exact').length && `Themes: ${selectedLabels('themes', 'exact').join(', ')}`,
    criteria.themes.adjacent.length && `Adjacent themes: ${criteria.themes.adjacent.join(', ')}`,
    criteria.context && `Context: ${criteria.context}`
  ].filter((item): item is string => typeof item === 'string' && !!item);
  $: duplicateNames = (['authors', 'mentions'] as const).some((role) => {
    const names = criteria[role].names.map((name) => name.trim().toLowerCase()).filter(Boolean);
    return new Set(names).size !== names.length;
  });
  async function search(event: SubmitEvent) {
    event.preventDefault();
    if (!confirmed || !summary.length || duplicateNames || stage === 'searching' || stage === 'suggesting') return;
    const ticket = ++requestSerial;
    const input = structuredClone(criteria);
    input.authors.names = input.authors.names.map((name) => name.trim()).filter(Boolean);
    input.mentions.names = input.mentions.names.map((name) => name.trim()).filter(Boolean);
    input.context = input.context.trim();
    input.date.min = input.date.min.trim(); input.date.max = input.date.max.trim();
    stage = 'searching'; results = null; error = '';
    try {
      const next = await searchDiscoveryQuery(input);
      if (ticket !== requestSerial) return;
      results = next; stage = 'done';
    } catch (cause) {
      if (ticket !== requestSerial) return;
      error = formatApiError(cause, 'Search could not be completed. No partial results were shown.'); stage = 'review';
    }
  }
  const facets = ['author', 'mention', 'feeling', 'theme', 'context'] as const;
  const facetNames: Record<(typeof facets)[number], string> = { author: 'Author', mention: 'Mention', feeling: 'Feeling', theme: 'Theme', context: 'Context' };
  function facetState(card: DiscoveryQueryCard, facet: (typeof facets)[number]) {
    return discoveryFacetState(card.components[facet]);
  }
  function hasFacet(facet: (typeof facets)[number]) {
    if (facet === 'author') return !!(criteria.authors.names.some(Boolean) || criteria.authors.relationship_to_user);
    if (facet === 'mention') return !!(criteria.mentions.names.some(Boolean) || criteria.mentions.relationship_to_author || criteria.mentions.relationships_to_user.length);
    if (facet === 'feeling') return !!(selectedLabels('feelings', 'exact').length || criteria.feelings.adjacent.length);
    if (facet === 'theme') return !!(selectedLabels('themes', 'exact').length || criteria.themes.adjacent.length);
    return !!criteria.context;
  }
  function documentHref(card: DiscoveryQueryCard) {
    return /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(card.document_id) &&
      card.source_url === `/documents/${card.document_id}` ? card.source_url : null;
  }
  function passageHref(card: DiscoveryQueryCard, firstSpan: string, source: string) {
    return discoverySpanSourceHref(card.document_id, firstSpan, source);
  }
</script>

<svelte:head><title>Search your archive · Archive Lens</title></svelte:head>
{#if user}
  <AppShell {user} active="discovery">
    <main class="discovery">
      <header class="hero">
        <p class="eyebrow">DISCOVERY</p>
        <h1>Find the story in your archive.</h1>
        <p>Describe what you’re looking for. Review the suggested search before exploring your documents.</p>
      </header>
      {#if error}<p class="error" role="alert">{error}</p>{/if}
      {#if options}
        <div class="layout">
          <div class="workspace">
            {#if options.assisted_entry_enabled}
              <nav class="modes" aria-label="Search mode">
                <button type="button" aria-pressed={!manual} onclick={() => setMode(false)}>Describe a search</button>
                <button type="button" aria-pressed={manual} onclick={() => setMode(true)}>Manual search</button>
              </nav>
            {/if}
            {#if !manual}
              <form class="searchbox" onsubmit={suggest}>
                <label for="search-query">What would you like to find?</label>
                <textarea id="search-query" bind:value={query} oninput={queryChanged} maxlength="200" rows="3" placeholder="Letters by Ada about moving west, with a hopeful feeling…"></textarea>
                <div class="search-actions"><span>{Array.from(query).length}/200</span><button class="primary" disabled={!query.trim() || stage === 'suggesting'}>{stage === 'suggesting' ? 'Preparing…' : 'Explore this search →'}</button></div>
                <p class="privacy">Your description is sent to the configured interpretation providers, which may be hosted. No archive documents are sent for suggestions.</p>
              </form>
            {/if}
            {#if stage === 'suggesting' || stage === 'searching'}
              <section class="loading" aria-live="polite" aria-busy="true">
                <h2>{stage === 'suggesting' ? 'Finding the shape of your search…' : 'Checking your archive…'}</h2>
                <p>{stage === 'suggesting' ? 'You’ll review the suggested criteria before any document search.' : 'Checking current evidence and permissions.'}</p>
                {#each [1, 2, 3] as item}<div class="skeleton" aria-hidden="true"><div class="shimmer title-line"></div><div class="shimmer text-line"></div><div class="shimmer short-line"></div></div>{/each}
              </section>
            {/if}
            {#if (manual || proposal) && stage !== 'suggesting'}
              <form class="editor" onsubmit={search}>
                <div class="editor-heading"><h2>Refine your search</h2><p>{proposal ? 'Suggestions are a starting point, not evidence. Edit anything before confirming.' : 'Choose what to search. Manual search makes no interpretation-model calls.'}</p></div>
                {#if proposal}<p class="proposal-status" role="status">Proposal only · coverage unverified. No documents have been searched.</p>{/if}
                {#if proposal}
                  <details class="proposal-details" open><summary>Review suggestions and anything not covered</summary>
                    <p>Original request: “{proposal.query}”</p><p>{proposal.coverage_notice}</p>
                    {#each proposal.fields as field}<div class="proposal-field"><strong>{field.field.replaceAll('_', ' ')} · {field.status}</strong> {field.value || ''}{#if field.source_phrase}<small>Model-attributed phrase (unverified): “{field.source_phrase}”</small>{/if}{#if field.note}<small>{field.note}</small>{/if}</div>{/each}
                  </details>
                  {#if proposal.fields.some((field) => field.status !== 'proposed')}<p class="caution">Some parts of your request were not applied. Open “Review suggestions” and edit the search below.</p>{/if}
                {/if}
                <details open><summary>People</summary>
                  {#each ['authors', 'mentions'] as role}
                    <div class="name-group"><h3>{role === 'authors' ? 'Written by' : 'Mentions'}</h3>
                      {#each criteria[role as 'authors' | 'mentions'].names as name, index (index)}<div class="name-row"><input aria-label="{role === 'authors' ? 'Author' : 'Mentioned person'} name {index + 1}" maxlength="160" value={name} oninput={(event) => updateName(role as 'authors' | 'mentions', index, event.currentTarget.value)} /><button type="button" aria-label="Remove {role} name {index + 1}" onclick={() => removeName(role as 'authors' | 'mentions', index)}>Remove</button></div>{/each}
                      <button type="button" onclick={() => addName(role as 'authors' | 'mentions')} disabled={criteria[role as 'authors' | 'mentions'].names.length >= (options?.limits?.max_names_per_role ?? 12)}>+ Add name</button>
                    </div>
                  {/each}
                  <div class="fields"><label>Author’s relationship to you<select bind:value={criteria.authors.relationship_to_user} onchange={invalidate}><option value="">Any</option>{#each options.relationships as relation}<option value={relation}>{relation.replaceAll('_', ' ')}</option>{/each}</select></label>
                    <label>Mentioned person’s relationship to you<select value={criteria.mentions.relationships_to_user[0] ?? ''} onchange={(event) => { criteria.mentions.relationships_to_user = event.currentTarget.value ? [event.currentTarget.value] : []; criteria = criteria; invalidate(); }}><option value="">Any</option>{#each options.relationships as relation}<option value={relation}>{relation.replaceAll('_', ' ')}</option>{/each}</select></label>
                    <label>Mentioned person’s relationship to author<select bind:value={criteria.mentions.relationship_to_author} onchange={invalidate}><option value="">Any</option>{#each options.relationships as relation}<option value={relation}>{relation.replaceAll('_', ' ')}</option>{/each}</select></label></div>
                </details>
                <details open><summary>Feelings &amp; themes</summary><div class="fields">
                  {#each ['feelings', 'themes'] as kind}{#each ['exact', 'adjacent'] as tier}
                    <fieldset><legend>{tier === 'adjacent' ? 'Adjacent ' : ''}{kind}</legend><div class="choices">
                      {#each (kind === 'feelings' ? options.feelings : options.themes) as label}<label class="choice"><input type="checkbox" checked={selectedLabels(kind as 'feelings' | 'themes', tier as 'exact' | 'adjacent').includes(label)} disabled={!selectedLabels(kind as 'feelings' | 'themes', tier as 'exact' | 'adjacent').includes(label) && (selectedLabels(kind as 'feelings' | 'themes', tier === 'exact' ? 'adjacent' : 'exact').includes(label) || selectedLabels(kind as 'feelings' | 'themes', 'exact').length + selectedLabels(kind as 'feelings' | 'themes', 'adjacent').length >= (options?.limits?.max_taxonomy_labels_per_kind ?? 13))} onchange={() => toggleLabel(kind as 'feelings' | 'themes', tier as 'exact' | 'adjacent', label)} />{label.replaceAll('_', ' ')}</label>{/each}
                    </div></fieldset>
                  {/each}{/each}
                </div></details>
                <details open><summary>Context &amp; date</summary><div class="fields">
                  <label>What is it about?<textarea bind:value={criteria.context} oninput={invalidate} maxlength="512" rows="2"></textarea></label>
                  <label>Document type<select bind:value={criteria.document_type} onchange={invalidate}><option value="">Any</option>{#each options.document_types as type}<option value={type}>{type}</option>{/each}</select></label>
                  <label>From (inclusive)<input bind:value={criteria.date.min} oninput={invalidate} maxlength="10" placeholder="YYYY or YYYY-MM-DD" /></label>
                  <label>Through (inclusive)<input bind:value={criteria.date.max} oninput={invalidate} maxlength="10" placeholder="YYYY or YYYY-MM-DD" /></label>
                </div></details>
                {#if duplicateNames}<p class="error" role="alert">Each name must be unique within its role.</p>{/if}
                <label class="confirm"><input type="checkbox" bind:checked={confirmed} disabled={!summary.length || duplicateNames || stage === 'searching'} /> I’ve reviewed these criteria and want to search my archive.</label>
                <button class="primary" disabled={!confirmed || !summary.length || duplicateNames || stage === 'searching'}>{stage === 'searching' ? 'Searching…' : 'Search documents →'}</button>
              </form>
            {/if}
            {#if results && stage === 'done'}
              <section class="results" aria-label="Search results"><div class="result-heading"><h2>Documents</h2><span>{results.cards.length} shown</span></div>
                {#if results.context_coverage?.missing_embedding_count_available && results.context_coverage.missing_embedding_documents}<p class="caution">{results.context_coverage.missing_embedding_documents} documents in the checked scope have no usable current embedding; context matches may be missing.</p>{/if}
                {#if results.taxonomy_cohort}<p class="caution">Feeling and theme results cover currently classified documents only. Unassessed labels are not verified nonmatches.</p>{/if}
                {#if results.unserved_criteria.length}<p class="caution">Some selected criteria were not searched. Review your search before drawing conclusions.</p>{/if}
                {#if !results.cards.length}<p>No checked matches for these criteria in the available scope. Try broadening your search.</p>{/if}
                <ol class="cards">{#each results.cards as card (card.document_id)}<li><article class="card">
                  <div class="card-top"><h3>{card.title}</h3><span class="score">{card.score} <small>/ {results.possible_points} points</small></span></div>
                  <ul class="facets">{#each facets as facet}{#if hasFacet(facet)}{@const state = facetState(card, facet)}<li class:positive={state === 'matched'} class:negative={state === 'not_matched'} class:uncertain={state === 'unknown'}><span aria-hidden="true">{state === 'matched' ? '✓' : state === 'unknown' ? '?' : '✕'}</span> {facetNames[facet]}<span class="sr-only">: {state === 'matched' ? 'matched' : state === 'unknown' ? 'unknown' : 'verified nonmatch'}</span></li>{/if}{/each}</ul>
                  {#if card.matching_sections.length}<div class="passages"><h4>Matching passages</h4>{#each card.matching_sections as section}<div class="passage">
                    {#if section.classification_support.length}<p><strong>Checked labels:</strong> {section.classification_support.map((item) => `${facetNames[item.criterion === 'feeling' ? 'feeling' : 'theme']} “${item.label.replaceAll('_', ' ')}” (${item.tier})`).join('; ')}</p>{/if}
                    {#if passageHref(card, section.first_span_id, section.source_url)}<p>{section.snippet}{section.truncated ? '…' : ''}</p>{#if section.pages.length}<p class="hint">Linked pages: {section.pages.join(', ')}{#if section.pages_truncated} (list truncated){/if}</p>{/if}<a href={passageHref(card, section.first_span_id, section.source_url)!}>Read this passage →</a>{/if}
                  </div>{/each}</div>
                    {#if card.matching_sections_truncated}<p class="hint">More checked matching passages were omitted by the display limit.</p>{/if}
                    {#if card.classification_evidence.length || card.context_evidence}<details class="additional-citations"><summary>Other checked citations</summary>
                      {#each card.classification_evidence as evidence}{#if passageHref(card, evidence.first_span_id, evidence.source_url)}<div class="passage"><p><strong>{evidence.criterion === 'feeling' ? 'Feeling' : 'Theme'}: {evidence.label.replaceAll('_', ' ')} ({evidence.tier})</strong></p><p>{evidence.snippet}{evidence.truncated ? '…' : ''}</p>{#if evidence.pages.length}<p class="hint">Cited pages: {evidence.pages.join(', ')}{#if evidence.pages_truncated} (list truncated){/if}</p>{/if}<a href={passageHref(card, evidence.first_span_id, evidence.source_url)!}>Read checked citation →</a></div>{/if}{/each}
                      {#if card.context_evidence && passageHref(card, card.context_evidence.first_span_id, card.context_evidence.source_url)}<div class="passage"><p>{card.context_evidence.snippet}{card.context_evidence.truncated ? '…' : ''}</p>{#if card.context_evidence.pages.length}<p class="hint">Cited pages: {card.context_evidence.pages.join(', ')}{#if card.context_evidence.pages_truncated} (list truncated){/if}</p>{/if}<a href={passageHref(card, card.context_evidence.first_span_id, card.context_evidence.source_url)!}>Read checked context citation →</a></div>{/if}
                    </details>{/if}
                  {:else if card.context_evidence}{#if passageHref(card, card.context_evidence.first_span_id, card.context_evidence.source_url)}<div class="passage"><p>{card.context_evidence.snippet}{card.context_evidence.truncated ? '…' : ''}</p>{#if card.context_evidence.pages.length}<p class="hint">Cited pages: {card.context_evidence.pages.join(', ')}{#if card.context_evidence.pages_truncated} (list truncated){/if}</p>{/if}<a href={passageHref(card, card.context_evidence.first_span_id, card.context_evidence.source_url)!}>Read checked context passage →</a></div>{/if}
                  {:else if card.classification_evidence.length}{#each card.classification_evidence as evidence}{#if passageHref(card, evidence.first_span_id, evidence.source_url)}<div class="passage"><p><strong>{evidence.criterion === 'feeling' ? 'Feeling' : 'Theme'}: {evidence.label.replaceAll('_', ' ')} ({evidence.tier})</strong></p><p>{evidence.snippet}{evidence.truncated ? '…' : ''}</p>{#if evidence.pages.length}<p class="hint">Cited pages: {evidence.pages.join(', ')}{#if evidence.pages_truncated} (list truncated){/if}</p>{/if}<a href={passageHref(card, evidence.first_span_id, evidence.source_url)!}>Read checked citation →</a></div>{/if}{/each}{/if}
                  {#if documentHref(card)}<a class="open-document" href={documentHref(card)!}>Open document →</a>{/if}
                </article></li>{/each}</ol>
                <p class="footnote">Scores are points, not percentages or probabilities. A red X appears only when the API reports a complete verified nonmatch; ? means evidence is missing, unknown, unavailable, or unrecognized—not a nonmatch.</p>
              </section>
            {/if}
          </div>
          <aside class="sidebar" aria-label="Search criteria"><div class="sticky"><p class="eyebrow">YOUR SEARCH</p><h2>What we’re looking for</h2>
            {#if !summary.length}<p class="muted">Your selected authors, mentions, feelings, themes, dates and context will appear here.</p>
            {:else}<ul>{#each summary as item}<li>{item}</li>{/each}</ul>{/if}
            {#if proposal}<p class="caution">Suggested by a model. Check the original request and any unresolved suggestions before confirming.</p>{/if}
          </div></aside>
        </div>
      {:else if !loading && !error}<p role="status">Search isn’t available here yet.</p>{/if}
    </main>
  </AppShell>
{:else if loading}<main class="center-screen"><p role="status">Opening your archive…</p></main>{/if}

<style>
  .discovery { max-width: 1440px; margin: 0 auto; padding: clamp(1.25rem, 4vw, 4rem); color: #233332; }
  .hero { padding: 1rem 0 2rem; } .eyebrow { color: #496d5a; font-size: .75rem; font-weight: 800; letter-spacing: .18em; } h1 { font-size: clamp(2.2rem, 4vw, 3.8rem); letter-spacing: -.04em; margin: .3rem 0; } .hero p:last-child { color: #52645e; max-width: 58ch; }
  .layout { display: grid; grid-template-columns: minmax(0, 1fr) minmax(240px, 310px); gap: clamp(1.5rem, 4vw, 4rem); align-items: start; }
  .workspace { min-width: 0; } .sidebar { border-left: 1px solid #d8e2dc; padding-left: 1.5rem; } .sticky { position: sticky; top: 2rem; } .sidebar h2 { font-size: 1.15rem; margin: .5rem 0 1.25rem; } .sidebar ul { padding: 0; list-style: none; display: grid; gap: .65rem; } .sidebar li { padding: .75rem; background: #f1f6f2; border-radius: .5rem; overflow-wrap: anywhere; }
  .modes { display: flex; gap: .5rem; margin-bottom: 1rem; } button { cursor: pointer; font: inherit; border: 1px solid #a5b8ab; background: white; color: #234837; border-radius: .6rem; padding: .55rem .9rem; } button[aria-pressed="true"] { background: #e5efe8; border-color: #426b50; font-weight: 700; } button:disabled { opacity: .55; cursor: not-allowed; } .primary { color: white; background: #235b3c; border-color: #235b3c; padding: .8rem 1.25rem; font-weight: 700; } button:focus-visible, input:focus-visible, textarea:focus-visible, select:focus-visible, a:focus-visible { outline: 3px solid #d48832; outline-offset: 2px; }
  .searchbox, .editor, .card { background: white; border: 1px solid #d8e2dc; border-radius: 1rem; padding: clamp(1rem, 2.5vw, 2rem); box-shadow: 0 8px 30px #1c3b2910; } .searchbox label { font-size: 1.2rem; font-weight: 700; } textarea, input:not([type="checkbox"]), select { box-sizing: border-box; width: 100%; font: inherit; color: inherit; border: 1px solid #a4b8ac; border-radius: .5rem; padding: .65rem; background: white; } .searchbox textarea { display: block; margin: .8rem 0; font-size: 1.1rem; } .search-actions { display: flex; justify-content: space-between; align-items: center; gap: .75rem; } .search-actions span, .privacy, .muted, .footnote { color: #53675e; font-size: .9rem; } .privacy { margin-bottom: 0; }
  .editor { margin-top: 1.5rem; } .editor-heading h2 { margin: 0; } .editor-heading p { color: #53675e; } .editor details { border-top: 1px solid #d8e2dc; padding: 1rem 0; } summary { cursor: pointer; font-weight: 700; } .proposal-details { background: #f1f6f2; border-radius: .5rem; padding: 1rem !important; } .proposal-status { color: #234837; background: #e7f1ea; padding: .7rem; border-radius: .5rem; font-weight: 700; } .proposal-field { border-top: 1px solid #d8e2dc; padding: .45rem 0; overflow-wrap: anywhere; } .proposal-field small { display: block; color: #52645e; } .name-group { margin: 1rem 0; } .name-group h3 { font-size: 1rem; } .name-row { display: flex; gap: .5rem; margin: .5rem 0; } .name-row input { flex: 1; min-width: 0; } .fields { display: grid; grid-template-columns: repeat(auto-fit, minmax(210px, 1fr)); gap: 1rem; margin-top: 1rem; } .fields label { display: grid; gap: .35rem; } fieldset { border: 1px solid #d8e2dc; border-radius: .5rem; min-width: 0; } .choices { max-height: 11rem; overflow: auto; display: grid; gap: .35rem; } .choice { display: flex !important; gap: .5rem !important; align-items: center; } .confirm { display: flex; align-items: start; gap: .65rem; margin: 1.5rem 0; font-weight: 650; }
  .caution { color: #634a17; background: #fff6df; padding: .7rem; border-radius: .5rem; } .error { background: #fff0ec; color: #852b20; padding: .9rem; border-radius: .5rem; } .loading { margin: 2rem 0; } .skeleton { border: 1px solid #d8e2dc; border-radius: 1rem; padding: 1.5rem; margin: .85rem 0; } .shimmer { height: 1rem; background: linear-gradient(100deg, #e7eee9 20%, #f7faf7 45%, #e7eee9 70%); background-size: 220% 100%; border-radius: .4rem; animation: pulse 1.8s ease-in-out infinite; margin: .7rem 0; } .title-line { width: 45%; height: 1.4rem; } .text-line { width: 95%; } .short-line { width: 60%; } @keyframes pulse { to { background-position: -220% 0; } } @media (prefers-reduced-motion: reduce) { .shimmer { animation: none; } }
  .results { margin-top: 2rem; } .result-heading, .card-top { display: flex; align-items: baseline; justify-content: space-between; gap: 1rem; } .cards { padding: 0; list-style: none; display: grid; gap: 1rem; } .card h3 { margin-top: 0; } .score { white-space: nowrap; font-weight: 800; color: #285a3d; } .score small { font-weight: 400; color: #52645e; } .facets { padding: 0; list-style: none; display: flex; flex-wrap: wrap; gap: .5rem; } .facets li { border-radius: 2rem; padding: .3rem .7rem; font-size: .9rem; } .positive { color: #165c38; background: #e3f4e9; } .negative { color: #a53232; background: #fceae8; } .uncertain { color: #614c21; background: #fff4d8; } .passage { border-left: 3px solid #9bbca6; padding: .15rem 1rem; margin: 1rem 0; } .passage p { white-space: pre-wrap; overflow-wrap: anywhere; } .open-document { display: inline-block; margin-top: .6rem; font-weight: 700; } a { color: #205a3c; } .footnote { margin-top: 1.5rem; } .sr-only { position: absolute; width: 1px; height: 1px; padding: 0; margin: -1px; overflow: hidden; clip: rect(0,0,0,0); white-space: nowrap; border: 0; }
  @media (max-width: 800px) { .layout { display: flex; flex-direction: column-reverse; } .sidebar { border: 0; border-bottom: 1px solid #d8e2dc; padding: 0; width: 100%; } .sticky { position: static; } .workspace { width: 100%; } } @media (max-width: 480px) { .card-top { display: block; } }
</style>
