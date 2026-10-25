// Search/navigation IDs can come from URL parameters. Compare data attributes
// as values instead of interpolating an untrusted ID into a CSS selector.
export type ViewerMarkerAttribute = 'span-id' | 'person-reference-id' | 'suggestion-id';

export function findViewerMarker(
  root: ParentNode | null | undefined,
  attribute: ViewerMarkerAttribute,
  id: string
): HTMLElement | null {
  if (!root || !id) return null;
  for (const element of root.querySelectorAll<HTMLElement>(`[data-${attribute}]`)) {
    if (element.getAttribute(`data-${attribute}`) === id) return element;
  }
  return null;
}
