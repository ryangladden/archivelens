import type { DiscoveryQueryComponent } from './api.ts';

// A missing or unrecognized component is not evidence of a nonmatch.
export function discoveryFacetState(component?: DiscoveryQueryComponent): 'matched' | 'not_matched' | 'unknown' {
  if (component?.status === 'matched') return 'matched';
  // The displayed people, taxonomy, and context components use this explicit
  // complete-check negative state. `not_matched` belongs to other API shapes
  // (for example document-type components and label assessments), not these facets.
  if (component?.status === 'no_verified_match') return 'not_matched';
  return 'unknown';
}
