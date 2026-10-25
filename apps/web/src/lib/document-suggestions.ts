import type { Document, DocumentSuggestion } from './api.ts';

export type CorrectionDraft = { spanId: string; offset: number; originalText: string };
export type InlineSuggestionPart = { text: string; suggestion?: DocumentSuggestion };

export function selectedWordDraft(draft: CorrectionDraft): CorrectionDraft | null {
  const word = draft.originalText.trim();
  if (!word) return null;
  const leadingWhitespace = draft.originalText.match(/^\s*/u)?.[0] ?? '';
  return { ...draft, offset: draft.offset + Array.from(leadingWhitespace).length, originalText: word };
}

export function suggestionsBySpan(suggestions: readonly DocumentSuggestion[]): Map<string, DocumentSuggestion[]> {
  const lookup = new Map<string, DocumentSuggestion[]>();
  for (const suggestion of suggestions) {
    const entries = lookup.get(suggestion.span_id) ?? [];
    entries.push(suggestion);
    lookup.set(suggestion.span_id, entries);
  }
  return lookup;
}

export function suggestionLabel(type: DocumentSuggestion['type']): string {
  switch (type) {
    case 'transcription_correction': return 'Transcription';
    case 'person': return 'Person';
    case 'relationship': return 'Relationship';
    case 'location': return 'Location';
  }
}

export function canReviewInlineSuggestion(permission: Document['permission'], suggestion: DocumentSuggestion): boolean {
  return canUpdateTranscription(permission) &&
    suggestion.type === 'transcription_correction' && suggestion.state === 'proposed';
}

export function canUpdateTranscription(permission: Document['permission']): boolean {
  return permission === 'edit' || permission === 'own';
}

export function inlineSuggestionParts(
  content: string,
  suggestions: DocumentSuggestion[],
  showAll: boolean,
  activeId: string | null
): InlineSuggestionPart[] {
  const characters = Array.from(content);
  const candidates = suggestions.filter((suggestion) =>
    suggestion.type === 'transcription_correction' && suggestion.state === 'proposed' && suggestion.content_offset !== null &&
    suggestion.content_length !== null && suggestion.content_length > 0 &&
    suggestion.content_offset >= 0 && suggestion.content_offset + suggestion.content_length <= characters.length
  );
  const active = candidates.find((suggestion) => suggestion.id === activeId);
  const selected: DocumentSuggestion[] = [];
  const prioritize = showAll ? [active, ...candidates] : [active];
  for (const suggestion of prioritize) {
    if (!suggestion || selected.some((existing) => existing.id === suggestion.id)) continue;
    const start = suggestion.content_offset!;
    const end = start + suggestion.content_length!;
    if (selected.some((existing) => start < existing.content_offset! + existing.content_length! && end > existing.content_offset!)) continue;
    selected.push(suggestion);
  }
  selected.sort((left, right) => left.content_offset! - right.content_offset!);

  const parts: InlineSuggestionPart[] = [];
  let cursor = 0;
  for (const suggestion of selected) {
    const start = suggestion.content_offset!;
    const end = start + suggestion.content_length!;
    if (start > cursor) parts.push({ text: characters.slice(cursor, start).join('') });
    parts.push({ text: characters.slice(start, end).join(''), suggestion });
    cursor = end;
  }
  if (cursor < characters.length || parts.length === 0) parts.push({ text: characters.slice(cursor).join('') });
  return parts;
}

export type InlineDocumentPart = { text: string; correction?: DocumentSuggestion; personTags: DocumentSuggestion[] };

export function inlineDocumentParts(
  content: string,
  suggestions: DocumentSuggestion[],
  showCorrections: boolean,
  activeCorrectionId: string | null,
  showPersonTags: boolean
): InlineDocumentPart[] {
  const characters = Array.from(content);
  const correctionParts = inlineSuggestionParts(content, suggestions, showCorrections, activeCorrectionId)
    .filter((part): part is InlineSuggestionPart & { suggestion: DocumentSuggestion } => !!part.suggestion);
  const corrections = correctionParts.map((part) => ({ suggestion: part.suggestion, start: part.suggestion.content_offset!, end: part.suggestion.content_offset! + part.suggestion.content_length! }));
  const persons = showPersonTags ? suggestions.filter((item) => item.type === 'person' &&
    (item.state === 'proposed' || (item.state === 'accepted' && !!item.person_id)) &&
    item.content_offset !== null && item.content_length !== null && item.content_length > 0 &&
    item.content_offset >= 0 && item.content_offset + item.content_length <= characters.length
  ).map((suggestion) => ({ suggestion, start: suggestion.content_offset!, end: suggestion.content_offset! + suggestion.content_length! })) : [];

  const result: InlineDocumentPart[] = [];
  for (let offset = 0; offset < characters.length;) {
    const correction = corrections.find((item) => offset >= item.start && offset < item.end)?.suggestion;
    const personTags = persons.filter((item) => offset >= item.start && offset < item.end).map((item) => item.suggestion);
    const signature = `${correction?.id ?? ''}|${personTags.map((item) => item.id).join(',')}`;
    let end = offset + 1;
    while (end < characters.length) {
      const nextCorrection = corrections.find((item) => end >= item.start && end < item.end)?.suggestion;
      const nextPersons = persons.filter((item) => end >= item.start && end < item.end).map((item) => item.suggestion);
      if (`${nextCorrection?.id ?? ''}|${nextPersons.map((item) => item.id).join(',')}` !== signature) break;
      end++;
    }
    result.push({ text: characters.slice(offset, end).join(''), ...(correction ? { correction } : {}), personTags });
    offset = end;
  }
  return result.length ? result : [{ text: '', personTags: [] }];
}

export function selectedTextMatches(content: string, offset: number, text: string): boolean {
  const characters = Array.from(content);
  const selected = Array.from(text);
  return offset >= 0 && selected.length > 0 && selected.length <= 2000 &&
    offset + selected.length <= characters.length && characters.slice(offset, offset + selected.length).join('') === text;
}
