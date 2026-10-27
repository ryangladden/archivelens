<script lang="ts">
  import { tick } from 'svelte';
  import { formatApiError, getPersonPortrait, listPersons, type Person } from '#lib/api.ts';

  let { label, selected = $bindable([]), excluded = [], suggested = [], allOptions, multiple = true, createName, onselect, onquickcreate }: {
    label: string;
    selected?: Person[];
    excluded?: Pick<Person, 'id'>[];
    suggested?: Person[];
    allOptions?: Person[];
    multiple?: boolean;
    createName?: string;
    onselect?: (person: Person) => void;
    onquickcreate: (name?: string) => void;
  } = $props();

  let open = $state(false);
  let search = $state('');
  let results = $state<Person[]>([]);
  let loading = $state(false);
  let error = $state('');
  let portraitURLs = $state<Record<string, string>>({});
  let requestNumber = 0;
  let searchTimer: ReturnType<typeof setTimeout> | undefined;
  let triggerElement: HTMLDivElement;
  let menuElement: HTMLDivElement;
  let searchElement: HTMLInputElement;

  const excludedIDs = $derived(new Set([...selected.map((person) => person.id), ...excluded.map((person) => person.id)]));
  function matchesSearch(person: Person) {
    const query = search.trim().toLocaleLowerCase();
    return !query || `${person.first_name} ${person.last_name}`.toLocaleLowerCase().includes(query);
  }
  const availableSuggested = $derived(suggested.filter((person) => !excludedIDs.has(person.id) && matchesSearch(person)));
  const suggestedIDs = $derived(new Set(suggested.map((person) => person.id)));
  const available = $derived((allOptions ?? results).filter((person) => !excludedIDs.has(person.id) && !suggestedIDs.has(person.id) && matchesSearch(person)));

  async function load() {
    const currentRequest = ++requestNumber;
    error = '';
    if (allOptions) { results = allOptions; loading = false; return; }
    loading = true;
    try {
      const page = await listPersons(1, 20, search);
      if (currentRequest === requestNumber) {
        results = page.items;
        const portraits = await Promise.allSettled(page.items.filter((person) => person.portrait_state === 'available').map(async (person) => [person.id, (await getPersonPortrait(person.id, 'thumbnail')).url] as const));
        if (currentRequest === requestNumber) portraitURLs = Object.fromEntries(portraits.filter((result): result is PromiseFulfilledResult<readonly [string, string]> => result.status === 'fulfilled').map((result) => result.value));
      }
    } catch (reason) {
      if (currentRequest === requestNumber) error = formatApiError(reason, 'Persons could not be searched. Try again.');
    } finally {
      if (currentRequest === requestNumber) loading = false;
    }
  }

  function searchChanged() {
    if (searchTimer) clearTimeout(searchTimer);
    searchTimer = setTimeout(load, 180);
  }

  function add(person: Person) {
    if (!selected.some((item) => item.id === person.id)) selected = multiple ? [...selected, person] : [person];
    onselect?.(person);
    search = '';
    if (!multiple) menuElement.hidePopover();
    else load();
  }

  function remove(personID: string) {
    selected = selected.filter((person) => person.id !== personID);
  }

  function fullName(person: Person) {
    return `${person.first_name} ${person.last_name}`.trim();
  }

  async function toggleMenu() {
    if (menuElement.matches(':popover-open')) { menuElement.hidePopover(); return; }
    const bounds = triggerElement.getBoundingClientRect();
    menuElement.style.left = `${bounds.left}px`;
    menuElement.style.top = `${bounds.bottom + 6}px`;
    menuElement.style.width = `${bounds.width}px`;
    menuElement.showPopover();
    open = true;
    load();
    await tick();
    const menuHeight = menuElement.offsetHeight;
    if (bounds.bottom + menuHeight + 12 > window.innerHeight && bounds.top > menuHeight + 12) {
      menuElement.style.top = `${bounds.top - menuHeight - 6}px`;
    }
    searchElement.focus();
  }

  function popoverToggled(event: ToggleEvent) {
    open = event.newState === 'open';
    if (!open) search = '';
  }
</script>

<div class="person-select-field">
  <span class="person-select-label">{label} <span class="optional">Optional</span></span>
  <div class:open class="person-select" bind:this={triggerElement}>
    <div class="person-select-values">
      {#each selected as person}<span class="person-chip">{fullName(person)}<button type="button" aria-label={`Remove ${fullName(person)} from ${label}`} onclick={() => remove(person.id)}>×</button></span>{/each}
      <button class="person-select-trigger" type="button" aria-expanded={open} onclick={toggleMenu}>{selected.length ? 'Add another…' : `Select ${label.toLowerCase()}…`}<span aria-hidden="true">⌄</span></button>
    </div>
    <div class="person-select-menu" popover="auto" bind:this={menuElement} ontoggle={popoverToggled}>
        <input bind:this={searchElement} aria-label={`Search ${label}`} placeholder="Search Persons…" bind:value={search} oninput={searchChanged} />
        <div class="person-select-options">
          {#if error}<div class="person-search-error" role="alert"><span>{error}</span><button type="button" disabled={loading} onclick={() => void load()}>{loading ? 'Searching…' : 'Retry'}</button></div>{/if}
          {#if availableSuggested.length}
            <strong class="person-select-group-label">Suggested matches</strong>
            {#each availableSuggested as person}<button type="button" onclick={() => add(person)}><span class="mini-person-avatar">{#if portraitURLs[person.id]}<img src={portraitURLs[person.id]} alt="" />{:else}{person.first_name[0]}{person.last_name[0] ?? ''}{/if}</span><span>{fullName(person)}</span><small>Suggested</small></button>{/each}
          {/if}
          {#if available.length}
            {#if availableSuggested.length}<strong class="person-select-group-label">All Persons</strong>{/if}
            {#each available as person}<button type="button" onclick={() => add(person)}><span class="mini-person-avatar">{#if portraitURLs[person.id]}<img src={portraitURLs[person.id]} alt="" />{:else}{person.first_name[0]}{person.last_name[0] ?? ''}{/if}</span><span>{fullName(person)}</span></button>{/each}
          {:else if !availableSuggested.length && !loading}<p class="muted">No matching Persons.</p>{/if}
          {#if loading}<p class="muted">Searching…</p>{/if}
        </div>
        <button class="person-quick-create" type="button" onclick={() => { menuElement.hidePopover(); onquickcreate(createName || (suggested[0] ? fullName(suggested[0]) : search)); }}><span aria-hidden="true">＋</span> Create a new Person</button>
      </div>
  </div>
</div>
