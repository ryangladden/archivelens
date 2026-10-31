import type { DocumentSuggestion, TranscriptionSpan } from './api.ts';
import { selectedTextMatches, type CorrectionDraft } from './document-suggestions.ts';

// Use the current normalized span rather than trusting the text rendered in a
// highlight or an old browser selection. The API rechecks the anchor on save.
export function personHighlightDraft(suggestion: DocumentSuggestion, span: TranscriptionSpan): CorrectionDraft | null {
  if (suggestion.type !== 'person' || !['proposed', 'accepted'].includes(suggestion.state) ||
      suggestion.span_id !== span.id || suggestion.content_offset === null || suggestion.content_length === null ||
      suggestion.content_length < 1 || suggestion.content_length > 200) return null;
  const content = span.normalized_content ?? span.content;
  const text = Array.from(content).slice(suggestion.content_offset, suggestion.content_offset + suggestion.content_length).join('');
  if (!selectedTextMatches(content, suggestion.content_offset, text) || Array.from(text).length !== suggestion.content_length ||
      !text.trim() || (suggestion.source === 'user' && text !== suggestion.original_text)) return null;
  return { spanId: span.id, offset: suggestion.content_offset, originalText: text };
}
