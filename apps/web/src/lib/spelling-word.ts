export function isSpellcheckableWord(text: string): boolean {
  return Array.from(text).length <= 64 && /^[\p{L}\p{M}\p{N}]+(?:['’\-][\p{L}\p{M}\p{N}]+)*$/u.test(text) && /\p{L}/u.test(text);
}

export function distinctSpellingOptions(original: string, candidates: string[]): string[] {
  const seen = new Set([original.toLocaleLowerCase('en')]);
  return candidates.filter((candidate) => {
    const key = candidate.toLocaleLowerCase('en');
    if (!candidate || seen.has(key)) return false;
    seen.add(key);
    return true;
  }).slice(0, 5);
}
