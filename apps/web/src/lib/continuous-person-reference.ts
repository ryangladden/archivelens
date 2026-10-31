import type { DocumentSuggestion, TranscriptionSpan } from './api.ts';

// The HTML view has no span identifiers. Navigate only when the entire current
// normalized span occurs exactly once in the DOM text; never guess among names.
export function continuousReferenceRange(text: string, span: TranscriptionSpan, suggestion: DocumentSuggestion): { start: number; end: number } | null {
  return suggestion.state === 'accepted' ? continuousSuggestionRange(text, span, suggestion) : null;
}

export function continuousSuggestionRange(text: string, span: TranscriptionSpan, suggestion: DocumentSuggestion): { start: number; end: number } | null {
  if (suggestion.type !== 'person' || (suggestion.state !== 'accepted' && suggestion.state !== 'proposed') || suggestion.span_id !== span.id ||
      suggestion.content_offset === null || suggestion.content_length === null || suggestion.content_length < 1) return null;
  const content = span.normalized_content ?? span.content;
  const start = text.indexOf(content);
  if (!content || start < 0 || text.indexOf(content, start + 1) !== -1) return null;
  const runes = Array.from(content);
  if (suggestion.content_offset < 0 || suggestion.content_offset + suggestion.content_length > runes.length) return null;
  const prefix = runes.slice(0, suggestion.content_offset).join('');
  const selected = runes.slice(suggestion.content_offset, suggestion.content_offset + suggestion.content_length).join('');
  if (!selected || (suggestion.source === 'user' && selected !== suggestion.original_text)) return null;
  return { start: start + prefix.length, end: start + prefix.length + selected.length };
}
