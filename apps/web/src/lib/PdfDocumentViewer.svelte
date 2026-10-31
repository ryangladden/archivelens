<script lang="ts">
  import { onMount, tick } from 'svelte';
  import type { DocumentSuggestion, PersonTagDraft, TranscriptionSpan } from './api.ts';
  import { pdfPersonDraft } from './pdf-person-selection.ts';
  import type { PersonMenuAnchor } from './person-menu-position.ts';
  import PdfPersonTagMenu from './PdfPersonTagMenu.svelte';
  import { canOpenPdfPersonHighlight, locatePdfMention, type PdfPersonMention } from './pdf-person-highlights.ts';
  import type { PDFDocumentLoadingTask } from 'pdfjs-dist';
  import type { EventBus as PDFEventBus, PDFViewer as PDFViewerAPI } from 'pdfjs-dist/web/pdf_viewer.mjs';
  import workerURL from 'pdfjs-dist/legacy/build/pdf.worker.min.mjs?url';
  import { isOutsideViewerPopup } from './viewer-popup.ts';
  import 'pdfjs-dist/legacy/web/pdf_viewer.css';
  import { clampPage, pageFromHash, pageHash, type PageLayout } from './viewer-pages.ts';

  export let url: string;
  export let mentions: PdfPersonMention[] = [];
  export let spans: TranscriptionSpan[] = [];
  export let normalizationVersionId = '';
  export let documentId = '';
  export let referenceId = '';
  export let referenceRequest = 0;
  export let canTag = false;
  export let onRefresh: () => Promise<void> = async () => {};

  let container: HTMLDivElement;
  let viewer: HTMLDivElement;
  let currentPage = 1;
  let pageCount = 0;
  let scale = 'page-width';
  let pageLayout: PageLayout = 'continuous';
  let zoomPercent = '100%';
  let loading = true;
  let error = '';
  let darkCanvas = false;
  let pdfViewer: PDFViewerAPI | null = null;
  let scrollModes: { PAGE: number; VERTICAL: number } | null = null;
  let loadingTask: PDFDocumentLoadingTask | null = null;
  let selectedMention: DocumentSuggestion | null = null;
  let selectedDraft: PersonTagDraft | null = null;
  let selectedAnchor: PersonMenuAnchor | null = null;
  let tagHint = '';
  let highlightedReferenceId = '';
  let lastNavigatedRequest = -1;

  $: if (viewer && referenceId && mentions && referenceRequest) void tick().then(() => requestAnimationFrame(scrollToReference));

  function scrollToReference() {
    if (!viewer || !referenceId || !pdfViewer) return;
    const reference = mentions.find((item) => item.suggestion.id === referenceId && item.suggestion.state === 'accepted');
    if (!reference) return;
    if (pdfViewer.currentPageNumber !== reference.pageNumber) { pdfViewer.currentPageNumber = reference.pageNumber; return; }
    const marker = [...viewer.querySelectorAll<HTMLElement>('[data-person-reference-id]')].find((element) => element.dataset.personReferenceId === referenceId);
    if (!marker) return;
    if (lastNavigatedRequest === referenceRequest) { marker.classList.add('reference-active'); return; }
    lastNavigatedRequest = referenceRequest;
    marker.scrollIntoView({ block: 'center', behavior: 'smooth' });
    highlightedReferenceId = referenceId;
    marker.classList.add('reference-active');
    const id = referenceId;
    setTimeout(() => { if (highlightedReferenceId === id) { highlightedReferenceId = ''; marker.classList.remove('reference-active'); } }, 3500);
  }

  function closePersonMenu() {
    selectedMention = null;
    selectedDraft = null;
    selectedAnchor = null;
  }

  function dismissPersonMenu(event: PointerEvent) {
    if ((selectedMention || selectedDraft) && isOutsideViewerPopup(event.composedPath())) closePersonMenu();
  }

  function capturePersonSelection(event: MouseEvent) {
    if (!canTag || !normalizationVersionId || !(event.target instanceof Element) || !event.target.closest('.textLayer')) return;
    const selection = window.getSelection();
    if (!selection || selection.isCollapsed || selection.rangeCount !== 1) return;
    const range = selection.getRangeAt(0);
    const layer = (node: Node) => (node instanceof Element ? node : node.parentElement)?.closest<HTMLElement>('.textLayer');
    const textLayer = layer(range.startContainer);
    if (!textLayer || textLayer !== layer(range.endContainer) || !viewer.contains(textLayer)) return;
    const page = textLayer.closest<HTMLElement>('.page');
    const pageNumber = Number(page?.dataset.pageNumber);
    const rect = range.getBoundingClientRect();
    const bounds = page?.getBoundingClientRect();
    if (!bounds || !rect.width || !rect.height || !Number.isInteger(pageNumber)) return;
    const point = { x: (rect.left + rect.width / 2 - bounds.left) / bounds.width, y: (rect.top + rect.height / 2 - bounds.top) / bounds.height };
    const draft = pdfPersonDraft(spans, normalizationVersionId, pageNumber, range.toString(), point);
    if (!draft) return;
    event.preventDefault();
    selectedDraft = draft;
    selectedMention = null;
    selectedAnchor = { left: rect.left, top: rect.top, right: rect.right, bottom: rect.bottom };
    tagHint = selectedDraft ? '' : 'This selection could not be matched to one PDF text line. Select one name within a line.';
  }

  function openMention(mention: PdfPersonMention, button: HTMLButtonElement) {
    if (!canOpenPdfPersonHighlight(mention.suggestion, canTag)) return;
    const anchor = button.getBoundingClientRect();
    selectedAnchor = { left: anchor.left, top: anchor.top, right: anchor.right, bottom: anchor.bottom };
    selectedDraft = null;
    selectedMention = mention.suggestion;
  }

  $: if (viewer && mentions) void tick().then(renderPersonHighlights);

  function renderPersonHighlights() {
    if (!viewer) return;
    viewer.querySelectorAll('.pdf-person-highlight-layer').forEach((layer) => layer.remove());
    for (const mention of mentions) {
      const page = [...viewer.querySelectorAll<HTMLElement>('.page')].find((element) => Number(element.dataset.pageNumber) === mention.pageNumber);
      const textLayer = page?.querySelector<HTMLElement>('.textLayer');
      if (!page || !textLayer) continue;
      const rects = locatePdfMention(page, textLayer, mention);
      if (!rects.length) continue;
      const layer = document.createElement('div');
      layer.className = 'pdf-person-highlight-layer';
      layer.style.cssText = 'position:absolute;inset:0;pointer-events:none;z-index:4';
      page.appendChild(layer);
      const bounds = page.getBoundingClientRect();
      for (const rect of rects) {
        const button = document.createElement('button');
        button.type = 'button';
        button.disabled = !canOpenPdfPersonHighlight(mention.suggestion, canTag);
        button.className = `pdf-person-highlight ${mention.suggestion.state === 'accepted' ? 'accepted' : 'pending'}`;
        if (mention.suggestion.state === 'accepted') button.dataset.personReferenceId = mention.suggestion.id;
        if (highlightedReferenceId === mention.suggestion.id) button.classList.add('reference-active');
        button.setAttribute('aria-label', mention.suggestion.state === 'accepted' ? `Tagged Person: ${mention.suggestion.original_text}` : `Tag ${mention.suggestion.original_text}`);
        button.title = mention.suggestion.state === 'accepted' ? `Tagged: ${mention.suggestion.original_text}` : `Tag ${mention.suggestion.original_text}`;
        button.style.cssText = `left:${rect.left - bounds.left}px;top:${rect.top - bounds.top}px;width:${rect.width}px;height:${rect.height}px`;
        button.onclick = () => openMention(mention, button);
        button.oncontextmenu = (event) => { if (button.disabled) return; event.preventDefault(); openMention(mention, button); };
        layer.appendChild(button);
      }
    }
    scrollToReference();
  }

  onMount(() => {
    let disposed = false;
    let eventBus: PDFEventBus | null = null;
    const handleHashChange = () => {
      const requested = pageFromHash(window.location.hash);
      if (pdfViewer && requested !== null && pageCount) goToPage(clampPage(requested, pageCount));
    };
    window.addEventListener('hashchange', handleHashChange);
    window.addEventListener('contextmenu', capturePersonSelection);
    window.addEventListener('pointerdown', dismissPersonMenu, true);
    container.addEventListener('scroll', closePersonMenu);
    void (async () => {
      try {
        // The viewer reads globalThis.pdfjsLib while its module is evaluated.
        const pdfjs = await import('pdfjs-dist/legacy/build/pdf.mjs');
        const controls = await import('pdfjs-dist/legacy/web/pdf_viewer.mjs');
        if (disposed) return;
        scrollModes = controls.ScrollMode;
        pdfjs.GlobalWorkerOptions.workerSrc = workerURL;
        eventBus = new controls.EventBus();
        const linkService = new controls.PDFLinkService({ eventBus });
        pdfViewer = new controls.PDFViewer({
          container,
          viewer,
          eventBus,
          linkService,
          annotationMode: 0,
          textLayerMode: 1,
          removePageBorders: false
        });
        linkService.setViewer(pdfViewer);
        eventBus.on('pagesinit', () => {
          if (!pdfViewer) return;
          pdfViewer.currentScaleValue = 'page-width';
          pageCount = pdfViewer.pagesCount;
          handleHashChange();
          currentPage = pdfViewer.currentPageNumber;
          loading = false;
        });
        eventBus.on('pagechanging', (event: { pageNumber: number }) => {
          closePersonMenu();
          currentPage = event.pageNumber;
          const next = pageHash(event.pageNumber);
          if (!loading && window.location.hash !== next) window.history.replaceState(window.history.state, '', `${window.location.pathname}${window.location.search}${next}`);
        });
        eventBus.on('scalechanging', (event: { scale: number }) => { closePersonMenu(); zoomPercent = `${Math.round(event.scale * 100)}%`; });
        eventBus.on('textlayerrendered', () => requestAnimationFrame(renderPersonHighlights));
        const task = pdfjs.getDocument({ url });
        loadingTask = task;
        const pdfDocument = await task.promise;
        if (disposed) {
          await task.destroy();
          return;
        }
        linkService.setDocument(pdfDocument);
        pdfViewer.setDocument(pdfDocument);
      } catch {
        if (!disposed) {
          error = 'The PDF could not be opened. Please try again later.';
          loading = false;
        }
      }
    })();
    return () => {
      disposed = true;
      window.removeEventListener('hashchange', handleHashChange);
      window.removeEventListener('contextmenu', capturePersonSelection);
      window.removeEventListener('pointerdown', dismissPersonMenu, true);
      container.removeEventListener('scroll', closePersonMenu);
      pdfViewer?.setDocument(null);
      void loadingTask?.destroy();
      pdfViewer = null;
      loadingTask = null;
    };
  });

  function goToPage(pageNumber: number) {
    if (pdfViewer && pageNumber >= 1 && pageNumber <= pageCount) pdfViewer.currentPageNumber = pageNumber;
  }
  function zoom(delta: number) {
    if (!pdfViewer) return;
    const current = typeof pdfViewer.currentScale === 'number' ? pdfViewer.currentScale : 1;
    scale = String(Math.min(3, Math.max(.5, current + delta)));
    pdfViewer.currentScaleValue = scale;
  }
  function fitWidth() {
    if (!pdfViewer) return;
    scale = 'page-width';
    pdfViewer.currentScaleValue = scale;
  }
  function setPageLayout(layout: PageLayout) {
    if (!pdfViewer || !scrollModes || pageLayout === layout) return;
    pageLayout = layout;
    pdfViewer.scrollMode = layout === 'paged' ? scrollModes.PAGE : scrollModes.VERTICAL;
  }
</script>

<section class:dark-canvas={darkCanvas} class="pdf-document-viewer" aria-label="PDF document viewer">
  <div class="pdf-toolbar" aria-label="PDF viewing controls">
    <div class="pdf-control-group">
      <button type="button" aria-label="Previous page" title="Previous page" disabled={currentPage <= 1} onclick={() => goToPage(currentPage - 1)}>‹</button>
      <span class="page-counter" aria-live="polite">{pageCount ? `${currentPage} / ${pageCount}` : '— / —'}</span>
      <button type="button" aria-label="Next page" title="Next page" disabled={!pageCount || currentPage >= pageCount} onclick={() => goToPage(currentPage + 1)}>›</button>
    </div>
    <div class="pdf-control-group">
      <button type="button" aria-label="Zoom out" title="Zoom out" onclick={() => zoom(-.15)}>−</button>
      <span class="zoom-counter" aria-live="polite">{zoomPercent}</span>
      <button type="button" aria-label="Zoom in" title="Zoom in" onclick={() => zoom(.15)}>+</button>
      <button type="button" onclick={fitWidth}>Fit width</button>
    </div>
    <div class="pdf-control-group" aria-label="Page layout">
      <button type="button" class:active={pageLayout === 'paged'} aria-pressed={pageLayout === 'paged'} onclick={() => setPageLayout('paged')}>Pages</button>
      <button type="button" class:active={pageLayout === 'continuous'} aria-pressed={pageLayout === 'continuous'} onclick={() => setPageLayout('continuous')}>Continuous</button>
    </div>
    <button class:active={darkCanvas} type="button" aria-label={`Switch to ${darkCanvas ? 'light' : 'dark'} canvas`} aria-pressed={darkCanvas} onclick={() => darkCanvas = !darkCanvas}>{darkCanvas ? 'Light canvas' : 'Dark canvas'}</button>
  </div>
  {#if loading}<p class="pdf-status muted">Loading PDF…</p>{:else if error}<p class="pdf-status form-message error" role="alert">{error}</p>{/if}
  {#if tagHint}<p class="pdf-tag-hint" role="status">{tagHint} <button type="button" aria-label="Dismiss selection message" onclick={() => tagHint = ''}>×</button></p>{/if}
  {#if (selectedMention || selectedDraft) && (canTag || selectedMention?.state === 'accepted')}<PdfPersonTagMenu suggestion={selectedMention ?? undefined} draft={selectedDraft ?? undefined} anchor={selectedAnchor ?? undefined} {documentId} {onRefresh} onClose={() => { closePersonMenu(); window.getSelection()?.removeAllRanges(); }} />{/if}
  <div bind:this={container} class="pdfjs-container" aria-label="PDF pages">
    <div bind:this={viewer} class="pdfjs-viewer pdfViewer"></div>
  </div>
</section>

<style>
  :global(:root) { color-scheme: light; }
  :global(:root[data-theme="dark"]) { color-scheme: dark; }
  .pdf-document-viewer { position: relative; min-height: 0; height: 100%; border: 1px solid var(--line); border-radius: 1rem; overflow: hidden; background: #d5d7d3; }
  .pdf-toolbar { position: absolute; z-index: 5; inset: 0 0 auto; display: flex; justify-content: center; align-items: center; gap: .6rem; padding: .55rem .75rem; background: var(--paper); border-bottom: 1px solid var(--line); color: var(--ink); }
  .pdf-control-group { display: inline-flex; align-items: center; gap: .3rem; }
  .pdf-toolbar button { min-width: 2.25rem; min-height: 2.1rem; padding: .35rem .65rem; border: 1px solid var(--line); border-radius: .5rem; color: var(--ink); background: var(--paper); }
  .pdf-toolbar button:hover, .pdf-toolbar button.active { background: var(--cream); }
  .pdf-toolbar button:disabled { opacity: .45; }
  .page-counter { min-width: 3.8rem; text-align: center; font-variant-numeric: tabular-nums; font-size: .85rem; }
  .zoom-counter { min-width: 2.8rem; text-align: center; font-variant-numeric: tabular-nums; font-size: .85rem; }
  .pdfjs-container { position: absolute; inset: 3.25rem 0 0; overflow: auto; }
  .pdfjs-viewer { position: relative; }
  .pdf-tag-hint { position: absolute; z-index: 7; top: 4rem; left: 1rem; max-width: 23rem; padding: .6rem; border-radius: .5rem; background: var(--paper); color: var(--ink); }
  .pdf-status { position: absolute; z-index: 6; left: 50%; top: 4rem; transform: translateX(-50%); padding: .6rem 1rem; border-radius: .5rem; background: var(--paper); }
  .dark-canvas { background: #171b18; }
  :global(.pdfjs-viewer .page) { margin: 1rem auto; border: 0; }
  :global(.pdf-person-highlight) { position: absolute; display: block; border: 0; padding: 0; pointer-events: auto; cursor: pointer; }
  :global(.pdf-person-highlight.pending) { background: rgba(242,150,55,.35); box-shadow: inset 0 -2px #df7d18; }
  :global(.pdf-person-highlight.accepted) { background: rgba(63,133,224,.25); box-shadow: inset 0 -2px #2870c7; }
  :global(.pdf-person-highlight.reference-active) { outline: 3px solid #2870c7; outline-offset: 2px; }
  :global(.pdf-person-highlight:disabled) { pointer-events: none; cursor: default; }
  :global(.pdf-person-highlight:focus-visible) { outline: 2px solid var(--forest-light); outline-offset: 2px; }
  :global(.dark-canvas .pdfjs-container) { background: #171b18; }
  @media (max-width: 650px) {
    .pdf-toolbar { flex-wrap: wrap; justify-content: space-around; gap: .3rem; }
    .pdfjs-container { inset-block-start: 5.4rem; }
    .pdf-document-viewer { height: 100%; min-height: 0; }
  }
</style>
