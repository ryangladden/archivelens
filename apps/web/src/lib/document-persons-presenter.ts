import { associatePersonDocument, formatApiError, removePersonDocument } from './api.ts';

type AssociationResult = { status: 'saved' } | { status: 'failed'; message: string };
type Associate = typeof associatePersonDocument;
type Remove = typeof removePersonDocument;

export async function addDocumentPerson(
  personId: string,
  documentId: string,
  role: 'author' | 'mention',
  refresh: () => Promise<void>,
  associate: Associate = associatePersonDocument
): Promise<AssociationResult> {
  try {
    await associate(personId, documentId, role);
  } catch (reason) {
    return { status: 'failed', message: formatApiError(reason, 'The Person could not be added.') };
  }
  try {
    await refresh();
    return { status: 'saved' };
  } catch (reason) {
    return { status: 'failed', message: `Person was added, but the list could not be refreshed. ${formatApiError(reason, 'Reload the document.')}` };
  }
}

export async function removeDocumentPerson(
  personId: string,
  documentId: string,
  refresh: () => Promise<void>,
  remove: Remove = removePersonDocument
): Promise<AssociationResult> {
  try {
    await remove(personId, documentId);
  } catch (reason) {
    return { status: 'failed', message: formatApiError(reason, 'The Person could not be removed.') };
  }
  try {
    await refresh();
    return { status: 'saved' };
  } catch (reason) {
    return { status: 'failed', message: `Person was removed, but the list could not be refreshed. ${formatApiError(reason, 'Reload the document.')}` };
  }
}
