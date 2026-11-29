<script lang="ts">
  import { onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import AppShell from '#lib/AppShell.svelte';
  import { currentUser, formatApiError, getDiscoveryQueryOptions, searchDiscoveryQuery, suggestDiscoveryCriteria,
    type AssistedCriteriaProposal, type AssistedCriteriaField, type DiscoveryQueryCard, type DiscoveryQueryCriteria,
    type DiscoveryQueryOptions, type DiscoveryQueryResult, type User, ApiError, discoverySpanSourceHref } from '#lib/api.ts';

  let user: User | null = null;
  let options: DiscoveryQueryOptions | null = null;
  let checking = true;
  let available = false;
  let busy = false;
  let confirmed = false;
  let error = '';
  let result: DiscoveryQueryResult | null = null;
  let authorNames = [''];
  let authorRelationship = '';
  let mentionNames = [''];
  let mentionToUser = '';
  let mentionToAuthor = '';
  let minDate = '';
  let maxDate = '';
  let feelingExact: string[] = [];
  let feelingAdjacent: string[] = [];
  let themeExact: string[] = [];
  let themeAdjacent: string[] = [];
  let documentType = '';
  let contextText = '';
  let assistedMode = false;
  let criteriaReady = false;
  let assistantQuery = '';
  let suggestions: AssistedCriteriaProposal | null = null;
  let suggestionBusy = false;
  let suggestionError = '';
  let selectedSuggestionIndexes: number[] = [];
  let replaceExisting = false;
  let applyNotice = '';

  onMount(() => { void initialize(); });
  async function initialize() {
    try {
      user = await currentUser();
      if (!user) { await goto('/'); return; }
      if (user.password_reset_required) { await goto('/account'); return; }
      options = await getDiscoveryQueryOptions();
      available = true;
      assistedMode = options.assisted_entry_enabled === true;
      criteriaReady = !assistedMode;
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
  function showManualSearch() {
    assistedMode = false;
    criteriaReady = true;
    resetConfirmation();
  }
  function showAssistedSearch() {
    if (options?.assisted_entry_enabled !== true) return;
    assistedMode = true;
    resetConfirmation();
  }
  function updateAssistantQuery() {
    suggestions = null;
    selectedSuggestionIndexes = [];
    suggestionError = '';
    applyNotice = '';
    resetConfirmation();
  }
  async function generateSuggestions() {
    if (options?.assisted_entry_enabled !== true || !assistantQuery.trim() || Array.from(assistantQuery).length > 200 || suggestionBusy) return;
    suggestionBusy = true;
    suggestions = null;
    selectedSuggestionIndexes = [];
    suggestionError = '';
    applyNotice = '';
    resetConfirmation();
    try { suggestions = await suggestDiscoveryCriteria(assistantQuery); }
    catch (cause) { suggestionError = formatApiError(cause, 'Suggestions could not be generated. Your manual criteria are unchanged.'); }
    finally { suggestionBusy = false; }
  }
  function toggleSuggestion(index: number, event: Event) {
    const checked = (event.currentTarget as HTMLInputElement).checked;
    selectedSuggestionIndexes = checked
      ? [...new Set([...selectedSuggestionIndexes, index])]
      : selectedSuggestionIndexes.filter((selected) => selected !== index);
  }
  function suggestionFieldLabel(field: string): string {
    return ({ 'authors.names': 'Author name alternative', 'authors.relationship_to_user': 'Author relationship to you',
      'mentions.names': 'Mentioned Person name alternative', 'mentions.relationship_to_user': 'Mentioned Person relationship to you',
      'mentions.relationship_to_author': 'Mentioned Person relationship to author', 'mentions.relationships': 'Mentioned Person relationship',
      'date': 'Inclusive date range', 'document_type': 'Document type', 'context': 'Semantic context',
      'feelings.exact_labels': 'Exact feeling label', 'feelings.adjacent_labels': 'Adjacent feeling label',
      'themes.exact_labels': 'Exact theme label', 'themes.adjacent_labels': 'Adjacent theme label',
      'feelings.selection': 'Feeling-label decisions', 'themes.selection': 'Theme-label decisions', 'medium': 'Medium', 'proposal': 'Overall proposal' } as Record<string, string>)[field] ?? field.replaceAll('_', ' ');
  }
  function suggestionReason(reason: string): string {
    return ({ quoted_role_name: 'Quoted in the matching role; still search text, not a Person identity.',
      quoted_relationship_direction: 'Quoted relationship and direction passed Go validation; it does not prove an actual relationship.',
      quoted_document_type: 'Explicit supported document type.', document_type_not_quoted: 'The supported type was not quoted in the original query.',
      invalid_document_type: 'The proposed document type is not supported by this form.', unsupported_document_type: 'This document type is not served by the current query form.',
      invalid_or_duplicate_document_type: 'This document type was invalid or duplicated.',
      jev_taxonomy_proposal: 'Jev proposed this deployed label and exact/adjacent tier from the whole query; review it before applying. This is intent, not document evidence.',
      explicit_inclusive_date_range: 'The literal date phrase explicitly defines inclusive bounds.', quoted_residual_context: 'Quoted residual meaning; context coverage remains bounded and separately checked.',
      invalid_name: 'The model name was empty or exceeded the safe length limit.', name_role_not_anchored: 'The name was not clearly tied to this role in the original query.',
      relationship_phrase_is_not_person_identity: 'A kinship phrase is not treated as a Person identity.', name_selection_limit_exceeded: 'The form limit for name alternatives was reached.',
      duplicate_name: 'This name was already proposed for the same role.', self_identity_requires_user_selection: 'Self-authorship is not mapped to a Person identity by this assistant.',
      unquoted_self_authorship: 'The self-authorship phrase was not quoted in the original query.',
      relationship_role_or_direction_unverified: 'The relationship role or direction is not unambiguous.',
      relationship_requires_manual_review: 'This relationship is not directly supported by the current form vocabulary.',
      invalid_relationship_direction: 'The relationship direction is not valid for this role.',
      model_relationship_mapping_not_applied: 'The worker’s suggested relationship normalization was not trusted; review it manually.',
      unquoted_relationship_mapping: 'The worker’s relationship mapping had no quoted source phrase.',
      multiple_values_need_manual_review: 'The form cannot represent these alternatives in this field.',
      exact_adjacent_conflict: 'The same label was proposed at both tiers; neither was applied.', duplicate_label: 'Duplicate taxonomy label.',
      unsupported_taxonomy_label: 'The label is outside the deployed vocabulary.',
      invalid_taxonomy_match: 'The requested taxonomy tier is not supported.', taxonomy_selection_limit_exceeded: 'The maximum number of taxonomy selections was reached; none from the over-limit set were applied.',
      unsupported_medium: 'This medium is not served by the current query form.', unsupported_medium_needs_review: 'A possible unsupported medium clause needs manual review.',
      unquoted_unsupported_medium: 'The unsupported-medium phrase was not quoted in the original query.',
      exclusive_date_semantics_require_review: 'The worker’s exclusive before/after bound cannot be converted safely to inclusive dates.',
      legacy_exclusive_date_not_used: 'The worker’s exclusive date interpretation was ignored in favor of the literal inclusive range.',
      unquoted_date_phrase: 'The worker’s date phrase was not quoted in the original query.', date_not_safely_mapped: 'The date phrase was not mapped to an unambiguous inclusive range.',
      relative_or_ambiguous_date: 'Relative or ambiguous dates remain unresolved.',
      residual_context_requires_manual_review: 'The residual context may absorb structured or unserved intent, so it was not proposed.',
      decision_stage_incomplete: 'The decision stage omitted or invalidated votes; no taxonomy proposals were applied.',
      no_serviceable_suggestion: 'No supported field was proposed. Compare the original query and use Manual Search.' } as Record<string, string>)[reason] ?? 'Go did not apply this model mapping.';
  }
  function displaySuggestionValue(field: AssistedCriteriaField): string {
    if (field.field === 'date' && suggestions) {
      const { min, max } = suggestions.proposed_criteria.date;
      return `${min || 'any'} through ${max || 'any'}`;
    }
    if (field.value) return field.value;
    return 'No value applied';
  }
  function applySelectedSuggestions() {
    if (!suggestions || selectedSuggestionIndexes.length === 0) return;
    const selected = selectedSuggestionIndexes.map((index) => suggestions!.fields[index]).filter((field): field is AssistedCriteriaField => !!field && field.status === 'proposed');
    const groups = new Map<string, string[]>();
    for (const field of selected) {
      const values = groups.get(field.field) ?? [];
      if (field.value && !values.includes(field.value)) values.push(field.value);
      groups.set(field.field, values);
    }
    const warnings: string[] = [];
    const merge = (current: string[], added: string[]) => replaceExisting ? [...new Set(added)] : [...new Set([...current.filter(Boolean), ...added])];
    const selectedAuthors = groups.get('authors.names') ?? [];
    if (selectedAuthors.length) {
      const next = merge(cleanNames(authorNames), selectedAuthors);
      if (next.length <= (options?.limits?.max_names_per_role ?? 12)) authorNames = next.length ? next : [''];
      else warnings.push('Author-name alternatives exceed the limit and were left unchanged.');
    }
    const selectedMentions = groups.get('mentions.names') ?? [];
    if (selectedMentions.length) {
      const next = merge(cleanNames(mentionNames), selectedMentions);
      if (next.length <= (options?.limits?.max_names_per_role ?? 12)) mentionNames = next.length ? next : [''];
      else warnings.push('Mentioned-name alternatives exceed the limit and were left unchanged.');
    }
    const applyTaxonomy = (kind: 'feeling' | 'theme', tier: 'exact' | 'adjacent', values: string[]) => {
      if (!values.length) return;
      let exact = kind === 'feeling' ? feelingExact : themeExact;
      let adjacent = kind === 'feeling' ? feelingAdjacent : themeAdjacent;
      const target = tier === 'exact' ? exact : adjacent;
      const other = tier === 'exact' ? adjacent : exact;
      const allowed = replaceExisting ? values : values.filter((value) => !other.includes(value));
      if (allowed.length !== values.length) warnings.push(`${kind} tier conflict was left unapplied.`);
      const next = merge(target, allowed);
      const remainingOther = replaceExisting ? other.filter((value) => !allowed.includes(value)) : other;
      const limit = options?.limits?.max_taxonomy_labels_per_kind ?? 13;
      if (next.length + remainingOther.length > limit) { warnings.push(`${kind} selections exceeded the limit and were left unchanged.`); return; }
      if (replaceExisting) {
        if (kind === 'feeling' && tier === 'exact') { feelingExact = next; feelingAdjacent = remainingOther; }
        else if (kind === 'feeling') { feelingAdjacent = next; feelingExact = remainingOther; }
        else if (tier === 'exact') { themeExact = next; themeAdjacent = remainingOther; }
        else { themeAdjacent = next; themeExact = remainingOther; }
      } else if (kind === 'feeling' && tier === 'exact') feelingExact = next;
      else if (kind === 'feeling') feelingAdjacent = next;
      else if (tier === 'exact') themeExact = next;
      else themeAdjacent = next;
    };
    applyTaxonomy('feeling', 'exact', groups.get('feelings.exact_labels') ?? []);
    applyTaxonomy('feeling', 'adjacent', groups.get('feelings.adjacent_labels') ?? []);
    applyTaxonomy('theme', 'exact', groups.get('themes.exact_labels') ?? []);
    applyTaxonomy('theme', 'adjacent', groups.get('themes.adjacent_labels') ?? []);
    const applyScalar = (label: string, current: string, values: string[], set: (value: string) => void) => {
      const value = values[0];
      if (!value) return;
      if (!current || current === value || replaceExisting) set(value);
      else warnings.push(`${label} was not replaced; enable “Replace existing values” to replace it.`);
      if (values.length > 1) warnings.push(`${label} supports one value; extra alternatives were not applied.`);
    };
    applyScalar('Author relationship', authorRelationship, groups.get('authors.relationship_to_user') ?? [], (value) => authorRelationship = value);
    const mentionRelation = groups.get('mentions.relationships_to_user') ?? groups.get('mentions.relationship_to_user') ?? [];
    if (mentionRelation.length) {
      const value = mentionRelation[0];
      if (!mentionToUser || mentionToUser === value || replaceExisting) mentionToUser = value;
      else warnings.push('Mentioned Person relationship to you was not replaced.');
    }
    applyScalar('Relationship to author', mentionToAuthor, groups.get('mentions.relationship_to_author') ?? [], (value) => mentionToAuthor = value);
    applyScalar('Document type', documentType, groups.get('document_type') ?? [], (value) => documentType = value);
    if (groups.has('date') && suggestions) {
      const { min, max } = suggestions.proposed_criteria.date;
      if ((!minDate && !maxDate) || minDate.trim() === min && maxDate.trim() === max || replaceExisting) { minDate = min; maxDate = max; }
      else warnings.push('Date range was not replaced.');
    }
    applyScalar('Semantic context', contextText.trim(), groups.get('context') ?? [], (value) => contextText = value);
    criteriaReady = true;
    applyNotice = warnings.length ? warnings.join(' ') : 'Selected suggestions were applied to the editable form. Review every field before confirming.';
    resetConfirmation();
  }

  function cleanNames(values: string[]): string[] {
    return values.map((value) => value.trim()).filter(Boolean);
  }
  function hasDuplicateNames(values: string[]): boolean {
    const normalized = cleanNames(values).map((value) => value.toLowerCase());
    return new Set(normalized).size !== normalized.length;
  }
  function selectedExactLabels(value: { exact: string; exact_labels?: string[] }): string[] {
    return value.exact_labels?.length ? value.exact_labels : value.exact ? [value.exact] : [];
  }
  function selectionSummary(value: DiscoveryQueryCriteria): string[] {
    const selected: string[] = [];
    if (value.authors.names.length) selected.push(`Author name (any): ${value.authors.names.join(', ')}`);
    if (value.authors.relationship_to_user) selected.push(`Author relationship to you: ${value.authors.relationship_to_user}`);
    if (value.mentions.names.length) selected.push(`Mentioned Person (any): ${value.mentions.names.join(', ')}`);
    if (value.mentions.relationships_to_user.length) selected.push(`Mentioned Person relationship to you: ${value.mentions.relationships_to_user.join(', ')}`);
    if (value.mentions.relationship_to_author) selected.push(`Mentioned Person relationship to author: ${value.mentions.relationship_to_author}`);
    if (value.date.min || value.date.max) selected.push(`Inclusive date range: ${value.date.min || 'any'} through ${value.date.max || 'any'}`);
    const exactFeelings = selectedExactLabels(value.feelings);
    const exactThemes = selectedExactLabels(value.themes);
    if (exactFeelings.length) selected.push(`Exact feelings (any): ${exactFeelings.join(', ')}`);
    if (value.feelings.adjacent.length) selected.push(`Adjacent feelings (any): ${value.feelings.adjacent.join(', ')}`);
    if (exactThemes.length) selected.push(`Exact themes (any): ${exactThemes.join(', ')}`);
    if (value.themes.adjacent.length) selected.push(`Adjacent themes (any): ${value.themes.adjacent.join(', ')}`);
    if (value.document_type) selected.push(`Document type: ${value.document_type}`);
    if (value.context) selected.push(`Semantic context: ${value.context}`);
    return selected;
  }
  function updateName(role: 'author' | 'mention', index: number, value: string) {
    if (role === 'author') {
      authorNames = authorNames.map((name, item) => item === index ? value : name);
    } else {
      mentionNames = mentionNames.map((name, item) => item === index ? value : name);
    }
    resetConfirmation();
  }
  function addName(role: 'author' | 'mention') {
    if (role === 'author' && authorNames.length < (options?.limits?.max_names_per_role ?? 12)) authorNames = [...authorNames, ''];
    if (role === 'mention' && mentionNames.length < (options?.limits?.max_names_per_role ?? 12)) mentionNames = [...mentionNames, ''];
    resetConfirmation();
  }
  function removeName(role: 'author' | 'mention', index: number) {
    if (role === 'author') authorNames = authorNames.filter((_, item) => item !== index);
    else mentionNames = mentionNames.filter((_, item) => item !== index);
    if (role === 'author' && authorNames.length === 0) authorNames = [''];
    if (role === 'mention' && mentionNames.length === 0) mentionNames = [''];
    resetConfirmation();
  }
  function toggleLabel(kind: 'feeling' | 'theme', tier: 'exact' | 'adjacent', label: string, event: Event) {
    const checked = (event.currentTarget as HTMLInputElement).checked;
    const exact = kind === 'feeling' ? feelingExact : themeExact;
    const adjacent = kind === 'feeling' ? feelingAdjacent : themeAdjacent;
    const target = tier === 'exact' ? exact : adjacent;
    if (checked && (tier === 'exact' ? adjacent : exact).includes(label)) return;
    if (checked && !target.includes(label) && taxonomyLimitReached(kind)) return;
    const update = (values: string[]) => checked ? [...values, label] : values.filter((item) => item !== label);
    if (kind === 'feeling' && tier === 'exact') feelingExact = update(feelingExact);
    else if (kind === 'feeling') feelingAdjacent = update(feelingAdjacent);
    else if (tier === 'exact') themeExact = update(themeExact);
    else themeAdjacent = update(themeAdjacent);
    resetConfirmation();
  }
  function taxonomyLimitReached(kind: 'feeling' | 'theme'): boolean {
    const selected = kind === 'feeling' ? feelingExact.length + feelingAdjacent.length : themeExact.length + themeAdjacent.length;
    return selected >= (options?.limits?.max_taxonomy_labels_per_kind ?? 13);
  }
  function selectionsOverlap(exact: string[], adjacent: string[]): boolean {
    return exact.some((label) => adjacent.includes(label));
  }
  $: draftCriteria = {
    authors: { names: cleanNames(authorNames), relationship_to_user: authorRelationship },
    mentions: { names: cleanNames(mentionNames), relationship_to_author: mentionToAuthor, relationships_to_user: mentionToUser ? [mentionToUser] : [] },
    date: { min: minDate.trim(), max: maxDate.trim() },
    feelings: { exact: '', exact_labels: feelingExact, adjacent: feelingAdjacent },
    themes: { exact: '', exact_labels: themeExact, adjacent: themeAdjacent },
    medium: '', document_type: documentType, context: contextText.trim()
  } satisfies DiscoveryQueryCriteria;
  $: draftSummary = selectionSummary(draftCriteria);
  $: taxonomyConflict = selectionsOverlap(draftCriteria.feelings.exact_labels ?? [], draftCriteria.feelings.adjacent) ||
    selectionsOverlap(draftCriteria.themes.exact_labels ?? [], draftCriteria.themes.adjacent);
  $: duplicateNameConflict = hasDuplicateNames(authorNames) || hasDuplicateNames(mentionNames);
  $: canSubmit = available && !busy && confirmed && draftSummary.length > 0 && !taxonomyConflict && !duplicateNameConflict;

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
    return discoverySpanSourceHref(card.document_id, evidence.first_span_id, evidence.source_url);
  }
  function matchingSectionHref(card: DiscoveryQueryCard, section: DiscoveryQueryCard['matching_sections'][number]): string | null {
    return discoverySpanSourceHref(card.document_id, section.first_span_id, section.source_url);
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
        <p class="eyebrow">Confirmed query · results require explicit confirmation</p>
        <h1>Confirmed Discovery query</h1>
        <p class="muted">Choose only criteria this query version checks. Review the exact selections and explicitly confirm before sending them. Names are search text, not confirmed identity; the server checks current permissions and evidence.</p>
      </header>
      {#if checking}<p role="status">Checking query availability…</p>
      {:else if !available}<section class="notice" role="status"><h2>Search unavailable</h2><p>The confirmed-query API is not enabled in this environment. This page will not submit a query while the API flag is off. Existing search and development pilots are separate.</p>{#if error}<p role="alert">{error}</p>{/if}</section>
      {:else}
        {#if options?.assisted_entry_enabled}
          <div class="mode-switch" role="group" aria-label="Search entry mode">
            <button class="button" type="button" aria-pressed={!assistedMode} onclick={showManualSearch}>Manual Search</button>
            <button class="button" type="button" aria-pressed={assistedMode} onclick={showAssistedSearch}>Assisted Search</button>
          </div>
        {/if}
        {#if assistedMode && options?.assisted_entry_enabled}
          <section class="panel assistant" aria-labelledby="assistant-heading">
            <h2 id="assistant-heading">Describe what you want to find</h2>
            <p class="notice" role="note">Generating suggestions sends this exact text to the configured interpretation and decision-model providers, which may be hosted. Only your query, the captured UTC date, and public vocabularies are sent; no documents, Person records, aliases, IDs, vectors, or search results are included. This action does not search, embed, or confirm anything.</p>
            <label for="assistant-query">Your request<textarea id="assistant-query" bind:value={assistantQuery} maxlength="200" rows="4" oninput={updateAssistantQuery} autocomplete="off"></textarea></label>
            <p class="hint">{Array.from(assistantQuery).length} / 200 characters. Compare every proposal with your full original request.</p>
            <button class="button primary" type="button" onclick={generateSuggestions} disabled={suggestionBusy || !assistantQuery.trim() || Array.from(assistantQuery).length > 200}>
              {suggestionBusy ? 'Generating suggestions…' : 'Generate suggestions'}
            </button>
            {#if suggestionBusy}<p role="status">Waiting for bounded model suggestions. Your manual form remains unchanged.</p>{/if}
            {#if suggestionError}<p role="alert" class="error">{suggestionError}</p>{/if}
            {#if suggestions}
              <section class="suggestions" aria-labelledby="suggestions-heading">
                <h3 id="suggestions-heading">Proposal only · coverage unverified</h3>
                <p class="notice" role="status">{suggestions.coverage_notice}</p>
                <h4>Original query sent</h4>
                <blockquote class="original-query">{suggestions.query}</blockquote>
                <p>Captured UTC reference date: <strong>{suggestions.reference_date}</strong></p>
                <h4>Model stages</h4>
                <ul class="stage-list">
                  <li><strong>Interpretation:</strong> {suggestions.provenance.interpretation.provider} · {suggestions.provenance.interpretation.model} · version {suggestions.provenance.interpretation.model_version} · prompt {suggestions.provenance.interpretation.prompt_version}</li>
                  <li><strong>Decision:</strong> {suggestions.provenance.decision.provider} · {suggestions.provenance.decision.model} · version {suggestions.provenance.decision.model_version} · template {suggestions.provenance.decision.prompt_version}</li>
                </ul>
                <h4>Go mapping and validation</h4>
                {#if suggestions.fields.length}
                  <div class="suggestion-list">
                    {#each suggestions.fields as field, index (index)}
                      <article class="suggestion-row">
                        <div class="suggestion-title">
                          {#if field.status === 'proposed'}<label class="apply-choice"><input type="checkbox" checked={selectedSuggestionIndexes.includes(index)} onchange={(event) => toggleSuggestion(index, event)} /> Select to apply</label>{/if}
                          <strong>{suggestionFieldLabel(field.field)} · {field.status}</strong>
                        </div>
                        {#if field.value || field.field === 'date'}<p><strong>Proposed value:</strong> <code>{displaySuggestionValue(field)}</code></p>{/if}
                        {#if field.source_phrase}<p><strong>Quoted source:</strong> <q>{field.source_phrase}</q></p>{/if}
                        <p class="hint">{suggestionReason(field.reason_code)}</p>
                      </article>
                    {/each}
                  </div>
                {:else}<p>No serviceable suggestion was produced. The original request is not verified as covered; use Manual Search.</p>{/if}
                <label class="confirm-row"><input type="checkbox" bind:checked={replaceExisting} /> Replace existing values in selected form fields. Leave unchecked to preserve and merge manual selections where possible.</label>
                <div class="apply-actions">
                  <button class="button primary" type="button" onclick={applySelectedSuggestions} disabled={!selectedSuggestionIndexes.length}>Apply selected suggestions to the editable form</button>
                  <button class="button secondary" type="button" onclick={showManualSearch}>Open Manual Search</button>
                </div>
                {#if applyNotice}<p role="status" class="notice">{applyNotice}</p>{/if}
                <details class="inspection">
                  <summary>Model input and output · {suggestions.inspection.length} bounded calls</summary>
                  <p class="hint">These are captured model-facing payloads and bounded parsed outputs, not provider response envelopes or evidence. Decision signals are uncalibrated and are not probabilities.</p>
                  {#each suggestions.inspection as call, index (index)}
                    <section class="inspection-call">
                      <h5>{index + 1}. {call.stage.replaceAll('_', ' ')}{#if call.stage === 'decision_labels'} · batch {call.batch} of {call.batch_count}{/if}</h5>
                      <p>{call.provider} · {call.model} · version {call.model_version} · prompt {call.prompt_version}</p>
                      <details><summary>Exact model input payload</summary><pre>{JSON.stringify(call.input, null, 2)}</pre></details>
                      <details><summary>Bounded parsed output</summary><pre>{JSON.stringify(call.output, null, 2)}</pre></details>
                    </section>
                  {/each}
                </details>
                <details><summary>Proposal criteria (not yet applied)</summary><pre>{JSON.stringify(suggestions.proposed_criteria, null, 2)}</pre></details>
              </section>
            {/if}
          </section>
        {/if}
        {#if !assistedMode || criteriaReady}
        <form class="panel" onsubmit={submit}>
          <h2>Choose criteria</h2>
          <fieldset disabled={busy}>
            <legend>People (each selected option is checked independently)</legend>
            <div class="name-list" aria-label="Author name alternatives">
              {#each authorNames as name, index (index)}
                <div class="name-row"><label for="author-name-{index}">Author name {index + 1}<input id="author-name-{index}" maxlength="160" value={name} oninput={(event) => updateName('author', index, (event.currentTarget as HTMLInputElement).value)} autocomplete="off" /></label>
                  {#if authorNames.length > 1}<button class="button secondary" type="button" aria-label="Remove author name {index + 1}" onclick={() => removeName('author', index)}>Remove</button>{/if}
                </div>
              {/each}
              <button class="button secondary" type="button" onclick={() => addName('author')} disabled={authorNames.length >= (options?.limits?.max_names_per_role ?? 12)}>Add another author name</button>
            </div>
            <label>Author’s relationship to you<select bind:value={authorRelationship} onchange={resetConfirmation}><option value="">Not selected</option>{#each options?.relationships ?? [] as relation}<option value={relation}>{relation.replaceAll('_', ' ')}</option>{/each}</select></label>
            <div class="name-list" aria-label="Mentioned Person name alternatives">
              {#each mentionNames as name, index (index)}
                <div class="name-row"><label for="mention-name-{index}">Mentioned Person name {index + 1}<input id="mention-name-{index}" maxlength="160" value={name} oninput={(event) => updateName('mention', index, (event.currentTarget as HTMLInputElement).value)} autocomplete="off" /></label>
                  {#if mentionNames.length > 1}<button class="button secondary" type="button" aria-label="Remove mentioned Person name {index + 1}" onclick={() => removeName('mention', index)}>Remove</button>{/if}
                </div>
              {/each}
              <button class="button secondary" type="button" onclick={() => addName('mention')} disabled={mentionNames.length >= (options?.limits?.max_names_per_role ?? 12)}>Add another mentioned Person name</button>
            </div>
            {#if duplicateNameConflict}<p role="alert">Name alternatives must be unique within each role (case-insensitively).</p>{/if}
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
              <fieldset class="label-options"><legend>Exact feelings (select any)</legend>
                {#each options?.feelings ?? [] as label}
                  <label class="choice"><input type="checkbox" aria-label="Exact feeling: {label}" checked={feelingExact.includes(label)} disabled={feelingAdjacent.includes(label) || (!feelingExact.includes(label) && taxonomyLimitReached('feeling'))} onchange={(event) => toggleLabel('feeling', 'exact', label, event)} />{label.replaceAll('_', ' ')}</label>
                {/each}
              </fieldset>
              <fieldset class="label-options"><legend>Adjacent feelings (select any)</legend>
                {#each options?.feelings ?? [] as label}
                  <label class="choice"><input type="checkbox" aria-label="Adjacent feeling: {label}" checked={feelingAdjacent.includes(label)} disabled={feelingExact.includes(label) || (!feelingAdjacent.includes(label) && taxonomyLimitReached('feeling'))} onchange={(event) => toggleLabel('feeling', 'adjacent', label, event)} />{label.replaceAll('_', ' ')}</label>
                {/each}
              </fieldset>
              <fieldset class="label-options"><legend>Exact themes (select any)</legend>
                {#each options?.themes ?? [] as label}
                  <label class="choice"><input type="checkbox" aria-label="Exact theme: {label}" checked={themeExact.includes(label)} disabled={themeAdjacent.includes(label) || (!themeExact.includes(label) && taxonomyLimitReached('theme'))} onchange={(event) => toggleLabel('theme', 'exact', label, event)} />{label.replaceAll('_', ' ')}</label>
                {/each}
              </fieldset>
              <fieldset class="label-options"><legend>Adjacent themes (select any)</legend>
                {#each options?.themes ?? [] as label}
                  <label class="choice"><input type="checkbox" aria-label="Adjacent theme: {label}" checked={themeAdjacent.includes(label)} disabled={themeExact.includes(label) || (!themeAdjacent.includes(label) && taxonomyLimitReached('theme'))} onchange={(event) => toggleLabel('theme', 'adjacent', label, event)} />{label.replaceAll('_', ' ')}</label>
                {/each}
              </fieldset>
            </div>
            <p class="hint">Selections are OR within each list. Exact and adjacent lists must not overlap. Any exact label match earns the feeling/theme group once; adjacent support earns the lower tier only when no selected exact label matches.</p>
          </fieldset>
          <section aria-labelledby="confirmation-heading" class="confirmation">
            <h2 id="confirmation-heading">Confirm before searching</h2>
            {#if draftSummary.length}<ul>{#each draftSummary as item}<li>{item}</li>{/each}</ul>{:else}<p>Select at least one criterion.</p>{/if}
            {#if taxonomyConflict}<p role="alert">Choose different labels for exact and adjacent selections.</p>{/if}
            {#if duplicateNameConflict}<p role="alert">Remove duplicate name alternatives before searching.</p>{/if}
            <label class="confirm-row"><input type="checkbox" bind:checked={confirmed} disabled={busy || draftSummary.length === 0 || taxonomyConflict || duplicateNameConflict} /> I confirm these are the criteria I want to search.</label>
            <button class="button primary" type="submit" disabled={!canSubmit}>{busy ? 'Checking current evidence…' : 'Run confirmed query'}</button>
          </section>
          <details class="notice"><summary>Not served by this query</summary><p>Medium (including audio) and audio document type are not searched. Context search uses one query-embedding worker call; it does not use Discovery interpretation.</p></details>
        </form>
        {/if}
        {#if error}<p role="alert" class="error">{error}</p>{/if}
        {#if result}
          <section class="panel results" aria-label="Confirmed query results">
            <h2>Checked results</h2>
            <p>Effective criteria ({result.score_version}):</p>
            <p class="hint">Each classification citation identifies one selected label supporting that criterion. Feeling and theme evidence may come from different passages; they are not presented as one combined passage.</p>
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
                {#if result.taxonomy_cohort.label_assessments?.some((assessment) => assessment.unknown_documents > 0)}
                  <p>Some requested labels are unassessed for documents in this cohort. Unknown is not a verified nonmatch:</p>
                  <ul>{#each (result.taxonomy_cohort.label_assessments ?? []).filter((assessment) => assessment.unknown_documents > 0) as assessment}
                    <li>{assessment.criterion === 'feeling' ? 'Feeling' : 'Theme'} “{assessment.label.replaceAll('_', ' ')}”: {assessment.unknown_documents} unknown.</li>
                  {/each}</ul>
                {/if}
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
                  {#if card.matching_sections.length}
                    <h4>Matching sections · up to 3</h4>
                    <p class="hint">Section scores rank passages separately and do not change this document’s score or rank. Feeling and theme labels shown together here matched this same segment; labels elsewhere are separate sections. People and metadata remain document-level evidence.</p>
                    {#each card.matching_sections as section, index (section.segment_id)}
                      <div class="citation matching-section"><p><strong>Section {index + 1} · {section.score} section points</strong></p>
                        {#if section.classification_support.length}<p><strong>Same-segment selected labels:</strong> {section.classification_support.map((item) => `${componentName(item.criterion)} “${item.label.replaceAll('_', ' ')}” (${item.tier})`).join('; ')}</p>{/if}
                        {#if section.context_support}<p><strong>Semantic context support:</strong> {section.context_support.points} points; cosine {section.context_support.similarity.toFixed(3)} (uncalibrated, not a probability).</p>{/if}
                        <blockquote>{section.snippet}{#if section.truncated}…{/if}</blockquote>
                        {#if section.pages.length}<p>Linked pages: {section.pages.join(', ')}{#if section.pages_truncated} (page list truncated){/if}</p>{:else}<p>No linked page numbers are available for this segment.</p>{/if}
                        {#if matchingSectionHref(card, section)}<a href={matchingSectionHref(card, section)!}>Open matching section</a>{/if}
                      </div>
                    {/each}
                    {#if card.matching_sections_truncated}<p class="hint">Further non-overlapping matching sections were omitted by the display limit.</p>{/if}
                  {/if}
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
                      <div class="citation"><p><strong>Selected {componentName(evidence.criterion).toLowerCase()} label: {evidence.label.replaceAll('_', ' ')} · {evidence.tier}</strong></p>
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
  .name-list { display: grid; gap: .5rem; }
  .name-row { display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: end; gap: .5rem; max-width: 48rem; }
  .label-options { display: grid; align-content: start; gap: .25rem; max-height: 18rem; overflow: auto; }
  .choice { display: flex; align-items: center; gap: .5rem; }
  .choice input { flex: 0 0 auto; }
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
  .mode-switch, .apply-actions { display: flex; flex-wrap: wrap; gap: .6rem; margin: .8rem 0; }
  .assistant > label { max-width: 48rem; }
  .suggestion-list { display: grid; gap: .6rem; }
  .suggestion-row, .inspection-call { border: 1px solid var(--border, #ccd2d9); border-radius: .5rem; padding: .7rem; margin: .6rem 0; overflow-wrap: anywhere; }
  .suggestion-title { display: flex; flex-wrap: wrap; align-items: center; gap: .6rem; }
  .apply-choice { display: flex; align-items: center; gap: .35rem; }
  .stage-list { overflow-wrap: anywhere; }
  .original-query { border-left: 3px solid #8294a2; padding: .5rem .8rem; background: var(--surface-alt, #f4f6f8); }
  .inspection { margin: 1rem 0; }
  pre { max-height: 28rem; overflow: auto; white-space: pre-wrap; overflow-wrap: anywhere; padding: .7rem; border-radius: .4rem; background: var(--surface-alt, #f4f6f8); font-size: .85rem; }
  code { overflow-wrap: anywhere; }
  @media (max-width: 520px) { .panel { padding: .8rem; } .cards { padding-left: 1.1rem; } .suggestion-title { align-items: flex-start; flex-direction: column; } }
</style>
