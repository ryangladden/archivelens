import {
  formatApiError,
  getDocumentSuggestions,
  getTranscription,
  proposeDocumentSuggestion,
  reviewDocumentSuggestion,
  updateDocumentText,
  type DocumentSuggestion,
  type Transcription
} from './api.ts';
import { canReviewInlineSuggestion, canUpdateTranscription } from './document-suggestions.ts';

export type CorrectionAction = 'update' | 'suggest';
export type CorrectionDraft = { spanId: string; offset: number; originalText: string };

export type SuggestionWorkflowResult =
  | { status: 'saved'; transcription?: Transcription; suggestions: DocumentSuggestion[] }
  | { status: 'saved-refresh-failed'; message: string }
  | { status: 'failed'; message: string }
  | { status: 'ignored' };

type CorrectionDependencies = {
  propose: typeof proposeDocumentSuggestion;
  update: typeof updateDocumentText;
  getTranscription: typeof getTranscription;
  getSuggestions: typeof getDocumentSuggestions;
};

const correctionDependencies: CorrectionDependencies = {
  propose: proposeDocumentSuggestion,
  update: updateDocumentText,
  getTranscription,
  getSuggestions: getDocumentSuggestions
};

function refreshFailureMessage(message: string, reason: unknown): string {
  const detail = formatApiError(reason, '');
  return detail ? `${message} ${detail}` : message;
}

export async function submitTranscriptionCorrection(
  input: {
    action: CorrectionAction;
    documentId: string;
    permission: Parameters<typeof canUpdateTranscription>[0];
    normalizationVersionId: string;
    draft: CorrectionDraft;
    replacement: string;
  },
  dependencies: CorrectionDependencies = correctionDependencies
): Promise<SuggestionWorkflowResult> {
  if (input.action === 'update' && !canUpdateTranscription(input.permission)) return { status: 'ignored' };

  let saved = false;
  try {
    const correction = {
      normalization_version_id: input.normalizationVersionId,
      span_id: input.draft.spanId,
      content_offset: input.draft.offset,
      original_text: input.draft.originalText
    };
    if (input.action === 'update') {
      await dependencies.update(input.documentId, { ...correction, replacement_text: input.replacement });
    } else {
      await dependencies.propose(input.documentId, {
        ...correction,
        type: 'transcription_correction',
        suggested_text: input.replacement
      });
    }
    saved = true;

    if (input.action === 'update') {
      const [transcription, suggestions] = await Promise.all([
        dependencies.getTranscription(input.documentId),
        dependencies.getSuggestions(input.documentId)
      ]);
      return { status: 'saved', transcription, suggestions: suggestions.items };
    }

    const suggestions = await dependencies.getSuggestions(input.documentId);
    return { status: 'saved', suggestions: suggestions.items };
  } catch (reason) {
    if (saved) {
      return {
        status: 'saved-refresh-failed',
        message: refreshFailureMessage('The change was saved, but the document could not be refreshed. Reload to see the latest version.', reason)
      };
    }
    return {
      status: 'failed',
      message: formatApiError(reason, input.action === 'update'
        ? 'The transcription could not be updated.'
        : 'The suggestion could not be submitted.')
    };
  }
}

type ReviewDependencies = {
  review: typeof reviewDocumentSuggestion;
  getTranscription: typeof getTranscription;
  getSuggestions: typeof getDocumentSuggestions;
};

const reviewDependencies: ReviewDependencies = {
  review: reviewDocumentSuggestion,
  getTranscription,
  getSuggestions: getDocumentSuggestions
};

export async function reviewTranscriptionSuggestion(
  input: {
    documentId: string;
    permission: Parameters<typeof canUpdateTranscription>[0];
    suggestion: DocumentSuggestion;
    action: 'accept' | 'reject' | 'change';
    replacement?: string;
    optionText?: string;
  },
  dependencies: ReviewDependencies = reviewDependencies
): Promise<SuggestionWorkflowResult> {
  if (!canReviewInlineSuggestion(input.permission, input.suggestion)) return { status: 'ignored' };

  let saved = false;
  try {
    if (input.optionText !== undefined) {
      await dependencies.review(input.documentId, input.suggestion.id, input.action, input.replacement, input.optionText);
    } else {
      await dependencies.review(input.documentId, input.suggestion.id, input.action, input.replacement);
    }
    saved = true;
    const [transcription, suggestions] = await Promise.all([
      dependencies.getTranscription(input.documentId),
      dependencies.getSuggestions(input.documentId)
    ]);
    return { status: 'saved', transcription, suggestions: suggestions.items };
  } catch (reason) {
    if (saved) {
      return {
        status: 'saved-refresh-failed',
        message: refreshFailureMessage('Review saved, but the text could not be refreshed. Reload to see the latest version.', reason)
      };
    }
    return { status: 'failed', message: formatApiError(reason, 'The suggestion could not be reviewed.') };
  }
}
