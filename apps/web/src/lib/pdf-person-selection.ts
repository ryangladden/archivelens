import type { PersonTagDraft, TranscriptionSpan } from './api.ts';

// PDF.js text is only an interaction surface. The persisted anchor must refer to
// the current, exact normalized span and a unique occurrence of the PDFium line.
export function pdfPersonDraft(
  spans: TranscriptionSpan[], normalizationVersionId: string, pageNumber: number,
  text: string, point: { x: number; y: number }
): PersonTagDraft | null {
  if (!normalizationVersionId || !text.trim() || text !== text.trim() || /[\r\n]/u.test(text) || Array.from(text).length > 200) return null;
  const candidates = spans.filter((span) => span.page_number === pageNumber).flatMap((span) => {
    const source = span.original_transcription;
    const content = span.normalized_content ?? span.content;
    if (source.indexOf(text) < 0 || source.indexOf(text) !== source.lastIndexOf(text) ||
        content.indexOf(text) < 0 || content.indexOf(text) !== content.lastIndexOf(text)) return [];
    const polygon = span.source_geometry;
    if (!Array.isArray(polygon) || polygon.length !== 4 || !polygon.every((pair) => Array.isArray(pair) && pair.length === 2 && pair.every((v) => typeof v === 'number' && Number.isFinite(v) && v >= 0 && v <= 1))) return [];
    const x1 = Math.min(...polygon.map((pair) => pair[0] as number));
    const x2 = Math.max(...polygon.map((pair) => pair[0] as number));
    const y1 = Math.min(...polygon.map((pair) => pair[1] as number));
    const y2 = Math.max(...polygon.map((pair) => pair[1] as number));
    const distance = Math.hypot(Math.max(x1 - point.x, 0, point.x - x2), Math.max(y1 - point.y, 0, point.y - y2));
    return [{ span, distance, offset: Array.from(content.slice(0, content.indexOf(text))).length }];
  }).sort((a, b) => a.distance - b.distance);
  if (!candidates.length || candidates[0].distance > .03 || (candidates[1] && candidates[1].distance - candidates[0].distance < .015)) return null;
  return { normalization_version_id: normalizationVersionId, span_id: candidates[0].span.id, content_offset: candidates[0].offset, original_text: text };
}
