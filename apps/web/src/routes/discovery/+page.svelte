<script lang="ts">
  import { onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import AppShell from '#lib/AppShell.svelte';
  import DocumentListItem from '#lib/DocumentListItem.svelte';
  import { discoveryFacetState } from '#lib/discovery-search-view.ts';
  import { currentUser, getDiscoveryQueryOptions, suggestDiscoveryCriteria, searchDiscoveryQuery, formatApiError,
    discoverySpanSourceHref, type User, type Document, type DiscoveryQueryCriteria, type DiscoveryQueryOptions,
    type AssistedCriteriaProposal, type DiscoveryQueryResult, type DiscoveryQueryCard } from '#lib/api.ts';
  import { loadDocumentDetails } from '#lib/document-list-presenter.ts';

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
  let error = '';
  let metadataLoading = false;
  let missingDocumentCount = 0;
  let searchHasRun = false;
  let documents: Record<string, Document> = {};
  let thumbnailUrls: Record<string, string> = {};
  let authorPortraitUrls: Record<string, string> = {};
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
    documents = {};
    thumbnailUrls = {};
    authorPortraitUrls = {};
    metadataLoading = false;
    missingDocumentCount = 0;
    error = '';
    if (stage === 'done' || stage === 'searching') stage = 'review';
  }
  function queryChanged() {
    invalidate();
    proposal = null;
    searchHasRun = false;
    if (!manual) { criteria = emptyCriteria(); stage = 'idle'; }
  }
  function setMode(value: boolean) {
    invalidate();
    manual = value;
    proposal = null;
    criteria = emptyCriteria();
    searchHasRun = false;
    stage = value ? 'review' : 'idle';
  }
  async function suggest(event: SubmitEvent) {
    event.preventDefault();
    if (!options?.assisted_entry_enabled || !query.trim() || Array.from(query).length > 200 || stage === 'suggesting') return;
    const ticket = ++requestSerial;
    error = ''; results = null; proposal = null; searchHasRun = false; criteria = emptyCriteria(); stage = 'suggesting';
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
    criteria.medium && `Medium: ${criteria.medium}`,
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
  function hasCriteria() {
    return !!(criteria.authors.names.some((name) => name.trim()) || criteria.authors.relationship_to_user ||
      criteria.mentions.names.some((name) => name.trim()) || criteria.mentions.relationship_to_author || criteria.mentions.relationships_to_user.length ||
      criteria.date.min.trim() || criteria.date.max.trim() || criteria.feelings.exact || selectedLabels('feelings', 'exact').length || criteria.feelings.adjacent.length ||
      criteria.themes.exact || selectedLabels('themes', 'exact').length || criteria.themes.adjacent.length || criteria.medium || criteria.document_type || criteria.context.trim());
  }
  async function runSearch() {
    if (!hasCriteria() || duplicateNames) {
      stage = 'review';
      error = duplicateNames ? 'Each name must be unique within its role.' : 'Add at least one supported criterion to search.';
      return;
    }
    const ticket = ++requestSerial;
    searchHasRun = true;
    const input = structuredClone(criteria);
    input.authors.names = input.authors.names.map((name) => name.trim()).filter(Boolean);
    input.mentions.names = input.mentions.names.map((name) => name.trim()).filter(Boolean);
    input.context = input.context.trim();
    input.date.min = input.date.min.trim(); input.date.max = input.date.max.trim();
    stage = 'searching'; results = null; documents = {}; thumbnailUrls = {}; authorPortraitUrls = {}; error = ''; metadataLoading = false;
    try {
      const next = await searchDiscoveryQuery(input);
      if (ticket !== requestSerial) return;
      results = next;
      stage = 'done';
      if (next.cards.length) void hydrateDocuments(ticket, next.cards);
    } catch (cause) {
      if (ticket !== requestSerial) return;
      error = formatApiError(cause, 'Search could not be completed. No partial results were shown.'); stage = 'review';
    }
  }
  async function hydrateDocuments(ticket: number, cards: DiscoveryQueryCard[]) {
    metadataLoading = true;
    try {
      const details = await loadDocumentDetails(cards.map((card) => card.document_id));
      if (ticket !== requestSerial) return;
      documents = details.documents;
      thumbnailUrls = details.thumbnailUrls;
      authorPortraitUrls = details.authorPortraitUrls;
      missingDocumentCount = details.missingDocumentIDs.length;
    } catch {
      if (ticket !== requestSerial) return;
      missingDocumentCount = cards.length;
    } finally {
      if (ticket === requestSerial) metadataLoading = false;
    }
  }
  function search(event: SubmitEvent) { event.preventDefault(); void runSearch(); }

  const facets = ['author', 'mention', 'feeling', 'theme', 'context'] as const;
  const facetNames: Record<(typeof facets)[number], string> = { author: 'Author', mention: 'Mention', feeling: 'Feeling', theme: 'Theme', context: 'Context' };
  function facetState(card: DiscoveryQueryCard, facet: (typeof facets)[number]) { return discoveryFacetState(card.components[facet]); }
  function hasFacet(facet: (typeof facets)[number]) {
    if (facet === 'author') return !!(criteria.authors.names.some(Boolean) || criteria.authors.relationship_to_user);
    if (facet === 'mention') return !!(criteria.mentions.names.some(Boolean) || criteria.mentions.relationship_to_author || criteria.mentions.relationships_to_user.length);
    if (facet === 'feeling') return !!(selectedLabels('feelings', 'exact').length || criteria.feelings.adjacent.length);
    if (facet === 'theme') return !!(selectedLabels('themes', 'exact').length || criteria.themes.adjacent.length);
    return !!criteria.context;
  }
  function badgesFor(card: DiscoveryQueryCard) {
    return facets.filter(hasFacet).map((facet) => ({ label: facetNames[facet], state: facetState(card, facet) }));
  }
  function documentHref(card: DiscoveryQueryCard) {
    return /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(card.document_id) &&
      card.source_url === `/documents/${card.document_id}` ? card.source_url : null;
  }
  function passageHref(card: DiscoveryQueryCard, firstSpan: string, source: string) {
    return discoverySpanSourceHref(card.document_id, firstSpan, source);
  }
  function cardHref(card: DiscoveryQueryCard) {
    for (const section of card.matching_sections) {
      const href = passageHref(card, section.first_span_id, section.source_url);
      if (href) return href;
    }
    if (card.context_evidence) {
      const href = passageHref(card, card.context_evidence.first_span_id, card.context_evidence.source_url);
      if (href) return href;
    }
    for (const evidence of card.classification_evidence) {
      const href = passageHref(card, evidence.first_span_id, evidence.source_url);
      if (href) return href;
    }
    return documentHref(card) ?? '/documents';
  }
  function pagesFor(card: DiscoveryQueryCard) {
    const pages = [
      ...card.matching_sections.flatMap((section) => section.pages),
      ...(card.context_evidence?.pages ?? []),
      ...card.classification_evidence.flatMap((evidence) => evidence.pages)
    ];
    return [...new Set(pages)].sort((a, b) => a - b);
  }
  function scorePercent(card: DiscoveryQueryCard) {
    if (!results || results.possible_points <= 0) return undefined;
    return Math.max(0, Math.min(100, Math.round(card.score / results.possible_points * 100)));
  }
</script>

<svelte:head><title>Discovery · Archive Lens</title></svelte:head>
{#if user}
  <AppShell {user} active="discovery">
    <main class="discovery">
      {#if error}<p class="error" role="alert">{error}</p>{/if}
      {#if options}
        <div class="layout">
          <aside class="sidebar" aria-label="Search criteria">
            <div class="sidebar-panel">
              <header class="sidebar-heading"><p class="eyebrow">DISCOVERY</p><h1>Find documents</h1></header>
              {#if options.assisted_entry_enabled}<nav class="modes" aria-label="Search mode">
                <button type="button" aria-pressed={!manual} onclick={() => setMode(false)}>Describe</button>
                <button type="button" aria-pressed={manual} onclick={() => setMode(true)}>Manual</button>
              </nav>{/if}
              {#if !manual}<form class="searchbox" onsubmit={suggest}>
                <label for="search-query">Describe what you’re looking for</label>
                <textarea id="search-query" bind:value={query} oninput={queryChanged} maxlength="200" rows="3" placeholder="Letters by Ada about moving west…"></textarea>
                <button class="primary" disabled={!query.trim() || stage === 'suggesting'}>{stage === 'suggesting' ? 'Interpreting…' : proposal ? 'Update search' : 'Find documents'}</button>
                <small>Your description is sent to configured interpretation providers. Archive documents are not sent for suggestions.</small>
              </form>{/if}

              {#if proposal}<details class="proposal-review"><summary>Model notes · coverage unverified</summary>
                <p class="original-query">“{proposal.query}”</p><p>{proposal.coverage_notice}</p>
                {#each proposal.fields.filter((field) => field.status !== 'proposed') as field}
                  <div class="proposal-note"><strong>{field.field.replaceAll('_', ' ')} · {field.status}</strong>{#if field.source_phrase}<span>“{field.source_phrase}”</span>{/if}{#if field.note}<span>{field.note}</span>{/if}</div>
                {/each}
              </details>{/if}

              {#if manual || proposal}
                <section class="current-search" aria-label="Current search criteria">
                  <h2>Current criteria</h2>
                  {#if summary.length}<ul class="criteria-summary">{#each summary as item}<li>{item}</li>{/each}</ul>
                  {:else}<p class="muted">Choose at least one criterion below.</p>{/if}
                </section>
                <form class="criteria-editor" onsubmit={search}>
                  <details class="criteria-group"><summary>People</summary>
                    {#each ['authors', 'mentions'] as role}
                      <div class="name-group"><span class="group-label">{role === 'authors' ? 'Authors' : 'Mentioned people'}</span>
                        {#each criteria[role as 'authors' | 'mentions'].names as name, index (index)}<div class="name-row"><input aria-label="{role === 'authors' ? 'Author' : 'Mentioned person'} name {index + 1}" maxlength="160" value={name} oninput={(event) => updateName(role as 'authors' | 'mentions', index, event.currentTarget.value)} /><button type="button" aria-label="Remove {role} name {index + 1}" onclick={() => removeName(role as 'authors' | 'mentions', index)}>×</button></div>{/each}
                        <button class="subtle" type="button" onclick={() => addName(role as 'authors' | 'mentions')} disabled={criteria[role as 'authors' | 'mentions'].names.length >= (options?.limits?.max_names_per_role ?? 12)}>+ Add {role === 'authors' ? 'author' : 'person'}</button>
                      </div>
                    {/each}
                    <div class="fields">
                      <label>Author relationship<select bind:value={criteria.authors.relationship_to_user} onchange={invalidate}><option value="">Any</option>{#each options.relationships as relation}<option value={relation}>{relation.replaceAll('_', ' ')}</option>{/each}</select></label>
                      <label>Mention relationship<select value={criteria.mentions.relationships_to_user[0] ?? ''} onchange={(event) => { criteria.mentions.relationships_to_user = event.currentTarget.value ? [event.currentTarget.value] : []; criteria = criteria; invalidate(); }}><option value="">Any</option>{#each options.relationships as relation}<option value={relation}>{relation.replaceAll('_', ' ')}</option>{/each}</select></label>
                      <label>Relationship to author<select bind:value={criteria.mentions.relationship_to_author} onchange={invalidate}><option value="">Any</option>{#each options.relationships as relation}<option value={relation}>{relation.replaceAll('_', ' ')}</option>{/each}</select></label>
                    </div>
                  </details>
                  <details class="criteria-group"><summary>Feelings &amp; themes</summary>
                    {#each ['feelings', 'themes'] as kind}<div class="taxonomy-group"><strong>{kind === 'feelings' ? 'Feelings' : 'Themes'}</strong>
                      {#each ['exact', 'adjacent'] as tier}<fieldset><legend>{tier === 'exact' ? 'Exact' : 'Adjacent'}</legend><div class="choices">
                        {#each (kind === 'feelings' ? options.feelings : options.themes) as label}<label><input type="checkbox" checked={selectedLabels(kind as 'feelings' | 'themes', tier as 'exact' | 'adjacent').includes(label)} disabled={!selectedLabels(kind as 'feelings' | 'themes', tier as 'exact' | 'adjacent').includes(label) && (selectedLabels(kind as 'feelings' | 'themes', tier === 'exact' ? 'adjacent' : 'exact').includes(label) || selectedLabels(kind as 'feelings' | 'themes', 'exact').length + selectedLabels(kind as 'feelings' | 'themes', 'adjacent').length >= (options?.limits?.max_taxonomy_labels_per_kind ?? 13))} onchange={() => toggleLabel(kind as 'feelings' | 'themes', tier as 'exact' | 'adjacent', label)} />{label.replaceAll('_', ' ')}</label>{/each}
                      </div></fieldset>{/each}
                    </div>{/each}
                  </details>
                  <details class="criteria-group"><summary>Type, dates &amp; context</summary>
                    <div class="fields">
                      <label>Document type<select bind:value={criteria.document_type} onchange={invalidate}><option value="">Any</option>{#each options.document_types as type}<option value={type}>{type}</option>{/each}</select></label>
                      <label>From<input bind:value={criteria.date.min} oninput={invalidate} maxlength="10" placeholder="YYYY or YYYY-MM-DD" /></label>
                      <label>Through<input bind:value={criteria.date.max} oninput={invalidate} maxlength="10" placeholder="YYYY or YYYY-MM-DD" /></label>
                      <label class="context-field">Context<textarea bind:value={criteria.context} oninput={invalidate} maxlength="512" rows="2"></textarea></label>
                    </div>
                  </details>
                  {#if duplicateNames}<p class="error" role="alert">Names must be unique within each role.</p>{/if}
                  <button class="primary apply-button" disabled={!summary.length || duplicateNames || stage === 'searching' || stage === 'suggesting'}>{stage === 'searching' ? 'Searching…' : searchHasRun ? 'Confirm and update results' : proposal ? 'Confirm and show documents' : 'Search documents'}</button>
                </form>
              {/if}
            </div>
          </aside>

          <section class="workspace" aria-label="Search results">
            <header class="results-heading"><h2>Documents</h2>{#if results}<span>{results.cards.length} found</span>{/if}{#if metadataLoading}<span class="muted">Loading document details…</span>{/if}</header>
            {#if stage === 'suggesting' || stage === 'searching'}
              <div class="loading" aria-live="polite" aria-busy="true"><p>{stage === 'suggesting' ? 'Interpreting your request…' : 'Checking current evidence and loading documents…'}</p>
                {#each [1, 2, 3] as item}<div class="result-skeleton"><span></span><span></span><span></span></div>{/each}
              </div>
            {:else if results && stage === 'done'}
              {#if missingDocumentCount}<p class="notice">Details for {missingDocumentCount} result{missingDocumentCount === 1 ? '' : 's'} could not be loaded. The checked result remains available.</p>{/if}
              {#if results.context_coverage?.missing_embedding_count_available && results.context_coverage.missing_embedding_documents}<p class="notice">{results.context_coverage.missing_embedding_documents} documents in the checked scope have no usable current embedding; context matches may be missing.</p>{/if}
              {#if results.taxonomy_cohort}<p class="notice">Taxonomy coverage includes currently classified documents only; unassessed labels are unknown.</p>{/if}
              {#if results.unserved_criteria.length}<p class="notice">Some selected criteria were not searched. Review the model notes in the sidebar.</p>{/if}
              {#if !results.cards.length}<p class="empty-results">No checked matches in the available scope. Broaden a criterion in the sidebar to try again.</p>
              {:else}<ol class="document-grid document-list results-list">{#each results.cards as card (card.document_id)}<li><DocumentListItem document={documents[card.document_id] ?? null} title={card.title}
                href={cardHref(card)} thumbnailUrl={thumbnailUrls[card.document_id]} {authorPortraitUrls}
                badges={badgesFor(card)} scorePercent={scorePercent(card)} pages={pagesFor(card)} /></li>{/each}</ol>{/if}
              <p class="score-note">Scores show the share of available weighted evidence points, not a probability. ? means unknown or unassessed evidence.</p>
            {:else if manual && !summary.length}
              <div class="empty-results"><h3>Choose what to search</h3><p>Add criteria in the sidebar to find checked documents.</p></div>
            {:else if stage === 'review'}
              <div class="empty-results"><h3>{summary.length ? 'Criteria ready' : 'No supported criteria yet'}</h3><p>{summary.length ? 'Review the summary and confirm in the sidebar to show documents. No edits are required.' : 'Revise your description or switch to Manual to choose searchable criteria.'}</p></div>
            {:else}
              <div class="empty-results"><h3>Search your archive</h3><p>Describe a search to get document results, or switch to Manual to choose criteria.</p></div>
            {/if}
          </section>
        </div>
      {:else if !loading && !error}<p role="status">Search isn’t available here yet.</p>{/if}
    </main>
  </AppShell>
{:else if loading}<main class="center-screen"><p role="status">Opening your archive…</p></main>{/if}

<style>
  .discovery { max-width: 1600px; margin: 0 auto; padding: .75rem clamp(.75rem, 1.8vw, 1.5rem); color: #233332; }
  .layout { display: grid; grid-template-columns: minmax(265px, 330px) minmax(0, 1fr); align-items: start; gap: .9rem; }
  .sidebar { position: sticky; top: .7rem; min-width: 0; max-height: calc(100dvh - 1.4rem); overflow-y: auto; overscroll-behavior: contain; }
  .sidebar-panel { display: grid; gap: .7rem; padding: .8rem; border: 1px solid #d8e2dc; border-radius: .8rem; background: #fff; box-shadow: 0 4px 16px #1c3b290a; }
  .sidebar-heading .eyebrow { margin: 0; color: #496d5a; font-size: .65rem; font-weight: 800; letter-spacing: .15em; }
  h1 { margin: .1rem 0; font-size: 1.45rem; letter-spacing: -.03em; } h2 { margin: 0; font-size: 1rem; } h3 { margin: 0; font-size: .95rem; }
  .modes { display: flex; gap: .35rem; } button { cursor: pointer; font: inherit; border: 1px solid #a5b8ab; background: #fff; color: #234837; border-radius: .45rem; padding: .4rem .6rem; font-size: .82rem; }
  button[aria-pressed="true"] { background: #e5efe8; border-color: #426b50; font-weight: 700; } button:disabled { opacity: .55; cursor: not-allowed; }
  .primary { color: #fff; background: #235b3c; border-color: #235b3c; font-weight: 700; } .apply-button { width: 100%; }
  button:focus-visible, input:focus-visible, textarea:focus-visible, select:focus-visible { outline: 3px solid #d48832; outline-offset: 2px; }
  .searchbox { display: grid; gap: .35rem; } .searchbox label, .group-label { font-size: .78rem; font-weight: 700; }
  textarea, input:not([type="checkbox"]), select { box-sizing: border-box; width: 100%; min-width: 0; font: inherit; font-size: .8rem; color: inherit; border: 1px solid #a4b8ac; border-radius: .4rem; padding: .45rem .5rem; background: #fff; }
  .searchbox textarea { resize: vertical; min-height: 4.4rem; } .searchbox small, .muted { color: #53675e; font-size: .72rem; line-height: 1.35; }
  .proposal-review { border: 1px solid #e3d7b5; border-radius: .45rem; padding: .5rem; background: #fff9e8; font-size: .74rem; }
  summary { cursor: pointer; font-size: .78rem; font-weight: 700; } .original-query { margin-bottom: .25rem; font-weight: 650; }
  .proposal-review p { margin: .35rem 0; } .proposal-note { display: grid; gap: .1rem; padding: .3rem 0; border-top: 1px solid #e8dfc8; } .proposal-note span { color: #5a5544; }
  .current-search { border-top: 1px solid #e0e7e1; padding-top: .55rem; } .current-search h2 { margin-bottom: .35rem; font-size: .82rem; }
  .criteria-summary { display: flex; flex-wrap: wrap; gap: .25rem; margin: 0; padding: 0; list-style: none; }
  .criteria-summary li { max-width: 100%; border-radius: 99px; padding: .2rem .45rem; background: #f0f5f1; color: #314b3b; font-size: .68rem; overflow-wrap: anywhere; }
  .criteria-editor { display: grid; gap: .45rem; }
  .criteria-group { border-top: 1px solid #e0e7e1; padding-top: .4rem; }
  .name-group { margin-top: .45rem; } .group-label { display: block; margin-bottom: .2rem; color: #52645e; }
  .name-row { display: flex; gap: .3rem; margin: .25rem 0; } .name-row input { flex: 1; } .name-row button { width: 2rem; padding: .2rem; }
  .subtle { padding: .2rem .35rem; border: 0; font-size: .72rem; }
  .fields { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: .45rem; margin-top: .45rem; }
  .fields label { display: grid; gap: .2rem; font-size: .72rem; } .context-field { grid-column: 1 / -1; }
  .taxonomy-group { display: grid; gap: .3rem; margin: .5rem 0; font-size: .75rem; }
  fieldset { min-width: 0; margin: 0; padding: .35rem; border: 1px solid #d8e2dc; border-radius: .4rem; } legend { padding: 0 .2rem; color: #52645e; font-size: .68rem; }
  .choices { display: flex; flex-wrap: wrap; gap: .15rem .5rem; max-height: 8rem; overflow: auto; } .choices label { display: flex; align-items: center; gap: .18rem; font-size: .7rem; }
  .error, .notice { margin: 0 0 .6rem; padding: .55rem .7rem; border-radius: .45rem; font-size: .78rem; }
  .error { color: #852b20; background: #fff0ec; } .notice { color: #634a17; background: #fff6df; }
  .workspace { min-width: 0; } .results-heading { display: flex; align-items: baseline; flex-wrap: wrap; gap: .6rem; margin: .2rem 0 .55rem; } .results-heading h2 { font-size: 1.2rem; } .results-heading span { color: #53675e; font-size: .75rem; }
  .results-list { margin: 0; padding: 0; list-style: none; gap: .45rem; } .results-list > li { min-width: 0; }
  .score-note { margin: .5rem 0; color: #53675e; font-size: .7rem; }
  .empty-results { display: grid; gap: .3rem; min-height: 8rem; align-content: center; padding: 1rem; border: 1px dashed #cbd8ce; border-radius: .65rem; color: #53675e; }
  .empty-results p { margin: 0; font-size: .8rem; } .loading > p { color: #53675e; font-size: .8rem; }
  .result-skeleton { display: grid; grid-template-columns: 6rem 1fr; gap: .65rem; min-height: 6rem; margin: .45rem 0; padding: .5rem; border: 1px solid #d8e2dc; border-radius: .6rem; }
  .result-skeleton span { border-radius: .3rem; background: linear-gradient(100deg, #e7eee9 20%, #f7faf7 45%, #e7eee9 70%); background-size: 220% 100%; animation: pulse 1.8s ease-in-out infinite; }
  .result-skeleton span:first-child { grid-row: span 3; } .result-skeleton span:nth-child(2) { width: 50%; height: 1rem; } .result-skeleton span:nth-child(3) { width: 80%; height: .8rem; }
  @keyframes pulse { to { background-position: -220% 0; } } @media (prefers-reduced-motion: reduce) { .result-skeleton span { animation: none; } }
  @media (max-width: 850px) { .layout { grid-template-columns: minmax(230px, 290px) minmax(0, 1fr); gap: .6rem; } }
  @media (max-width: 650px) { .discovery { padding: .35rem; } .layout { display: flex; flex-direction: column; } .sidebar { position: sticky; top: 0; z-index: 5; width: 100%; max-height: 52dvh; border-bottom: 1px solid #cbd8ce; background: #f7f8f5; } .sidebar-panel { border-radius: 0 0 .65rem .65rem; } .workspace { width: 100%; } }
</style>
