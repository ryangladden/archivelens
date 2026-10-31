export type PersonMenuAnchor = { left: number; top: number; right: number; bottom: number };

// Work in viewport coordinates: PDF pages and OCR transcription can scroll inside
// independent panes, while typed text can live inside an iframe.
export function personMenuPosition(anchor: PersonMenuAnchor, viewport: { width: number; height: number }, menuHeight = 320) {
  const gap = 8;
  const margin = 8;
  const width = Math.min(336, Math.max(0, viewport.width - margin * 2));
  const height = Math.max(0, viewport.height - margin * 2);
  const left = Math.max(margin, Math.min(anchor.left, viewport.width - width - margin));
  const below = viewport.height - anchor.bottom - gap - margin;
  const above = anchor.top - gap - margin;
  const useAbove = below < menuHeight && above > below;
  const maxHeight = Math.max(0, Math.min(height, useAbove ? above : below));
  const top = useAbove
    ? Math.max(margin, anchor.top - gap - Math.min(menuHeight, maxHeight))
    : Math.max(margin, Math.min(anchor.bottom + gap, viewport.height - margin));
  return { left, top, width, maxHeight };
}
