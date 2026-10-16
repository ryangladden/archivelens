<script lang="ts">
  import { onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import AppShell from '#lib/AppShell.svelte';
  import PdfDocumentViewer from '#lib/PdfDocumentViewer.svelte';
  import ContinuousDocumentViewer from '#lib/ContinuousDocumentViewer.svelte';
  import { ApiError, currentUser, formatApiError, getArtifact, getDocument, getDocumentPages, getDocumentProcessing, getDocumentSuggestions, getTranscription, type Document, type DocumentJob, type DocumentSuggestion, type Transcription, type User } from '#lib/api.ts';

  let user: User | null = null;
  let document: Document | null = null;
  let transcription: Transcription | null = null;
  let suggestions: DocumentSuggestion[] = [];
  let processingJobs: DocumentJob[] = [];
  let processingLookupError = '';
  let previewUrl = '';
  let pdfUrl = '';
  let continuousHtmlUrl = '';
  let previewPages: {page_number:number;url:string}[] = [];
  let selectedPage = 1;
  let previewNaturalWidth = 0;
  let previewNaturalHeight = 0;
  let sourceNaturalWidth = 0;
  let sourceNaturalHeight = 0;
  let loading = true;
  let error = '';
  let sessionLoading = true;
  let sessionError = '';
  let previewError = '';
  let originalSourceError = '';
  let transcriptionError = '';
  let suggestionsError = '';
  let mode: 'original' | 'transcription' | 'both' = 'both';
  let metadataOpen = true;
  let hovered: number | null = null;
  let scrollLocked = true;
  let originalZoom = 1;
  let transcriptionFontSize = 1;
  let originalScroller: HTMLDivElement;
  let transcriptionScroller: HTMLDivElement;
  let synchronizingScroll = false;

  onMount(() => {
    scrollLocked = localStorage.getItem('archivelens.viewer-scroll-lock') !== 'unlocked';
    const rememberedFontSize = Number(localStorage.getItem('archivelens.transcription-font-size'));
    if (rememberedFontSize >= .75 && rememberedFontSize <= 1.75) transcriptionFontSize = rememberedFontSize;
    void loadViewer();
  });

  async function loadViewer() {
    sessionLoading = true;
    sessionError = '';
    originalSourceError = '';
    sourceNaturalWidth = 0;
    sourceNaturalHeight = 0;
    try {
      const sessionUser = await currentUser();
      if (!sessionUser) { await goto('/'); return; }
      user = sessionUser;
    } catch (reason) {
      sessionError = formatApiError(reason, 'The document viewer could not be opened.');
    } finally { sessionLoading = false; }
    if (!user) return;

    const id = page.params.id;
    if (!id) { error = 'That document could not be found.'; loading = false; return; }

    try {
      document = await getDocument(id);
      if ([document.artifact_processing_state, document.transcription_processing_state, document.normalization_processing_state, document.segmentation_processing_state].includes('failed')) {
        processingJobs = (await getDocumentProcessing(id).catch((reason: unknown) => {
          processingLookupError = formatApiError(reason, 'Job details could not be loaded.');
          return { items: [] };
        })).items;
      }
      if (document.artifact_processing_state === 'succeeded') {
        const [pages, source] = await Promise.all([
          getDocumentPages(id).catch((reason: unknown) => {
            previewError = formatApiError(reason, 'The document preview could not be loaded.');
            return null;
          }),
          getArtifact(id, 'original').catch((reason: unknown) => {
            if (!(reason instanceof ApiError && reason.status === 404)) {
              originalSourceError = formatApiError(reason, 'The original file could not be checked.');
            }
            return null;
          })
        ]);
        if (pages?.items.length) {
          previewPages = pages.items;
          previewUrl = pages.items[0].url;
          await measurePreview(previewUrl);
        } else if (pages?.items.length === 0) {
          const continuous = await getArtifact(id, 'continuous_html').catch((reason: unknown) => {
            if (!(reason instanceof ApiError && reason.status === 404)) previewError = formatApiError(reason, 'The document text could not be loaded.');
            return null;
          });
          continuousHtmlUrl = continuous?.url ?? '';
          if (!continuousHtmlUrl && !previewError) {
            const pdf = await getArtifact(id, 'pdf').catch((reason: unknown) => {
              if (!(reason instanceof ApiError && reason.status === 404)) previewError = formatApiError(reason, 'The PDF could not be loaded.');
              return null;
            });
            pdfUrl = pdf?.url ?? '';
          }
        }
        // PDF, typed, TIFF, and HEIF originals are rendered through derived previews.
        // Their original bytes are not necessarily browser-decodable images.
        if (source && ['image/jpeg', 'image/png', 'image/webp'].includes(document.declared_mime_type)) {
          await measureSource(source.url, id);
        }
        if (document.transcription_processing_state === 'succeeded') {
          transcription = await getTranscription(id).catch((reason: unknown) => {
            transcriptionError = formatApiError(reason, 'The transcription could not be loaded.');
            return null;
          });
          if (document.normalization_processing_state === 'succeeded') {
            suggestions = (await getDocumentSuggestions(id).catch((reason: unknown) => {
              suggestionsError = formatApiError(reason, 'Suggestions could not be loaded.');
              return { items: [] };
            })).items;
          }
        }
      }
    } catch (reason) {
      error = formatApiError(reason, 'The document could not be loaded.');
    } finally {
      loading = false;
    }
  }

  function measurePreview(url: string): Promise<void> {
    return new Promise((resolve) => {
      const image = new Image();
      image.onload = () => {
        previewNaturalWidth = image.naturalWidth;
        previewNaturalHeight = image.naturalHeight;
        resolve();
      };
      image.onerror = () => {
        if (previewUrl === url) previewError = `The preview image could not be loaded. ${failureReference('artifacts')}`;
        resolve();
      };
      image.src = url;
    });
  }

  function measureSource(url: string, documentId: string): Promise<void> {
    return new Promise((resolve) => {
      const image = new Image();
      image.onload = () => {
        sourceNaturalWidth = image.naturalWidth;
        sourceNaturalHeight = image.naturalHeight;
        resolve();
      };
      image.onerror = () => {
        originalSourceError = `The original image could not be loaded. Give the administrator document ID ${documentId}.`;
        resolve();
      };
      image.src = url;
    });
  }

  function previewLoaded(event: Event) {
    const image = event.currentTarget as HTMLImageElement;
    previewNaturalWidth = image.naturalWidth;
    previewNaturalHeight = image.naturalHeight;
  }
  function previewFailed() { previewError = `The preview image could not be loaded. ${failureReference('artifacts')}`; }
  async function showPage(pageNumber:number) { const item=previewPages.find((candidate)=>candidate.page_number===pageNumber); if(!item)return; selectedPage=pageNumber;previewError='';previewUrl=item.url;previewNaturalWidth=0;previewNaturalHeight=0;hovered=null;await measurePreview(item.url);originalScroller?.scrollTo(0,0);transcriptionScroller?.scrollTo(0,0); }

  function geometry(span: { source_geometry?: unknown }) {
    let width = sourceNaturalWidth || previewNaturalWidth;
    let height = sourceNaturalHeight || previewNaturalHeight;
    if (sourceNaturalWidth && previewNaturalWidth) {
      const previewRatio = previewNaturalWidth / previewNaturalHeight;
      const sourceRatio = sourceNaturalWidth / sourceNaturalHeight;
      const rotatedRatio = sourceNaturalHeight / sourceNaturalWidth;
      if (Math.abs(rotatedRatio - previewRatio) < Math.abs(sourceRatio - previewRatio)) {
        width = sourceNaturalHeight;
        height = sourceNaturalWidth;
      }
    }
    if (!Array.isArray(span.source_geometry) || !width || !height) return '';
    const points = span.source_geometry.filter((point): point is number[] =>
      Array.isArray(point) && point.length >= 2 && typeof point[0] === 'number' && typeof point[1] === 'number'
    );
    if (!points.length) return '';
    const xs = points.map((point) => point[0]);
    const ys = points.map((point) => point[1]);
    const left = Math.max(0, Math.min(...xs));
    const top = Math.max(0, Math.min(...ys));
    const right = Math.min(width, Math.max(...xs));
    const bottom = Math.min(height, Math.max(...ys));
    return `left:${left / width * 100}%;top:${top / height * 100}%;width:${Math.max(0, right - left) / width * 100}%;height:${Math.max(0, bottom - top) / height * 100}%;`;
  }

  function hover(value: number | null) { hovered = mode === 'both' ? value : null; }
  function setScrollLock(locked: boolean) {
    scrollLocked = locked;
    localStorage.setItem('archivelens.viewer-scroll-lock', locked ? 'locked' : 'unlocked');
    if (locked) synchronizeScroll(originalScroller, transcriptionScroller);
  }
  function setOriginalZoom(value: number) {
    originalZoom = Math.min(2.5, Math.max(1, value));
  }
  function setTranscriptionFontSize(value: number) {
    transcriptionFontSize = Math.min(1.75, Math.max(.75, value));
    localStorage.setItem('archivelens.transcription-font-size', String(transcriptionFontSize));
  }
  function synchronizeScroll(source?: HTMLDivElement, target?: HTMLDivElement) {
    if (!scrollLocked || mode !== 'both' || synchronizingScroll || !source || !target) return;
    synchronizingScroll = true;
    const sourceVerticalRange = source.scrollHeight - source.clientHeight;
    const sourceHorizontalRange = source.scrollWidth - source.clientWidth;
    const targetVerticalRange = target.scrollHeight - target.clientHeight;
    const targetHorizontalRange = target.scrollWidth - target.clientWidth;
    target.scrollTop = sourceVerticalRange > 0 ? source.scrollTop / sourceVerticalRange * targetVerticalRange : 0;
    target.scrollLeft = sourceHorizontalRange > 0 ? source.scrollLeft / sourceHorizontalRange * targetHorizontalRange : 0;
    requestAnimationFrame(() => { synchronizingScroll = false; });
  }
  function formatDate(value: string) { return new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric', year: 'numeric' }).format(new Date(value)); }
  function failureReference(jobType: DocumentJob['job_type']) {
    const job = processingJobs.find((item) => item.job_type === jobType);
    return job ? `Give the administrator job ID ${job.id} and attempt ID ${job.current_attempt_id}.` : `Give the administrator document ID ${document?.id ?? page.params.id}.`;
  }
  function previewStatus() {
    if (!document) return '';
    if (document.artifact_processing_state === 'failed') return `Something went wrong while preparing this document preview. ${failureReference('artifacts')}`;
    if (document.artifact_processing_state !== 'succeeded') return 'This document preview is still processing.';
    return previewError || 'The document preview is unavailable.';
  }
  function transcriptionStatus() {
    if (!document) return '';
    if (document.artifact_processing_state === 'failed') return `Preview processing failed. ${failureReference('artifacts')}`;
    if (document.artifact_processing_state !== 'succeeded') return 'This document is still processing.';
    if (document.transcription_processing_state === 'failed') return `Something went wrong with the transcription. ${failureReference('transcription')}`;
    if (document.transcription_processing_state !== 'succeeded') return 'This document has not been transcribed yet.';
    return transcriptionError || 'The transcription is unavailable.';
  }
</script>

<svelte:head><title>{document ? `${document.title} · Archive Lens` : 'Document · Archive Lens'}</title></svelte:head>

{#if user}<AppShell {user} active="documents">
  <main class="library viewer-page">
    <button class="back-link" type="button" onclick={() => goto('/documents')}>← Back to documents</button>
    {#if loading}
      <div class="document-viewer"><p class="muted">Loading document…</p></div>
    {:else if error}
      <section class="empty-state"><p class="eyebrow">Document unavailable</p><h2>We couldn’t open this document.</h2><p class="muted">{error}</p><button class="button primary" onclick={() => goto('/documents')}>Back to documents</button></section>
    {:else if document}
      <section class="document-viewer" aria-live="polite" aria-labelledby="viewer-title">
        {#if processingLookupError}<p class="form-message error" role="alert">{processingLookupError} Give the administrator document ID {document.id}.</p>{/if}
        <div class="transcription-heading viewer-heading">
          <div><p class="eyebrow">Document viewer</p><h2 id="viewer-title">{document.title}</h2></div>
          <div class="viewer-actions">{#if !pdfUrl && !continuousHtmlUrl}<div class="viewer-modes" aria-label="Document view"><button class:active={mode === 'original'} type="button" onclick={() => mode = 'original'}>Original</button><button class:active={mode === 'transcription'} type="button" onclick={() => mode = 'transcription'}>Transcription</button><button class:active={mode === 'both'} type="button" onclick={() => mode = 'both'}>Both</button></div>{/if}<button class="text-button" type="button" onclick={() => metadataOpen = !metadataOpen}>{metadataOpen ? 'Hide details' : 'Show details'}</button></div>
        </div>
        {#if document.normalization_processing_state === 'failed'}<p class="form-message error" role="alert">Text normalization failed. {failureReference('normalization')}</p>{/if}
        {#if document.segmentation_processing_state === 'failed'}<p class="form-message error" role="alert">Text segmentation failed. {failureReference('segmentation')}</p>{/if}

        <div class:with-metadata={metadataOpen} class="viewer-layout">
          <div class="viewer-canvas" class:viewer-both={!pdfUrl && !continuousHtmlUrl && mode === 'both'}>
            {#if continuousHtmlUrl}
              <ContinuousDocumentViewer url={continuousHtmlUrl} />
            {:else if pdfUrl}
              <PdfDocumentViewer url={pdfUrl} />
            {:else}
            {#if mode !== 'transcription'}
              <div class="viewer-pane"><div class="viewer-pane-heading"><p class="viewer-label">Original preview {#if previewPages.length>1}<span>· Page {selectedPage} of {previewPages.length}</span>{/if}</p><div class="viewer-tools" aria-label="Original preview controls">{#if previewPages.length>1}<button type="button" aria-label="Previous page" disabled={selectedPage<=1} onclick={() => showPage(selectedPage-1)}>‹</button><button type="button" aria-label="Next page" disabled={selectedPage>=previewPages.length} onclick={() => showPage(selectedPage+1)}>›</button>{/if}<button type="button" aria-label="Zoom out" title="Zoom out" disabled={originalZoom <= 1} onclick={() => setOriginalZoom(originalZoom - .25)}>−</button><span aria-live="polite">🔍 {Math.round(originalZoom * 100)}%</span><button type="button" aria-label="Zoom in" title="Zoom in" disabled={originalZoom >= 2.5} onclick={() => setOriginalZoom(originalZoom + .25)}>+</button></div></div>
              {#if originalSourceError}<p class="form-message error" role="alert">Original file details are unavailable. {originalSourceError}</p>{/if}
              <div class="viewer-pane-scroll" bind:this={originalScroller} onscroll={() => synchronizeScroll(originalScroller, transcriptionScroller)}>
                {#if previewUrl && !previewError}
                  <div class="document-stage" style:width={`${originalZoom * 100}%`} style:aspect-ratio={`${previewNaturalWidth || 4} / ${previewNaturalHeight || 3}`}><img src={previewUrl} alt={`Original preview of ${document.title}, page ${selectedPage}`} onload={previewLoaded} onerror={previewFailed} />{#if transcription && previewNaturalWidth}{#each transcription.spans.filter((span)=>span.page_number===selectedPage) as span}<span aria-hidden="true" class:highlighted={hovered === span.ordinal} class="geometry-box" style={geometry(span)} onmouseenter={() => hover(span.ordinal)} onmouseleave={() => hover(null)}></span>{/each}{/if}</div>
                {:else}<p class="viewer-status muted">{previewStatus()}</p>{/if}
              </div>
              </div>
            {/if}

            {#if mode !== 'original'}
              <div class="viewer-pane"><div class="viewer-pane-heading"><p class="viewer-label">Transcription</p><div class="viewer-tools" aria-label="Transcription controls"><button type="button" aria-label="Decrease transcription text size" title="Decrease text size" disabled={transcriptionFontSize <= .75} onclick={() => setTranscriptionFontSize(transcriptionFontSize - .125)}>A−</button><span aria-live="polite">{Math.round(transcriptionFontSize * 100)}%</span><button type="button" aria-label="Increase transcription text size" title="Increase text size" disabled={transcriptionFontSize >= 1.75} onclick={() => setTranscriptionFontSize(transcriptionFontSize + .125)}>A+</button>{#if mode === 'both'}<button class:active={scrollLocked} type="button" aria-pressed={scrollLocked} aria-label={scrollLocked ? 'Unlock pane scrolling' : 'Lock pane scrolling'} title={scrollLocked ? 'Unlock scrolling' : 'Lock scrolling'} onclick={() => setScrollLock(!scrollLocked)}>{scrollLocked ? '🔒' : '🔓'}</button>{/if}</div></div><div class="viewer-pane-scroll" bind:this={transcriptionScroller} onscroll={() => synchronizeScroll(transcriptionScroller, originalScroller)}>
                {#if previewError}<p class="form-message error" role="alert">{previewError}</p>{/if}
                {#if transcription && previewUrl}
                  <div class="document-stage transcription-stage" style:aspect-ratio={`${previewNaturalWidth || 4} / ${previewNaturalHeight || 3}`}>{#if !previewError}<img class="transcription-underlay" src={previewUrl} alt="" aria-hidden="true" onerror={previewFailed} />{/if}{#each transcription.spans.filter((span)=>span.page_number===selectedPage) as span}<span class:flowing={!geometry(span)} class:highlighted={mode === 'both' && hovered === span.ordinal} class="transcription-box" style={geometry(span)}><span role="group" aria-label={`Transcription line ${span.ordinal + 1}`} class="transcription-outline" style:font-size={`${transcriptionFontSize}rem`} onmouseenter={() => hover(span.ordinal)} onmouseleave={() => hover(null)}>{span.normalized_content ?? span.content}</span></span>{/each}</div>
                {:else}<p class="viewer-status muted">{transcriptionStatus()}</p>{/if}
              </div>
              </div>
            {/if}
            {/if}
          </div>

          {#if metadataOpen}<aside class="metadata-panel" aria-label="Document metadata"><div class="metadata-header"><p class="eyebrow">Details</p><button class="text-button" type="button" onclick={() => metadataOpen = false}>×</button></div><dl><dt>File</dt><dd>{document.original_filename}</dd><dt>Type</dt><dd>{document.document_type}</dd><dt>Added</dt><dd>{formatDate(document.created_at)}</dd>{#if document.date}<dt>Date</dt><dd>{formatDate(document.date)}</dd>{/if}{#if document.location}<dt>Location</dt><dd>{document.location}</dd>{/if}{#if transcription}<dt>{transcription.method === 'tika' ? 'Text extraction' : 'OCR'}</dt><dd>{transcription.model}{#if transcription.method !== 'tika'} · English · CPU{/if}</dd>{/if}<dt>Normalization</dt><dd>{document.normalization_processing_state}{#if document.normalization_processing_state === 'failed'} · {failureReference('normalization')}{/if}</dd><dt>Segmentation</dt><dd>{document.segmentation_processing_state}{#if document.segmentation_processing_state === 'failed'} · {failureReference('segmentation')}{/if}</dd></dl>{#if suggestionsError}<p class="form-message error" role="alert">{suggestionsError}</p>{/if}{#if suggestions.length}<div class="viewer-suggestions"><p class="eyebrow">Suggestions</p>{#each suggestions as suggestion}<article><strong>{suggestion.type.replaceAll('_', ' ')}</strong><span>{suggestion.original_text} → {suggestion.suggested_text}</span><small>{suggestion.source === 'user' ? 'Reader suggestion' : `${Math.round((suggestion.confidence ?? 0) * 100)}% confidence`} · {suggestion.state}</small></article>{/each}</div>{/if}</aside>{/if}
        </div>
      </section>
    {/if}
  </main>
</AppShell>{/if}
{#if !user}
  <main class="library">
    {#if sessionLoading}<p class="muted">Loading document…</p>{:else if sessionError}
      <p class="form-message error" role="alert">{sessionError}</p>
      <button class="button primary" type="button" onclick={loadViewer}>Try again</button>
    {/if}
  </main>
{/if}
