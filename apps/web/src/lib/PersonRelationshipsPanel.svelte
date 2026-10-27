<script lang="ts">
  import type { Person, PersonRelationship } from '#lib/api.ts';
  import CollapsibleSection from '#lib/CollapsibleSection.svelte';
  import PersonAvatar from '#lib/PersonAvatar.svelte';
  import { relationshipOptionsForGender } from '#lib/person-relationship-options.ts';

  type RelationshipOptions = ReturnType<typeof relationshipOptionsForGender>;

  let {
    persons,
    relationships,
    portraits,
    options,
    busy = false,
    error = '',
    selectedPersonID = $bindable(''),
    selectedRelationship = $bindable(''),
    onadd,
    onremove
  }: {
    persons: Person[];
    relationships: PersonRelationship[];
    portraits: Record<string, string>;
    options: RelationshipOptions;
    busy?: boolean;
    error?: string;
    selectedPersonID?: string;
    selectedRelationship?: string;
    onadd: () => void;
    onremove: (relationship: PersonRelationship) => void;
  } = $props();
</script>

<CollapsibleSection id="person-relationships" title="Related Persons" count={relationships.length}>
<section class="relationships-panel" aria-label="Related Persons">
  {#if error}<p class="form-message error" role="alert">{error}</p>{/if}

  {#if relationships.length}
    <ul class="relationship-list">
      {#each relationships as relationship (relationship.person_id)}
        <li>
          <a class="relationship-person" href={`/persons/${relationship.person_id}`}>
            <PersonAvatar firstName={relationship.first_name} lastName={relationship.last_name} src={portraits[relationship.person_id]} size="medium" />
            <span class="relationship-copy">
              <strong>{relationship.first_name} {relationship.last_name}</strong>
              <small>{relationship.relationship.replaceAll('_', ' ')}</small>
            </span>
          </a>
          <button class="remove-relationship" type="button" aria-label={`Remove relationship with ${relationship.first_name} ${relationship.last_name}`} title="Remove relationship" disabled={busy} onclick={() => onremove(relationship)}>×</button>
        </li>
      {/each}
    </ul>
  {:else}
    <p class="relationships-empty">No relationships yet. Add a related Person to connect this profile to the archive.</p>
  {/if}

  <details class="relationship-add-menu">
    <summary>Add relationship</summary>
    <div class="relationship-add-popover">
  <form class="relationship-form" onsubmit={(event) => { event.preventDefault(); onadd(); }}>
    <label>
      <span>Person</span>
      <select bind:value={selectedPersonID} onchange={() => selectedRelationship = ''} required>
        <option value="" disabled>Select a Person</option>
        {#each persons as option (option.id)}<option value={option.id}>{option.first_name} {option.last_name}</option>{/each}
      </select>
    </label>
    <label>
      <span>Related Person is this Person's</span>
      <select bind:value={selectedRelationship} required>
        <option value="" disabled>Select a relationship</option>
        {#each options as [group, values]}<optgroup label={group}>{#each values as [value, label]}<option {value}>{label}</option>{/each}</optgroup>{/each}
      </select>
    </label>
    <button class="button primary" type="submit" disabled={busy || !selectedPersonID || !selectedRelationship}>{busy ? 'Saving…' : 'Add relationship'}</button>
  </form>
    </div>
  </details>
</section>
</CollapsibleSection>

<style>
  .relationships-panel { position: relative; display: grid; gap: .7rem; padding: .2rem 0 0; border-top: 1px solid var(--line); }

  .relationship-list { display: grid; gap: .45rem; max-height: 14rem; overflow-y: auto; margin: 0; padding: 0 .15rem 0 0; list-style: none; }
  .relationship-list li {
    min-width: 0;
    display: flex;
    align-items: center;
    gap: .5rem;
    padding: .45rem;
    border: 1px solid var(--line);
    border-radius: .5rem;
    background: var(--cream);
  }

  .relationship-person { min-width: 0; flex: 1; display: flex; align-items: center; gap: .65rem; color: var(--ink); text-decoration: none; }
  .relationship-person:hover .relationship-copy strong { color: var(--forest-light); }
  .relationship-copy { min-width: 0; display: grid; gap: .18rem; }
  .relationship-copy strong { overflow: hidden; font-size: .82rem; text-overflow: ellipsis; white-space: nowrap; }
  .relationship-copy small { color: var(--muted); font-size: .7rem; text-transform: capitalize; }
  .remove-relationship { width: 2rem; height: 2rem; flex: 0 0 auto; border: 1px solid transparent; border-radius: .4rem; background: transparent; color: var(--muted); font-size: 1.2rem; }
  .remove-relationship:hover:not(:disabled) { border-color: #e8c4bb; background: #fbefeb; color: #9b3926; }
  .relationships-empty { margin: 0; color: var(--muted); font-size: .82rem; line-height: 1.6; }
  .relationship-add-menu { position: relative; }
  .relationship-add-menu > summary { padding: .48rem .6rem; border: 1px solid var(--line); border-radius: .45rem; background: var(--cream); color: var(--forest-light); font-size: .72rem; font-weight: 750; cursor: pointer; list-style: none; }
  .relationship-add-menu > summary::-webkit-details-marker { display: none; }
  .relationship-add-menu > summary::before { content: '＋'; margin-right: .35rem; }
  .relationship-add-popover { position: absolute; z-index: 9; top: calc(100% + .25rem); right: 0; left: 0; padding: .7rem; border: 1px solid var(--line); border-radius: .55rem; background: var(--paper); box-shadow: 0 12px 28px rgba(23, 38, 28, .18); }
  .relationship-form { display: grid; gap: .75rem; margin: 0; }
  .relationship-form label { gap: .35rem; margin: 0; color: var(--muted); font-size: .72rem; letter-spacing: 0; }
  .relationship-form select { padding: .65rem .7rem; font-size: .78rem; }
  .relationship-form .button { justify-self: start; padding: .62rem .95rem; font-size: .76rem; }

  :global(:root[data-theme="dark"]) .remove-relationship:hover:not(:disabled) { background: #402a26; }
</style>
