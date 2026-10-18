import type { TranscriptionSpan } from './api.ts';

export function recoveredPolygonPoints(sourceGeometry: unknown): string | null {
  if (!sourceGeometry || typeof sourceGeometry !== 'object' || Array.isArray(sourceGeometry)
    || !('unit' in sourceGeometry) || sourceGeometry.unit !== 'relative'
    || !('points' in sourceGeometry) || !Array.isArray(sourceGeometry.points)) return null;

  const points = sourceGeometry.points;
  if (points.length !== 4 || points.some((point) => !Array.isArray(point) || point.length !== 2
    || point.some((value: unknown) => typeof value !== 'number' || value < 0 || value > 1))) return null;

  return points.map((point) => `${point[0] * 100},${point[1] * 100}`).join(' ');
}

export function orderedLineCorners(points: [number, number][]): [number, number][] {
  if (points.length !== 4) return points;
  const center = points.reduce((sum, point) => [sum[0] + point[0] / 4, sum[1] + point[1] / 4], [0, 0]);
  const sorted = [...points].sort((a, b) => Math.atan2(a[1] - center[1], a[0] - center[0]) - Math.atan2(b[1] - center[1], b[0] - center[0]));
  const start = sorted.reduce((best, point, index) => point[0] + point[1] < sorted[best][0] + sorted[best][1] ? index : best, 0);
  return [...sorted.slice(start), ...sorted.slice(0, start)];
}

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
