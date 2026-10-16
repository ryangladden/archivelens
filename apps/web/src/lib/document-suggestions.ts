import type { Document, DocumentSuggestion } from './api.ts';

export type InlineSuggestionPart = { text: string; suggestion?: DocumentSuggestion };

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
    suggestion.state === 'proposed' && suggestion.content_offset !== null &&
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

export function selectedTextMatches(content: string, offset: number, text: string): boolean {
  const characters = Array.from(content);
  const selected = Array.from(text);
  return offset >= 0 && selected.length > 0 && selected.length <= 2000 &&
    offset + selected.length <= characters.length && characters.slice(offset, offset + selected.length).join('') === text;
}
