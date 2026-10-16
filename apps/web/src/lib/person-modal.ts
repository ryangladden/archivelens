import type { Person } from './api.ts';

export function portraitRetryError(person: Pick<Person, 'portrait_filename'> | null, portrait: File | undefined): string | undefined {
  if (person?.portrait_filename && !portrait) {
    return 'Choose and crop a portrait to retry, or keep the Person without a portrait.';
  }
  return undefined;
}
