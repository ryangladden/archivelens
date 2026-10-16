import { formatApiError } from './api.ts';

export function relationshipRefreshError(action: 'save' | 'remove', reason: unknown): string {
  const detail = formatApiError(reason, 'Reload the page to see the latest relationships.');
  const outcome = action === 'save' ? 'The relationship was saved' : 'The relationship was removed';
  return `${outcome}, but the list could not be refreshed. ${detail}`;
}
