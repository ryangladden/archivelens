import type { AssemblyInput, AssemblyStatus, DiscoveryPlanDiagnostic, DiscoveryPreview, DraftPage, OpenedAssembly, SavedAssembly, TaxonomyOptions } from './discovery-review.ts';

export type User = {
  id: string;
  email: string;
  first_name: string;
  last_name: string;
  role: 'admin' | 'user';
  password_reset_required: boolean;
};

export type Document = {
  id: string;
  permission?: 'read' | 'edit' | 'share' | 'own';
  title: string;
  document_type: string;
  medium: string;
  date?: string;
  date_precision?: 'day' | 'year';
  location?: string;
  original_filename: string;
  declared_mime_type: string;
  upload_state: string;
  artifact_processing_state: string;
  transcription_processing_state: string;
  normalization_processing_state: string;
  segmentation_processing_state: string;
  classification_processing_state: string;
  embedding_processing_state: string;
  created_at: string;
  authors: DocumentAuthor[];
  persons: DocumentPerson[];
};

export type DocumentPerson = {
  id: string;
  first_name: string;
  last_name: string;
  portrait_state: 'created' | 'pending' | 'available' | 'rejected';
  role: 'author' | 'mention';
};

export type DocumentAuthor = {
  id: string;
  first_name: string;
  last_name: string;
  portrait_state: 'created' | 'pending' | 'available' | 'rejected';
  gender: 'unspecified' | 'female' | 'male' | 'other';
};

export type TranscriptionSpan = {
  id: string;
  ordinal: number;
  span_type: 'visual_line' | 'text_block' | 'audio_section';
  original_transcription: string;
  content: string;
  normalized_content?: string;
  confidence?: number;
  page_number: number;
  source_geometry?: unknown;
};

export type SegmentTag = { segment_id: string; ordinal: number; first_span_id: string; page_number?: number; base_emotions: string[]; secondary_emotion: string; themes: string[] };
export type ClassificationView = { state: string; segments: SegmentTag[] };

export function getDocumentClassifications(documentId: string) {
  return request<ClassificationView>(`/api/v1/documents/${documentId}/classifications`);
}
export function reclassifyDocument(documentId: string) {
  return request<{ job_id: string; attempt_id: string; document_id: string; job_type: 'classification' }>(`/api/v1/documents/${documentId}/reclassify`, { method: 'POST' });
}

export type DocumentSuggestion = { id: string; span_id: string; type: 'transcription_correction' | 'person' | 'relationship' | 'location'; source: 'machine' | 'user'; source_offset: number | null; source_length: number | null; content_offset: number | null; content_length: number | null; original_text: string; suggested_text: string; options?: { text: string; source: 'spellcheck' | 'llm' | 'both' }[]; confidence: number | null; state: 'proposed' | 'accepted' | 'rejected'; person_id?: string };

export type InferenceModel = { provider_type: string; model: string; model_version: string; configuration_version: string };
export type Transcription = {
  id: string;
  normalization_version_id?: string;
  normalization?: InferenceModel;
  method: string;
  provider_type: string;
  model: string;
  model_version: string;
  configuration_version: string;
  status: string;
  spans: TranscriptionSpan[];
};

export type RelativePolygon = [[number, number], [number, number], [number, number], [number, number]];

export type RecoveredLineInput = {
  transcription_version_id: string;
  page_number: number;
  polygon: RelativePolygon;
  content: string;
  after_span_id?: string;
  draft_id?: string;
};

export type LineOCRDraft = { id: string; transcription_version_id: string; page_number: number; polygon: RelativePolygon; state: 'queued' | 'running' | 'ready' | 'failed'; text?: string };

export function previewRecoveredLine(documentId: string, pageNumber: number, polygon: RelativePolygon) {
  return request<LineOCRDraft>(`/api/v1/documents/${documentId}/recovered-lines/preview`, {
    method: 'POST', body: JSON.stringify({ page_number: pageNumber, polygon })
  }, isLineOCRDraft);
}

export function getRecoveredLineDrafts(documentId: string) {
  return request<{ items: LineOCRDraft[] }>(`/api/v1/documents/${documentId}/recovered-lines/drafts`, {}, isLineOCRDraftPage);
}

export function deleteRecoveredLineDraft(documentId: string, draftId: string) {
  return request<void>(`/api/v1/documents/${documentId}/recovered-lines/drafts/${draftId}`, { method: 'DELETE' });
}

export function confirmRecoveredLine(documentId: string, input: RecoveredLineInput) {
  return request<{ span_id: string; already_exists?: boolean; segmentation_dispatch_deferred?: boolean }>(`/api/v1/documents/${documentId}/recovered-lines`, {
    method: 'POST', body: JSON.stringify(input)
  });
}

export type DocumentInput = {
  title: string;
  document_type: string;
  medium: 'visual';
  date?: string;
  location?: string;
  original_filename: string;
  declared_mime_type: string;
  sources?: { filename: string; declared_mime_type: string }[];
};

export type DocumentPage = {
  items: Document[];
  page: number;
  limit: number;
  total: number;
  total_pages: number;
};

export type Person = {
  id: string;
  first_name: string;
  last_name: string;
  date_of_birth?: string;
  date_of_death?: string;
  portrait_filename?: string;
  portrait_mime_type?: string;
  gender: 'unspecified' | 'female' | 'male' | 'other';
  relationship_to_you?: string;
  derived_relationship_to_you?: string;
  is_self: boolean;
  aliases?: string[];
  portrait_state: 'created' | 'pending' | 'available' | 'rejected';
  created_at: string;
  updated_at: string;
};

export type PersonInput = {
  first_name: string;
  last_name?: string;
  date_of_birth?: string;
  date_of_death?: string;
  portrait_filename?: string;
  portrait_mime_type?: string;
  gender?: Person['gender'];
  relationship_to_you?: string;
};

export type PersonPage = {
  items: Person[];
  page: number;
  limit: number;
  total: number;
  total_pages: number;
};

export type PersonMention = { id: string; span_id: string; page_number: number; text: string; excerpt: string; content_offset: number };
export type PersonDocument = { document_id: string; title: string; role: 'author' | 'mention'; mention_count: number; mentions: PersonMention[] };
export type PersonRelationship = { id: string; group_id: string; person_id: string; first_name: string; last_name: string; gender: Person['gender']; portrait_state: Person['portrait_state']; relationship: string; created_at: string };
export type AdminJob = { id: string; document_id: string; document_title: string; job_type: 'artifacts' | 'transcription' | 'normalization' | 'segmentation' | 'classification' | 'embedding'; state: string; attempt_id: string; attempt_number: number; retryable: boolean; error_message?: string; updated_at: string };
export type DocumentJob = { id: string; job_type: AdminJob['job_type']; state: string; current_attempt_id: string; attempt_number?: number; error_code?: string; error_message?: string; provider_type?: string; model?: string; model_version?: string; configuration_version?: string };
export type QueuedTranscriptionJob = { job_id: string; attempt_id: string; document_id: string; job_type: 'transcription' };
export type JobStatistic = { job_type: AdminJob['job_type']; state: string; count: number };

type ErrorEnvelope = {
  error?: { code?: string; message?: string; fields?: Record<string, string>; request_id?: string };
};

const uuidPattern = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const maxAssistedModelCalls = 12;
// Go rejects worker responses above 384 KiB, so the inspection alone cannot validly exceed it.
const maxAssistedInspectionBytes = 384 * 1024;

export class ApiError extends Error {
  constructor(
    message: string,
    public status: number,
    public code = 'request_failed',
    public requestId?: string
  ) {
    super(message);
  }
}

export function formatApiError(reason: unknown, fallback: string): string {
  if (!(reason instanceof ApiError)) return fallback;
  return reason.requestId && uuidPattern.test(reason.requestId)
    ? `${reason.message} (Request ID: ${reason.requestId})`
    : reason.message;
}

async function readResponseBody(response: Response): Promise<unknown> {
  try {
    return await response.json();
  } catch {
    return undefined;
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === 'object' && !Array.isArray(value);
}

function isStringRecord(value: unknown): value is Record<string, string> {
  return isRecord(value) && Object.values(value).every((item) => typeof item === 'string');
}

function isPositiveInteger(value: unknown): value is number {
  return typeof value === 'number' && Number.isInteger(value) && value > 0;
}

type SignedResource = { url: string; expires_at: string };
type PreviewPage = { page_number: number; url: string; expires_at: string };
type PreparedDocumentUpload = { items: { page_number: number; url: string; method: string; headers: Record<string, string> }[]; upload_attempt_id: string };

type UploadObservation = { phase: 'preflight_or_network' | 'put' | 'confirmation'; category: 'fetch_rejected' | 'http_rejected' | 'confirmation_unknown'; page_number?: number; http_status?: number };
async function reportDocumentUploadFailure(documentId: string, attemptId: string, observation: UploadObservation): Promise<void> {
  try {
    await fetch(`/api/v1/documents/${documentId}/upload-failure-report`, {
      method: 'POST', credentials: 'include', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ upload_attempt_id: attemptId, ...observation }),
      signal: AbortSignal.timeout(2500)
    });
  } catch { /* best effort only: never change upload retry or replace its support reference */ }
}
type PreparedPortraitUpload = { url: string; thumbnail_url: string; method: string; headers: Record<string, string>; upload_attempt_id: string };
type PortraitUploadObservation = { phase: UploadObservation['phase']; category: UploadObservation['category']; variant?: 'portrait' | 'thumbnail'; http_status?: number };
// A fetch implementation can ignore abort (including in tests). Race a hard
// deadline as well as aborting the request; neither timer nor listener lingers.
type PortraitFetchResult = { kind: 'response'; response: Response } | { kind: 'rejected' } | { kind: 'stopped' };
async function boundedPortraitFetch(path: string, init: RequestInit, timeoutMs: number, navigation?: AbortSignal): Promise<PortraitFetchResult> {
  if (navigation?.aborted) return { kind: 'stopped' };
  const controller = new AbortController();
  let timer: ReturnType<typeof setTimeout>;
  let onAbort: (() => void) | undefined;
  const stopped = new Promise<PortraitFetchResult>((resolve) => {
    timer = setTimeout(() => { controller.abort(); resolve({ kind: 'stopped' }); }, timeoutMs);
    if (navigation) {
      onAbort = () => { controller.abort(); resolve({ kind: 'stopped' }); };
      navigation.addEventListener('abort', onAbort, { once: true });
      if (navigation.aborted) onAbort();
    }
  });
  try {
    const request = Promise.resolve().then(() => {
      if (controller.signal.aborted) return null;
      return fetch(path, { ...init, signal: controller.signal });
    }).then(
      (response): PortraitFetchResult => controller.signal.aborted ? { kind: 'stopped' } : response ? { kind: 'response', response } : { kind: 'stopped' },
      (reason): PortraitFetchResult => controller.signal.aborted || (reason instanceof Error && (reason.name === 'AbortError' || reason.name === 'TimeoutError'))
        ? { kind: 'stopped' } : { kind: 'rejected' }
    );
    return await Promise.race([request, stopped]);
  } finally {
    clearTimeout(timer!);
    if (navigation && onAbort) navigation.removeEventListener('abort', onAbort);
  }
}
async function reportPortraitUploadFailure(personId: string, attemptId: string, observation: PortraitUploadObservation, navigation?: AbortSignal): Promise<void> {
  try {
    await boundedPortraitFetch(`/api/v1/persons/${personId}/portrait-upload-failure-report`, {
      method: 'POST', credentials: 'include', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ upload_attempt_id: attemptId, ...observation })
    }, 2500, navigation);
  } catch { /* never retry the report or replace the original failure */ }
}

function isSignedResource(value: unknown): value is SignedResource {
  return isRecord(value) && typeof value.url === 'string' && value.url.length > 0
    && typeof value.expires_at === 'string';
}

function isPreviewPages(value: unknown): value is { items: PreviewPage[] } {
  return isRecord(value) && Array.isArray(value.items) && value.items.every((item) =>
    isRecord(item) && isPositiveInteger(item.page_number) && isSignedResource(item));
}

function isPreparedDocumentUpload(value: unknown): value is PreparedDocumentUpload {
  return isRecord(value) && typeof value.upload_attempt_id === 'string' && uuidPattern.test(value.upload_attempt_id)
    && value.upload_attempt_id !== '00000000-0000-0000-0000-000000000000' && Array.isArray(value.items) && value.items.every((item) =>
    isRecord(item) && isPositiveInteger(item.page_number)
    && typeof item.url === 'string' && item.url.length > 0
    && typeof item.method === 'string' && item.method.length > 0 && isStringRecord(item.headers));
}

function isPreparedPortraitUpload(value: unknown): value is PreparedPortraitUpload {
  return isRecord(value) && typeof value.upload_attempt_id === 'string' && uuidPattern.test(value.upload_attempt_id)
    && value.upload_attempt_id !== '00000000-0000-0000-0000-000000000000'
    && typeof value.url === 'string' && value.url.length > 0
    && typeof value.thumbnail_url === 'string' && value.thumbnail_url.length > 0
    && typeof value.method === 'string' && value.method.length > 0 && isStringRecord(value.headers);
}

function isNullableInteger(value: unknown): value is number | null {
  return value === null || (typeof value === 'number' && Number.isInteger(value));
}

function isNullableNumber(value: unknown): value is number | null {
  return value === null || (typeof value === 'number' && Number.isFinite(value));
}

function isTranscriptionSpan(value: unknown): value is TranscriptionSpan {
  return isRecord(value) && typeof value.id === 'string' && Number.isInteger(value.ordinal)
    && ['visual_line', 'text_block', 'audio_section'].includes(String(value.span_type))
    && typeof value.original_transcription === 'string' && typeof value.content === 'string'
    && isPositiveInteger(value.page_number)
    && (value.normalized_content === undefined || typeof value.normalized_content === 'string')
    && (value.confidence === undefined || (typeof value.confidence === 'number' && Number.isFinite(value.confidence)));
}

function isTranscription(value: unknown): value is Transcription {
  return isRecord(value) && typeof value.id === 'string'
    && (value.normalization_version_id === undefined || typeof value.normalization_version_id === 'string')
    && typeof value.method === 'string' && typeof value.provider_type === 'string'
    && typeof value.model === 'string' && typeof value.model_version === 'string'
    && typeof value.configuration_version === 'string' && typeof value.status === 'string'
    && Array.isArray(value.spans) && value.spans.every(isTranscriptionSpan);
}

function isDocumentSuggestion(value: unknown): value is DocumentSuggestion {
  return isRecord(value) && typeof value.id === 'string' && typeof value.span_id === 'string'
    && ['transcription_correction', 'person', 'relationship', 'location'].includes(String(value.type))
    && ['machine', 'user'].includes(String(value.source))
    && isNullableInteger(value.source_offset) && isNullableInteger(value.source_length)
    && isNullableInteger(value.content_offset) && isNullableInteger(value.content_length)
    && typeof value.original_text === 'string' && typeof value.suggested_text === 'string'
    && (value.options === undefined || (Array.isArray(value.options) && value.options.length <= 8 && value.options.every((option) =>
      isRecord(option) && typeof option.text === 'string' && option.text.length > 0 && ['spellcheck', 'llm', 'both'].includes(String(option.source)))))
    && isNullableNumber(value.confidence)
    && (value.person_id === undefined || typeof value.person_id === 'string')
    && ['proposed', 'accepted', 'rejected'].includes(String(value.state));
}

function isSuggestionsPage(value: unknown): value is { items: DocumentSuggestion[] } {
  return isRecord(value) && Array.isArray(value.items) && value.items.every(isDocumentSuggestion);
}

function isRelativePolygon(value: unknown): value is RelativePolygon {
  return Array.isArray(value) && value.length === 4 && value.every((point) =>
    Array.isArray(point) && point.length === 2 && point.every((coordinate) =>
      typeof coordinate === 'number' && Number.isFinite(coordinate) && coordinate >= 0 && coordinate <= 1));
}

function isLineOCRDraft(value: unknown): value is LineOCRDraft {
  return isRecord(value) && typeof value.id === 'string' && typeof value.transcription_version_id === 'string'
    && isPositiveInteger(value.page_number) && isRelativePolygon(value.polygon)
    && ['queued', 'running', 'ready', 'failed'].includes(String(value.state))
    && (value.text === undefined || typeof value.text === 'string');
}

function isLineOCRDraftPage(value: unknown): value is { items: LineOCRDraft[] } {
  return isRecord(value) && Array.isArray(value.items) && value.items.every(isLineOCRDraft);
}

function apiError(body: unknown, response: Response, fallback: string): ApiError {
  const envelope = isRecord(body) ? body as ErrorEnvelope : undefined;
  const detail = isRecord(envelope?.error) ? envelope.error : undefined;
  const message = typeof detail?.message === 'string' && detail.message ? detail.message : fallback;
  const code = typeof detail?.code === 'string' && detail.code ? detail.code : 'request_failed';
  const headerId = response.headers.get('X-Request-ID');
  const bodyId = typeof detail?.request_id === 'string' ? detail.request_id : undefined;
  const requestId = bodyId && uuidPattern.test(bodyId) ? bodyId : (headerId && uuidPattern.test(headerId) ? headerId : bodyId);
  return new ApiError(message, response.status, code, requestId);
}

function hasDurableUploadJob(body: unknown, documentId: string): boolean {
  if (!isRecord(body) || !isRecord(body.error) || body.error.code !== 'queue_unavailable' || !isRecord(body.job)) return false;
  const job = body.job;
  return typeof job.id === 'string' && uuidPattern.test(job.id)
    && typeof job.current_attempt_id === 'string' && uuidPattern.test(job.current_attempt_id)
    && job.document_id === documentId && job.job_type === 'artifacts';
}

function invalidResponse(response: Response): ApiError {
  const requestId = response.headers.get('X-Request-ID');
  return new ApiError('The server returned an invalid response.', response.status, 'invalid_response',
    requestId && uuidPattern.test(requestId) ? requestId : undefined);
}

async function request<T>(path: string, init: RequestInit = {}, validate?: (body: unknown) => body is T): Promise<T> {
  const headers = new Headers(init.headers);
  if (init.body && !headers.has('Content-Type')) headers.set('Content-Type', 'application/json');
  const response = await fetch(path, { ...init, headers, credentials: 'include' });
  if (!response.ok) {
    throw apiError(await readResponseBody(response), response, 'The request could not be completed.');
  }
  if (response.status === 204) {
    if (validate) throw invalidResponse(response);
    return undefined as T;
  }
  try {
    const body: unknown = await response.json();
    if (validate && !validate(body)) throw new Error('invalid response shape');
    return body as T;
  } catch {
    throw invalidResponse(response);
  }
}

export async function registrationAvailable(): Promise<boolean> {
  const result = await request<{ registration_available: boolean }>('/api/v1/auth/setup');
  return result.registration_available;
}

export async function currentUser(): Promise<User | null> {
  try {
    return await request<User>('/api/v1/users/me');
  } catch (error) {
    if (error instanceof ApiError && error.status === 401) return null;
    throw error;
  }
}

export function register(input: { email: string; first_name: string; last_name: string; password: string }) {
  return request<User>('/api/v1/auth/register', { method: 'POST', body: JSON.stringify(input) });
}

export function login(email: string, password: string) {
  return request<User>('/api/v1/auth/login', { method: 'POST', body: JSON.stringify({ email, password }) });
}

export function logout() {
  return request<void>('/api/v1/auth/logout', { method: 'DELETE' });
}

export function changePassword(currentPassword: string, newPassword: string) {
  return request<void>('/api/v1/users/me/password', { method: 'POST', body: JSON.stringify({ current_password: currentPassword, new_password: newPassword }) });
}

export function listUsers() {
  return request<{ items: User[] }>('/api/v1/admin/users');
}

export function createUser(input: { email: string; first_name: string; last_name: string; temporary_password: string }) {
  return request<User>('/api/v1/admin/users', { method: 'POST', body: JSON.stringify(input) });
}

export function deleteUser(userId: string) {
  return request<void>(`/api/v1/admin/users/${userId}`, { method: 'DELETE' });
}

export function getAdminJobs() { return request<{ jobs: AdminJob[]; statistics: JobStatistic[] }>('/api/v1/admin/jobs'); }
export function retryAdminJob(jobId: string) { return request<void>(`/api/v1/admin/jobs/${jobId}/retry`, { method: 'POST' }); }
export function retryAdminJobs(jobType: AdminJob['job_type'] | 'all') { return request<{ retried: number }>('/api/v1/admin/jobs/retry', { method: 'POST', body: JSON.stringify({ job_type: jobType }) }); }
export function getDocumentSuggestions(documentId: string) { return request<{ items: DocumentSuggestion[] }>(`/api/v1/documents/${documentId}/suggestions`, {}, isSuggestionsPage); }

export type SuggestionProposalInput = {
  normalization_version_id: string;
  span_id: string;
  type: 'transcription_correction';
  content_offset: number;
  original_text: string;
  suggested_text: string;
};

export type PersonTagDraft = { normalization_version_id: string; span_id: string; content_offset: number; original_text: string };

export function tagDocumentPerson(documentId: string, draft: PersonTagDraft, personId: string) {
  return request<{ id: string; state: 'accepted' }>(`/api/v1/documents/${documentId}/suggestions`, {
    method: 'POST', body: JSON.stringify({ ...draft, type: 'person', suggested_text: draft.original_text, person_id: personId })
  });
}

export function proposeDocumentSuggestion(documentId: string, input: SuggestionProposalInput) {
  return request<{ id: string; state: 'proposed' }>(`/api/v1/documents/${documentId}/suggestions`, {
    method: 'POST', body: JSON.stringify(input)
  });
}

export function updateDocumentText(documentId: string, input: Omit<SuggestionProposalInput, 'type' | 'suggested_text'> & { replacement_text: string }) {
  return request<{ content: string; content_changed: boolean }>(`/api/v1/documents/${documentId}/text-edits`, {
    method: 'POST', body: JSON.stringify(input)
  });
}

export function reviewDocumentSuggestion(documentId: string, suggestionId: string, action: 'accept' | 'reject' | 'change' | 'accept_person' | 'change_person', replacementText?: string, optionText?: string, personId?: string) {
  return request<{ suggestion_id: string; state: 'accepted' | 'rejected'; content: string; content_changed: boolean }>(
    `/api/v1/documents/${documentId}/suggestions/${suggestionId}`,
    { method: 'PATCH', body: JSON.stringify({ action, ...(action === 'change' ? { replacement_text: replacementText } : {}), ...(action === 'accept' && optionText ? { option_text: optionText } : {}), ...((action === 'accept_person' || action === 'change_person') && personId ? { person_id: personId } : {}) }) }
  );
}

export function listDocuments(page = 1, limit = 20): Promise<DocumentPage> {
  const query = new URLSearchParams({ page: String(page), limit: String(limit) });
  return request<DocumentPage>(`/api/v1/documents?${query}`);
}

export type ExactSearchResult = { document_id: string; segment_id?: string; title: string; span_id: string; page_number: number; snippet: string; match_offset: number; snippet_match_offset: number; match_type: 'exact' | 'fuzzy' | 'semantic'; similarity: number };
export type ExactSearchPage = { items: ExactSearchResult[]; page: number; limit: number; total: number; total_pages: number };
export function searchDocuments(query: string, page = 1, limit = 20, fuzzy = true, mode: 'exact' | 'semantic' = 'exact'): Promise<ExactSearchPage> {
  return request<ExactSearchPage>('/api/v1/search', { method: 'POST', body: JSON.stringify({ mode, query, fuzzy, page, limit }) });
}

export function getDocument(documentId: string) {
  return request<Document>(`/api/v1/documents/${documentId}`);
}

export function setDocumentType(documentId: string, documentType: 'letter' | 'journal') {
  return request<void>(`/api/v1/documents/${documentId}`, { method: 'PATCH', body: JSON.stringify({ document_type: documentType }) });
}

export function setDocumentDate(documentId: string, date: string) {
  return request<void>(`/api/v1/documents/${documentId}`, { method: 'PATCH', body: JSON.stringify({ date }) });
}

export function setDocumentYear(documentId: string, year: string) {
  return request<void>(`/api/v1/documents/${documentId}`, { method: 'PATCH', body: JSON.stringify({ date: year, date_precision: 'year' }) });
}

export function setDocumentLocation(documentId: string, location: string) {
  return request<void>(`/api/v1/documents/${documentId}`, { method: 'PATCH', body: JSON.stringify({ location }) });
}

export function getDocumentProcessing(documentId: string) {
  return request<{ items: DocumentJob[] }>(`/api/v1/documents/${documentId}/processing`);
}

export function getTranscription(documentId: string) {
  return request<Transcription>(`/api/v1/documents/${documentId}/transcription`, {}, isTranscription);
}

export function getArtifact(documentId: string, kind: 'original' | 'thumbnail' | 'preview' | 'pdf' | 'continuous_html') {
  return request<SignedResource>(`/api/v1/documents/${documentId}/${kind}`, {}, isSignedResource);
}
function isQueuedTranscriptionResponse(body: unknown, documentId: string): body is { job: QueuedTranscriptionJob } {
  if (!isRecord(body) || !isRecord(body.job)) return false;
  const job = body.job;
  return typeof job.job_id === 'string' && uuidPattern.test(job.job_id)
    && typeof job.attempt_id === 'string' && uuidPattern.test(job.attempt_id)
    && job.document_id === documentId && job.job_type === 'transcription';
}

export async function retranscribeDocument(documentId: string, keepRecoveredLines: boolean): Promise<QueuedTranscriptionJob> {
  let response: Response;
  try {
    response = await fetch(`/api/v1/documents/${documentId}/retranscribe`, {
      method: 'POST', credentials: 'include', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ keep_recovered_lines: keepRecoveredLines })
    });
  } catch {
    throw new ApiError(`Re-transcription could not be confirmed. Reload before trying again. Give the administrator document ID ${documentId}.`, 0, 'retranscription_unknown');
  }
  const body = await readResponseBody(response);
  if (response.status === 503 && isRecord(body) && isRecord(body.error) && body.error.code === 'queue_unavailable'
      && isQueuedTranscriptionResponse(body, documentId)) return body.job;
  if (!response.ok) throw apiError(body, response, 'Re-transcription could not be started.');
  if (response.status !== 202 || !isQueuedTranscriptionResponse(body, documentId)) throw invalidResponse(response);
  return body.job;
}

export function getDocumentPages(documentId: string) { return request<{ items: PreviewPage[] }>(`/api/v1/documents/${documentId}/pages`, {}, isPreviewPages); }

export function createDocument(input: DocumentInput) {
  return request<Document>('/api/v1/documents', { method: 'POST', body: JSON.stringify(input) });
}

export async function uploadDocument(document: Document, files: File[]): Promise<void> {
  let prepared: PreparedDocumentUpload;
  try {
    prepared = await request(`/api/v1/documents/${document.id}/upload`, { method: 'POST' }, isPreparedDocumentUpload);
  } catch (reason) {
    if (reason instanceof ApiError) throw reason;
    throw new ApiError(`Upload preparation could not be verified. Give the administrator document ID ${document.id}.`, 0, 'upload_preparation_unknown');
  }
  if (prepared.items.length !== files.length || prepared.items.some((item, index) => item.page_number !== index + 1)) {
    throw new ApiError('The prepared upload does not match the selected files.', 409, 'upload_mismatch');
  }
  for (let start = 0; start < files.length; start += 4) {
    await Promise.all(prepared.items.slice(start, start + 4).map(async (item, offset) => {
      let upload: Response;
      try { upload = await fetch(item.url, { method: item.method, headers: item.headers, body: files[start + offset] }); }
      catch {
        await reportDocumentUploadFailure(document.id, prepared.upload_attempt_id, { phase: 'preflight_or_network', category: 'fetch_rejected', page_number: item.page_number });
        throw new ApiError(`The file upload could not reach storage. Give the administrator document ID ${document.id}.`, 0, 'storage_upload_failed');
      }
      if (!upload.ok) {
        await reportDocumentUploadFailure(document.id, prepared.upload_attempt_id, { phase: 'put', category: 'http_rejected', page_number: item.page_number, http_status: upload.status });
        throw new ApiError(`Object storage rejected a file upload. Give the administrator document ID ${document.id}.`, upload.status, 'storage_upload_failed');
      }
    }));
  }

  let completion: Response;
  try {
    completion = await fetch(`/api/v1/documents/${document.id}/upload-complete`, {
      method: 'POST',
      credentials: 'include'
    });
  } catch {
    await reportDocumentUploadFailure(document.id, prepared.upload_attempt_id, { phase: 'confirmation', category: 'confirmation_unknown' });
    throw new ApiError(`Upload confirmation could not be verified. Give the administrator document ID ${document.id}.`, 0, 'upload_confirmation_unknown');
  }
  const body = completion.ok ? undefined : await readResponseBody(completion);
  // A 503 with a durable job means the upload succeeded and dispatch will be retried.
  if (completion.status === 503) {
    if (hasDurableUploadJob(body, document.id)) return;
  }
  if (!completion.ok) {
    throw apiError(body, completion, 'The uploaded file could not be confirmed.');
  }
}

export function listPersons(page = 1, limit = 20, search = ''): Promise<PersonPage> {
  const query = new URLSearchParams({ page: String(page), limit: String(limit) });
  if (search.trim()) query.set('q', search.trim());
  return request<PersonPage>(`/api/v1/persons?${query}`);
}

export function createPerson(input: PersonInput) {
  return request<Person>('/api/v1/persons', { method: 'POST', body: JSON.stringify(input) });
}

export function getPerson(personId: string) { return request<Person>(`/api/v1/persons/${personId}`); }
export async function getPersonDocuments(personId: string) {
  const response = await request<{ items: PersonDocument[] }>(`/api/v1/persons/${personId}/documents`);
  return response.items;
}
export async function getPersonRelationships(personId: string) {
  const response = await request<{ items: PersonRelationship[] }>(`/api/v1/persons/${personId}/relationships`);
  return response.items;
}
export function createPersonRelationship(personId: string, relatedPersonId: string, relationship: string) {
  return request<void>(`/api/v1/persons/${personId}/relationships`, { method: 'POST', body: JSON.stringify({ related_person_id: relatedPersonId, relationship }) });
}
export function deletePersonRelationship(personId: string, relationshipId: string) {
  return request<void>(`/api/v1/persons/${personId}/relationships/${relationshipId}`, { method: 'DELETE' });
}
export function setPersonSelf(personId: string) { return request<Person>(`/api/v1/persons/${personId}/self`, { method: 'PUT' }); }
export function clearPersonSelf(personId: string) { return request<Person>(`/api/v1/persons/${personId}/self`, { method: 'DELETE' }); }
export function setPersonRelationshipToYou(personId: string, relationship: string) {
  return request<Person>(`/api/v1/persons/${personId}/relationship-to-you`, { method: 'PUT', body: JSON.stringify({ relationship_to_you: relationship }) });
}
export function updatePerson(personId: string, input: PersonInput) {
  return request<Person>(`/api/v1/persons/${personId}`, { method: 'PATCH', body: JSON.stringify(input) });
}

export function getPersonPortrait(personId: string, size: 'full' | 'thumbnail' = 'full') {
  const query = size === 'thumbnail' ? '?size=thumbnail' : '';
  return request<SignedResource>(`/api/v1/persons/${personId}/portrait${query}`, {}, isSignedResource);
}

export function cancelPersonPortrait(personId: string) {
  return request<Person>(`/api/v1/persons/${personId}/portrait-upload`, { method: 'DELETE' });
}

export async function uploadPersonPortrait(person: Person, file: File, thumbnail: File, navigation?: AbortSignal): Promise<void> {
  let prepared: PreparedPortraitUpload;
  try {
    prepared = await request(`/api/v1/persons/${person.id}/portrait-upload`, { method: 'POST' }, isPreparedPortraitUpload);
  } catch (reason) {
    if (reason instanceof ApiError) throw reason;
    throw new ApiError(`Portrait preparation could not be verified. Give the administrator person ID ${person.id}.`, 0, 'upload_preparation_unknown');
  }
  // Cropped stored objects are at most 2 MiB each. Give each concurrent PUT
  // 90 seconds, then abort and stop waiting even if fetch ignores cancellation.
  const outcomes = await Promise.all([
    boundedPortraitFetch(prepared.url, { method: prepared.method, headers: prepared.headers, body: file }, 90_000, navigation),
    boundedPortraitFetch(prepared.thumbnail_url, { method: prepared.method, headers: prepared.headers, body: thumbnail }, 90_000, navigation)
  ]);
  const variants = ['portrait', 'thumbnail'] as const;
  const reports: Promise<void>[] = [];
  outcomes.forEach((outcome, index) => {
    const variant = variants[index];
    if (navigation?.aborted) return;
    if (outcome.kind === 'rejected') {
      reports.push(reportPortraitUploadFailure(person.id, prepared.upload_attempt_id, { phase: 'preflight_or_network', category: 'fetch_rejected', variant }, navigation));
    } else if (outcome.kind === 'response' && !outcome.response.ok && outcome.response.status >= 300 && outcome.response.status <= 599) {
      reports.push(reportPortraitUploadFailure(person.id, prepared.upload_attempt_id, { phase: 'put', category: 'http_rejected', variant, http_status: outcome.response.status }, navigation));
    }
  });
  if (outcomes.some((result) => result.kind !== 'response' || !result.response.ok)) {
    // Report attempts finish (or time out) before the original error returns.
    await Promise.all(reports);
    if (outcomes.some((result) => result.kind === 'stopped'))
      throw new ApiError(`The portrait upload could not be verified. Give the administrator person ID ${person.id}.`, 0, 'storage_upload_unknown');
    if (outcomes.some((result) => result.kind === 'rejected'))
      throw new ApiError(`The portrait upload could not reach storage. Give the administrator person ID ${person.id}.`, 0, 'storage_upload_failed');
    const rejected = outcomes.find((result) => result.kind === 'response' && !result.response.ok);
    if (rejected?.kind === 'response') throw new ApiError(`Object storage rejected the portrait upload. Give the administrator person ID ${person.id}.`, rejected.response.status, 'storage_upload_failed');
  }
  try {
    await request<void>(`/api/v1/persons/${person.id}/portrait-upload-complete`, { method: 'POST', signal: navigation });
  } catch (reason) {
    const canceled = navigation?.aborted || (reason instanceof Error && reason.name === 'AbortError');
    if (!canceled && (!(reason instanceof ApiError) || reason.status === 0 || reason.status >= 500 || reason.code === 'invalid_response')) {
      await reportPortraitUploadFailure(person.id, prepared.upload_attempt_id, { phase: 'confirmation', category: 'confirmation_unknown' }, navigation);
    }
    if (reason instanceof ApiError) throw reason;
    throw new ApiError(`Portrait confirmation could not be verified. Give the administrator person ID ${person.id}.`, 0, 'upload_confirmation_unknown');
  }
}

export function associatePersonDocument(personId: string, documentId: string, role: 'author' | 'mention') {
  return request<void>(`/api/v1/persons/${personId}/documents/${documentId}`, { method: 'PUT', body: JSON.stringify({ role }) });
}
export function removePersonDocument(personId: string, documentId: string) {
  return request<void>(`/api/v1/persons/${personId}/documents/${documentId}`, { method: 'DELETE' });
}

export async function discoveryPreviewStatus(): Promise<{ available: boolean; diagnostics: boolean; personSearch: boolean }> {
  try {
    const result = await request<{ preview_enabled: boolean; search_ready: boolean; plan_diagnostics_enabled?: boolean; person_search_enabled?: boolean }>('/api/v1/discovery/status');
    const available = result.preview_enabled === true && result.search_ready === false;
    return { available, diagnostics: available && result.plan_diagnostics_enabled === true, personSearch: available && result.person_search_enabled === true };
  } catch (error) {
    if (error instanceof ApiError && error.status === 404) return { available: false, diagnostics: false, personSearch: false };
    throw error;
  }
}
export async function discoveryPreviewAvailable(): Promise<boolean> {
  return (await discoveryPreviewStatus()).available;
}
export function discoveryPlanDiagnostics(query: string): Promise<DiscoveryPlanDiagnostic> {
  return request<DiscoveryPlanDiagnostic>('/api/v1/discovery/plan-diagnostics', { method: 'POST', body: JSON.stringify({ query }) }, isDiscoveryPlanDiagnostic);
}
function isDiscoveryPlanDiagnostic(body: unknown): body is DiscoveryPlanDiagnostic {
  if (!body || typeof body !== 'object') return false;
  const value = body as Record<string, unknown>;
  const texts = (items: unknown) => Array.isArray(items) && items.every((item) => typeof item === 'string');
  const labels = (items: unknown) => Array.isArray(items) && items.every((item) => item && typeof item === 'object' &&
    typeof item.requested_term === 'string' && typeof item.label === 'string' && ['exact', 'adjacent'].includes(item.match));
  const date = value.date as Record<string, unknown> | null;
  const self = value.self_author_proposal as Record<string, unknown> | null;
  return value.version === 'discovery-plan-diagnostic-v1' && typeof value.reference_date === 'string' &&
    value.criterion_coverage === 'unverified' && value.search_ready === false && value.document_retrieval_ran === false &&
    typeof value.semantic_query === 'string' && typeof value.scope_limited === 'boolean' &&
    texts(value.document_types) && texts(value.unserved) && labels(value.emotions) && labels(value.themes) &&
    (self === null || !!self && typeof self === 'object' && typeof self.id === 'string' &&
      typeof self.name === 'string' && self.matched_by === 'self_designation') &&
    (date === null || !!date && typeof date === 'object' &&
      (date.before === null || typeof date.before === 'string') &&
      (date.after === null || typeof date.after === 'string') && typeof date.hard === 'boolean') &&
    Array.isArray(value.people) && value.people.every((item) => item && typeof item === 'object' &&
      ['author', 'mentioned'].includes(item.role) && Number.isInteger(item.position) && typeof item.name === 'string' &&
      typeof item.name_status === 'string' && typeof item.limited === 'boolean' && typeof item.document_dependent === 'boolean' &&
      Array.isArray(item.people) && item.people.every((person: unknown) => person && typeof person === 'object' &&
        typeof (person as Record<string, unknown>).id === 'string' && typeof (person as Record<string, unknown>).name === 'string' &&
        typeof (person as Record<string, unknown>).matched_by === 'string') &&
      Array.isArray(item.relationships) && item.relationships.every((relation: unknown) => relation && typeof relation === 'object' &&
        typeof (relation as Record<string, unknown>).raw === 'string' && typeof (relation as Record<string, unknown>).direction === 'string' &&
        typeof (relation as Record<string, unknown>).value === 'string' && typeof (relation as Record<string, unknown>).status === 'string' &&
        typeof (relation as Record<string, unknown>).people_count === 'number' && typeof (relation as Record<string, unknown>).limited === 'boolean'));
}
export type TaxonomyLead = { document_id: string; title: string; snippet: string; pages: number[]; source_url: string; support: { kind: 'theme' | 'emotion'; label: string; tier: 'exact'; reason: string }[] };
export type TaxonomySearchPage = { scope: 'limited_taxonomy_evidence'; notice: string; order: string; leads: TaxonomyLead[]; next_cursor: string | null };
export function taxonomySearchOptions(): Promise<TaxonomyOptions> {
  return request<TaxonomyOptions>('/api/v1/discovery/taxonomy-search/options');
}
export function searchTaxonomy(input: { theme?: string; emotion?: string; cursor?: string; page_size?: number }): Promise<TaxonomySearchPage> {
  return request<TaxonomySearchPage>('/api/v1/discovery/taxonomy-search', { method: 'POST', body: JSON.stringify(input) });
}

export type DiscoveryQueryCriteria = {
  authors: { names: string[]; relationship_to_user: string };
  mentions: { names: string[]; relationship_to_author: string; relationships_to_user: string[] };
  date: { min: string; max: string };
  feelings: { exact: string; exact_labels?: string[]; adjacent: string[] };
  themes: { exact: string; exact_labels?: string[]; adjacent: string[] };
  medium: string;
  document_type: string;
  context: string;
};
export type DiscoveryQueryOptions = {
  feelings: string[]; themes: string[]; relationships: string[]; document_types: string[];
  assisted_entry_enabled?: boolean;
  limits?: { max_names_per_role: number; max_taxonomy_labels_per_kind: number };
};
export type AssistedCriteriaField = {
  field: string; value?: string; source_phrase?: string; note?: string;
  status: 'proposed' | 'rejected' | 'unresolved' | 'unserved'; reason_code: string;
};
export type AssistedModelCall = {
  stage: 'interpretation' | 'decision_gate' | 'decision_labels'; batch?: number; batch_count?: number;
  provider: string; model: string; model_version: string; prompt_version: string;
  input: Record<string, unknown>; output: Record<string, unknown>;
};
export type AssistedCriteriaProposal = {
  proposal_version: string; reference_date: string; query: string; criterion_coverage: 'unverified'; coverage_notice: string;
  provenance: { interpretation: { provider: string; model: string; model_version: string; prompt_version: string };
    decision: { provider: string; model: string; model_version: string; prompt_version: string } };
  proposed_criteria: DiscoveryQueryCriteria; fields: AssistedCriteriaField[]; inspection: AssistedModelCall[];
};
export type DiscoveryQueryComponent = { points: number; possible: number; status: string };
export type DiscoveryQueryPerson = { person_id: string; person_name: string; role: string; matched_by: string; relationship?: string; related_person_name?: string };
export type DiscoveryQueryContextEvidence = {
  similarity: number; points: number; snippet: string; truncated: boolean;
  segment_id: string; transcription_version_id: string; normalization_version_id: string; segmentation_run_id: string; embedding_run_id: string;
  first_span_id: string; last_span_id: string; pages: number[]; pages_truncated: boolean; source_url: string;
};
export type DiscoveryQueryContextCoverage = {
  result_scope: 'top 20 by currently verified evidence';
  missing_embedding_documents: number | null;
  missing_embedding_count_available: boolean;
};
export type DiscoveryQueryClassEvidence = {
  criterion: 'feeling' | 'theme'; label: string; tier: 'exact' | 'adjacent'; snippet: string; truncated: boolean;
  segment_id: string; transcription_version_id: string; normalization_version_id: string; segmentation_run_id: string;
  classification_run_id: string; first_span_id: string; last_span_id: string; pages: number[]; pages_truncated: boolean; source_url: string;
};
export type DiscoveryQueryLabelAssessment = { criterion: 'feeling' | 'theme'; label: string; status: 'matched' | 'not_matched' | 'unknown' };
export type DiscoveryQueryLabelAssessmentSummary = {
  criterion: 'feeling' | 'theme'; label: string;
  matched_documents: number; verified_nonmatch_documents: number; unknown_documents: number;
};
export type DiscoveryQueryMatchingSectionLabel = { criterion: 'feeling' | 'theme'; label: string; tier: 'exact' | 'adjacent' };
export type DiscoveryQueryMatchingSection = {
  score: number; snippet: string; truncated: boolean;
  segment_id: string; transcription_version_id: string; normalization_version_id: string; segmentation_run_id: string;
  first_span_id: string; last_span_id: string; pages: number[]; pages_truncated: boolean;
  classification_support: DiscoveryQueryMatchingSectionLabel[];
  context_support?: { similarity: number; points: number };
  source_url: string;
};
export type DiscoveryQueryCard = {
  document_id: string; title: string; score: number; components: Record<string, DiscoveryQueryComponent>;
  people_evidence: { option: string; points: number; people: DiscoveryQueryPerson[] }[];
  classification_evidence: DiscoveryQueryClassEvidence[]; classification_assessments?: DiscoveryQueryLabelAssessment[];
  context_evidence?: DiscoveryQueryContextEvidence;
  matching_sections: DiscoveryQueryMatchingSection[]; matching_sections_truncated: boolean; source_url: string;
};
export type DiscoveryQueryResult = {
  score_version: string; effective_criteria: DiscoveryQueryCriteria; unserved_criteria: { criterion: string }[];
  possible_points: number; candidate_limited: boolean;
  taxonomy_cohort?: {
    result_scope: string; excluded_unclassified_documents: number | null; excluded_document_count_available: boolean;
    label_assessments?: DiscoveryQueryLabelAssessmentSummary[];
  };
  context_coverage?: DiscoveryQueryContextCoverage;
  cards: DiscoveryQueryCard[];
};

export function getDiscoveryQueryOptions(): Promise<DiscoveryQueryOptions> {
  return request<DiscoveryQueryOptions>('/api/v1/discovery/query/options', {}, isDiscoveryQueryOptions);
}
export function searchDiscoveryQuery(criteria: DiscoveryQueryCriteria): Promise<DiscoveryQueryResult> {
  return request<DiscoveryQueryResult>('/api/v1/discovery/query', {
    method: 'POST', body: JSON.stringify({ version: 'discovery-query-v1', criteria })
  }, isDiscoveryQueryResult);
}
export function suggestDiscoveryCriteria(query: string): Promise<AssistedCriteriaProposal> {
  return request<AssistedCriteriaProposal>('/api/v1/discovery/query/suggestions', {
    method: 'POST', body: JSON.stringify({ query })
  }, isAssistedCriteriaProposal);
}
function isAssistedCriteriaProposal(value: unknown): value is AssistedCriteriaProposal {
  const validProvenance = (stage: unknown) => isRecord(stage) && ['provider', 'model', 'model_version', 'prompt_version'].every((key) =>
    typeof stage[key] === 'string' && (stage[key] as string).length <= 120);
  if (!isRecord(value) || value.proposal_version !== 'discovery-query-criteria-proposal-v3' ||
    typeof value.reference_date !== 'string' || !/^\d{4}-\d{2}-\d{2}$/.test(value.reference_date) ||
    typeof value.query !== 'string' || !value.query.trim() || Array.from(value.query).length > 200 ||
    value.criterion_coverage !== 'unverified' || typeof value.coverage_notice !== 'string' ||
    !isDiscoveryQueryCriteria(value.proposed_criteria) || !Array.isArray(value.fields) || value.fields.length > 256 ||
    !Array.isArray(value.inspection) || value.inspection.length < 2 || value.inspection.length > maxAssistedModelCalls || !isRecord(value.provenance) ||
    !validProvenance(value.provenance.interpretation) || !validProvenance(value.provenance.decision)) return false;
  const calls = value.inspection as unknown[];
  if (!calls.every((call) => isRecord(call) && ['interpretation', 'decision_gate', 'decision_labels'].includes(String(call.stage)) &&
    typeof call.provider === 'string' && call.provider.length <= 16 && typeof call.model === 'string' && call.model.length <= 120 &&
    typeof call.model_version === 'string' && call.model_version.length <= 120 && typeof call.prompt_version === 'string' &&
    call.prompt_version.length <= 120 && isRecord(call.input) && isRecord(call.output) &&
    (call.batch === undefined || Number.isInteger(call.batch)) && (call.batch_count === undefined || Number.isInteger(call.batch_count)))) return false;
  const parsed = value as unknown as AssistedCriteriaProposal;
  const [extraction, gate, ...batches] = parsed.inspection;
  if (extraction.stage !== 'interpretation' || gate.stage !== 'decision_gate' || batches.some((call) => call.stage !== 'decision_labels')) return false;
  return parsed.fields.every((field) => isRecord(field) && typeof field.field === 'string' &&
    ['proposed', 'rejected', 'unresolved', 'unserved'].includes(field.status) && typeof field.reason_code === 'string' &&
    (field.value === undefined || typeof field.value === 'string') &&
    (field.source_phrase === undefined || typeof field.source_phrase === 'string') &&
    (field.note === undefined || typeof field.note === 'string')) &&
    new TextEncoder().encode(JSON.stringify(parsed.inspection)).byteLength <= maxAssistedInspectionBytes;
}
function isDiscoveryQueryOptions(value: unknown): value is DiscoveryQueryOptions {
  if (!isRecord(value) || !['feelings', 'themes', 'relationships', 'document_types'].every((key) =>
    Array.isArray(value[key]) && (value[key] as unknown[]).every((item) => typeof item === 'string')) ||
    value.assisted_entry_enabled !== undefined && typeof value.assisted_entry_enabled !== 'boolean') return false;
  if (value.limits === undefined) return true;
  return isRecord(value.limits) && isPositiveInteger(value.limits.max_names_per_role) &&
    isPositiveInteger(value.limits.max_taxonomy_labels_per_kind);
}
function isDiscoveryQueryLabelAssessment(value: unknown): value is DiscoveryQueryLabelAssessment {
  return isRecord(value) && (value.criterion === 'feeling' || value.criterion === 'theme') && typeof value.label === 'string' &&
    ['matched', 'not_matched', 'unknown'].includes(String(value.status));
}
function isDiscoveryQueryLabelAssessmentSummary(value: unknown): value is DiscoveryQueryLabelAssessmentSummary {
  return isRecord(value) && (value.criterion === 'feeling' || value.criterion === 'theme') && typeof value.label === 'string' &&
    ['matched_documents', 'verified_nonmatch_documents', 'unknown_documents'].every((key) =>
      Number.isInteger(value[key]) && (value[key] as number) >= 0);
}
function isDiscoveryQueryResult(value: unknown): value is DiscoveryQueryResult {
  if (!isRecord(value) || typeof value.score_version !== 'string' || !isDiscoveryQueryCriteria(value.effective_criteria) ||
    !Array.isArray(value.unserved_criteria) || !value.unserved_criteria.every((item) => isRecord(item) && typeof item.criterion === 'string') ||
    typeof value.possible_points !== 'number' || !Number.isFinite(value.possible_points) || typeof value.candidate_limited !== 'boolean' ||
    !Array.isArray(value.cards) || value.cards.length > 20) return false;
  if (value.context_coverage !== undefined) {
    const coverage = value.context_coverage;
    if (!isRecord(coverage) || coverage.result_scope !== 'top 20 by currently verified evidence' ||
      typeof coverage.missing_embedding_count_available !== 'boolean' ||
      !(coverage.missing_embedding_documents === null || (Number.isInteger(coverage.missing_embedding_documents) && (coverage.missing_embedding_documents as number) >= 0)) ||
      coverage.missing_embedding_count_available !== (typeof coverage.missing_embedding_documents === 'number')) return false;
  }
  if ((value.effective_criteria.context !== '') !== (value.context_coverage !== undefined)) return false;
  if (value.taxonomy_cohort !== undefined) {
    const cohort = value.taxonomy_cohort;
    if (!isRecord(cohort) || cohort.result_scope !== 'top 20 among currently classified documents' ||
      typeof cohort.excluded_document_count_available !== 'boolean' ||
      !(cohort.excluded_unclassified_documents === null || (Number.isInteger(cohort.excluded_unclassified_documents) && (cohort.excluded_unclassified_documents as number) >= 0)) ||
      (cohort.excluded_document_count_available !== (typeof cohort.excluded_unclassified_documents === 'number')) ||
      (cohort.label_assessments !== undefined && (!Array.isArray(cohort.label_assessments) || cohort.label_assessments.length > 26 ||
        !cohort.label_assessments.every(isDiscoveryQueryLabelAssessmentSummary)))) return false;
  }
  return value.cards.every((card) => isDiscoveryQueryCard(card));
}
function isDiscoveryQueryCriteria(value: unknown): value is DiscoveryQueryCriteria {
  if (!isRecord(value) || !isRecord(value.authors) || !isRecord(value.mentions) || !isRecord(value.date) ||
    !isRecord(value.feelings) || !isRecord(value.themes)) return false;
  const exactLabelsValid = (group: Record<string, unknown>) => (group.exact_labels === undefined ||
    (Array.isArray(group.exact_labels) && group.exact_labels.every((item) => typeof item === 'string'))) &&
    !(typeof group.exact === 'string' && group.exact !== '' && Array.isArray(group.exact_labels) && group.exact_labels.length > 0);
  return Array.isArray(value.authors.names) && value.authors.names.every((item) => typeof item === 'string') &&
    typeof value.authors.relationship_to_user === 'string' && Array.isArray(value.mentions.names) && value.mentions.names.every((item) => typeof item === 'string') &&
    typeof value.mentions.relationship_to_author === 'string' && Array.isArray(value.mentions.relationships_to_user) && value.mentions.relationships_to_user.every((item) => typeof item === 'string') &&
    typeof value.date.min === 'string' && typeof value.date.max === 'string' && typeof value.feelings.exact === 'string' &&
    exactLabelsValid(value.feelings) && Array.isArray(value.feelings.adjacent) && value.feelings.adjacent.every((item) => typeof item === 'string') &&
    typeof value.themes.exact === 'string' && exactLabelsValid(value.themes) && Array.isArray(value.themes.adjacent) && value.themes.adjacent.every((item) => typeof item === 'string') &&
    typeof value.medium === 'string' && typeof value.document_type === 'string' && typeof value.context === 'string';
}
function isDiscoveryQueryCard(value: unknown): value is DiscoveryQueryCard {
  if (!isRecord(value) || typeof value.document_id !== 'string' || !uuidPattern.test(value.document_id) ||
    typeof value.title !== 'string' || typeof value.score !== 'number' || !Number.isFinite(value.score) ||
    !isRecord(value.components) || !Array.isArray(value.people_evidence) || value.people_evidence.length > 10000 ||
    !Array.isArray(value.classification_evidence) || value.classification_evidence.length > 2 ||
    !Array.isArray(value.matching_sections) || value.matching_sections.length > 3 || typeof value.matching_sections_truncated !== 'boolean' ||
    (value.classification_assessments !== undefined && (!Array.isArray(value.classification_assessments) || value.classification_assessments.length > 26 ||
      !value.classification_assessments.every(isDiscoveryQueryLabelAssessment))) ||
    value.source_url !== `/documents/${value.document_id}`) return false;
  if (!Object.values(value.components).every((component) => isRecord(component) && typeof component.points === 'number' &&
    Number.isFinite(component.points) && typeof component.possible === 'number' && Number.isFinite(component.possible) && typeof component.status === 'string')) return false;
  if (!value.people_evidence.every((entry) => isRecord(entry) && typeof entry.option === 'string' && typeof entry.points === 'number' &&
    Array.isArray(entry.people) && entry.people.every((person) => isRecord(person) && typeof person.person_id === 'string' && uuidPattern.test(person.person_id) &&
      typeof person.person_name === 'string' && typeof person.role === 'string' && typeof person.matched_by === 'string'))) return false;
  const contextEvidence = value.context_evidence;
  const contextComponent = value.components.context;
  if (contextEvidence !== undefined) {
    if (!isRecord(contextEvidence)) return false;
    const contextPages = contextEvidence.pages;
    if (typeof contextEvidence.similarity !== 'number' || !Number.isFinite(contextEvidence.similarity) || contextEvidence.similarity < -1 || contextEvidence.similarity > 1 ||
      typeof contextEvidence.points !== 'number' || !Number.isFinite(contextEvidence.points) || contextEvidence.points < 0 || contextEvidence.points > 20 ||
      typeof contextEvidence.snippet !== 'string' || typeof contextEvidence.truncated !== 'boolean' ||
      [contextEvidence.segment_id, contextEvidence.transcription_version_id, contextEvidence.normalization_version_id, contextEvidence.segmentation_run_id,
        contextEvidence.embedding_run_id, contextEvidence.first_span_id, contextEvidence.last_span_id].some((id) => typeof id !== 'string' || !uuidPattern.test(id)) ||
      !Array.isArray(contextPages) || contextPages.length > 500 || !contextPages.every((page, index) => isPositiveInteger(page) && (index === 0 || page > contextPages[index - 1])) || typeof contextEvidence.pages_truncated !== 'boolean' ||
      contextEvidence.source_url !== `/documents/${value.document_id}?search_span=${contextEvidence.first_span_id}`) return false;
    if (!isRecord(contextComponent) || contextComponent.status !== 'matched' || contextComponent.points !== contextEvidence.points) return false;
  } else if (isRecord(contextComponent) && contextComponent.status === 'matched') return false;
  const validPages = (pages: unknown) => Array.isArray(pages) && pages.length <= 500 &&
    pages.every((page, index) => isPositiveInteger(page) && (index === 0 || page > pages[index - 1]));
  return value.classification_evidence.every((entry) => isRecord(entry) &&
    (entry.criterion === 'feeling' || entry.criterion === 'theme') && typeof entry.label === 'string' &&
    (entry.tier === 'exact' || entry.tier === 'adjacent') && typeof entry.snippet === 'string' && typeof entry.truncated === 'boolean' &&
    [entry.segment_id, entry.transcription_version_id, entry.normalization_version_id, entry.segmentation_run_id,
      entry.classification_run_id, entry.first_span_id, entry.last_span_id].every((id) => typeof id === 'string' && uuidPattern.test(id)) &&
    validPages(entry.pages) && typeof entry.pages_truncated === 'boolean' &&
    entry.source_url === `/documents/${value.document_id}?search_span=${entry.first_span_id}`) &&
    value.matching_sections.every((section) => isRecord(section) && typeof section.score === 'number' && Number.isFinite(section.score) && section.score >= 0 && section.score <= 50 &&
      typeof section.snippet === 'string' && typeof section.truncated === 'boolean' &&
      [section.segment_id, section.transcription_version_id, section.normalization_version_id, section.segmentation_run_id,
        section.first_span_id, section.last_span_id].every((id) => typeof id === 'string' && uuidPattern.test(id)) &&
      validPages(section.pages) && typeof section.pages_truncated === 'boolean' && Array.isArray(section.classification_support) &&
      section.classification_support.length <= 26 && section.classification_support.every((item) => isRecord(item) &&
        (item.criterion === 'feeling' || item.criterion === 'theme') && typeof item.label === 'string' &&
        (item.tier === 'exact' || item.tier === 'adjacent')) &&
      new Set(section.classification_support.map((item) => `${item.criterion}:${item.label}`)).size === section.classification_support.length &&
      (section.context_support === undefined || (isRecord(section.context_support) && typeof section.context_support.similarity === 'number' &&
        Number.isFinite(section.context_support.similarity) && section.context_support.similarity > 0.3 && section.context_support.similarity <= 1 &&
        typeof section.context_support.points === 'number' && Number.isFinite(section.context_support.points) &&
        section.context_support.points > 0 && section.context_support.points <= 20)) &&
      (section.classification_support.length > 0 || section.context_support !== undefined) &&
      section.source_url === `/documents/${value.document_id}?search_span=${section.first_span_id}`) &&
    (!value.matching_sections_truncated || value.matching_sections.length === 3);
}

export function discoverySpanSourceHref(documentId: string, firstSpanId: string, sourceUrl: string): string | null {
  if (!uuidPattern.test(documentId) || !uuidPattern.test(firstSpanId)) return null;
  const expected = `/documents/${documentId}?search_span=${firstSpanId}`;
  return sourceUrl === expected ? sourceUrl : null;
}

export type PersonSearchPage = { scope: 'reviewed_person_first_page' | 'reviewed_person_exact_label_first_page'; notice: string; order: string; more_in_bounded_window: boolean; leads: { document_id: string; title: string; source_url: string; role: 'author' | 'mention'; reason: string; exact_label?: { kind: 'emotion' | 'theme'; label: string; tier: 'exact' }; snippet?: string; pages?: number[] }[] };
function isPersonSearchPage(body: unknown): body is PersonSearchPage {
  if (!body || typeof body !== 'object') return false;
  const page = body as Record<string, unknown>;
  return (page.scope === 'reviewed_person_first_page' || page.scope === 'reviewed_person_exact_label_first_page') && typeof page.notice === 'string' && typeof page.order === 'string' &&
    typeof page.more_in_bounded_window === 'boolean' && Array.isArray(page.leads) && page.leads.length <= 20 &&
    page.leads.every((item: unknown) => {
      if (!item || typeof item !== 'object') return false;
      const lead = item as Record<string, unknown>;
      const pages = lead.pages;
      return typeof lead.document_id === 'string' && /^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$/.test(lead.document_id) &&
        typeof lead.title === 'string' && typeof lead.reason === 'string' && (lead.role === 'author' || lead.role === 'mention') &&
        (page.scope === 'reviewed_person_first_page'
          ? lead.source_url === `/documents/${lead.document_id}` && lead.exact_label === undefined && lead.snippet === undefined && lead.pages === undefined
          : !!lead.exact_label && typeof lead.exact_label === 'object' &&
            ['emotion', 'theme'].includes((lead.exact_label as Record<string, unknown>).kind as string) &&
            (lead.exact_label as Record<string, unknown>).tier === 'exact' && typeof (lead.exact_label as Record<string, unknown>).label === 'string' &&
            typeof lead.snippet === 'string' && lead.snippet.length > 0 && Array.isArray(pages) && pages.length > 0 &&
            pages.length <= 500 && pages.every((n: unknown, i: number) => Number.isSafeInteger(n) && (n as number) > 0 && (i === 0 || (n as number) > pages[i - 1])) &&
            lead.source_url === `/documents/${lead.document_id}#page=${pages[0]}`);
    });
}
export function searchReviewedPerson(input: AssemblyInput): Promise<PersonSearchPage> {
  return request<PersonSearchPage>('/api/v1/discovery/person-search', { method: 'POST', body: JSON.stringify(input) }, isPersonSearchPage);
}

export function discoveryTaxonomies(): Promise<TaxonomyOptions> {
  return request<TaxonomyOptions>('/api/v1/discovery/taxonomies');
}
export function interpretDiscovery(query: string): Promise<DiscoveryPreview> {
  return request<DiscoveryPreview>('/api/v1/discovery/interpret', { method: 'POST', body: JSON.stringify({ query }) });
}
export function assembleDiscoveryReview(input: AssemblyInput): Promise<AssemblyStatus> {
  return request<AssemblyStatus>('/api/v1/discovery/assemble-review', { method: 'POST', body: JSON.stringify(input) });
}
export function saveDiscoveryReview(input: AssemblyInput): Promise<SavedAssembly> {
  return request<SavedAssembly>('/api/v1/discovery/reviews', { method: 'POST', body: JSON.stringify(input) });
}
export function listDiscoveryReviews(cursor = ''): Promise<DraftPage> {
  const parameters = new URLSearchParams({ limit: '20' });
  if (cursor) parameters.set('cursor', cursor);
  return request<DraftPage>(`/api/v1/discovery/reviews?${parameters}`);
}
export function openDiscoveryReview(id: string): Promise<OpenedAssembly> {
  return request<OpenedAssembly>(`/api/v1/discovery/reviews/${encodeURIComponent(id)}`);
}
export function deleteDiscoveryReview(id: string): Promise<void> {
  return request<void>(`/api/v1/discovery/reviews/${encodeURIComponent(id)}`, { method: 'DELETE' });
}
