import { associatePersonDocument, createDocument, formatApiError, uploadDocument, type Document, type Person } from './api.ts';

const mimeByExtension: Record<string, string> = {
  jpg: 'image/jpeg', jpeg: 'image/jpeg', png: 'image/png', webp: 'image/webp', tif: 'image/tiff', tiff: 'image/tiff', bmp: 'image/bmp', heic: 'image/heic', heif: 'image/heif', pdf: 'application/pdf',
  txt: 'text/plain', md: 'text/markdown', markdown: 'text/markdown', rtf: 'application/rtf', doc: 'application/msword', docx: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document', odt: 'application/vnd.oasis.opendocument.text', fodt: 'application/vnd.oasis.opendocument.text-flat-xml'
};
const acceptedExtensions = new Set(Object.keys(mimeByExtension));
const natural = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' });

export function relativeName(file: File): string {
  return (file as File & { webkitRelativePath?: string }).webkitRelativePath || file.name;
}

export function fileMIME(file: File): string {
  return mimeByExtension[file.name.split('.').pop()?.toLowerCase() ?? ''] || file.type || '';
}

export function selectUploadFiles(list: FileList | File[] | null, fromDirectory = false): { files: File[]; error: string } {
  const files = Array.from(list ?? []).filter((file) => acceptedExtensions.has(file.name.split('.').pop()?.toLowerCase() ?? ''));
  if (fromDirectory) files.sort((a, b) => natural.compare(relativeName(a), relativeName(b)));
  const standalone = files.filter((file) => !fileMIME(file).startsWith('image/'));
  if (!files.length) return { files: [], error: 'No supported document or image files were found.' };
  if (files.length > 100) return { files: [], error: 'A document can contain at most 100 selected files.' };
  if (standalone.length > 1 || (standalone.length === 1 && files.length > 1)) return { files: [], error: 'Upload one PDF or typed document by itself, or up to 100 image files.' };
  if (files.reduce((total, file) => total + file.size, 0) > 250 * 1024 * 1024) return { files: [], error: 'The selected files exceed the 250 MB total limit.' };
  if (files.some((file) => ['txt', 'md', 'markdown', 'rtf'].includes(file.name.split('.').pop()?.toLowerCase() ?? '') && file.size > 16 * 1024 * 1024)) return { files: [], error: 'Text, Markdown, and RTF documents must be 16 MB or smaller.' };
  return { files, error: '' };
}

type UploadInput = {
  files: File[];
  title: string;
  documentType: string;
  date: string;
  location: string;
  authors: Person[];
  mentions: Person[];
};
type UploadDependencies = {
  create: typeof createDocument;
  associate: typeof associatePersonDocument;
  upload: typeof uploadDocument;
};
const defaults: UploadDependencies = { create: createDocument, associate: associatePersonDocument, upload: uploadDocument };

export async function submitDocumentUpload(
  input: UploadInput,
  onStep: (step: string) => void,
  dependencies: UploadDependencies = defaults
): Promise<{ status: 'uploaded'; document: Document; message: string } | { status: 'failed'; message: string }> {
  if (!input.files.length) return { status: 'failed', message: 'Choose a document, one or more images, or a folder.' };
  try {
    onStep('Creating document record…');
    const sources = input.files.map((source) => ({ filename: relativeName(source), declared_mime_type: fileMIME(source) }));
    const document = await dependencies.create({
      title: input.title, document_type: input.documentType, medium: 'visual', date: input.date || undefined,
      location: input.location.trim() || undefined, original_filename: sources[0].filename,
      declared_mime_type: sources[0].declared_mime_type, sources
    });
    if (input.authors.length || input.mentions.length) {
      onStep('Connecting Persons…');
      await Promise.all([
        ...input.authors.map((person) => dependencies.associate(person.id, document.id, 'author')),
        ...input.mentions.map((person) => dependencies.associate(person.id, document.id, 'mention'))
      ]);
    }
    onStep(`Uploading ${input.files.length === 1 ? 'source' : `${input.files.length} pages`}…`);
    await dependencies.upload(document, input.files);
    return { status: 'uploaded', document, message: `${document.title} was uploaded and queued for processing.` };
  } catch (reason) {
    return { status: 'failed', message: formatApiError(reason, 'The upload could not be completed.') };
  }
}
