import { getArtifact, getDocument, getPersonPortrait, listDocuments, type Document } from './api.ts';

type PresentationDependencies = {
  artifact: typeof getArtifact;
  portrait: typeof getPersonPortrait;
};
type ListDependencies = PresentationDependencies & { list: typeof listDocuments };
type DetailDependencies = PresentationDependencies & { document: typeof getDocument };
const presentationDefaults: PresentationDependencies = { artifact: getArtifact, portrait: getPersonPortrait };
const listDefaults: ListDependencies = { ...presentationDefaults, list: listDocuments };
const detailDefaults: DetailDependencies = { ...presentationDefaults, document: getDocument };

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

async function loadPresentation(documents: Document[], dependencies: PresentationDependencies) {
  const thumbnailResults = await Promise.allSettled(documents.map(async (document) =>
    [document.id, (await dependencies.artifact(document.id, 'thumbnail')).url] as const));
  const thumbnailUrls = Object.fromEntries(thumbnailResults
    .filter((item): item is PromiseFulfilledResult<readonly [string, string]> => item.status === 'fulfilled')
    .map((item) => item.value));
  const authors = documents.flatMap((document) => document.authors ?? [])
    .filter((author) => author.portrait_state === 'available');
  const uniqueAuthors = [...new Map(authors.map((author) => [author.id, author])).values()];
  const portraitResults = await Promise.allSettled(uniqueAuthors.map(async (author) =>
    [author.id, (await dependencies.portrait(author.id, 'thumbnail')).url] as const));
  const authorPortraitUrls = Object.fromEntries(portraitResults
    .filter((item): item is PromiseFulfilledResult<readonly [string, string]> => item.status === 'fulfilled')
    .map((item) => item.value));
  return { thumbnailUrls, authorPortraitUrls };
}

export async function loadDocumentList(page: number, pageSize: number, dependencies: ListDependencies = listDefaults) {
  const result = await dependencies.list(page, pageSize);
  return { page: result, ...await loadPresentation(result.items, dependencies) };
}

export async function loadDocumentDetails(documentIDs: string[], dependencies: DetailDependencies = detailDefaults) {
  const uniqueIDs = [...new Set(documentIDs)];
  const settled = await Promise.allSettled(uniqueIDs.map(async (id) => {
    const document = await dependencies.document(id);
    if (document.id !== id) throw new Error('document identity mismatch');
    return document;
  }));
  const documents = Object.fromEntries(settled.flatMap((item) => item.status === 'fulfilled' ? [[item.value.id, item.value]] : []));
  const missingDocumentIDs = uniqueIDs.filter((id) => documents[id] === undefined);
  return { documents, missingDocumentIDs, ...await loadPresentation(Object.values(documents), dependencies) };
}
