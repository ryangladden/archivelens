import type { Document, DocumentJob, Transcription } from './api.ts';

// Derived display rules live here; the route owns reactive state and DOM navigation.
export function canUseOcrSuggestions(transcription: Transcription | null, pdfUrl: string, continuousHtmlUrl: string): boolean {
  return transcription?.method === 'paddleocr' && !!transcription.normalization_version_id && !pdfUrl && !continuousHtmlUrl;
}

export function suggestionAvailability(transcription: Transcription | null, pdfUrl: string, continuousHtmlUrl: string): string {
  if (!transcription) return 'Suggestions will be available after transcription and normalization.';
  if (transcription.method !== 'paddleocr' || pdfUrl || continuousHtmlUrl) return 'Interactive suggestions are available for OCR documents.';
  if (!transcription.normalization_version_id) return 'Suggestions will be available after normalization.';
  return '';
}

export function failureReference(jobs: readonly DocumentJob[], jobType: DocumentJob['job_type'], documentId: string): string {
  const job = jobs.find((item) => item.job_type === jobType);
  return job ? `Give the administrator job ID ${job.id} and attempt ID ${job.current_attempt_id}.` : `Give the administrator document ID ${documentId}.`;
}

export function previewStatus(document: Document | null, jobs: readonly DocumentJob[], documentId: string, previewError: string): string {
  if (!document) return '';
  if (document.artifact_processing_state === 'failed') return `Something went wrong while preparing this document preview. ${failureReference(jobs, 'artifacts', documentId)}`;
  if (document.artifact_processing_state !== 'succeeded') return 'This document preview is still processing.';
  return previewError || 'The document preview is unavailable.';
}

export function transcriptionStatus(document: Document | null, jobs: readonly DocumentJob[], documentId: string, transcriptionError: string): string {
  if (!document) return '';
  if (document.artifact_processing_state === 'failed') return `Preview processing failed. ${failureReference(jobs, 'artifacts', documentId)}`;
  if (document.artifact_processing_state !== 'succeeded') return 'This document is still processing.';
  if (document.transcription_processing_state === 'failed') return `Something went wrong with the transcription. ${failureReference(jobs, 'transcription', documentId)}`;
  if (document.transcription_processing_state !== 'succeeded') return 'This document has not been transcribed yet.';
  return transcriptionError || 'The transcription is unavailable.';
}
