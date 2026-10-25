import {
  ApiError,
  formatApiError,
  getArtifact,
  getDocument,
  getDocumentPages,
  getDocumentProcessing,
  getDocumentSuggestions,
  getRecoveredLineDrafts,
  getTranscription,
  retranscribeDocument,
  type Document,
  type DocumentJob,
  type DocumentSuggestion,
  type LineOCRDraft,
  type Transcription
} from './api.ts';

type ViewerDependencies = {
  getDocument: typeof getDocument;
  getProcessing: typeof getDocumentProcessing;
  getPages: typeof getDocumentPages;
  getArtifact: typeof getArtifact;
  getTranscription: typeof getTranscription;
  getSuggestions: typeof getDocumentSuggestions;
  getLineDrafts: typeof getRecoveredLineDrafts;
};

const viewerDependencies: ViewerDependencies = {
  getDocument,
  getProcessing: getDocumentProcessing,
  getPages: getDocumentPages,
  getArtifact,
  getTranscription,
  getSuggestions: getDocumentSuggestions,
  getLineDrafts: getRecoveredLineDrafts
};

export type DocumentViewerData = {
  document: Document;
  processingJobs: DocumentJob[];
  processingLookupError: string;
  previewPages: { page_number: number; url: string; expires_at: string }[] | null;
  originalSource: { url: string; expires_at: string } | null;
  previewError: string;
  originalSourceError: string;
  continuousHtmlUrl: string;
  pdfUrl: string;
  transcription: Transcription | null;
  transcriptionError: string;
  suggestions: DocumentSuggestion[];
  suggestionsError: string;
  lineOCRDrafts: LineOCRDraft[];
  lineDraftsError: string;
};

export async function refreshViewerPersons(
  documentId: string,
  dependencies: Pick<ViewerDependencies, 'getDocument' | 'getSuggestions'> = viewerDependencies
): Promise<{ document: Document; suggestions: DocumentSuggestion[] }> {
  const [document, suggestions] = await Promise.all([
    dependencies.getDocument(documentId), dependencies.getSuggestions(documentId)
  ]);
  return { document, suggestions: suggestions.items };
}

export async function queueDocumentRetranscription(
  document: Document,
  processingJobs: readonly DocumentJob[],
  keepRecoveredLines: boolean,
  submit: typeof retranscribeDocument = retranscribeDocument
): Promise<{ document: Document; processingJobs: DocumentJob[] }> {
  const job = await submit(document.id, keepRecoveredLines);
  return {
    document: { ...document, transcription_processing_state: 'queued' },
    processingJobs: [...processingJobs.filter((item) => item.job_type !== 'transcription'),
      { id: job.job_id, current_attempt_id: job.attempt_id, job_type: 'transcription', state: 'queued' }]
  };
}

export async function loadDocumentViewerData(documentId: string, dependencies: ViewerDependencies = viewerDependencies): Promise<DocumentViewerData> {
  const document = await dependencies.getDocument(documentId);
  let processingJobs: DocumentJob[] = [];
  let processingLookupError = '';
  let previewPages: DocumentViewerData['previewPages'] = null;
  let originalSource: DocumentViewerData['originalSource'] = null;
  let previewError = '';
  let originalSourceError = '';
  let continuousHtmlUrl = '';
  let pdfUrl = '';
  let transcription: Transcription | null = null;
  let transcriptionError = '';
  let suggestions: DocumentSuggestion[] = [];
  let suggestionsError = '';
  let lineOCRDrafts: LineOCRDraft[] = [];
  let lineDraftsError = '';

  const processingStates = [document.artifact_processing_state, document.transcription_processing_state,
    document.normalization_processing_state, document.segmentation_processing_state];
  if (processingStates.includes('failed')) {
    try {
      processingJobs = (await dependencies.getProcessing(documentId)).items;
    } catch (reason) {
      processingLookupError = formatApiError(reason, 'Job details could not be loaded.');
    }
  }

  if (document.artifact_processing_state === 'succeeded') {
    const [pages, source] = await Promise.all([
      dependencies.getPages(documentId).catch((reason: unknown) => {
        previewError = formatApiError(reason, 'The document preview could not be loaded.');
        return null;
      }),
      dependencies.getArtifact(documentId, 'original').catch((reason: unknown) => {
        if (!(reason instanceof ApiError && reason.status === 404)) {
          originalSourceError = formatApiError(reason, 'The original file could not be checked.');
        }
        return null;
      })
    ]);
    previewPages = pages?.items ?? null;
    originalSource = source;

    if (pages?.items.length === 0) {
      const continuous = await dependencies.getArtifact(documentId, 'continuous_html').catch((reason: unknown) => {
        if (!(reason instanceof ApiError && reason.status === 404)) {
          previewError = formatApiError(reason, 'The document text could not be loaded.');
        }
        return null;
      });
      continuousHtmlUrl = continuous?.url ?? '';
      if (!continuousHtmlUrl && !previewError) {
        const pdf = await dependencies.getArtifact(documentId, 'pdf').catch((reason: unknown) => {
          if (!(reason instanceof ApiError && reason.status === 404)) {
            previewError = formatApiError(reason, 'The PDF could not be loaded.');
          }
          return null;
        });
        pdfUrl = pdf?.url ?? '';
      }
    }

    if (document.transcription_processing_state === 'succeeded') {
      transcription = await dependencies.getTranscription(documentId).catch((reason: unknown) => {
        transcriptionError = formatApiError(reason, 'The transcription could not be loaded.');
        return null;
      });
      if (transcription?.normalization_version_id) {
        suggestions = (await dependencies.getSuggestions(documentId).catch((reason: unknown) => {
          suggestionsError = formatApiError(reason, 'Suggestions could not be loaded.');
          return { items: [] };
        })).items;
        if (document.permission === 'edit' || document.permission === 'own') {
          lineOCRDrafts = (await dependencies.getLineDrafts(documentId).catch((reason: unknown) => {
            lineDraftsError = formatApiError(reason, 'Line transcription drafts could not be loaded.');
            return { items: [] };
          })).items;
        }
      }
    }
  }

  return {
    document, processingJobs, processingLookupError, previewPages, originalSource, previewError,
    originalSourceError, continuousHtmlUrl, pdfUrl, transcription, transcriptionError,
    suggestions, suggestionsError, lineOCRDrafts, lineDraftsError
  };
}
