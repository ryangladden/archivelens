import { createPersonRelationship, deletePersonRelationship, formatApiError, getPersonPortrait, getPersonRelationships, type PersonRelationship } from './api.ts';
import { relationshipRefreshError } from './person-relationship-errors.ts';

type Portraits = Record<string, string>;
type AddResult =
  | { status: 'failed'; message: string }
  | { status: 'saved'; relationships: PersonRelationship[]; portraits: Portraits }
  | { status: 'refresh-failed'; message: string };
type RemoveResult =
  | { status: 'failed'; message: string }
  | { status: 'saved'; relationships: PersonRelationship[]; portraits: Portraits }
  | { status: 'refresh-failed'; message: string; relationships: PersonRelationship[]; portraits: Portraits };

type RelationshipDependencies = {
  create: typeof createPersonRelationship;
  remove: typeof deletePersonRelationship;
  list: typeof getPersonRelationships;
  portrait: typeof getPersonPortrait;
};

const defaults: RelationshipDependencies = {
  create: createPersonRelationship,
  remove: deletePersonRelationship,
  list: getPersonRelationships,
  portrait: getPersonPortrait
};

async function loadPortraits(items: PersonRelationship[], getPortrait: typeof getPersonPortrait): Promise<Portraits> {
  const results = await Promise.allSettled(items
    .filter((item) => item.portrait_state === 'available')
    .map(async (item) => [item.person_id, (await getPortrait(item.person_id, 'thumbnail')).url] as const));
  return Object.fromEntries(results
    .filter((result): result is PromiseFulfilledResult<readonly [string, string]> => result.status === 'fulfilled')
    .map((result) => result.value));
}

export async function addPersonRelationship(
  personId: string,
  relatedPersonId: string,
  relationship: string,
  dependencies: RelationshipDependencies = defaults
): Promise<AddResult> {
  try {
    await dependencies.create(personId, relatedPersonId, relationship);
  } catch (reason) {
    return { status: 'failed', message: formatApiError(reason, 'The relationship could not be saved.') };
  }
  try {
    const relationships = await dependencies.list(personId);
    return { status: 'saved', relationships, portraits: await loadPortraits(relationships, dependencies.portrait) };
  } catch (reason) {
    return { status: 'refresh-failed', message: relationshipRefreshError('save', reason) };
  }
}

export async function removePersonRelationship(
  personId: string,
  relationship: PersonRelationship,
  currentRelationships: PersonRelationship[],
  currentPortraits: Portraits,
  dependencies: RelationshipDependencies = defaults
): Promise<RemoveResult> {
  try {
    await dependencies.remove(personId, relationship.id);
  } catch (reason) {
    return { status: 'failed', message: formatApiError(reason, 'The relationship could not be removed.') };
  }
  const remaining = currentRelationships.filter((item) => item.id !== relationship.id);
  const portraits = Object.fromEntries(Object.entries(currentPortraits)
    .filter(([relatedPersonId]) => relatedPersonId !== relationship.person_id));
  try {
    const relationships = await dependencies.list(personId);
    return { status: 'saved', relationships, portraits: await loadPortraits(relationships, dependencies.portrait) };
  } catch (reason) {
    return { status: 'refresh-failed', message: relationshipRefreshError('remove', reason), relationships: remaining, portraits };
  }
}

export { loadPortraits as loadRelationshipPortraits };
