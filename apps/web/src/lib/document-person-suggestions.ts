import type { DocumentAuthor, DocumentSuggestion, Person, PersonRelationship } from './api.ts';

function normalizeName(value: string) {
  return value.normalize('NFKD').replace(/[\u0300-\u036f]/g, '').toLowerCase().replace(/[^a-z0-9]+/g, ' ').trim();
}

function editDistance(a: string, b: string) {
  const row = Array.from({ length: b.length + 1 }, (_, index) => index);
  for (let i = 1; i <= a.length; i++) {
    let diagonal = row[0];
    row[0] = i;
    for (let j = 1; j <= b.length; j++) {
      const above = row[j];
      row[j] = Math.min(row[j] + 1, row[j - 1] + 1, diagonal + (a[i - 1] === b[j - 1] ? 0 : 1));
      diagonal = above;
    }
  }
  return row[b.length];
}

export function rankPersonNameMatches(name: string, people: Person[]) {
  const target = normalizeName(name);
  if (!target) return [];
  const targetParts = target.split(' ');
  return people.map((person) => {
    const candidate = normalizeName(`${person.first_name} ${person.last_name}`);
    const candidateParts = candidate.split(' ');
    const firstScore = 1 - editDistance(targetParts[0] ?? '', candidateParts[0] ?? '') / Math.max((targetParts[0] ?? '').length, (candidateParts[0] ?? '').length, 1);
    const targetLast = targetParts.slice(1).join(' ');
    const candidateLast = candidateParts.slice(1).join(' ');
    const lastScore = targetLast && candidateLast
      ? 1 - editDistance(targetLast, candidateLast) / Math.max(targetLast.length, candidateLast.length, 1)
      : 0;
    let similarity = candidate === target ? 1 : 0;
    if (targetLast && candidateLast && firstScore >= 0.6 && lastScore >= 0.6) similarity = firstScore * 0.65 + lastScore * 0.35;
    else if (!targetLast && candidateParts[0] === target) similarity = 0.9;
    else if (candidateLast === target) similarity = 0.8;
    // A confirmed alias is a candidate, not an automatic identity decision:
    // multiple people can have the same nickname.
    if (person.aliases?.some((alias) => normalizeName(alias) === target)) similarity = 1;
    return { person, similarity };
  }).filter((item) => item.similarity >= 0.75)
    .sort((a, b) => b.similarity - a.similarity || normalizeName(`${a.person.first_name} ${a.person.last_name}`).localeCompare(normalizeName(`${b.person.first_name} ${b.person.last_name}`)))
    .map((item) => item.person);
}

const relationshipAliases: Record<string, string> = {
  wife: 'wife', spouse: 'spouse', husband: 'husband', sister: 'sister', brother: 'brother', sibling: 'sibling',
  mother: 'mother', mom: 'mother', father: 'father', dad: 'father', parent: 'parent', daughter: 'daughter',
  son: 'son', child: 'child', aunt: 'aunt', uncle: 'uncle', niece: 'niece', nephew: 'nephew', cousin: 'cousin',
  grandmother: 'grandmother', grandma: 'grandmother', grandfather: 'grandfather', grandpa: 'grandfather',
  'brother in law': 'brother_in_law', 'sister in law': 'sister_in_law'
};

export function canonicalRelationship(value: string) {
  const words = normalizeName(value).replace(/^(my|our|his|her|their) /, '');
  return relationshipAliases[words] ?? words.replaceAll(' ', '_');
}

export function matchingAuthorRelationships(value: string, authors: DocumentAuthor[], relationships: Record<string, PersonRelationship[]>) {
  const wanted = canonicalRelationship(value);
  return authors.flatMap((author) => (relationships[author.id] ?? [])
    .filter((relationship) => canonicalRelationship(relationship.relationship) === wanted)
    .map((relationship) => ({ author, relationship })));
}

export function nameParts(name: string) {
  const parts = name.trim().split(/\s+/).filter(Boolean);
  if (parts.length < 2) return { firstName: parts[0] ?? '', lastName: '' };
  return { firstName: parts.slice(0, -1).join(' '), lastName: parts.at(-1) ?? '' };
}

export function relationshipSuggestions(suggestions: DocumentSuggestion[]) {
  return suggestions.filter((item) => item.type === 'relationship' && item.state === 'proposed');
}
