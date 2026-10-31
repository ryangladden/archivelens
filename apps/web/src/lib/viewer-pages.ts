export type PageLayout = 'paged' | 'continuous';
export type PageSize = { width: number; height: number };

export function pageAspect(
  pageNumber: number,
  selectedPage: number,
  sizes: Readonly<Record<number, PageSize>>,
  previewSize: PageSize
): string {
  const size = sizes[pageNumber] ?? sizes[selectedPage] ?? {
    width: previewSize.width || 3, height: previewSize.height || 4
  };
  return `${size.width} / ${size.height}`;
}

export function pageFromHash(hash: string): number | null {
  const named = /^#page=([1-9]\d*)$/.exec(hash);
  if (named) {
    const page = Number(named[1]);
    return Number.isSafeInteger(page) ? page : null;
  }
  const zeroBased = /^#(0|[1-9]\d*)$/.exec(hash);
  if (!zeroBased) return null;
  const page = Number(zeroBased[1]) + 1;
  return Number.isSafeInteger(page) ? page : null;
}

// Track the page near the middle of the reading area, rather than waiting until
// the previous page has completely scrolled out of view.
export function pageAtViewportAnchor(
  pages: ReadonlyArray<{ pageNumber: number; top: number }>,
  viewportTop: number,
  viewportHeight: number
): number | null {
  if (!pages.length) return null;
  const anchor = viewportTop + Math.max(0, viewportHeight) * 0.45;
  return pages.findLast((item) => item.top <= anchor)?.pageNumber ?? pages[0].pageNumber;
}

export function pageHash(pageNumber: number): string {
  return `#page=${pageNumber}`;
}

export function clampPage(pageNumber: number, pageCount: number): number {
  return Math.min(pageCount, Math.max(1, pageNumber));
}
