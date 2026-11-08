// Phase 1 is an interpretation-and-review preview, never a search request.
export const discoveryCategories = [
  'author', 'mentioned_people', 'document_type', 'date_or_time', 'medium',
  'emotion', 'theme', 'semantic_context'
] as const;
export type DiscoveryCategory = typeof discoveryCategories[number];
export type ReviewStatus = 'selected' | 'not_requested' | 'needs_review';
export type ReviewDecision = { criterion: DiscoveryCategory; status: ReviewStatus };
export type ReviewedPerson = { name: string; person_id: string; relationship_to_user: string[]; relationship_to_author: string[] };
export type ReviewedDate = { before: string; after: string; hard: boolean | null; phrase: string };
export type ReviewedMedium = { phrase: string; decision: 'unsupported_medium' | 'topic_only' };
export type ReviewedLabel = { requested_term: string; label: string; match: 'exact' | 'adjacent' };
export type DiscoveryInterpretation = {
  author: { name?: string | null; relationship_to_user?: string[]; relationship_to_author?: string[] } | null;
  mentioned: { name?: string | null; relationship_to_user?: string[]; relationship_to_author?: string[] }[];
  document_types: string[];
  date: { before?: string | null; after?: string | null; hard: boolean } | null;
  unsupported_medium_phrases: string[];
  unresolved_time_phrases: string[];
  self_authorship_phrase: string | null;
  emotions: { requested_term: string; label: string; match: 'exact' | 'adjacent'; reason: string }[];
  themes: { requested_term: string; label: string; match: 'exact' | 'adjacent'; reason: string }[];
  semantic_query: string;
};
export type RelationshipHint = { raw: string; value?: string; status: 'exact' | 'class' | 'proposed' | 'unresolved' | 'direction_conflict' };
export type DiscoveryPreview = {
  interpretation_version: string;
  reference_date: string;
  interpretation: DiscoveryInterpretation;
  author_match?: { status: string; person_id?: string; name: string };
  author_relationships?: { to_user: RelationshipHint[]; to_author: RelationshipHint[] };
  mention_relationships: { to_user: RelationshipHint[]; to_author: RelationshipHint[] }[];
  mention_matches: { status: string; person_id?: string; name: string }[];
  resolved_time_suggestions: { phrase: string; calendar_period: string }[];
  clarifications: { code: string }[];
  review_checklist: { criterion: DiscoveryCategory; status: 'proposal_present' | 'no_proposal' }[];
  criterion_coverage: 'unverified';
  search_ready: false;
};
export type AssemblyInput = {
  query: string;
  reference_date: string;
  decisions: ReviewDecision[];
  author: ReviewedPerson | null;
  author_alternatives?: ReviewedPerson[]; // optional for existing saved review drafts
  mentioned: ReviewedPerson[];
  document_types: string[];
  date: ReviewedDate | null;
  medium: ReviewedMedium | null;
  emotions: ReviewedLabel[];
  themes: ReviewedLabel[];
  semantic_query: string;
  confirm_user_review: true;
};
export type AssemblyStatus = {
  review_version: string;
  reference_date: string;
  needs_review: boolean;
  criterion_coverage: 'unverified';
  search_ready: false;
  reviewed_relative_date?: { calendar_period: string; reference_date: string };
};
export type SavedAssembly = { id: string; review: AssemblyStatus };
export type OpenedAssembly = { id: string; input: AssemblyInput; review: AssemblyStatus };
export type DraftPage = { drafts: { id: string; created_at: string }[]; next_cursor?: string };
export type TaxonomyOptions = { emotion_version: string; theme_version: string; emotions: string[]; themes: string[] };
// Gated plan-only diagnostic: not a document search or an authorization grant.
export type DiscoveryPlanDiagnostic = {
  version: 'discovery-plan-diagnostic-v1'; reference_date: string;
  document_types: string[]; emotions: ReviewedLabel[]; themes: ReviewedLabel[];
  semantic_query: string; date: { before: string | null; after: string | null; hard: boolean } | null;
  self_author_proposal: { id: string; name: string; matched_by: 'self_designation' } | null;
  people: { role: 'author' | 'mentioned'; position: number; name: string; name_status: string;
    people: { id: string; name: string; matched_by: string }[];
    relationships: { raw: string; direction: string; value: string; status: string; people_count: number; limited: boolean }[];
    limited: boolean; document_dependent: boolean }[];
  scope_limited: boolean; unserved: string[];
  criterion_coverage: 'unverified'; search_ready: false; document_retrieval_ran: false;
};

export type ReviewEditor = Omit<AssemblyInput, 'decisions' | 'confirm_user_review'> & {
  author_alternatives: ReviewedPerson[];
  decisions: Record<DiscoveryCategory, ReviewStatus>;
  dateMode: 'absolute' | 'relative';
};
export function newReviewedPerson(): ReviewedPerson {
  return { name: '', person_id: '', relationship_to_user: [], relationship_to_author: [] };
}
export function fromPreview(query: string, preview: DiscoveryPreview): ReviewEditor {
  const q = preview.interpretation;
  // A self-authorship proposal is never a stored relationship or an ID chosen
  // by the reviewer; only the explicit "Use my Person" action may select it.
  const selfAuthor = !!q.self_authorship_phrase || /^(i|me|myself|self)$/i.test(q.author?.name ?? '') ||
    !!q.author?.relationship_to_user?.some((value) => /^(self|myself|my self)$/i.test(value));
  const decisions = Object.fromEntries(discoveryCategories.map((criterion) => [criterion, 'needs_review'])) as Record<DiscoveryCategory, ReviewStatus>;
  return {
    query, reference_date: preview.reference_date, decisions,
    author: selfAuthor ? newReviewedPerson() : q.author ? {
      name: q.author.name ?? '', person_id: '', // a model-resolved candidate is never an explicit user selection
      relationship_to_user: [...(q.author.relationship_to_user ?? [])], relationship_to_author: []
    } : null,
    author_alternatives: [], // an additional author is never inferred from a model suggestion
    mentioned: (q.mentioned ?? []).map((person) => ({
      name: person.name ?? '', person_id: '', // require a deliberate accessible-Person choice
      relationship_to_user: [...(person.relationship_to_user ?? [])], relationship_to_author: [...(person.relationship_to_author ?? [])]
    })),
    document_types: [...(q.document_types ?? [])],
    date: q.date ? { before: q.date.before ?? '', after: q.date.after ?? '', hard: q.date.hard, phrase: '' } : null,
    dateMode: 'absolute',
    medium: q.unsupported_medium_phrases?.length ? { phrase: q.unsupported_medium_phrases[0], decision: 'unsupported_medium' } : null,
    emotions: (q.emotions ?? []).map(({ requested_term, label, match }) => ({ requested_term, label, match })),
    themes: (q.themes ?? []).map(({ requested_term, label, match }) => ({ requested_term, label, match })),
    semantic_query: q.semantic_query ?? ''
  };
}

export function fromSaved(input: AssemblyInput): ReviewEditor {
  return {
    ...input,
    author_alternatives: input.author_alternatives ?? [],
    decisions: Object.fromEntries(input.decisions.map(({ criterion, status }) => [criterion, status])) as Record<DiscoveryCategory, ReviewStatus>,
    dateMode: input.date?.phrase ? 'relative' : 'absolute'
  };
}

function selectedMedium(editor: ReviewEditor, status: ReviewStatus): ReviewedMedium | null {
  const medium = editor.medium;
  if (!medium || status === 'selected' || status === 'not_requested' && medium.decision !== 'topic_only' ||
      status === 'needs_review' && medium.decision !== 'unsupported_medium') return null;
  if (!medium.phrase.trim()) throw new Error('Enter the exact words from your request, or remove the medium note.');
  return medium;
}

// A model proposal never becomes selected by default. Only the eight explicit
// user choices contribute values. Unsupported media can never be selected.
export function buildAssembly(editor: ReviewEditor): AssemblyInput {
  const status = (kind: DiscoveryCategory) => editor.decisions[kind];
  if (discoveryCategories.some((kind) => !['selected', 'not_requested', 'needs_review'].includes(status(kind)))) {
    throw new Error('Review every category before saving.');
  }
  if (status('medium') === 'selected') throw new Error('Unsupported media cannot be selected.');
  const date = status('date_or_time') === 'selected' ? editor.date : null;
  const validPerson = (person: ReviewedPerson) => {
    if ([...person.relationship_to_user, ...person.relationship_to_author].some((value) => /^(self|myself|my self)$/i.test(value))) {
      throw new Error('“Self” is not a relationship. Choose your own Person as the author instead.');
    }
    if (!!person.name !== !!person.person_id || (!person.person_id &&
      !person.relationship_to_user.length && !person.relationship_to_author.length)) {
      throw new Error('Choose an accessible Person, or leave both name and ID blank and enter a relationship.');
    }
  };
  if (status('author') === 'selected') {
    if (!editor.author) throw new Error('Choose an author or a supported relationship.');
    validPerson(editor.author);
    if (editor.author_alternatives.length > 11) throw new Error('Choose no more than 12 authors.');
    editor.author_alternatives.forEach(validPerson);
  }
  if (status('mentioned_people') === 'selected') {
    if (!editor.mentioned.length) throw new Error('Add a mentioned Person or relationship.');
    editor.mentioned.forEach(validPerson);
  }
  const ids = [status('author') === 'selected' ? editor.author : null,
    ...(status('author') === 'selected' ? editor.author_alternatives : []),
    ...(status('mentioned_people') === 'selected' ? editor.mentioned : [])]
    .map((person) => person?.person_id).filter((id): id is string => !!id);
  if (new Set(ids).size !== ids.length) throw new Error('Select each Person only once across authors and mentions.');
  if (status('document_type') === 'selected' && !editor.document_types.length ||
      status('date_or_time') === 'selected' && !date ||
      status('emotion') === 'selected' && !editor.emotions.length ||
      status('theme') === 'selected' && !editor.themes.length ||
      status('semantic_context') === 'selected' && !editor.semantic_query.trim()) {
    throw new Error('A requested category needs your chosen value.');
  }
  return {
    query: editor.query, reference_date: editor.reference_date,
    decisions: discoveryCategories.map((criterion) => ({ criterion, status: status(criterion) })),
    author: status('author') === 'selected' ? editor.author : null,
    ...(status('author') === 'selected' && editor.author_alternatives.length ? { author_alternatives: editor.author_alternatives } : {}),
    mentioned: status('mentioned_people') === 'selected' ? editor.mentioned : [],
    document_types: status('document_type') === 'selected' ? editor.document_types : [],
    date: date ? editor.dateMode === 'relative'
      ? { before: '', after: '', hard: null, phrase: date.phrase }
      : { before: date.before, after: date.after, hard: date.hard, phrase: '' } : null,
    medium: selectedMedium(editor, status('medium')),
    emotions: status('emotion') === 'selected' ? editor.emotions : [],
    themes: status('theme') === 'selected' ? editor.themes : [],
    semantic_query: status('semantic_context') === 'selected' ? editor.semantic_query : '',
    confirm_user_review: true
  };
}
