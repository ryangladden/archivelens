import {
  confirmRecoveredLine,
  deleteRecoveredLineDraft,
  formatApiError,
  getDocument,
  getRecoveredLineDrafts,
  getTranscription,
  previewRecoveredLine,
  type Document,
  type LineOCRDraft,
  type RelativePolygon,
  type Transcription
} from './api.ts';
import { orderedLineCorners } from './line-recovery.ts';

type DraftDependencies = {
  getDrafts: typeof getRecoveredLineDrafts;
  deleteDraft: typeof deleteRecoveredLineDraft;
};

const draftDependencies: DraftDependencies = {
  getDrafts: getRecoveredLineDrafts,
  deleteDraft: deleteRecoveredLineDraft
};

export type DraftResult = { status: 'success'; drafts: LineOCRDraft[] } | { status: 'failed'; message: string };

export async function loadLineOCRDrafts(documentId: string, dependencies: DraftDependencies = draftDependencies): Promise<DraftResult> {
  try {
    return { status: 'success', drafts: (await dependencies.getDrafts(documentId)).items };
  } catch (reason) {
    return { status: 'failed', message: formatApiError(reason, 'Line transcription drafts could not be loaded.') };
  }
}

export async function removeLineOCRDraft(
  documentId: string,
  draftId: string,
  drafts: LineOCRDraft[],
  dependencies: DraftDependencies = draftDependencies
): Promise<DraftResult> {
  try {
    await dependencies.deleteDraft(documentId, draftId);
    return { status: 'success', drafts: drafts.filter((draft) => draft.id !== draftId) };
  } catch (reason) {
    return { status: 'failed', message: formatApiError(reason, 'The draft could not be removed.') };
  }
}

type PreviewDependencies = { preview: typeof previewRecoveredLine };
const previewDependencies: PreviewDependencies = { preview: previewRecoveredLine };

export async function requestLineTranscription(
  input: { documentId: string; transcriptionId: string; pageNumber: number; points: [number, number][] },
  dependencies: PreviewDependencies = previewDependencies
): Promise<{ status: 'success'; draft: LineOCRDraft } | { status: 'ignored' } | { status: 'failed'; message: string }> {
  if (input.points.length !== 4) return { status: 'ignored' };
  try {
    const draft = await dependencies.preview(input.documentId, input.pageNumber, orderedLineCorners(input.points) as RelativePolygon);
    if (draft.transcription_version_id !== input.transcriptionId) {
      return { status: 'failed', message: 'The document changed while this line was being transcribed. Reload the document before continuing.' };
    }
    return { status: 'success', draft };
  } catch (reason) {
    return {
      status: 'failed',
      message: formatApiError(reason, 'The selection could not be transcribed. Adjust the corners or enter the line manually.')
    };
  }
}

export function lineDraftReviewStatus(draft: LineOCRDraft, transcriptionId: string): 'ready' | 'not-ready' | 'stale' {
  if (draft.state !== 'ready') return 'not-ready';
  return draft.transcription_version_id === transcriptionId ? 'ready' : 'stale';
}

type SaveDependencies = {
  confirm: typeof confirmRecoveredLine;
  getTranscription: typeof getTranscription;
  getDocument: typeof getDocument;
};

const saveDependencies: SaveDependencies = {
  confirm: confirmRecoveredLine,
  getTranscription,
  getDocument
};

export type SaveLineResult =
  | { status: 'success'; document: Document; transcription: Transcription; message: string }
  | { status: 'saved-refresh-failed'; message: string }
  | { status: 'ignored' }
  | { status: 'failed'; message: string };

export async function addRecoveredLine(
  input: {
    documentId: string;
    transcriptionId: string;
    pageNumber: number;
    points: [number, number][];
    content: string;
    afterSpanId?: string;
    draftId?: string;
  },
  dependencies: SaveDependencies = saveDependencies
): Promise<SaveLineResult> {
  const content = input.content.trim();
  if (input.points.length !== 4 || !content) return { status: 'ignored' };
  let confirmed = false;
  try {
    const result = await dependencies.confirm(input.documentId, {
      transcription_version_id: input.transcriptionId,
      page_number: input.pageNumber,
      polygon: orderedLineCorners(input.points) as RelativePolygon,
      content,
      ...(input.afterSpanId ? { after_span_id: input.afterSpanId } : {}),
      ...(input.draftId ? { draft_id: input.draftId } : {})
    });
    confirmed = true;
    const transcription = await dependencies.getTranscription(input.documentId);
    const document = await dependencies.getDocument(input.documentId);
    const message = result.already_exists
      ? 'This line was already added.'
      : result.segmentation_dispatch_deferred
        ? 'Line added. Segmentation is queued and will resume when processing is available.'
        : 'Line added to the transcription. Segmentation is updating.';
    return { status: 'success', document, transcription, message };
  } catch (reason) {
    if (confirmed) {
      return { status: 'saved-refresh-failed', message: `The line was saved, but the document could not be refreshed. Reload before adding it again. ${formatApiError(reason, 'Refresh failed.')}` };
    }
    return { status: 'failed', message: formatApiError(reason, 'The line could not be added.') };
  }
}
