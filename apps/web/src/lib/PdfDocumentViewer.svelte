<script lang="ts">
  import { onMount } from 'svelte';
  import type { PDFDocumentLoadingTask } from 'pdfjs-dist';
  import type { EventBus as PDFEventBus, PDFViewer as PDFViewerAPI } from 'pdfjs-dist/web/pdf_viewer.mjs';
  import workerURL from 'pdfjs-dist/legacy/build/pdf.worker.min.mjs?url';
  import 'pdfjs-dist/legacy/web/pdf_viewer.css';

  export let url: string;

  let container: HTMLDivElement;
  let viewer: HTMLDivElement;
  let currentPage = 1;
  let pageCount = 0;
  let scale = 'page-width';
  let zoomPercent = '100%';
  let loading = true;
  let error = '';
  let darkCanvas = false;
  let pdfViewer: PDFViewerAPI | null = null;
  let loadingTask: PDFDocumentLoadingTask | null = null;

  onMount(() => {
    let disposed = false;
    let eventBus: PDFEventBus | null = null;
    void (async () => {
      try {
        // The viewer reads globalThis.pdfjsLib while its module is evaluated.
        const pdfjs = await import('pdfjs-dist/legacy/build/pdf.mjs');
        const controls = await import('pdfjs-dist/legacy/web/pdf_viewer.mjs');
        if (disposed) return;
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
          currentPage = pdfViewer.currentPageNumber;
          loading = false;
        });
        eventBus.on('pagechanging', (event: { pageNumber: number }) => currentPage = event.pageNumber);
        eventBus.on('scalechanging', (event: { scale: number }) => zoomPercent = `${Math.round(event.scale * 100)}%`);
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
      <button type="button" onclick={fitWidth}>Fit width</button>
      <button type="button" aria-label="Zoom in" title="Zoom in" onclick={() => zoom(.15)}>+</button>
    </div>
    <button class:active={darkCanvas} type="button" aria-label={`Switch to ${darkCanvas ? 'light' : 'dark'} canvas`} aria-pressed={darkCanvas} onclick={() => darkCanvas = !darkCanvas}>{darkCanvas ? 'Light canvas' : 'Dark canvas'}</button>
  </div>
  {#if loading}<p class="pdf-status muted">Loading PDF…</p>{:else if error}<p class="pdf-status form-message error" role="alert">{error}</p>{/if}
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
  .pdf-status { position: absolute; z-index: 6; left: 50%; top: 4rem; transform: translateX(-50%); padding: .6rem 1rem; border-radius: .5rem; background: var(--paper); }
  .dark-canvas { background: #171b18; }
  :global(.pdfjs-viewer .page) { margin: 1rem auto; border: 0; }
  :global(.dark-canvas .pdfjs-container) { background: #171b18; }
  @media (max-width: 650px) {
    .pdf-toolbar { flex-wrap: wrap; justify-content: space-around; gap: .3rem; }
    .pdfjs-container { inset-block-start: 5.4rem; }
    .pdf-document-viewer { height: 100%; min-height: 0; }
  }
</style>
