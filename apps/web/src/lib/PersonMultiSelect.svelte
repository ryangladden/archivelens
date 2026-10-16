<script lang="ts">
  import { tick } from 'svelte';
  import { getPersonPortrait, listPersons, type Person } from '#lib/api.ts';

  let { label, selected = $bindable([]), excluded = [], onquickcreate }: {
    label: string;
    selected?: Person[];
    excluded?: Person[];
    onquickcreate: () => void;
  } = $props();

  let open = $state(false);
  let search = $state('');
  let results = $state<Person[]>([]);
  let loading = $state(false);
  let portraitURLs = $state<Record<string, string>>({});
  let requestNumber = 0;
  let searchTimer: ReturnType<typeof setTimeout> | undefined;
  let triggerElement: HTMLDivElement;
  let menuElement: HTMLDivElement;
  let searchElement: HTMLInputElement;

  const excludedIDs = $derived(new Set([...selected, ...excluded].map((person) => person.id)));
  const available = $derived(results.filter((person) => !excludedIDs.has(person.id)));

  async function load() {
    const currentRequest = ++requestNumber;
    loading = true;
    try {
      const page = await listPersons(1, 20, search);
      if (currentRequest === requestNumber) {
        results = page.items;
        const portraits = await Promise.allSettled(page.items.filter((person) => person.portrait_state === 'available').map(async (person) => [person.id, (await getPersonPortrait(person.id, 'thumbnail')).url] as const));
        if (currentRequest === requestNumber) portraitURLs = Object.fromEntries(portraits.filter((result): result is PromiseFulfilledResult<readonly [string, string]> => result.status === 'fulfilled').map((result) => result.value));
      }
    } finally {
      if (currentRequest === requestNumber) loading = false;
    }
  }

  function searchChanged() {
    if (searchTimer) clearTimeout(searchTimer);
    searchTimer = setTimeout(load, 180);
  }

  function add(person: Person) {
    selected = [...selected, person];
    search = '';
    load();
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
          {#if loading}<p class="muted">Searching…</p>
          {:else if available.length}{#each available as person}<button type="button" onclick={() => add(person)}><span class="mini-person-avatar">{#if portraitURLs[person.id]}<img src={portraitURLs[person.id]} alt="" />{:else}{person.first_name[0]}{person.last_name[0] ?? ''}{/if}</span><span>{fullName(person)}</span></button>{/each}
          {:else}<p class="muted">No matching Persons.</p>{/if}
        </div>
        <button class="person-quick-create" type="button" onclick={() => { menuElement.hidePopover(); onquickcreate(); }}><span aria-hidden="true">＋</span> Create a new Person</button>
      </div>
  </div>
</div>
