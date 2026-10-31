<script lang="ts">
  import { onMount, tick } from 'svelte';
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import AppShell from '#lib/AppShell.svelte';
  import DetailsMenu from '#lib/DetailsMenu.svelte';
  import CollapsibleSection from '#lib/CollapsibleSection.svelte';
  import ToggleSwitch from '#lib/ToggleSwitch.svelte';
  import SegmentedControl from '#lib/SegmentedControl.svelte';
  import PdfDocumentViewer from '#lib/PdfDocumentViewer.svelte';
  import PdfPersonTagMenu from '#lib/PdfPersonTagMenu.svelte';
  import type { PersonMenuAnchor } from '#lib/person-menu-position.ts';
  import { pdfPersonMentions } from '#lib/pdf-person-highlights.ts';
  import ContinuousDocumentViewer from '#lib/ContinuousDocumentViewer.svelte';
  import DocumentSuggestionSidebar from '#lib/DocumentSuggestionSidebar.svelte';
  import DocumentPersonsSidebar from '#lib/DocumentPersonsSidebar.svelte';
  import DocumentProcessingDetails from '#lib/DocumentProcessingDetails.svelte';
  import DocumentClassificationSidebar from '#lib/DocumentClassificationSidebar.svelte';
  import DocumentMetadataEditor from '#lib/DocumentMetadataEditor.svelte';
  import InlineSuggestionMenu from '#lib/InlineSuggestionMenu.svelte';
  import InlineCorrectionMenu from '#lib/InlineCorrectionMenu.svelte';
  import MissingLineSelector from '#lib/MissingLineSelector.svelte';
  import RetranscribeConfirmation from '#lib/RetranscribeConfirmation.svelte';
  import { recoveredPolygonPoints, suggestedLineAnchor } from '#lib/line-recovery.ts';
  import { addRecoveredLine, lineDraftReviewStatus, loadLineOCRDrafts, removeLineOCRDraft, requestLineTranscription } from '#lib/document-line-recovery-presenter.ts';
  import { loadDocumentViewerData, queueDocumentRetranscription, refreshViewerPersons } from '#lib/document-viewer-presenter.ts';
  import { canUseOcrSuggestions, suggestionAvailability as modelSuggestionAvailability, failureReference as modelFailureReference, previewStatus, transcriptionStatus } from '#lib/document-viewer-model.ts';
  import { isOutsideViewerPopup } from '#lib/viewer-popup.ts';
  import { clampPage, pageAspect as pageAspectForSize, pageAtViewportAnchor, pageFromHash, pageHash, type PageLayout } from '#lib/viewer-pages.ts';
  import { boundingBoxStyle } from '#lib/viewer-geometry.ts';
  import { findViewerMarker } from '#lib/viewer-marker.ts';
  import { personHighlightDraft } from '#lib/person-highlight-context.ts';
  import { previewStageWidth, scaledTranscriptionFontSize } from '#lib/viewer-scale.ts';
  import { canReviewInlineSuggestion, canUpdateTranscription, inlineDocumentParts, selectedTextMatches, selectedWordDraft, suggestionsBySpan, type CorrectionDraft } from '#lib/document-suggestions.ts';
  import { submitTranscriptionCorrection, reviewTranscriptionSuggestion, type CorrectionAction } from '#lib/document-suggestion-presenter.ts';
  import { currentUser, formatApiError, type Document, type DocumentJob, type DocumentSuggestion, type LineOCRDraft, type Transcription, type TranscriptionSpan, type PersonTagDraft, type User } from '#lib/api.ts';

  let user = $state<User | null>(null);
  let document = $state<Document | null>(null);
  let transcription = $state<Transcription | null>(null);
  let suggestions = $state<DocumentSuggestion[]>([]);
  let processingJobs = $state<DocumentJob[]>([]);
  let processingLookupError = $state('');
  let retranscribeOpen = $state(false);
  let retranscribeBusy = $state(false);
  let retranscribeError = $state('');
  let retranscribeMessage = $state('');
  let previewUrl = $state('');
  let pdfUrl = $state('');
  let continuousHtmlUrl = $state('');
  let previewPages = $state<{page_number:number;url:string}[]>([]);
  let selectedPage = $state(1);
  let pageLayout = $state<PageLayout>('continuous');
  let pageDimensions = $state<Record<number, { width: number; height: number }>>({});
  let pageErrors = $state<Record<number, boolean>>({});
  let navigatingPage = $state(false);
  let previewNaturalWidth = $state(0);
  let previewNaturalHeight = $state(0);
  let sourceNaturalWidth = $state(0);
  let sourceNaturalHeight = $state(0);
  let loading = $state(true);
  let error = $state('');
  let sessionLoading = $state(true);
  let sessionError = $state('');
  let previewError = $state('');
  let originalSourceError = $state('');
  let transcriptionError = $state('');
  let suggestionsError = $state('');
  let mode = $state<'original' | 'transcription' | 'both'>('both');
  let metadataOpen = $state(true);
  let detailsView = $state<'overview' | 'people' | 'text' | 'activity'>('overview');
  let processingOpen = $state(false);
  let hovered = $state<number | null>(null);
  let scrollLocked = $state(true);
  let originalZoom = $state(1);
  let transcriptionFontSize = $state(1);
  let originalScroller: HTMLDivElement | undefined = $state();
  let transcriptionScroller: HTMLDivElement | undefined = $state();
  let synchronizingScroll = $state(false);
  let metadataPanel: HTMLElement | undefined = $state();
  let showSuggestions = $state(false);
  let showInlinePersonTags = $state(true);
  let activePersonReferenceId = $state('');
  let pdfReferenceId = $state('');
  let continuousReferenceId = $state('');
  let referenceRequest = $state(0);
  let activeSearchSpanId = $state('');
  let activeSuggestionId = $state<string | null>(null);
  let suggestionMenuVisible = $state(false);
  let suggestionMenuLeft = $state(0);
  let suggestionMenuTop = $state(0);
  let proposalDraft = $state<CorrectionDraft | null>(null);
  let manualPersonDraft = $state<PersonTagDraft | null>(null);
  let selectedPersonSuggestion = $state<DocumentSuggestion | null>(null);
  let personMenuAnchor = $state<PersonMenuAnchor | null>(null);
  let inlineDraft = $state<CorrectionDraft | null>(null);
  let inlinePersonSuggestion = $state<DocumentSuggestion | null>(null);
  let inlineMenuLeft = $state(0);
  let inlineMenuTop = $state(0);
  let inlineError = $state('');
  let inlineSaving = $state(false);
  let proposalError = $state('');
  let reviewError = $state('');
  let submittingProposal = $state(false);
  let reviewingSuggestion = $state(false);
  let recoveringLine = $state(false);
  let linePoints = $state<[number, number][]>([]);
  let lineDraft = $state('');
  let lineAfterSpanId = $state('');
  let lineBusy = $state(false);
  let lineError = $state('');
  let lineMessage = $state('');
  let lineReviewing = $state(false);
  let lineDraftId = $state('');
  let lineOCRDrafts = $state<LineOCRDraft[]>([]);
  let lineDraftsError = $state('');

  let ocrPageView = $derived(!continuousHtmlUrl && (!pdfUrl || (transcription?.method === 'paddleocr' && previewPages.length > 0)));
  let ocrSuggestionTools = $derived(canUseOcrSuggestions(transcription, ocrPageView ? '' : pdfUrl, continuousHtmlUrl));
  let canRecoverLine = $derived(ocrSuggestionTools && (document?.permission === 'edit' || document?.permission === 'own') && !!previewUrl);
  let canEditDocument = $derived(document?.permission === 'edit' || document?.permission === 'share' || document?.permission === 'own');
  let activeSuggestion = $derived(suggestions.find((suggestion) => suggestion.id === activeSuggestionId) ?? null);
  let suggestionLookup = $derived(suggestionsBySpan(suggestions));
  let suggestionAvailability = $derived(modelSuggestionAvailability(transcription, ocrPageView ? '' : pdfUrl, continuousHtmlUrl));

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

  function stageStatusLabel(status: string) {
    return ({ not_started: 'Not started', queued: 'Queued', dispatching: 'Queued', processing: 'Running', running: 'Running', succeeded: 'Complete', failed: 'Failed', stale: 'Out of date' } as Record<string, string>)[status] ?? status.replaceAll('_', ' ');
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
      const viewerData = await loadDocumentViewerData(id);
      document = viewerData.document;
      processingJobs = viewerData.processingJobs;
      processingLookupError = viewerData.processingLookupError;
      previewPages = viewerData.previewPages?.map(({ page_number, url }) => ({ page_number, url })) ?? [];
      previewError = viewerData.previewError;
      originalSourceError = viewerData.originalSourceError;
      continuousHtmlUrl = viewerData.continuousHtmlUrl;
      pdfUrl = viewerData.pdfUrl;
      transcription = viewerData.transcription;
      transcriptionError = viewerData.transcriptionError;
      suggestions = viewerData.suggestions;
      suggestionsError = viewerData.suggestionsError;
      lineOCRDrafts = viewerData.lineOCRDrafts;
      lineDraftsError = viewerData.lineDraftsError;

      if (previewPages.length) {
        const requestedPage = pageFromHash(window.location.hash);
        selectedPage = requestedPage === null ? previewPages[0].page_number : clampPage(requestedPage, previewPages.length);
        previewUrl = previewPages.find((item) => item.page_number === selectedPage)?.url ?? previewPages[0].url;
        await measurePreview(previewUrl);
        pageDimensions = { [selectedPage]: { width: previewNaturalWidth, height: previewNaturalHeight } };
      }

      if (viewerData.originalSource && ['image/jpeg', 'image/png', 'image/webp'].includes(document.declared_mime_type)) {
        await measureSource(viewerData.originalSource.url, id);
      }
    } catch (reason) {
      error = formatApiError(reason, 'The document could not be loaded.');
    } finally {
      loading = false;
      if (previewPages.length && pageLayout === 'continuous') {
        await tick();
        scrollToPage(selectedPage);
      }
      const referenceID = page.url.searchParams.get('person_reference');
      const searchSpanID = page.url.searchParams.get('search_span');
      if (referenceID) await scrollToPersonReference(referenceID);
      else if (searchSpanID) await scrollToSearchSpan(searchSpanID);
    }
  }

  async function scrollToSearchSpan(spanID: string) {
    const span = transcription?.spans.find((item) => item.id === spanID);
    if (!span) return;
    mode = 'both';
    if (span.page_number !== selectedPage) await showPage(span.page_number, false);
    await tick();
    const marker = findViewerMarker(transcriptionScroller, 'span-id', spanID);
    if (!marker) return;
    marker.scrollIntoView({ block: 'center', behavior: 'smooth' });
    activeSearchSpanId = spanID;
    setTimeout(() => { if (activeSearchSpanId === spanID) activeSearchSpanId = ''; }, 3500);
  }

  async function scrollToPersonReference(referenceID: string) {
    const reference = suggestions.find((item) => item.id === referenceID && item.type === 'person' && item.state === 'accepted');
    const span = reference && transcription?.spans.find((item) => item.id === reference.span_id);
    if (!reference || !span) return;
    referenceRequest++;
    if (pdfUrl && transcription?.method === 'pdfium') {
      pdfReferenceId = referenceID;
      return;
    }
    if (continuousHtmlUrl) {
      continuousReferenceId = referenceID;
      return;
    }
    showInlinePersonTags = true;
    mode = 'both';
    if (span.page_number !== selectedPage) await showPage(span.page_number, false);
    await tick();
    const marker = findViewerMarker(transcriptionScroller, 'person-reference-id', referenceID);
    if (!marker) return;
    marker.scrollIntoView({ block: 'center', behavior: 'smooth' });
    activePersonReferenceId = referenceID;
    setTimeout(() => { if (activePersonReferenceId === referenceID) activePersonReferenceId = ''; }, 2500);
  }

  async function navigatePersonReference(referenceID: string) {
    const reference = suggestions.find((item) => item.id === referenceID && item.type === 'person' && item.state === 'accepted');
    const span = reference && transcription?.spans.find((item) => item.id === reference.span_id);
    if (!span) return;
    const url = new URL(window.location.href);
    url.searchParams.set('person_reference', referenceID);
    url.hash = pageHash(span.page_number);
    window.history.pushState(window.history.state, '', url);
    await scrollToPersonReference(referenceID);
  }

  async function refreshLineOCRDrafts(documentId: string) {
    const result = await loadLineOCRDrafts(documentId);
    if (result.status === 'success') {
      lineOCRDrafts = result.drafts;
      lineDraftsError = '';
    } else {
      lineDraftsError = result.message;
    }
  }

  async function dismissLineOCRDraft(draftId: string) {
    if (!document) return;
    const result = await removeLineOCRDraft(document.id, draftId, lineOCRDrafts);
    if (result.status === 'success') {
      lineOCRDrafts = result.drafts;
      if (lineDraftId === draftId) cancelLineRecovery();
    } else {
      lineDraftsError = result.message;
    }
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
    return pageAspectForSize(pageNumber, selectedPage, pageDimensions, { width: previewNaturalWidth, height: previewNaturalHeight });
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
    const bounds = scroller.getBoundingClientRect();
    const pageNumber = pageAtViewportAnchor(
      stages.map((stage) => ({ pageNumber: Number(stage.dataset.pageNumber), top: stage.getBoundingClientRect().top })),
      bounds.top, bounds.height
    );
    if (pageNumber !== null && pageNumber !== selectedPage) {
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
    return boundingBoxStyle(span.source_geometry, pageSize.width, pageSize.height, transcriptionPadding);
  }

  function openRetranscription() {
    if (!document || !user || retranscribeBusy) return;
    retranscribeError = '';
    retranscribeMessage = '';
    if (localStorage.getItem(`archivelens.retranscribe.skip-warning.${user.id}`) === 'true') {
      void startRetranscription(true, false);
    } else retranscribeOpen = true;
  }

  async function startRetranscription(keepRecoveredLines: boolean, skipFutureWarnings: boolean) {
    if (!document || !user || retranscribeBusy) return;
    retranscribeBusy = true;
    retranscribeError = '';
    try {
      const queued = await queueDocumentRetranscription(document, processingJobs, keepRecoveredLines);
      if (skipFutureWarnings) localStorage.setItem(`archivelens.retranscribe.skip-warning.${user.id}`, 'true');
      processingJobs = queued.processingJobs;
      document = queued.document;
      retranscribeMessage = 'Re-transcription queued. Earlier versions remain in history.';
      retranscribeOpen = false;
    } catch (reason) {
      retranscribeError = formatApiError(reason, 'Re-transcription could not be started. Reload before trying again.');
    } finally {
      retranscribeBusy = false;
    }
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
      const result = await requestLineTranscription({
        documentId: document.id,
        transcriptionId: transcription.id,
        pageNumber: selectedPage,
        points: linePoints
      });
      if (result.status === 'success') {
        lineOCRDrafts = [result.draft, ...lineOCRDrafts];
        cancelLineRecovery();
        lineMessage = 'Line transcription queued. You can keep viewing this document and return later to review it.';
      } else if (result.status === 'failed') {
        lineError = result.message;
      }
    } finally { lineBusy = false; }
  }

  async function reviewLineOCRDraft(draft: LineOCRDraft) {
    if (!transcription) return;
    const status = lineDraftReviewStatus(draft, transcription.id);
    if (status === 'not-ready') return;
    if (status === 'stale') {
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
      const result = await addRecoveredLine({
        documentId: document.id,
        transcriptionId: transcription.id,
        pageNumber: selectedPage,
        points: linePoints,
        content: lineDraft,
        afterSpanId: lineAfterSpanId,
        draftId: lineDraftId
      });
      if (result.status === 'success') {
        transcription = result.transcription;
        document = result.document;
        lineMessage = result.message;
        cancelLineRecovery();
        await refreshLineOCRDrafts(document.id);
      } else if (result.status === 'saved-refresh-failed') {
        cancelLineRecovery();
        lineMessage = result.message;
        metadataOpen = true;
        detailsView = 'text';
      } else if (result.status === 'failed') {
        lineError = result.message;
      }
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
  function failureReference(jobType: DocumentJob['job_type']) {
    return modelFailureReference(processingJobs, jobType, document?.id ?? page.params.id ?? '');
  }

  function closeSuggestion() {
    activeSuggestionId = null;
    suggestionMenuVisible = false;
    reviewError = '';
  }

  function closeSelectionMenu() {
    inlineDraft = null;
    inlinePersonSuggestion = null;
    inlineError = '';
  }

  function positionSuggestionMenu() {
    if (!activeSuggestionId || !transcriptionScroller) return;
    const marker = findViewerMarker(transcriptionScroller, 'suggestion-id', activeSuggestionId);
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
      detailsView = 'text';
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
    const marker = findViewerMarker(transcriptionScroller, 'suggestion-id', suggestion.id);
    if (!marker) {
      proposalError = 'This suggestion cannot be located in the current transcription.';
      metadataOpen = true;
      detailsView = 'text';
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
      detailsView = 'text';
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
      detailsView = 'text';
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
    detailsView = 'text';
    void tick().then(() => requestAnimationFrame(() => metadataPanel?.querySelector<HTMLElement>('.suggestion-proposal')?.scrollIntoView({ block: 'nearest', behavior: 'smooth' })));
  }

  function openPersonSuggestion(suggestion: DocumentSuggestion, target: HTMLElement) {
    const rect = target.getBoundingClientRect();
    personMenuAnchor = { left: rect.left, top: rect.top, right: rect.right, bottom: rect.bottom };
    selectedPersonSuggestion = suggestion; manualPersonDraft = null;
  }

  function tagSelectedPerson(selection: CorrectionDraft | null, target: EventTarget | null) {
    if (!document || !transcription?.normalization_version_id || !selection || !(target instanceof HTMLElement) || !canUpdateTranscription(document.permission)) return;
    const word = selectedWordDraft(selection);
    if (!word || Array.from(word.originalText).length > 200 || /[\r\n]/u.test(word.originalText)) return;
    const selectionRange = window.getSelection();
    const range = selectionRange?.rangeCount ? selectionRange.getRangeAt(0) : null;
    const rect = range && range.toString() === selection.originalText ? range.getBoundingClientRect() : target.getBoundingClientRect();
    personMenuAnchor = { left: rect.left, top: rect.top, right: rect.right, bottom: rect.bottom };
    manualPersonDraft = { normalization_version_id: transcription.normalization_version_id, span_id: word.spanId, content_offset: word.offset, original_text: word.originalText };
    proposalDraft = null;
    closeSelectionMenu();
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

  function openSelectionContextMenu(event: MouseEvent) {
    if (event.type !== 'contextmenu' || !ocrSuggestionTools || !(event.target instanceof Element)) return;
    const highlight = event.target.closest<HTMLElement>('[data-person-suggestion-id], [data-person-reference-id]');
    let highlightSuggestion: DocumentSuggestion | null = null;
    let selected = highlight ? null : selectedTranscriptionRange(event);
    if (highlight && transcriptionScroller?.contains(highlight)) {
      const id = highlight.dataset.personSuggestionId ?? highlight.dataset.personReferenceId;
      const suggestion = suggestions.find((item) => item.id === id && item.type === 'person' && (item.state === 'proposed' || item.state === 'accepted'));
      const span = suggestion && transcription?.spans.find((item) => item.id === suggestion.span_id);
      const draft = suggestion && span ? personHighlightDraft(suggestion, span) : null;
      if (suggestion && draft) {
        highlightSuggestion = suggestion;
        selected = { draft, rect: highlight.getBoundingClientRect() };
      }
    }
    if (!selected) return;
    const wordDraft = selectedWordDraft(selected.draft);
    if (!wordDraft) return;
    event.preventDefault();
    closeSuggestion();
    proposalDraft = null;
    proposalError = '';
    inlineDraft = wordDraft;
    inlinePersonSuggestion = highlightSuggestion;
    inlineError = '';
    inlineMenuLeft = Math.max(8, Math.min(selected.rect.left, window.innerWidth - 280));
    inlineMenuTop = selected.rect.bottom + 288 < window.innerHeight
      ? selected.rect.bottom + 8
      : Math.max(8, selected.rect.top - 288);
  }

  async function submitCorrection(action: CorrectionAction, replacement: string) {
    if (!document || !transcription?.normalization_version_id || !proposalDraft || submittingProposal) return;
    const draft = proposalDraft;
    submittingProposal = true;
    proposalError = '';
    try {
      const result = await submitTranscriptionCorrection({
        action,
        documentId: document.id,
        permission: document.permission,
        normalizationVersionId: transcription.normalization_version_id,
        draft,
        replacement
      });
      if (result.status === 'saved') {
        proposalDraft = null;
        window.getSelection()?.removeAllRanges();
        if (result.transcription) transcription = result.transcription;
        suggestions = result.suggestions;
      } else if (result.status === 'saved-refresh-failed') {
        proposalDraft = null;
        window.getSelection()?.removeAllRanges();
        proposalError = result.message;
      } else if (result.status !== 'ignored') {
        proposalError = result.message;
      }
    } finally {
      submittingProposal = false;
    }
  }

  async function submitInlineCorrection(action: CorrectionAction, replacement: string) {
    if (!document || !transcription?.normalization_version_id || !inlineDraft || inlineSaving) return;
    const draft = inlineDraft;
    inlineSaving = true;
    inlineError = '';
    try {
      const result = await submitTranscriptionCorrection({
        action,
        documentId: document.id,
        permission: document.permission,
        normalizationVersionId: transcription.normalization_version_id,
        draft,
        replacement
      });
      if (result.status === 'saved') {
        if (result.transcription) transcription = result.transcription;
        suggestions = result.suggestions;
        closeSelectionMenu();
        window.getSelection()?.removeAllRanges();
      } else if (result.status === 'saved-refresh-failed') {
        closeSelectionMenu();
        proposalError = result.message;
        metadataOpen = true;
        detailsView = 'text';
      } else if (result.status === 'failed') {
        inlineError = result.message;
      }
    } finally {
      inlineSaving = false;
    }
  }

  async function reviewActiveSuggestion(action: 'accept' | 'reject' | 'change', replacement?: string, optionText?: string) {
    if (!document || !activeSuggestion || reviewingSuggestion) return;
    reviewingSuggestion = true;
    reviewError = '';
    try {
      const result = await reviewTranscriptionSuggestion({
        documentId: document.id,
        permission: document.permission,
        suggestion: activeSuggestion,
        action,
        replacement,
        optionText
      });
      if (result.status === 'saved') {
        if (result.transcription) transcription = result.transcription;
        suggestions = result.suggestions;
        closeSuggestion();
      } else if (result.status === 'saved-refresh-failed') {
        closeSuggestion();
        proposalError = result.message;
        metadataOpen = true;
        detailsView = 'text';
      } else if (result.status === 'failed') {
        reviewError = result.message;
      }
    } finally {
      reviewingSuggestion = false;
    }
  }

  function handleViewerKeydown(event: KeyboardEvent) {
    if (event.key === 'Escape' && activeSuggestionId) closeSuggestion();
    if (event.key === 'Escape' && inlineDraft) closeSelectionMenu();
  }

  function dismissPopupsOnOutsidePointer(event: PointerEvent) {
    if (!isOutsideViewerPopup(event.composedPath())) return;
    if (activeSuggestionId) closeSuggestion();
    if (inlineDraft) closeSelectionMenu();
    if (manualPersonDraft || selectedPersonSuggestion) {
      manualPersonDraft = null;
      selectedPersonSuggestion = null;
      personMenuAnchor = null;
    }
  }
</script>

<svelte:window onresize={() => { positionSuggestionMenu(); closeSelectionMenu(); }} onkeydown={handleViewerKeydown} onpointerdowncapture={dismissPopupsOnOutsidePointer} onmouseup={captureTranscriptionSelection} oncontextmenu={openSelectionContextMenu} />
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
      <section class="document-viewer" aria-live="polite" aria-label="Document viewer">
        {#if processingLookupError}<p class="form-message error" role="alert">{processingLookupError} Give the administrator document ID {document.id}.</p>{/if}
        {#if manualPersonDraft || selectedPersonSuggestion}<div class="ocr-person-tag-popup"><PdfPersonTagMenu suggestion={selectedPersonSuggestion ?? undefined} draft={manualPersonDraft ?? undefined} anchor={personMenuAnchor ?? undefined} documentId={document.id} onRefresh={async () => {
          const refreshed = await refreshViewerPersons(document!.id);
          document = refreshed.document; suggestions = refreshed.suggestions;
        }} onClose={() => { manualPersonDraft = null; selectedPersonSuggestion = null; personMenuAnchor = null; }} /></div>{/if}
        <div class="transcription-heading viewer-heading">
          <div class="viewer-actions">
            {#if ocrPageView}
              {#if previewPages.length > 1}
                <div class="viewer-page-nav" aria-label="Page navigation">
                  <button type="button" aria-label="Previous page" disabled={selectedPage <= 1 || recoveringLine} onclick={() => void showPage(selectedPage - 1)}>‹</button>
                  <span aria-live="polite">{selectedPage} / {previewPages.length}</span>
                  <button type="button" aria-label="Next page" disabled={selectedPage >= previewPages.length || recoveringLine} onclick={() => void showPage(selectedPage + 1)}>›</button>
                </div>
              {/if}
            {/if}
            <button class="button quiet detail-toggle" type="button" aria-expanded={metadataOpen} aria-controls="document-details" onclick={() => { if (metadataOpen && recoveringLine) cancelLineRecovery(); metadataOpen = !metadataOpen; }}><span aria-hidden="true">☷</span>{metadataOpen ? 'Hide details' : 'Details'}</button>
          </div>
        </div>
        {#if document.normalization_processing_state === 'failed'}<p class="form-message error" role="alert">Text normalization failed. {failureReference('normalization')}</p>{/if}
        {#if document.segmentation_processing_state === 'failed'}<p class="form-message error" role="alert">Text segmentation failed. {failureReference('segmentation')}</p>{/if}
        <div class:with-metadata={metadataOpen} class="viewer-layout">
          <div class="viewer-canvas" class:viewer-both={ocrPageView && mode === 'both'} class:with-page-layout={ocrPageView && previewPages.length > 1}>
            {#if ocrPageView}
              <div class="viewer-layout-controls">
                <SegmentedControl
                  label="Page layout"
                  value={pageLayout}
                  options={[{ value: 'continuous', label: 'Continuous' }, { value: 'paged', label: 'Pages' }]}
                  onchange={(layout) => void setPageLayout(layout)}
                />
                <SegmentedControl
                  label="Document view"
                  value={mode}
                  options={[{ value: 'original', label: 'Original' }, { value: 'transcription', label: 'Transcription' }, { value: 'both', label: 'Both' }]}
                  onchange={(view) => {
                    if (view === 'original') { mode = 'original'; closeSuggestion(); closeSelectionMenu(); }
                    else if (view === 'transcription') { cancelLineRecovery(); mode = 'transcription'; }
                    else mode = 'both';
                  }}
                />
              </div>
            {/if}
            {#if continuousHtmlUrl}
              <ContinuousDocumentViewer url={continuousHtmlUrl} referenceId={continuousReferenceId} {referenceRequest} {suggestions} spans={transcription?.spans ?? []} normalizationVersionId={transcription?.normalization_version_id ?? ''} canTag={document.permission === 'edit' || document.permission === 'own'} onTagSelection={(draft, anchor) => { manualPersonDraft = draft; selectedPersonSuggestion = null; personMenuAnchor = anchor; }} onSuggestionOpen={(suggestion, anchor) => { selectedPersonSuggestion = suggestion; manualPersonDraft = null; personMenuAnchor = anchor; }} onPersonOpen={(id) => void goto(`/persons/${id}`)} />
            {:else if pdfUrl && !ocrPageView}
              <PdfDocumentViewer url={pdfUrl} spans={transcription?.method === 'pdfium' ? transcription.spans : []} normalizationVersionId={transcription?.normalization_version_id ?? ''} mentions={transcription?.method === 'pdfium' ? pdfPersonMentions(transcription.spans, suggestions) : []} documentId={document.id} canTag={document.permission === 'edit' || document.permission === 'own'} referenceId={pdfReferenceId} {referenceRequest} onRefresh={async () => {
                if (!document) return;
                const refreshed = await refreshViewerPersons(document.id);
                document = refreshed.document;
                suggestions = refreshed.suggestions;
              }} />
            {:else}
            {#if mode !== 'transcription'}
              <div class="viewer-pane"><div class="viewer-pane-heading"><p class="viewer-label">Original preview</p><div class="viewer-tools" aria-label="Original preview controls"><button type="button" aria-label="Zoom out" title="Zoom out" disabled={originalZoom <= .5} onclick={() => setOriginalZoom(originalZoom - .25)}>−</button><span aria-live="polite">{Math.round(originalZoom * 100)}%</span><button type="button" aria-label="Zoom in" title="Zoom in" disabled={originalZoom >= 2.5} onclick={() => setOriginalZoom(originalZoom + .25)}>+</button><button type="button" aria-label="Fit width" title="Fit width" onclick={() => setOriginalZoom(1)}>Fit width</button></div></div>
              {#if originalSourceError}<p class="form-message error" role="alert">Original file details are unavailable. {originalSourceError}</p>{/if}
              <div class="viewer-pane-scroll image-page-scroll" bind:this={originalScroller} onscroll={() => { if (originalScroller) detectScrolledPage(originalScroller); synchronizeScroll(originalScroller, transcriptionScroller); }}>
                {#if previewPages.length && !previewError}
                  {#each (pageLayout === 'continuous' ? previewPages : previewPages.filter((item) => item.page_number === selectedPage)) as previewPage (previewPage.page_number)}
                  <div class="image-page" data-page-number={previewPage.page_number}>
                  <div class="document-stage" style:width={previewStageWidth(originalZoom)} style:aspect-ratio={pageAspect(previewPage.page_number)}>
                    {#if pageErrors[previewPage.page_number]}<p class="viewer-status muted">Page {previewPage.page_number} could not be loaded.</p>
                    {:else}<img src={previewPage.url} data-page-number={previewPage.page_number} alt={`Original preview of ${document.title}, page ${previewPage.page_number}`} onload={previewLoaded} onerror={() => previewFailed(previewPage.page_number)} loading={pageLayout === 'continuous' ? 'lazy' : 'eager'} />{/if}
                    {#if transcription && pageDimensions[previewPage.page_number]?.width}
                      {#each transcription.spans.filter((span) => span.page_number === previewPage.page_number) as span}
                        {#if recoveredPolygonPoints(span.source_geometry)}
                          <svg class="recovered-geometry" class:highlighted={hovered === span.ordinal} viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden="true"><polygon points={recoveredPolygonPoints(span.source_geometry) ?? ''} role="presentation" onmouseenter={() => hover(span.ordinal)} onmouseleave={() => hover(null)} /></svg>
                        {:else}
                          <span aria-hidden="true" class:highlighted={hovered === span.ordinal} class="geometry-box" style={geometry(span, previewPage.page_number)} onmouseenter={() => hover(span.ordinal)} onmouseleave={() => hover(null)}></span>
                        {/if}
                      {/each}
                    {/if}
                    {#if recoveringLine && previewPage.page_number === selectedPage}<MissingLineSelector points={linePoints} onPoint={addLineCorner} />{/if}
                  </div>
                  </div>
                  {/each}
                {:else}<p class="viewer-status muted">{previewStatus(document, processingJobs, document?.id ?? page.params.id ?? '', previewError)}</p>{/if}
              </div>
              </div>
            {/if}

            {#if mode !== 'original'}
              <div class="viewer-pane"><div class="viewer-pane-heading"><p class="viewer-label">Transcription</p><div class="viewer-tools" aria-label="Transcription controls"><button type="button" aria-label="Decrease transcription text size" title="Decrease text size" disabled={transcriptionFontSize <= .75} onclick={() => setTranscriptionFontSize(transcriptionFontSize - .125)}>A−</button><span aria-live="polite">{Math.round(transcriptionFontSize * 100)}%</span><button type="button" aria-label="Increase transcription text size" title="Increase text size" disabled={transcriptionFontSize >= 1.75} onclick={() => setTranscriptionFontSize(transcriptionFontSize + .125)}>A+</button>{#if mode === 'both'}<button class:active={scrollLocked} type="button" aria-pressed={scrollLocked} aria-label={scrollLocked ? 'Unlock pane scrolling' : 'Lock pane scrolling'} title={scrollLocked ? 'Unlock scrolling' : 'Lock scrolling'} onclick={() => setScrollLock(!scrollLocked)}>{scrollLocked ? '🔒' : '🔓'}</button>{/if}</div></div><div class="viewer-pane-scroll image-page-scroll" bind:this={transcriptionScroller} onscroll={() => { if (transcriptionScroller) detectScrolledPage(transcriptionScroller); synchronizeScroll(transcriptionScroller, originalScroller); positionSuggestionMenu(); closeSelectionMenu(); }}>
                {#if previewError}<p class="form-message error" role="alert">{previewError}</p>{/if}
                {#if transcription && previewPages.length}
                  {#each (pageLayout === 'continuous' ? previewPages : previewPages.filter((item) => item.page_number === selectedPage)) as previewPage (previewPage.page_number)}
                  <div class="image-page" data-page-number={previewPage.page_number}>
                  <div class="document-stage transcription-stage" role="group" aria-label={`Transcribed document text, page ${previewPage.page_number}`} style:width={previewStageWidth(originalZoom)} style:aspect-ratio={pageAspect(previewPage.page_number)}>
                    {#if !pageErrors[previewPage.page_number]}<img class="transcription-underlay" src={previewPage.url} data-page-number={previewPage.page_number} alt="" aria-hidden="true" onload={previewLoaded} onerror={() => previewFailed(previewPage.page_number)} loading={pageLayout === 'continuous' ? 'lazy' : 'eager'} />{/if}
                    {#each transcription.spans.filter((span)=>span.page_number===previewPage.page_number) as span (span.id)}
                      <span class:flowing={!geometry(span, previewPage.page_number)} class:highlighted={mode === 'both' && hovered === span.ordinal} class="transcription-box" style={geometry(span, previewPage.page_number, .06)}>
                        <span role="group" aria-label={`Transcription line ${span.ordinal + 1}`} data-span-id={span.id} class="transcription-outline" class:search-hit={activeSearchSpanId === span.id} style:font-size={scaledTranscriptionFontSize(transcriptionFontSize, originalZoom)} onmouseenter={() => hover(span.ordinal)} onmouseleave={() => hover(null)}>
                          {#each inlineDocumentParts(span.normalized_content ?? span.content, suggestionLookup.get(span.id) ?? [], showSuggestions, activeSuggestionId, showInlinePersonTags) as part}
                            {#if part.correction}
                              <span class="inline-suggestion" class:active={activeSuggestionId === part.correction.id} role="button" tabindex="0" data-suggestion-id={part.correction.id} aria-label={`Open transcription suggestion for ${part.text}`} onclick={(event) => { if (event.target instanceof Element && event.target.closest('.person-tag')) return; if (!window.getSelection() || window.getSelection()?.isCollapsed) void openSuggestion(part.correction!, true); }} onkeydown={(event) => { if (event.target instanceof Element && event.target.closest('.person-tag')) return; if (event.key === 'Enter' || event.key === ' ') { event.preventDefault(); void openSuggestion(part.correction!, true); } }}>
                                {#if part.personTags.length}{@const acceptedPerson = part.personTags.find((item) => item.state === 'accepted' && item.person_id)}{@const suggestedPersons = part.personTags.filter((item) => item.state === 'proposed')}{#if acceptedPerson?.person_id}<a class="person-tag person-tag-accepted" class:person-tag-active={activePersonReferenceId === acceptedPerson.id} data-person-reference-id={acceptedPerson.id} href={`/persons/${acceptedPerson.person_id}`} aria-label={`View ${document?.persons?.find((person) => person.id === acceptedPerson.person_id)?.first_name ?? 'tagged Person'}`}>{part.text}</a>{:else}{#if suggestedPersons.length}<button type="button" class="person-tag person-tag-suggested" data-person-suggestion-id={suggestedPersons[0].id} onclick={(event) => openPersonSuggestion(suggestedPersons[0], event.currentTarget)}>{part.text}</button>{:else}<span>{part.text}</span>{/if}{/if}{:else}{part.text}{/if}
                              </span>
                            {:else if part.personTags.length}
                              {@const acceptedPerson = part.personTags.find((item) => item.state === 'accepted' && item.person_id)}
                              {@const suggestedPersons = part.personTags.filter((item) => item.state === 'proposed')}
                              {#if acceptedPerson?.person_id}<a class="person-tag person-tag-accepted" class:person-tag-active={activePersonReferenceId === acceptedPerson.id} data-person-reference-id={acceptedPerson.id} href={`/persons/${acceptedPerson.person_id}`} aria-label={`View ${document?.persons?.find((person) => person.id === acceptedPerson.person_id)?.first_name ?? 'tagged Person'}`}>{part.text}</a>{:else if suggestedPersons.length}<button type="button" class="person-tag person-tag-suggested" data-person-suggestion-id={suggestedPersons[0].id} onclick={(event) => openPersonSuggestion(suggestedPersons[0], event.currentTarget)}>{part.text}</button>{/if}
                            {:else}{part.text}{/if}
                          {/each}
                        </span>
                      </span>
                    {/each}
                  </div>
                  </div>
                  {/each}
                {:else}<p class="viewer-status muted">{transcriptionStatus(document, processingJobs, document?.id ?? page.params.id ?? '', transcriptionError)}</p>{/if}
              </div>
              </div>
            {/if}
            {/if}
          </div>

          {#if metadataOpen}
            <DetailsMenu id="document-details" className="metadata-panel" eyebrow="Document details" title={document.title} bind:element={metadataPanel} onclose={() => { cancelLineRecovery(); metadataOpen = false; }}>
              <nav class="details-navigation" aria-label="Details sections">
                {#each ([['overview', 'Overview'], ['people', 'People'], ['text', 'Text'], ['activity', 'Activity']] as const) as [view, label]}
                  <button type="button" class:active={detailsView === view} aria-pressed={detailsView === view} onclick={() => { if (detailsView === 'text' && view !== 'text' && recoveringLine) cancelLineRecovery(); detailsView = view; metadataPanel?.scrollTo(0, 0); }}>{label}</button>
                {/each}
              </nav>
              {#if detailsView === 'overview'}
              <div class="details-intro"><p class="eyebrow">At a glance</p><p>Document information and access</p></div>
              <DocumentMetadataEditor
                {document}
                canEdit={canEditDocument}
                onDocumentChange={(updated) => document = updated}
              />
              {:else if detailsView === 'people'}
              <div class="details-intro"><p class="eyebrow">People</p><p>Authors, mentions, and suggested connections</p></div>
              <DocumentPersonsSidebar
                documentId={document.id}
                persons={document.persons ?? []}
                documentAuthors={document.authors ?? []}
                {suggestions}
                spans={transcription?.spans ?? []}
                editable={canEditDocument}
                reviewable={document?.permission === 'edit' || document?.permission === 'own'}
                showInlinePersons={showInlinePersonTags}
                onToggleInlinePersons={(show) => showInlinePersonTags = show}
                onReference={(id) => void navigatePersonReference(id)}
                onRefresh={async () => {
                  if (!document) return;
                  const refreshed = await refreshViewerPersons(document.id);
                  document = refreshed.document;
                  suggestions = refreshed.suggestions;
                }}
              />
              {:else if detailsView === 'text'}
              <div class="details-intro"><p class="eyebrow">Text</p><p>Review transcription and correct missing lines</p></div>
              <section class="metadata-transcription" aria-label="Transcription tools">
                  <div class="transcription-stage-state"><span>Current transcription</span><strong class:failed={document.transcription_processing_state === 'failed'}>{stageStatusLabel(document.transcription_processing_state)}</strong></div>
                  <ToggleSwitch label="Show suggestions inline" bind:checked={showSuggestions} disabled={!ocrSuggestionTools} onchange={() => requestAnimationFrame(positionSuggestionMenu)} />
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
                onTagPerson={(event) => tagSelectedPerson(proposalDraft, event.currentTarget)}
                onCancel={() => { proposalDraft = null; proposalError = ''; window.getSelection()?.removeAllRanges(); }}
              />
              <div class="metadata-actions">
                <div class="metadata-action-popover">
                  <button class="button quiet" class:active={recoveringLine} type="button" aria-pressed={recoveringLine} disabled={!canRecoverLine} title={canRecoverLine ? 'Draw a missing OCR line' : 'Available for normalized OCR documents'} onclick={() => { if (recoveringLine) cancelLineRecovery(); else { lineMessage = ''; recoveringLine = true; mode = 'both'; closeSuggestion(); closeSelectionMenu(); } }}>Add missing line</button>
                  <button class="button quiet" type="button" disabled={retranscribeBusy || transcription?.method !== 'paddleocr' || !(document.permission === 'edit' || document.permission === 'own') || ['queued', 'processing'].includes(document.transcription_processing_state) || ['queued', 'processing'].includes(document.normalization_processing_state) || ['queued', 'processing'].includes(document.segmentation_processing_state)} onclick={openRetranscription}>Re-transcribe</button>
                  {#if retranscribeMessage}<p role="status">{retranscribeMessage}</p>{/if}
                  {#if retranscribeError}<p class="form-message error" role="alert">{retranscribeError}</p>{/if}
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
                </div>
              </div>
              </section>
              {:else}
              <div class="details-intro"><p class="eyebrow">Activity</p><p>Analysis and processing history</p></div>
              <section class="details-activity-section" aria-label="Classification">
                <h3>Classification</h3>
                <DocumentClassificationSidebar documentId={document.id} permission={document.permission} segmentationState={document.segmentation_processing_state} />
              </section>
              <CollapsibleSection id="document-processing-details" title="Processing details" bind:expanded={processingOpen}>
                <DocumentProcessingDetails {document} {transcription} jobs={processingJobs} pageCount={previewPages.length} />
              </CollapsibleSection>
              {/if}
            </DetailsMenu>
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
              onReview={(action, replacement, optionText) => void reviewActiveSuggestion(action, replacement, optionText)}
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
              onTagPerson={(event) => { if (inlinePersonSuggestion) { openPersonSuggestion(inlinePersonSuggestion, event.currentTarget as HTMLElement); closeSelectionMenu(); } else tagSelectedPerson(inlineDraft, event.currentTarget); }}
              onSubmit={(action, replacement) => void submitInlineCorrection(action, replacement)}
            />
          {/key}
        {/if}
      </section>
    {/if}
  </main>
  {#if retranscribeOpen}
    <RetranscribeConfirmation busy={retranscribeBusy} error={retranscribeError}
      onCancel={() => { retranscribeOpen = false; retranscribeError = ''; }}
      onConfirm={startRetranscription} />
  {/if}
</AppShell>{/if}
{#if !user}
  <main class="library">
    {#if sessionLoading}<p class="muted">Loading document…</p>{:else if sessionError}
      <p class="form-message error" role="alert">{sessionError}</p>
      <button class="button primary" type="button" onclick={loadViewer}>Try again</button>
    {/if}
  </main>
{/if}
