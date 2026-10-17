export function boundingBoxStyle(sourceGeometry: unknown, width: number, height: number, extraRight = 0): string {
  const relative = sourceGeometry !== null && typeof sourceGeometry === 'object' && !Array.isArray(sourceGeometry)
    && 'unit' in sourceGeometry && sourceGeometry.unit === 'relative'
    && 'points' in sourceGeometry && Array.isArray(sourceGeometry.points);
  const sourcePoints = relative && sourceGeometry && typeof sourceGeometry === 'object' && 'points' in sourceGeometry
    ? sourceGeometry.points : sourceGeometry;
  if (!Array.isArray(sourcePoints) || width <= 0 || height <= 0) return '';
  const points = sourcePoints.filter((point): point is number[] =>
    Array.isArray(point) && point.length >= 2 && Number.isFinite(point[0]) && Number.isFinite(point[1])
  );
  if (!points.length) return '';
  const xs = points.map((point) => relative ? point[0] * width : point[0]);
  const ys = points.map((point) => relative ? point[1] * height : point[1]);
  const left = Math.max(0, Math.min(...xs));
  const top = Math.max(0, Math.min(...ys));
  const right = Math.min(width, Math.max(...xs) + width * extraRight);
  const bottom = Math.min(height, Math.max(...ys));
  return `left:${left / width * 100}%;top:${top / height * 100}%;width:${Math.max(0, right - left) / width * 100}%;height:${Math.max(0, bottom - top) / height * 100}%;`;
}
