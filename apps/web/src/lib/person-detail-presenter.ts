import { getPerson, getPersonDocuments, getPersonPortrait, getPersonRelationships, listPersons } from './api.ts';
import { loadRelationshipPortraits } from './person-relationship-presenter.ts';

type Dependencies = {
  person: typeof getPerson;
  documents: typeof getPersonDocuments;
  relationships: typeof getPersonRelationships;
  persons: typeof listPersons;
  portrait: typeof getPersonPortrait;
};
const defaults: Dependencies = {
  person: getPerson, documents: getPersonDocuments, relationships: getPersonRelationships,
  persons: listPersons, portrait: getPersonPortrait
};

export async function loadPersonDetail(personId: string, dependencies: Dependencies = defaults) {
  const person = await dependencies.person(personId);
  const [documents, relationships, people] = await Promise.all([
    dependencies.documents(personId), dependencies.relationships(personId), dependencies.persons(1, 100)
  ]);
  const relationshipPortraits = await loadRelationshipPortraits(relationships, dependencies.portrait);
  const portrait = person.portrait_state === 'available' ? (await dependencies.portrait(person.id)).url : '';
  return {
    person, documents, relationships, relationshipPortraits,
    persons: people.items.filter((candidate) => candidate.id !== personId), portrait
  };
}
