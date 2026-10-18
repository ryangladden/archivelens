import { getArtifact, getPersonPortrait, listDocuments, type Document } from './api.ts';

type Dependencies = {
  list: typeof listDocuments;
  artifact: typeof getArtifact;
  portrait: typeof getPersonPortrait;
};
const defaults: Dependencies = { list: listDocuments, artifact: getArtifact, portrait: getPersonPortrait };

export function documentStatusLabel(document: Document): string {
  if (document.artifact_processing_state === 'failed' || document.transcription_processing_state === 'failed') return 'Needs attention';
  if (document.artifact_processing_state === 'succeeded' && ['queued', 'processing'].includes(document.transcription_processing_state)) return 'Awaiting transcription';
  if (document.artifact_processing_state === 'succeeded' && document.transcription_processing_state === 'succeeded') return 'Transcribed';
  if (document.artifact_processing_state === 'succeeded') return 'Ready';
  if (document.upload_state === 'uploaded') return 'Processing';
  if (document.upload_state === 'pending') return 'Uploading';
  return 'Draft';
}

export function documentAuthorSummary(document: Document): string {
  const authors = document.authors ?? [];
  if (!authors.length) return 'No authors assigned';
  const first = `${authors[0].first_name} ${authors[0].last_name}`.trim();
  return authors.length === 1 ? first : `${first} and ${authors.length - 1} more`;
}

export async function loadDocumentList(page: number, pageSize: number, dependencies: Dependencies = defaults) {
  const result = await dependencies.list(page, pageSize);
  const thumbnailResults = await Promise.allSettled(result.items.map(async (document) =>
    [document.id, (await dependencies.artifact(document.id, 'thumbnail')).url] as const));
  const thumbnailUrls = Object.fromEntries(thumbnailResults
    .filter((item): item is PromiseFulfilledResult<readonly [string, string]> => item.status === 'fulfilled')
    .map((item) => item.value));
  const authors = result.items.flatMap((document) => document.authors ?? [])
    .filter((author) => author.portrait_state === 'available');
  const uniqueAuthors = [...new Map(authors.map((author) => [author.id, author])).values()];
  const portraitResults = await Promise.allSettled(uniqueAuthors.map(async (author) =>
    [author.id, (await dependencies.portrait(author.id, 'thumbnail')).url] as const));
  const authorPortraitUrls = Object.fromEntries(portraitResults
    .filter((item): item is PromiseFulfilledResult<readonly [string, string]> => item.status === 'fulfilled')
    .map((item) => item.value));
  return { page: result, thumbnailUrls, authorPortraitUrls };
}
