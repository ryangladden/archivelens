import type { TranscriptionSpan } from './api.ts';

function lineCenterY(span: TranscriptionSpan, estimatedHeight: number): number | null {
  const geometry = span.source_geometry;
  if (geometry && typeof geometry === 'object' && !Array.isArray(geometry)
    && 'unit' in geometry && geometry.unit === 'relative'
    && 'points' in geometry && Array.isArray(geometry.points)) {
    const points = geometry.points as number[][];
    return points.length ? points.reduce((sum, point) => sum + point[1], 0) / points.length : null;
  }
  if (!Array.isArray(geometry) || !geometry.length) return null;
  const points = geometry as number[][];
  return points.reduce((sum, point) => sum + point[1], 0) / points.length / estimatedHeight;
}

export function suggestedLineAnchor(spans: TranscriptionSpan[], points: [number, number][],
  sourceHeight: number, previewHeight: number): string {
  if (points.length !== 4) return '';
  const sourceY = spans.flatMap((span) => Array.isArray(span.source_geometry)
    ? (span.source_geometry as number[][]).map((point) => point[1]) : []);
  const estimatedHeight = Math.max(sourceHeight || previewHeight, ...sourceY, 1);
  const targetY = points.reduce((sum, point) => sum + point[1], 0) / points.length;
  let anchor = '';
  for (const span of spans) {
    const center = lineCenterY(span, estimatedHeight);
    if (center !== null && center < targetY) anchor = span.id;
  }
  return anchor;
}
