import { getPersonPortrait, listPersons, type Person } from './api.ts';

type Dependencies = { list: typeof listPersons; portrait: typeof getPersonPortrait };
const defaults: Dependencies = { list: listPersons, portrait: getPersonPortrait };

export function personLifeDates(person: Person): string {
  const year = (value?: string) => value ? new Date(value).getUTCFullYear() : '';
  const birth = year(person.date_of_birth);
  const death = year(person.date_of_death);
  if (!birth && !death) return 'Dates unknown';
  return `${birth || '?'}–${death || ''}`;
}

export async function loadPersonList(page: number, pageSize: number, dependencies: Dependencies = defaults) {
  const result = await dependencies.list(page, pageSize);
  const portraits = await Promise.allSettled(result.items
    .filter((person) => person.portrait_state === 'available')
    .map(async (person) => [person.id, (await dependencies.portrait(person.id)).url] as const));
  const portraitUrls = Object.fromEntries(portraits
    .filter((item): item is PromiseFulfilledResult<readonly [string, string]> => item.status === 'fulfilled')
    .map((item) => item.value));
  return { page: result, portraitUrls };
}
