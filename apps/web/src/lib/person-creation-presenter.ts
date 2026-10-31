import { cancelPersonPortrait, createPerson, formatApiError, uploadPersonPortrait, type Person } from './api.ts';
import { portraitRetryError } from './person-modal.ts';

type PersonInput = {
  createdPerson: Person | null;
  firstName: string;
  lastName: string;
  dateOfBirth: string;
  dateOfDeath: string;
  gender: Person['gender'];
  relationshipToYou?: string;
  selectedFileCount: number;
  cropSource?: File;
  portrait?: File;
  thumbnail?: File;
};
type PersonResult =
  | { status: 'created'; person: Person; message: string }
  | { status: 'failed'; message: string; createdPerson: Person | null };
type PersonDependencies = {
  create: typeof createPerson;
  upload: typeof uploadPersonPortrait;
  cancelPortrait: typeof cancelPersonPortrait;
};
const defaults: PersonDependencies = { create: createPerson, upload: uploadPersonPortrait, cancelPortrait: cancelPersonPortrait };

export function portraitFileError(file?: File): string {
  if (!file) return '';
  if (!['image/jpeg', 'image/png', 'image/webp'].includes(file.type)) return 'Choose a PNG, JPEG, or WebP photo.';
  if (file.size > 25 * 1024 * 1024) return 'Choose a photo smaller than 25 MB.';
  return '';
}

export async function submitPersonCreation(
  input: PersonInput,
  onStep: (step: string) => void,
  dependencies: PersonDependencies = defaults
): Promise<PersonResult> {
  const invalid = !input.createdPerson && input.dateOfBirth && input.dateOfDeath && input.dateOfDeath < input.dateOfBirth
    ? 'Date of death cannot be earlier than date of birth.'
    : portraitRetryError(input.createdPerson, input.portrait)
      || (input.selectedFileCount && !input.cropSource ? 'Choose a PNG, JPEG, or WebP photo.' : '')
      || (input.cropSource && (!input.portrait || !input.thumbnail) ? 'Finish cropping the photo before adding this Person.' : '');
  if (invalid) return { status: 'failed', message: invalid, createdPerson: input.createdPerson };

  let person = input.createdPerson;
  try {
    if (!person) {
      onStep('Creating Person…');
      person = await dependencies.create({
        first_name: input.firstName, last_name: input.lastName,
        date_of_birth: input.dateOfBirth || undefined, date_of_death: input.dateOfDeath || undefined,
        gender: input.gender, relationship_to_you: input.relationshipToYou || undefined, portrait_filename: input.portrait ? 'portrait.webp' : undefined,
        portrait_mime_type: input.portrait ? 'image/webp' : undefined
      });
    }
    if (input.portrait && input.thumbnail) {
      onStep('Uploading portrait…');
      await dependencies.upload(person, input.portrait, input.thumbnail);
    }
    return { status: 'created', person, message: `${person.first_name} ${person.last_name}`.trim() + ' was added to Persons.' };
  } catch (reason) {
    return { status: 'failed', createdPerson: person, message: person
      ? `Person was added, but the portrait upload was not confirmed. Try again or keep the Person without a portrait. ${formatApiError(reason, 'The portrait could not be uploaded.')}`
      : formatApiError(reason, 'The Person could not be created.') };
  }
}

export async function keepPersonWithoutPortrait(
  personId: string,
  dependencies: PersonDependencies = defaults
): Promise<{ status: 'kept'; person: Person; message: string } | { status: 'failed'; message: string }> {
  try {
    const person = await dependencies.cancelPortrait(personId);
    const name = `${person.first_name} ${person.last_name}`.trim();
    return { status: 'kept', person, message: person.portrait_state === 'available'
      ? `${name} was added to Persons with a portrait.`
      : `${name} was added to Persons without a portrait.` };
  } catch (reason) {
    return { status: 'failed', message: formatApiError(reason, 'The portrait could not be cleared. Try again.') };
  }
}
