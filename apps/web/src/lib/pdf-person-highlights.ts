import type { DocumentSuggestion, TranscriptionSpan } from './api.ts';

export type PdfPersonMention = { suggestion: DocumentSuggestion; pageNumber: number; line: string; geometry: unknown };

export function canOpenPdfPersonHighlight(suggestion: DocumentSuggestion, canTag: boolean): boolean {
  return suggestion.type === 'person' && (suggestion.state === 'accepted' ? !!suggestion.person_id : suggestion.state === 'proposed' && canTag);
}

export function pdfPersonMentions(spans: TranscriptionSpan[], suggestions: DocumentSuggestion[]): PdfPersonMention[] {
  const byId = new Map(spans.map((span) => [span.id, span]));
  return suggestions.flatMap((suggestion) => {
    const span = byId.get(suggestion.span_id);
    if (!span || suggestion.type !== 'person' ||
        suggestion.state === 'rejected' ||
        (suggestion.source !== 'user' && (suggestion.source_offset === null || suggestion.source_length === null || suggestion.source_offset < 0 || suggestion.source_length < 1 ||
          Array.from(span.original_transcription).slice(suggestion.source_offset, suggestion.source_offset + suggestion.source_length).join('') !== suggestion.original_text)) ||
        (suggestion.source === 'user' && (suggestion.state !== 'accepted' || suggestion.content_offset === null ||
          Array.from(span.normalized_content ?? span.content).slice(suggestion.content_offset, suggestion.content_offset + (suggestion.content_length ?? 0)).join('') !== suggestion.original_text)) ||
        span.original_transcription.indexOf(suggestion.original_text) !== span.original_transcription.lastIndexOf(suggestion.original_text)) return [];
    return [{ suggestion, pageNumber: span.page_number, line: span.original_transcription, geometry: span.source_geometry }];
  });
}

// PDF.js owns the text layer. Match an exact occurrence in that layer and use the
// PDFium line position to disambiguate repeated names on the same page. If the
// extractors disagree we do not guess at a location.
export function locatePdfMention(page: HTMLElement, textLayer: HTMLElement, mention: PdfPersonMention): DOMRect[] {
  const walker = document.createTreeWalker(textLayer, NodeFilter.SHOW_TEXT);
  const nodes: Text[] = [];
  let node: Node | null;
  while ((node = walker.nextNode())) if (node instanceof Text) nodes.push(node);
  const text = nodes.map((item) => item.data).join('');
  const needle = mention.suggestion.original_text;
  const geometry = mention.geometry;
  if (!Array.isArray(geometry) || geometry.length !== 4 || !geometry.every((point) => Array.isArray(point) && point.length === 2 && point.every((value) => typeof value === 'number' && Number.isFinite(value) && value >= 0 && value <= 1))) return [];
  const lineY = (geometry[0][1] + geometry[2][1]) / 2;
  const pageBounds = page.getBoundingClientRect();
  let best: { distance: number; rects: DOMRect[] } | null = null;
  for (let start = text.indexOf(needle); start >= 0; start = text.indexOf(needle, start + 1)) {
    let position = 0;
    let first: { node: Text; offset: number } | null = null;
    let last: { node: Text; offset: number } | null = null;
    for (const item of nodes) {
      if (first === null && start >= position && start < position + item.length) first = { node: item, offset: start - position };
      const end = start + needle.length;
      if (end > position && end <= position + item.length) { last = { node: item, offset: end - position }; break; }
      position += item.length;
    }
    if (!first || !last) continue;
    const range = document.createRange();
    range.setStart(first.node, first.offset);
    range.setEnd(last.node, last.offset);
    const rects = [...range.getClientRects()].filter((rect) => rect.width > 0 && rect.height > 0);
    if (!rects.length) continue;
    const distance = Math.abs((rects[0].top + rects[0].height / 2 - pageBounds.top) / pageBounds.height - lineY);
    if (!best || distance < best.distance) best = { distance, rects };
  }
  return best && best.distance < .08 ? best.rects : [];
}
