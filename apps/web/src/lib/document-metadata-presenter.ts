import { formatApiError, setDocumentDate, setDocumentYear, setDocumentLocation, setDocumentType, type Document } from './api.ts';

type SaveResult = { status: 'saved'; document: Document } | { status: 'ignored' } | { status: 'failed'; message: string };
type SaveDate = (documentId: string, date: string) => Promise<unknown>;
type SaveLocation = (documentId: string, location: string) => Promise<unknown>;
type SaveType = (documentId: string, documentType: 'letter' | 'journal') => Promise<unknown>;

export function formatDocumentDate(value: string, precision: 'day' | 'year' = 'day'): string {
  if (precision === 'year') return value.slice(0, 4);
  return new Intl.DateTimeFormat(undefined, {
    month: 'short', day: 'numeric', year: 'numeric', timeZone: 'UTC'
  }).format(new Date(`${value.slice(0, 10)}T00:00:00Z`));
}

export async function saveDocumentDate(
  document: Document,
  date: string,
  canEdit: boolean,
  save: SaveDate = setDocumentDate
): Promise<SaveResult> {
  if (!canEdit || !date) return { status: 'ignored' };
  try {
    await save(document.id, date);
    return { status: 'saved', document: { ...document, date, date_precision: 'day' } };
  } catch (reason) {
    return { status: 'failed', message: formatApiError(reason, 'The document date could not be saved.') };
  }
}

export async function saveDocumentYear(
  document: Document,
  year: string,
  canEdit: boolean,
  save: SaveDate = setDocumentYear
): Promise<SaveResult> {
  if (!canEdit || !year) return { status: 'ignored' };
  if (!/^[0-9]{4}$/.test(year) || year === '0000') return { status: 'failed', message: 'Enter a four-digit year.' };
  try {
    await save(document.id, year);
    return { status: 'saved', document: { ...document, date: `${year}-01-01`, date_precision: 'year' } };
  } catch (reason) {
    return { status: 'failed', message: formatApiError(reason, 'The document year could not be saved.') };
  }
}

export async function saveDocumentType(document: Document, documentType: 'letter' | 'journal', canEdit: boolean, save: SaveType = setDocumentType): Promise<SaveResult> {
  if (!canEdit || !['letter', 'journal'].includes(documentType)) return { status: 'ignored' };
  try {
    await save(document.id, documentType);
    return { status: 'saved', document: { ...document, document_type: documentType } };
  } catch (reason) {
    return { status: 'failed', message: formatApiError(reason, 'The document type could not be saved.') };
  }
}

export async function saveDocumentLocation(
  document: Document,
  value: string,
  canEdit: boolean,
  save: SaveLocation = setDocumentLocation
): Promise<SaveResult> {
  const location = value.trim();
  if (!canEdit || !location) return { status: 'ignored' };
  try {
    await save(document.id, location);
    return { status: 'saved', document: { ...document, location } };
  } catch (reason) {
    return { status: 'failed', message: formatApiError(reason, 'The document location could not be saved.') };
  }
}
