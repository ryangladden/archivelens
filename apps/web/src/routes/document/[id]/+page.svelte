<script lang="ts">
  import { onMount, tick } from 'svelte';
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import AppShell from '#lib/AppShell.svelte';
  import PdfDocumentViewer from '#lib/PdfDocumentViewer.svelte';
  import ContinuousDocumentViewer from '#lib/ContinuousDocumentViewer.svelte';
  import DocumentSuggestionSidebar from '#lib/DocumentSuggestionSidebar.svelte';
  import DocumentPersonsSidebar from '#lib/DocumentPersonsSidebar.svelte';
  import CalendarDateInput from '#lib/CalendarDateInput.svelte';
  import InlineSuggestionMenu from '#lib/InlineSuggestionMenu.svelte';
  import InlineCorrectionMenu from '#lib/InlineCorrectionMenu.svelte';
  import MissingLineSelector from '#lib/MissingLineSelector.svelte';
  import { orderedLineCorners, suggestedLineAnchor } from '#lib/line-recovery.ts';
  import { isOutsideViewerPopup } from '#lib/viewer-popup.ts';
  import { clampPage, pageFromHash, pageHash, type PageLayout } from '#lib/viewer-pages.ts';
  import { boundingBoxStyle } from '#lib/viewer-geometry.ts';
  import { previewStageWidth, scaledTranscriptionFontSize } from '#lib/viewer-scale.ts';
  import { canReviewInlineSuggestion, canUpdateTranscription, inlineSuggestionParts, selectedTextMatches } from '#lib/document-suggestions.ts';
  import { ApiError, confirmRecoveredLine, currentUser, deleteRecoveredLineDraft, formatApiError, getArtifact, getDocument, getDocumentPages, getDocumentProcessing, getDocumentSuggestions, getRecoveredLineDrafts, getTranscription, previewRecoveredLine, proposeDocumentSuggestion, reviewDocumentSuggestion, setDocumentDate, setDocumentLocation, updateDocumentText, type Document, type DocumentJob, type DocumentSuggestion, type LineOCRDraft, type RelativePolygon, type Transcription, type TranscriptionSpan, type User } from '#lib/api.ts';

  type CorrectionDraft = { spanId: string; offset: number; originalText: string };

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
  let pageLayout: PageLayout = 'paged';
  let pageDimensions: Record<number, { width: number; height: number }> = {};
  let pageErrors: Record<number, boolean> = {};
  let navigatingPage = false;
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
  let transcriptionOpen = true;
  let hovered: number | null = null;
  let scrollLocked = true;
  let originalZoom = 1;
  let transcriptionFontSize = 1;
  let originalScroller: HTMLDivElement;
  let transcriptionScroller: HTMLDivElement;
  let synchronizingScroll = false;
  let metadataPanel: HTMLElement;
  let showSuggestions = false;
  let activeSuggestionId: string | null = null;
  let suggestionMenuVisible = false;
  let suggestionMenuLeft = 0;
  let suggestionMenuTop = 0;
  let proposalDraft: CorrectionDraft | null = null;
  let inlineDraft: CorrectionDraft | null = null;
  let inlineMenuLeft = 0;
  let inlineMenuTop = 0;
  let inlineError = '';
  let inlineSaving = false;
  let proposalError = '';
  let dateEditing = false;
  let dateDraft = '';
  let dateSaving = false;
  let dateError = '';
  let locationEditing = false;
  let locationDraft = '';
  let locationSaving = false;
  let locationError = '';
  let reviewError = '';
  let submittingProposal = false;
  let reviewingSuggestion = false;
  let recoveringLine = false;
  let linePoints: [number, number][] = [];
  let lineDraft = '';
  let lineAfterSpanId = '';
  let lineBusy = false;
  let lineError = '';
  let lineMessage = '';
  let lineReviewing = false;
  let lineDraftId = '';
  let lineOCRDrafts: LineOCRDraft[] = [];
  let lineDraftsError = '';

  $: ocrSuggestionTools = transcription?.method === 'paddleocr' && !!transcription.normalization_version_id && !pdfUrl && !continuousHtmlUrl;
  $: canRecoverLine = ocrSuggestionTools && (document?.permission === 'edit' || document?.permission === 'own') && !!previewUrl;
  $: canEditDocument = document?.permission === 'edit' || document?.permission === 'share' || document?.permission === 'own';
  $: activeSuggestion = suggestions.find((suggestion) => suggestion.id === activeSuggestionId) ?? null;
  $: suggestionLookup = suggestions.reduce((lookup, suggestion) => {
    const entries = lookup.get(suggestion.span_id) ?? [];
    entries.push(suggestion);
    lookup.set(suggestion.span_id, entries);
    return lookup;
  }, new Map<string, DocumentSuggestion[]>());
  $: suggestionAvailability = !transcription
    ? 'Suggestions will be available after transcription and normalization.'
    : transcription.method !== 'paddleocr' || pdfUrl || continuousHtmlUrl
      ? 'Interactive suggestions are available for OCR documents.'
      : !transcription.normalization_version_id
        ? 'Suggestions will be available after normalization.'
        : '';

  onMount(() => {
    scrollLocked = localStorage.getItem('archivelens.viewer-scroll-lock') !== 'unlocked';
    const rememberedFontSize = Number(localStorage.getItem('archivelens.transcription-font-size'));
    if (rememberedFontSize >= .75 && rememberedFontSize <= 1.75) transcriptionFontSize = rememberedFontSize;
    window.addEventListener('hashchange', handlePageHashChange);
    void loadViewer();
    return () => window.removeEventListener('hashchange', handlePageHashChange);
  });

  function updatePageHash(pageNumber: number) {
    const next = pageHash(pageNumber);
    if (window.location.hash !== next) window.history.replaceState(window.history.state, '', `${window.location.pathname}${window.location.search}${next}`);
  }

  function handlePageHashChange() {
    const requested = pageFromHash(window.location.hash);
    if (requested !== null && previewPages.length) void showPage(clampPage(requested, previewPages.length), false);
  }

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
          const requestedPage = pageFromHash(window.location.hash);
          selectedPage = requestedPage === null ? pages.items[0].page_number : clampPage(requestedPage, pages.items.length);
          previewUrl = pages.items.find((item) => item.page_number === selectedPage)?.url ?? pages.items[0].url;
          await measurePreview(previewUrl);
          pageDimensions = { [selectedPage]: { width: previewNaturalWidth, height: previewNaturalHeight } };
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
          if (transcription?.normalization_version_id) {
            suggestions = (await getDocumentSuggestions(id).catch((reason: unknown) => {
              suggestionsError = formatApiError(reason, 'Suggestions could not be loaded.');
              return { items: [] };
            })).items;
            if (document.permission === 'edit' || document.permission === 'own') await refreshLineOCRDrafts(id);
          }
        }
      }
    } catch (reason) {
      error = formatApiError(reason, 'The document could not be loaded.');
    } finally {
      loading = false;
      if (previewPages.length && pageLayout === 'continuous') {
        await tick();
        scrollToPage(selectedPage);
      }
    }
  }

  async function refreshLineOCRDrafts(documentId: string) {
    try {
      lineOCRDrafts = (await getRecoveredLineDrafts(documentId)).items;
      lineDraftsError = '';
    } catch (reason) { lineDraftsError = formatApiError(reason, 'Line transcription drafts could not be loaded.'); }
  }

  async function dismissLineOCRDraft(draftId: string) {
    if (!document) return;
    try {
      await deleteRecoveredLineDraft(document.id, draftId);
      lineOCRDrafts = lineOCRDrafts.filter((draft) => draft.id !== draftId);
      if (lineDraftId === draftId) cancelLineRecovery();
    } catch (reason) { lineDraftsError = formatApiError(reason, 'The draft could not be removed.'); }
  }

  function measurePreview(url: string, pageNumber = selectedPage): Promise<void> {
    return new Promise((resolve) => {
      const image = new Image();
      image.onload = () => {
        previewNaturalWidth = image.naturalWidth;
        previewNaturalHeight = image.naturalHeight;
        resolve();
      };
      image.onerror = () => {
        if (previewUrl === url) previewFailed(pageNumber);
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
    const pageNumber = Number(image.dataset.pageNumber || selectedPage);
    pageDimensions = { ...pageDimensions, [pageNumber]: { width: image.naturalWidth, height: image.naturalHeight } };
    if (pageNumber === selectedPage) {
      previewNaturalWidth = image.naturalWidth;
      previewNaturalHeight = image.naturalHeight;
    }
  }
  function pageAspect(pageNumber: number) {
    const size = pageDimensions[pageNumber] ?? pageDimensions[selectedPage] ?? { width: previewNaturalWidth || 3, height: previewNaturalHeight || 4 };
    return `${size.width} / ${size.height}`;
  }
  function previewFailed(pageNumber = selectedPage) {
    if (pageLayout === 'continuous') pageErrors = { ...pageErrors, [pageNumber]: true };
    else previewError = `The preview image could not be loaded. ${failureReference('artifacts')}`;
  }
  function scrollToPage(pageNumber: number) {
    for (const scroller of [originalScroller, transcriptionScroller]) {
      if (!scroller) continue;
      const stage = scroller.querySelector<HTMLElement>(`[data-page-number="${pageNumber}"]`);
      if (!stage) continue;
      scroller.scrollTo({ top: scroller.scrollTop + stage.getBoundingClientRect().top - scroller.getBoundingClientRect().top, behavior: 'auto' });
    }
  }

  async function setPageLayout(layout: PageLayout) {
    if (layout === pageLayout) return;
    cancelLineRecovery();
    pageLayout = layout;
    await tick();
    if (layout === 'continuous') scrollToPage(selectedPage);
  }

  function detectScrolledPage(scroller: HTMLDivElement) {
    if (pageLayout !== 'continuous' || recoveringLine || navigatingPage || synchronizingScroll) return;
    const stages = [...scroller.querySelectorAll<HTMLElement>('[data-page-number]')];
    if (!stages.length) return;
    const top = scroller.getBoundingClientRect().top;
    const visible = stages.findLast((stage) => stage.getBoundingClientRect().top <= top + 32) ?? stages[0];
    const pageNumber = Number(visible.dataset.pageNumber);
    if (pageNumber !== selectedPage) {
      selectedPage = pageNumber;
      previewUrl = previewPages.find((item) => item.page_number === pageNumber)?.url ?? previewUrl;
      previewNaturalWidth = pageDimensions[pageNumber]?.width ?? 0;
      previewNaturalHeight = pageDimensions[pageNumber]?.height ?? 0;
      updatePageHash(pageNumber);
    }
  }

  async function showPage(pageNumber: number, updateHash = true) {
    cancelLineRecovery();
    const item = previewPages.find((candidate) => candidate.page_number === pageNumber);
    if (!item) return;
    closeSuggestion();
    closeSelectionMenu();
    selectedPage = pageNumber;
    previewError = '';
    previewUrl = item.url;
    previewNaturalWidth = pageDimensions[pageNumber]?.width ?? 0;
    previewNaturalHeight = pageDimensions[pageNumber]?.height ?? 0;
    hovered = null;
    if (updateHash) updatePageHash(pageNumber);
    if (pageLayout === 'continuous') {
      navigatingPage = true;
      if (!pageDimensions[pageNumber]) {
        await measurePreview(item.url, pageNumber);
        if (previewNaturalWidth && previewNaturalHeight) pageDimensions = { ...pageDimensions, [pageNumber]: { width: previewNaturalWidth, height: previewNaturalHeight } };
      }
      await tick();
      scrollToPage(pageNumber);
      requestAnimationFrame(() => { navigatingPage = false; });
    } else {
      await measurePreview(item.url);
      pageDimensions = { ...pageDimensions, [pageNumber]: { width: previewNaturalWidth, height: previewNaturalHeight } };
      originalScroller?.scrollTo(0, 0);
      transcriptionScroller?.scrollTo(0, 0);
    }
  }

  function geometry(span: { source_geometry?: unknown }, pageNumber = selectedPage, transcriptionPadding = 0) {
    const pageSize = pageDimensions[pageNumber] ?? { width: previewNaturalWidth, height: previewNaturalHeight };
    const sourceWidth = previewPages.length === 1 ? sourceNaturalWidth : 0;
    const sourceHeight = previewPages.length === 1 ? sourceNaturalHeight : 0;
    let width = sourceWidth || pageSize.width;
    let height = sourceHeight || pageSize.height;
    if (sourceWidth && pageSize.width) {
      const previewRatio = pageSize.width / pageSize.height;
      const sourceRatio = sourceWidth / sourceHeight;
      const rotatedRatio = sourceHeight / sourceWidth;
      if (Math.abs(rotatedRatio - previewRatio) < Math.abs(sourceRatio - previewRatio)) {
        width = sourceHeight;
        height = sourceWidth;
      }
    }
    return boundingBoxStyle(span.source_geometry, width, height, transcriptionPadding);
  }

  function recoveredPolygon(span: TranscriptionSpan): string | null {
    const geometry = span.source_geometry;
    if (!geometry || typeof geometry !== 'object' || Array.isArray(geometry) || !('unit' in geometry) || geometry.unit !== 'relative' || !('points' in geometry) || !Array.isArray(geometry.points)) return null;
    const points = geometry.points;
    if (points.length !== 4 || points.some((point) => !Array.isArray(point) || point.length !== 2 || point.some((value: unknown) => typeof value !== 'number' || value < 0 || value > 1))) return null;
    return points.map((point: number[]) => `${point[0] * 100},${point[1] * 100}`).join(' ');
  }

  function cancelLineRecovery() {
    recoveringLine = false;
    linePoints = [];
    lineDraft = '';
    lineAfterSpanId = '';
    lineError = '';
    lineReviewing = false;
    lineDraftId = '';
  }

  function suggestLinePlacement(points: [number, number][]) {
    const pageSpans = transcription?.spans.filter((span) => span.page_number === selectedPage) ?? [];
    lineAfterSpanId = suggestedLineAnchor(pageSpans, points, sourceNaturalHeight, previewNaturalHeight);
  }

  function addLineCorner(point: [number, number]) {
    if (linePoints.length >= 4) return;
    linePoints = [...linePoints, point];
    lineError = '';
    if (linePoints.length === 4) suggestLinePlacement(linePoints);
  }

  async function transcribeSelectedLine() {
    if (!document || !transcription || linePoints.length !== 4 || lineBusy) return;
    lineBusy = true;
    lineError = '';
    try {
      const result = await previewRecoveredLine(document.id, selectedPage, orderedLineCorners(linePoints) as RelativePolygon);
      if (result.transcription_version_id !== transcription.id) throw new Error('The transcription changed. Reload the document and try again.');
      lineOCRDrafts = [result, ...lineOCRDrafts];
      cancelLineRecovery();
      lineMessage = 'Line transcription queued. You can keep viewing this document and return later to review it.';
    } catch (reason) {
      lineError = formatApiError(reason, 'The selection could not be transcribed. Adjust the corners or enter the line manually.');
    } finally { lineBusy = false; }
  }

  async function reviewLineOCRDraft(draft: LineOCRDraft) {
    if (!transcription || draft.state !== 'ready') return;
    if (draft.transcription_version_id !== transcription.id) {
      lineMessage = 'This draft belongs to an earlier transcription and cannot be added to the current one.';
      return;
    }
    await showPage(draft.page_number);
    linePoints = draft.polygon;
    lineDraft = draft.text ?? '';
    lineDraftId = draft.id;
    suggestLinePlacement(linePoints);
    lineReviewing = true;
    recoveringLine = true;
    mode = 'both';
  }

  async function saveRecoveredLine() {
    if (!document || !transcription || linePoints.length !== 4 || !lineDraft.trim() || lineBusy) return;
    lineBusy = true;
    lineError = '';
    try {
      const result = await confirmRecoveredLine(document.id, {
        transcription_version_id: transcription.id, page_number: selectedPage,
        polygon: orderedLineCorners(linePoints) as RelativePolygon, content: lineDraft.trim(),
        ...(lineAfterSpanId ? { after_span_id: lineAfterSpanId } : {}),
        ...(lineDraftId ? { draft_id: lineDraftId } : {})
      });
      transcription = await getTranscription(document.id);
      document = await getDocument(document.id);
      lineMessage = result.already_exists
        ? 'This line was already added.'
        : result.segmentation_dispatch_deferred
          ? 'Line added. Segmentation is queued and will resume when processing is available.'
          : 'Line added to the transcription. Segmentation is updating.';
      cancelLineRecovery();
      await refreshLineOCRDrafts(document.id);
    } catch (reason) {
      lineError = formatApiError(reason, 'The line could not be added.');
    } finally { lineBusy = false; }
  }

  function hover(value: number | null) { hovered = mode === 'both' ? value : null; }
  function setScrollLock(locked: boolean) {
    scrollLocked = locked;
    localStorage.setItem('archivelens.viewer-scroll-lock', locked ? 'locked' : 'unlocked');
    if (locked) synchronizeScroll(originalScroller, transcriptionScroller);
  }
  function setOriginalZoom(value: number) {
    originalZoom = Math.min(2.5, Math.max(.5, value));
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
  function formatDocumentDate(value: string) {
    return new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric', year: 'numeric', timeZone: 'UTC' }).format(new Date(`${value.slice(0, 10)}T00:00:00Z`));
  }
  async function saveDocumentDate() {
    if (!document || !canEditDocument || !dateDraft || dateSaving) return;
    dateSaving = true;
    dateError = '';
    try {
      await setDocumentDate(document.id, dateDraft);
      document = { ...document, date: dateDraft };
      dateEditing = false;
    } catch (reason) {
      dateError = formatApiError(reason, 'The document date could not be saved.');
    } finally {
      dateSaving = false;
    }
  }
  async function saveDocumentLocation() {
    const location = locationDraft.trim();
    if (!document || !canEditDocument || !location || locationSaving) return;
    locationSaving = true;
    locationError = '';
    try {
      await setDocumentLocation(document.id, location);
      document = { ...document, location };
      locationEditing = false;
    } catch (reason) {
      locationError = formatApiError(reason, 'The document location could not be saved.');
    } finally {
      locationSaving = false;
    }
  }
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

  function closeSuggestion() {
    activeSuggestionId = null;
    suggestionMenuVisible = false;
    reviewError = '';
  }

  function closeSelectionMenu() {
    inlineDraft = null;
    inlineError = '';
  }

  function positionSuggestionMenu() {
    if (!activeSuggestionId || !transcriptionScroller) return;
    const marker = transcriptionScroller.querySelector<HTMLElement>(`[data-suggestion-id="${activeSuggestionId}"]`);
    if (!marker) { suggestionMenuVisible = false; return; }
    const markerRect = marker.getBoundingClientRect();
    const paneRect = transcriptionScroller.getBoundingClientRect();
    if (markerRect.bottom < paneRect.top || markerRect.top > paneRect.bottom) {
      suggestionMenuVisible = false;
      return;
    }
    suggestionMenuLeft = Math.max(8, Math.min(markerRect.left, window.innerWidth - 272));
    suggestionMenuTop = markerRect.bottom + 256 < window.innerHeight
      ? markerRect.bottom + 8
      : Math.max(8, markerRect.top - 256);
    suggestionMenuVisible = true;
  }

  async function openSuggestion(suggestion: DocumentSuggestion, fromInline = false) {
    if (!ocrSuggestionTools || suggestion.state !== 'proposed') return;
    const span = transcription?.spans.find((item) => item.id === suggestion.span_id);
    if (!span || suggestion.content_offset === null || suggestion.content_length === null || suggestion.content_length < 1) {
      proposalError = 'This suggestion cannot be located in the current transcription.';
      metadataOpen = true;
      transcriptionOpen = true;
      return;
    }
    proposalDraft = null;
    closeSelectionMenu();
    proposalError = '';
    reviewError = '';
    if (mode === 'original') mode = 'both';
    if (span.page_number !== selectedPage) await showPage(span.page_number);
    activeSuggestionId = suggestion.id;
    await tick();
    const marker = transcriptionScroller?.querySelector<HTMLElement>(`[data-suggestion-id="${suggestion.id}"]`);
    if (!marker) {
      proposalError = 'This suggestion cannot be located in the current transcription.';
      metadataOpen = true;
      transcriptionOpen = true;
      closeSuggestion();
      return;
    }
    if (!fromInline && transcriptionScroller) {
      const markerRect = marker.getBoundingClientRect();
      const paneRect = transcriptionScroller.getBoundingClientRect();
      transcriptionScroller.scrollTo({
        top: transcriptionScroller.scrollTop + markerRect.top - paneRect.top - transcriptionScroller.clientHeight / 2,
        behavior: 'auto'
      });
    }
    await tick();
    positionSuggestionMenu();
  }

  function selectedTranscriptionRange(event: MouseEvent): { draft: CorrectionDraft; rect: DOMRect } | null {
    if (!ocrSuggestionTools) return null;
    const selection = window.getSelection();
    if (!selection || selection.isCollapsed || selection.rangeCount !== 1) return null;
    const range = selection.getRangeAt(0);
    const stage = event.target instanceof Element ? event.target.closest('.transcription-stage') : null;
    if (!stage || !transcriptionScroller?.contains(stage)) return null;
    const containingOutline = (node: Node) => (node instanceof Element ? node : node.parentElement)?.closest<HTMLElement>('.transcription-outline');
    const outline = containingOutline(range.startContainer);
    if (!outline || outline !== containingOutline(range.endContainer)) {
      proposalError = 'Select text within one transcription line.';
      metadataOpen = true;
      return null;
    }
    const span = transcription?.spans.find((item) => item.id === outline.dataset.spanId);
    if (!span) return null;
    const before = range.cloneRange();
    before.selectNodeContents(outline);
    before.setEnd(range.startContainer, range.startOffset);
    const offset = Array.from(before.toString()).length;
    const originalText = range.toString();
    if (!selectedTextMatches(span.normalized_content ?? span.content, offset, originalText)) {
      proposalError = 'Select up to 2,000 characters within one transcription line.';
      metadataOpen = true;
      return null;
    }
    return { draft: { spanId: span.id, offset, originalText }, rect: range.getBoundingClientRect() };
  }

  function captureTranscriptionSelection(event: MouseEvent) {
    if (event.detail >= 2) return;
    const selected = selectedTranscriptionRange(event);
    if (!selected) return;
    closeSuggestion();
    closeSelectionMenu();
    proposalDraft = selected.draft;
    proposalError = '';
    metadataOpen = true;
    transcriptionOpen = true;
    requestAnimationFrame(() => metadataPanel?.querySelector<HTMLElement>('.suggestion-proposal')?.scrollIntoView({ block: 'nearest', behavior: 'smooth' }));
  }

  function dismissProposalDraft() {
    proposalDraft = null;
    proposalError = '';
  }

  function clearProposalWhenSelectionEnds() {
    if (!proposalDraft || submittingProposal) return;
    requestAnimationFrame(() => {
      if (!proposalDraft || submittingProposal) return;
      const activeElement = window.document.activeElement;
      if (activeElement instanceof Element && activeElement.closest('.suggestion-proposal')) return;
      const selection = window.getSelection();
      if (!selection || selection.isCollapsed || selection.rangeCount !== 1) { dismissProposalDraft(); return; }
      const range = selection.getRangeAt(0);
      const outline = (range.startContainer instanceof Element ? range.startContainer : range.startContainer.parentElement)?.closest<HTMLElement>('.transcription-outline');
      const endOutline = (range.endContainer instanceof Element ? range.endContainer : range.endContainer.parentElement)?.closest<HTMLElement>('.transcription-outline');
      if (!outline || outline !== endOutline || outline.dataset.spanId !== proposalDraft.spanId || range.toString() !== proposalDraft.originalText) {
        dismissProposalDraft();
        return;
      }
      const before = range.cloneRange();
      before.selectNodeContents(outline);
      before.setEnd(range.startContainer, range.startOffset);
      if (Array.from(before.toString()).length !== proposalDraft.offset) dismissProposalDraft();
    });
  }

  function openSelectedWordMenu(event: MouseEvent) {
    const selected = selectedTranscriptionRange(event);
    if (!selected) return;
    const trimmed = selected.draft.originalText.trim();
    if (!trimmed) return;
    const leadingWhitespace = selected.draft.originalText.match(/^\s*/u)?.[0] ?? '';
    closeSuggestion();
    proposalDraft = null;
    proposalError = '';
    inlineDraft = {
      ...selected.draft,
      offset: selected.draft.offset + Array.from(leadingWhitespace).length,
      originalText: trimmed
    };
    inlineError = '';
    inlineMenuLeft = Math.max(8, Math.min(selected.rect.left, window.innerWidth - 280));
    inlineMenuTop = selected.rect.bottom + 288 < window.innerHeight
      ? selected.rect.bottom + 8
      : Math.max(8, selected.rect.top - 288);
  }

  async function submitCorrection(action: 'update' | 'suggest', replacement: string) {
    if (!document || !transcription?.normalization_version_id || !proposalDraft || submittingProposal) return;
    if (action === 'update' && !canUpdateTranscription(document.permission)) return;
    const draft = proposalDraft;
    submittingProposal = true;
    proposalError = '';
    let saved = false;
    try {
      if (action === 'update') {
        await updateDocumentText(document.id, {
          normalization_version_id: transcription.normalization_version_id,
          span_id: draft.spanId,
          content_offset: draft.offset,
          original_text: draft.originalText,
          replacement_text: replacement
        });
      } else {
        await proposeDocumentSuggestion(document.id, {
          normalization_version_id: transcription.normalization_version_id,
          span_id: draft.spanId,
          type: 'transcription_correction',
          content_offset: draft.offset,
          original_text: draft.originalText,
          suggested_text: replacement
        });
      }
      saved = true;
      proposalDraft = null;
      window.getSelection()?.removeAllRanges();
      if (action === 'update') {
        const [updatedTranscription, updatedSuggestions] = await Promise.all([getTranscription(document.id), getDocumentSuggestions(document.id)]);
        transcription = updatedTranscription;
        suggestions = updatedSuggestions.items;
      } else {
        suggestions = (await getDocumentSuggestions(document.id)).items;
      }
    } catch (reason) {
      if (saved) proposalError = 'The change was saved, but the document could not be refreshed. Reload to see the latest version.';
      else proposalError = formatApiError(reason, action === 'update' ? 'The transcription could not be updated.' : 'The suggestion could not be submitted.');
    } finally {
      submittingProposal = false;
    }
  }

  async function submitInlineCorrection(action: 'update' | 'suggest', replacement: string) {
    if (!document || !transcription?.normalization_version_id || !inlineDraft || inlineSaving) return;
    if (action === 'update' && !canUpdateTranscription(document.permission)) return;
    const draft = inlineDraft;
    inlineSaving = true;
    inlineError = '';
    let saved = false;
    try {
      if (action === 'update') {
        await updateDocumentText(document.id, {
          normalization_version_id: transcription.normalization_version_id,
          span_id: draft.spanId,
          content_offset: draft.offset,
          original_text: draft.originalText,
          replacement_text: replacement
        });
      } else {
        await proposeDocumentSuggestion(document.id, {
          normalization_version_id: transcription.normalization_version_id,
          span_id: draft.spanId,
          type: 'transcription_correction',
          content_offset: draft.offset,
          original_text: draft.originalText,
          suggested_text: replacement
        });
      }
      saved = true;
      if (action === 'update') {
        const [updatedTranscription, updatedSuggestions] = await Promise.all([
          getTranscription(document.id), getDocumentSuggestions(document.id)
        ]);
        transcription = updatedTranscription;
        suggestions = updatedSuggestions.items;
      } else {
        suggestions = (await getDocumentSuggestions(document.id)).items;
      }
      closeSelectionMenu();
      window.getSelection()?.removeAllRanges();
    } catch (reason) {
      if (saved) {
        closeSelectionMenu();
        proposalError = 'The change was saved, but the document could not be refreshed. Reload to see the latest version.';
        metadataOpen = true;
        transcriptionOpen = true;
      } else {
        inlineError = formatApiError(reason, action === 'update' ? 'The transcription could not be updated.' : 'The suggestion could not be submitted.');
      }
    } finally {
      inlineSaving = false;
    }
  }

  async function reviewActiveSuggestion(action: 'accept' | 'reject' | 'change', replacement?: string) {
    if (!document || !activeSuggestion || !canReviewInlineSuggestion(document.permission, activeSuggestion) || reviewingSuggestion) return;
    reviewingSuggestion = true;
    reviewError = '';
    let saved = false;
    try {
      await reviewDocumentSuggestion(document.id, activeSuggestion.id, action, replacement);
      saved = true;
      const [updatedTranscription, updatedSuggestions] = await Promise.all([
        getTranscription(document.id), getDocumentSuggestions(document.id)
      ]);
      transcription = updatedTranscription;
      suggestions = updatedSuggestions.items;
      closeSuggestion();
    } catch (reason) {
      if (saved) {
        closeSuggestion();
        proposalError = 'Review saved, but the text could not be refreshed. Reload to see the latest version.';
        metadataOpen = true;
        transcriptionOpen = true;
      } else reviewError = formatApiError(reason, 'The suggestion could not be reviewed.');
    } finally {
      reviewingSuggestion = false;
    }
  }

  function handleViewerKeydown(event: KeyboardEvent) {
    if (event.key === 'Escape' && activeSuggestionId) closeSuggestion();
    if (event.key === 'Escape' && inlineDraft) closeSelectionMenu();
  }

  function dismissPopupsOnOutsidePointer(event: PointerEvent) {
    if ((!activeSuggestionId && !inlineDraft) || !isOutsideViewerPopup(event.composedPath())) return;
    closeSuggestion();
    closeSelectionMenu();
  }
</script>

<svelte:window onresize={() => { positionSuggestionMenu(); closeSelectionMenu(); }} onkeydown={handleViewerKeydown} onpointerdowncapture={dismissPopupsOnOutsidePointer} onmouseup={captureTranscriptionSelection} ondblclick={openSelectedWordMenu} />
<svelte:document onselectionchange={clearProposalWhenSelectionEnds} />

<svelte:head><title>{document ? `${document.title} · Archive Lens` : 'Document · Archive Lens'}</title></svelte:head>

{#if user}<AppShell {user} active="documents">
  <main class="library viewer-page">
    <button class="back-link viewer-back-button" type="button" onclick={() => goto('/documents')}><span aria-hidden="true">←</span><span>Back to documents</span></button>
    {#if loading}
      <div class="document-viewer"><p class="muted">Loading document…</p></div>
    {:else if error}
      <section class="empty-state"><p class="eyebrow">Document unavailable</p><h2>We couldn’t open this document.</h2><p class="muted">{error}</p><button class="button primary" onclick={() => goto('/documents')}>Back to documents</button></section>
    {:else if document}
      <section class="document-viewer" aria-live="polite" aria-labelledby="viewer-title">
        {#if processingLookupError}<p class="form-message error" role="alert">{processingLookupError} Give the administrator document ID {document.id}.</p>{/if}
        <div class="transcription-heading viewer-heading">
          <div class="viewer-title-block">
            <h2 id="viewer-title">{document.title}</h2>
            <div class="viewer-document-meta">
              <span class="viewer-document-type">{document.document_type.replaceAll('_', ' ')}</span>
              <span class="viewer-meta-separator" aria-hidden="true">•</span>
              {#if document.date}<span class="viewer-document-date">{formatDocumentDate(document.date)}</span>
              {:else if canEditDocument}
                {#if dateEditing}
                  <form class="viewer-date-form" onsubmit={(event) => { event.preventDefault(); void saveDocumentDate(); }}>
                    <CalendarDateInput id="viewer-document-date" label="Document date" bind:value={dateDraft} disabled={dateSaving} compact />
                    <button class="text-button" type="submit" disabled={dateSaving || !dateDraft}>{dateSaving ? 'Saving…' : 'Save'}</button>
                    <button class="text-button" type="button" disabled={dateSaving} onclick={() => { dateEditing = false; dateError = ''; }}>Cancel</button>
                  </form>
                {:else}<button class="viewer-add-date" type="button" onclick={() => { dateDraft = ''; dateError = ''; dateEditing = true; }}>Add a date</button>{/if}
              {:else}<button class="viewer-add-date" type="button" disabled title="Not available yet">Suggest Date</button>{/if}
              <span class="viewer-meta-separator" aria-hidden="true">•</span>
              {#if document.location}<span class="viewer-document-location">{document.location}</span>
              {:else if canEditDocument}
                {#if locationEditing}
                  <form class="viewer-date-form" onsubmit={(event) => { event.preventDefault(); void saveDocumentLocation(); }}>
                    <input aria-label="Document location" bind:value={locationDraft} maxlength="255" disabled={locationSaving} required placeholder="Location" />
                    <button class="text-button" type="submit" disabled={locationSaving || !locationDraft.trim()}>{locationSaving ? 'Saving…' : 'Save'}</button>
                    <button class="text-button" type="button" disabled={locationSaving} onclick={() => { locationEditing = false; locationError = ''; }}>Cancel</button>
                  </form>
                {:else}<button class="viewer-add-date" type="button" onclick={() => { locationDraft = ''; locationError = ''; locationEditing = true; }}>Add Location</button>{/if}
              {:else}<button class="viewer-add-date" type="button" disabled title="Not available yet">Suggest Location</button>{/if}
            </div>
            {#if dateError}<p class="form-message error" role="alert">{dateError}</p>{/if}
            {#if locationError}<p class="form-message error" role="alert">{locationError}</p>{/if}
          </div>
          <div class="viewer-actions">
            {#if !pdfUrl && !continuousHtmlUrl}
              <div class="viewer-modes" aria-label="Document view">
                <button class:active={mode === 'original'} type="button" onclick={() => { mode = 'original'; closeSuggestion(); closeSelectionMenu(); }}>Original</button>
                <button class:active={mode === 'transcription'} type="button" onclick={() => { cancelLineRecovery(); mode = 'transcription'; }}>Transcription</button>
                <button class:active={mode === 'both'} type="button" onclick={() => mode = 'both'}>Both</button>
              </div>
              {#if previewPages.length > 1}
                <div class="viewer-page-nav" aria-label="Page navigation">
                  <button type="button" aria-label="Previous page" disabled={selectedPage <= 1 || recoveringLine} onclick={() => void showPage(selectedPage - 1)}>‹</button>
                  <span aria-live="polite">{selectedPage} / {previewPages.length}</span>
                  <button type="button" aria-label="Next page" disabled={selectedPage >= previewPages.length || recoveringLine} onclick={() => void showPage(selectedPage + 1)}>›</button>
                </div>
              {/if}
            {/if}
            <button class="text-button" type="button" onclick={() => { if (metadataOpen && recoveringLine) cancelLineRecovery(); metadataOpen = !metadataOpen; }}>{metadataOpen ? 'Hide details' : 'Show details'}</button>
          </div>
        </div>
        {#if document.normalization_processing_state === 'failed'}<p class="form-message error" role="alert">Text normalization failed. {failureReference('normalization')}</p>{/if}
        {#if document.segmentation_processing_state === 'failed'}<p class="form-message error" role="alert">Text segmentation failed. {failureReference('segmentation')}</p>{/if}
        <div class:with-metadata={metadataOpen} class="viewer-layout">
          <div class="viewer-canvas" class:viewer-both={!pdfUrl && !continuousHtmlUrl && mode === 'both'} class:with-page-layout={!pdfUrl && !continuousHtmlUrl && previewPages.length > 1}>
            {#if !pdfUrl && !continuousHtmlUrl && previewPages.length > 1}
              <div class="viewer-layout-controls"><div class="viewer-modes" aria-label="Page layout">
                <button class:active={pageLayout === 'paged'} type="button" aria-pressed={pageLayout === 'paged'} onclick={() => void setPageLayout('paged')}>Pages</button>
                <button class:active={pageLayout === 'continuous'} type="button" aria-pressed={pageLayout === 'continuous'} onclick={() => void setPageLayout('continuous')}>Continuous</button>
              </div></div>
            {/if}
            {#if continuousHtmlUrl}
              <ContinuousDocumentViewer url={continuousHtmlUrl} />
            {:else if pdfUrl}
              <PdfDocumentViewer url={pdfUrl} />
            {:else}
            {#if mode !== 'transcription'}
              <div class="viewer-pane"><div class="viewer-pane-heading"><p class="viewer-label">Original preview</p><div class="viewer-tools" aria-label="Original preview controls"><button type="button" aria-label="Zoom out" title="Zoom out" disabled={originalZoom <= .5} onclick={() => setOriginalZoom(originalZoom - .25)}>−</button><span aria-live="polite">{Math.round(originalZoom * 100)}%</span><button type="button" aria-label="Zoom in" title="Zoom in" disabled={originalZoom >= 2.5} onclick={() => setOriginalZoom(originalZoom + .25)}>+</button><button type="button" aria-label="Fit width" title="Fit width" onclick={() => setOriginalZoom(1)}>Fit width</button></div></div>
              {#if originalSourceError}<p class="form-message error" role="alert">Original file details are unavailable. {originalSourceError}</p>{/if}
              <div class="viewer-pane-scroll image-page-scroll" bind:this={originalScroller} onscroll={() => { detectScrolledPage(originalScroller); synchronizeScroll(originalScroller, transcriptionScroller); }}>
                {#if previewPages.length && !previewError}
                  {#each (pageLayout === 'continuous' ? previewPages : previewPages.filter((item) => item.page_number === selectedPage)) as previewPage (previewPage.page_number)}
                  <div class="image-page" data-page-number={previewPage.page_number}>
                  <div class="document-stage" style:width={previewStageWidth(originalZoom)} style:aspect-ratio={pageAspect(previewPage.page_number)}>
                    {#if pageErrors[previewPage.page_number]}<p class="viewer-status muted">Page {previewPage.page_number} could not be loaded.</p>
                    {:else}<img src={previewPage.url} data-page-number={previewPage.page_number} alt={`Original preview of ${document.title}, page ${previewPage.page_number}`} onload={previewLoaded} onerror={() => previewFailed(previewPage.page_number)} loading={pageLayout === 'continuous' ? 'lazy' : 'eager'} />{/if}
                    {#if transcription && pageDimensions[previewPage.page_number]?.width}
                      {#each transcription.spans.filter((span) => span.page_number === previewPage.page_number) as span}
                        {#if recoveredPolygon(span)}
                          <svg class="recovered-geometry" class:highlighted={hovered === span.ordinal} viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden="true"><polygon points={recoveredPolygon(span) ?? ''} role="presentation" onmouseenter={() => hover(span.ordinal)} onmouseleave={() => hover(null)} /></svg>
                        {:else}
                          <span aria-hidden="true" class:highlighted={hovered === span.ordinal} class="geometry-box" style={geometry(span, previewPage.page_number)} onmouseenter={() => hover(span.ordinal)} onmouseleave={() => hover(null)}></span>
                        {/if}
                      {/each}
                    {/if}
                    {#if recoveringLine && previewPage.page_number === selectedPage}<MissingLineSelector points={linePoints} onPoint={addLineCorner} />{/if}
                  </div>
                  </div>
                  {/each}
                {:else}<p class="viewer-status muted">{previewStatus()}</p>{/if}
              </div>
              </div>
            {/if}

            {#if mode !== 'original'}
              <div class="viewer-pane"><div class="viewer-pane-heading"><p class="viewer-label">Transcription</p><div class="viewer-tools" aria-label="Transcription controls"><button type="button" aria-label="Decrease transcription text size" title="Decrease text size" disabled={transcriptionFontSize <= .75} onclick={() => setTranscriptionFontSize(transcriptionFontSize - .125)}>A−</button><span aria-live="polite">{Math.round(transcriptionFontSize * 100)}%</span><button type="button" aria-label="Increase transcription text size" title="Increase text size" disabled={transcriptionFontSize >= 1.75} onclick={() => setTranscriptionFontSize(transcriptionFontSize + .125)}>A+</button>{#if mode === 'both'}<button class:active={scrollLocked} type="button" aria-pressed={scrollLocked} aria-label={scrollLocked ? 'Unlock pane scrolling' : 'Lock pane scrolling'} title={scrollLocked ? 'Unlock scrolling' : 'Lock scrolling'} onclick={() => setScrollLock(!scrollLocked)}>{scrollLocked ? '🔒' : '🔓'}</button>{/if}</div></div><div class="viewer-pane-scroll image-page-scroll" bind:this={transcriptionScroller} onscroll={() => { detectScrolledPage(transcriptionScroller); synchronizeScroll(transcriptionScroller, originalScroller); positionSuggestionMenu(); closeSelectionMenu(); }}>
                {#if previewError}<p class="form-message error" role="alert">{previewError}</p>{/if}
                {#if transcription && previewPages.length}
                  {#each (pageLayout === 'continuous' ? previewPages : previewPages.filter((item) => item.page_number === selectedPage)) as previewPage (previewPage.page_number)}
                  <div class="image-page" data-page-number={previewPage.page_number}>
                  <div class="document-stage transcription-stage" role="group" aria-label={`Transcribed document text, page ${previewPage.page_number}`} style:width={previewStageWidth(originalZoom)} style:aspect-ratio={pageAspect(previewPage.page_number)}>
                    {#if !pageErrors[previewPage.page_number]}<img class="transcription-underlay" src={previewPage.url} data-page-number={previewPage.page_number} alt="" aria-hidden="true" onload={previewLoaded} onerror={() => previewFailed(previewPage.page_number)} loading={pageLayout === 'continuous' ? 'lazy' : 'eager'} />{/if}
                    {#each transcription.spans.filter((span)=>span.page_number===previewPage.page_number) as span (span.id)}
                      <span class:flowing={!geometry(span, previewPage.page_number)} class:highlighted={mode === 'both' && hovered === span.ordinal} class="transcription-box" style={geometry(span, previewPage.page_number, .06)}>
                        <span role="group" aria-label={`Transcription line ${span.ordinal + 1}`} data-span-id={span.id} class="transcription-outline" style:font-size={scaledTranscriptionFontSize(transcriptionFontSize, originalZoom)} onmouseenter={() => hover(span.ordinal)} onmouseleave={() => hover(null)}>
                          {#each inlineSuggestionParts(span.normalized_content ?? span.content, suggestionLookup.get(span.id) ?? [], showSuggestions, activeSuggestionId) as part}
                            {#if part.suggestion}
                              <span class:active={activeSuggestionId === part.suggestion.id} class="inline-suggestion" role="button" tabindex="0" data-suggestion-id={part.suggestion.id} aria-label={`Open ${part.suggestion.type === 'transcription_correction' ? 'transcription' : part.suggestion.type} suggestion for ${part.text}`} onclick={() => { if ((!window.getSelection() || window.getSelection()?.isCollapsed) && part.suggestion) void openSuggestion(part.suggestion, true); }} onkeydown={(event) => { if ((event.key === 'Enter' || event.key === ' ') && part.suggestion) { event.preventDefault(); void openSuggestion(part.suggestion, true); } }}>{part.text}</span>
                            {:else}{part.text}{/if}
                          {/each}
                        </span>
                      </span>
                    {/each}
                  </div>
                  </div>
                  {/each}
                {:else}<p class="viewer-status muted">{transcriptionStatus()}</p>{/if}
              </div>
              </div>
            {/if}
            {/if}
          </div>

          {#if metadataOpen}
            <aside class="metadata-panel" aria-label="Document metadata" bind:this={metadataPanel}>
              <div class="metadata-header"><p class="eyebrow">Details</p><button class="text-button" type="button" aria-label="Close details" onclick={() => { cancelLineRecovery(); metadataOpen = false; }}>×</button></div>
              <div class="metadata-suggestion-controls">
                <label class="metadata-inline-toggle"><span>Show suggestions inline</span><input type="checkbox" role="switch" checked={showSuggestions} disabled={!ocrSuggestionTools} onchange={(event) => { showSuggestions = event.currentTarget.checked; requestAnimationFrame(positionSuggestionMenu); }} /></label>
                <button class="button quiet" type="button" disabled title="Not available yet">Reset suggestions</button>
              </div>
              <DocumentPersonsSidebar
                documentId={document.id}
                persons={document.persons ?? []}
                {suggestions}
                editable={canEditDocument}
                onRefresh={async () => { if (document) document = await getDocument(document.id); }}
              />
              <section class="metadata-transcription" aria-label="Transcription tools">
                <h3><button type="button" class="metadata-section-toggle" aria-expanded={transcriptionOpen} onclick={() => transcriptionOpen = !transcriptionOpen}><span aria-hidden="true">{transcriptionOpen ? '⌄' : '›'}</span> Transcription</button></h3>
                {#if transcriptionOpen}
              <DocumentSuggestionSidebar
                {suggestions}
                activeId={activeSuggestionId}
                draft={proposalDraft}
                availableMessage={suggestionAvailability}
                interactive={ocrSuggestionTools}
                canUpdate={canUpdateTranscription(document.permission)}
                submitting={submittingProposal}
                error={proposalError || suggestionsError}
                onSelect={(suggestion) => void openSuggestion(suggestion)}
                onSubmit={(action, replacement) => void submitCorrection(action, replacement)}
                onCancel={() => { proposalDraft = null; proposalError = ''; window.getSelection()?.removeAllRanges(); }}
              />
              <div class="metadata-actions" aria-label="Document actions">
                <button class="button quiet" class:active={recoveringLine} type="button" aria-pressed={recoveringLine} disabled={!canRecoverLine} title={canRecoverLine ? 'Draw a missing OCR line' : 'Available for normalized OCR documents'} onclick={() => { if (recoveringLine) cancelLineRecovery(); else { lineMessage = ''; recoveringLine = true; mode = 'both'; closeSuggestion(); closeSelectionMenu(); } }}>Add missing line</button>
                <button class="button quiet" type="button" disabled title="Not available yet">Re-transcribe</button>
                <button class="button quiet" type="button" disabled title="Not available yet">Re-embed</button>
              </div>
              {#if lineMessage}<p class="form-message" role="status">{lineMessage}</p>{/if}
              {#if lineDraftsError}<p class="form-message error" role="alert">{lineDraftsError}</p>{/if}
              {#if recoveringLine}
                <section class="line-recovery-panel" aria-label="Add missing line">
                  <strong>Click to draw the bounding box</strong>
                  <p>{#if linePoints.length < 4}Choose corner {linePoints.length + 1} of 4 in any order.{:else}Review or enter the text, then place it in reading order.{/if}</p>
                  <div class="line-recovery-actions"><button class="button quiet" type="button" disabled={lineBusy} onclick={() => { linePoints = []; lineDraft = ''; lineDraftId = ''; lineReviewing = false; lineError = ''; }}>Start over</button><button class="button quiet" type="button" disabled={lineBusy} onclick={cancelLineRecovery}>Cancel</button></div>
                  {#if linePoints.length === 4}
                    <div class="line-recovery-fields">
                      <div class="line-recovery-actions"><button class="button quiet" type="button" disabled={lineBusy} onclick={() => void transcribeSelectedLine()}>{lineBusy ? 'Queuing…' : 'Send to transcribe'}</button><button class="button quiet" type="button" disabled={lineBusy} onclick={() => { lineReviewing = true; lineDraft = ''; lineDraftId = ''; }}>Enter text manually</button></div>
                      {#if lineReviewing}
                        <label>Review line text <input type="text" bind:value={lineDraft} maxlength="2000" spellcheck="true" disabled={lineBusy} /></label>
                        <label>Place after <select bind:value={lineAfterSpanId} disabled={lineBusy}><option value="">Start of page</option>{#each transcription?.spans.filter((span) => span.page_number === selectedPage) ?? [] as span (span.id)}<option value={span.id}>{span.original_transcription.slice(0, 80)}</option>{/each}</select></label>
                        <button class="button primary" type="button" disabled={lineBusy || !lineDraft.trim()} onclick={() => void saveRecoveredLine()}>Add line</button>
                      {/if}
                    </div>
                  {/if}
                  {#if lineError}<p class="form-message error" role="alert">{lineError}</p>{/if}
                </section>
              {/if}
              {#if canRecoverLine && lineOCRDrafts.length}
                <section class="metadata-drafts" aria-label="Line transcription drafts">
                  <div class="metadata-drafts-heading"><strong>Line drafts</strong><button class="text-button" type="button" onclick={() => document && void refreshLineOCRDrafts(document.id)}>Refresh</button></div>
                  {#each lineOCRDrafts as draft (draft.id)}
                    <div class="metadata-draft"><p>Page {draft.page_number} · {draft.state === 'ready' ? draft.text : draft.state === 'failed' ? 'Transcription failed. Select the line again or enter it manually.' : 'Transcribing…'}</p><div class="line-recovery-actions">{#if draft.state === 'ready'}<button class="button quiet" type="button" onclick={() => void reviewLineOCRDraft(draft)}>Review</button>{/if}<button class="button quiet" type="button" onclick={() => void dismissLineOCRDraft(draft.id)}>Dismiss</button></div></div>
                  {/each}
                </section>
              {/if}
              <details class="metadata-advanced" open><summary>Advanced</summary>
                <dl>
                  <dt>{transcription?.method === 'tika' ? 'Text extraction model' : 'OCR model'}</dt><dd>{transcription?.model ?? 'Not available'}</dd>
                  <dt>Normalization</dt><dd>{document.normalization_processing_state}{#if document.normalization_processing_state === 'failed'} · {failureReference('normalization')}{/if}</dd>
                  <dt>Segmentation</dt><dd>{document.segmentation_processing_state}{#if document.segmentation_processing_state === 'failed'} · {failureReference('segmentation')}{/if}</dd>
                  <dt>Added</dt><dd>{formatDate(document.created_at)}</dd>
                </dl>
              </details>
                {/if}
              </section>
            </aside>
          {/if}
        </div>
        {#if activeSuggestion && suggestionMenuVisible && ocrSuggestionTools}
          {#key activeSuggestion.id}
            <InlineSuggestionMenu
              suggestion={activeSuggestion}
              canReview={canReviewInlineSuggestion(document.permission, activeSuggestion)}
              busy={reviewingSuggestion}
              error={reviewError}
              left={suggestionMenuLeft}
              top={suggestionMenuTop}
              onClose={closeSuggestion}
              onReview={(action, replacement) => void reviewActiveSuggestion(action, replacement)}
            />
          {/key}
        {/if}
        {#if inlineDraft && ocrSuggestionTools}
          {#key `${inlineDraft.spanId}:${inlineDraft.offset}:${inlineDraft.originalText}`}
            <InlineCorrectionMenu
              originalText={inlineDraft.originalText}
              canUpdate={canUpdateTranscription(document.permission)}
              busy={inlineSaving}
              error={inlineError}
              left={inlineMenuLeft}
              top={inlineMenuTop}
              onClose={closeSelectionMenu}
              onSubmit={(action, replacement) => void submitInlineCorrection(action, replacement)}
            />
          {/key}
        {/if}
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
