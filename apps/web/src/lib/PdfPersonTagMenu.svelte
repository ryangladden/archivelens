<script lang="ts">
  import { onMount, tick } from 'svelte';
  import { personMenuPosition, type PersonMenuAnchor } from './person-menu-position.ts';
  import PersonModal from './PersonModal.svelte';
  import PersonMultiSelect from './PersonMultiSelect.svelte';
  import { formatApiError, listPersons, reviewDocumentSuggestion, tagDocumentPerson, type PersonTagDraft, type DocumentSuggestion, type Person } from './api.ts';
  import { rankPersonNameMatches, nameParts } from './document-person-suggestions.ts';

  let { suggestion, draft, anchor, documentId, onRefresh, onClose }: {
    suggestion?: DocumentSuggestion; draft?: PersonTagDraft; anchor?: PersonMenuAnchor; documentId: string; onRefresh: () => Promise<void>; onClose: () => void;
  } = $props();
  let people = $state<Person[]>([]);
  let menuElement: HTMLDivElement;
  let position = $state<ReturnType<typeof personMenuPosition> | null>(null);
  function reposition() {
    if (anchor && menuElement) position = personMenuPosition(anchor, { width: window.innerWidth, height: window.innerHeight }, menuElement.scrollHeight);
  }
  $effect(() => { if (anchor) void tick().then(reposition); });
  let busy = $state(false);
  let error = $state('');
  let create = $state(false);
  let changing = $state(false);
  let taggedPerson = $derived(people.find((person) => person.id === suggestion?.person_id));
  onMount(() => {
    let cancelled = false;
    const observer = new ResizeObserver(reposition);
    if (menuElement) observer.observe(menuElement);
    window.addEventListener('resize', reposition);
    reposition();
    void (async () => {
      try {
        const first = await listPersons(1, 100);
        const pages = await Promise.all(Array.from({ length: Math.max(0, first.total_pages - 1) }, (_, index) => listPersons(index + 2, 100)));
        if (!cancelled) people = [...first.items, ...pages.flatMap((page) => page.items)];
      } catch (reason) { if (!cancelled) error = formatApiError(reason, 'People could not be loaded.'); }
    })();
    return () => { cancelled = true; observer.disconnect(); window.removeEventListener('resize', reposition); };
  });
  async function reject() {
    if (!suggestion || busy) return;
    busy = true; error = '';
    try { await reviewDocumentSuggestion(documentId, suggestion.id, 'reject'); await onRefresh(); onClose(); }
    catch (reason) { error = formatApiError(reason, 'The Person suggestion could not be rejected.'); }
    finally { busy = false; }
  }
  async function accept(person: Person) {
    if (busy) return;
    busy = true; error = '';
    let saved = false;
    try {
      if (suggestion) await reviewDocumentSuggestion(documentId, suggestion.id, suggestion.state === 'accepted' ? 'change_person' : 'accept_person', undefined, undefined, person.id);
      else if (draft) await tagDocumentPerson(documentId, draft, person.id);
      saved = true;
      await onRefresh();
      onClose();
    } catch (reason) { error = saved ? `Person tag was saved, but this view could not refresh. ${formatApiError(reason, 'Reload the document to see it.')}` : formatApiError(reason, 'The Person tag could not be saved.'); }
    finally { busy = false; }
  }
  const name = $derived(suggestion?.suggested_text ?? draft?.original_text ?? '');
  const parts = $derived(nameParts(name));
</script>

<div bind:this={menuElement} class="pdf-person-menu" data-viewer-popup class:anchored={!!anchor} style:left={anchor && position ? `${position.left}px` : undefined} style:top={anchor && position ? `${position.top}px` : undefined} style:width={anchor && position ? `${position.width}px` : undefined} style:max-height={anchor && position ? `${position.maxHeight}px` : undefined} role="group" aria-label={`Tag ${name}`}>
  <div class="pdf-person-menu-heading"><strong>{suggestion?.state === 'accepted' ? 'Tagged Person' : `Tag “${name}”`}</strong><button type="button" aria-label="Close Person tag menu" onclick={onClose}>×</button></div>
  {#if error}<p class="form-message error" role="alert">{error}</p>{/if}
  {#if suggestion?.state === 'accepted' && suggestion.person_id && !changing}
    <a class="tagged-person-link" href={`/persons/${suggestion.person_id}`}>{taggedPerson ? `${taggedPerson.first_name} ${taggedPerson.last_name}`.trim() : 'Open tagged Person profile'} →</a>
    <button class="button quiet" type="button" onclick={() => changing = true}>Change tagged Person</button>
  {:else}
  <PersonMultiSelect label={changing ? 'Choose a different Person' : 'Choose an existing Person'} suggested={rankPersonNameMatches(name, people)} allOptions={people} multiple={false} createName={name} onselect={(person) => void accept(person)} onquickcreate={() => create = true} />
  {#if suggestion?.state === 'accepted'}<button class="button quiet" type="button" disabled={busy} onclick={() => changing = false}>Cancel changing Person</button>{/if}
  <button class="button quiet" type="button" disabled={busy} onclick={() => create = true}>Create new Person</button>
  {#if suggestion?.state === 'proposed'}<button class="button quiet" type="button" disabled={busy} onclick={() => void reject()}>Reject suggestion</button>{/if}
  {/if}
</div>
{#if create}<PersonModal onclose={() => create = false} initialFirstName={parts.firstName} initialLastName={parts.lastName} onsuccess={(_message, person) => { create = false; void accept(person); }} />{/if}

<style>
  .pdf-person-menu { position: absolute; z-index: 9; right: 1rem; top: 4rem; width: min(21rem, calc(100% - 2rem)); display: grid; gap: .7rem; max-height: calc(100% - 5rem); overflow-y: auto; padding: .9rem; border: 1px solid var(--line); border-radius: .6rem; background: var(--paper); color: var(--ink); box-shadow: 0 12px 30px rgba(0,0,0,.2); }
  .pdf-person-menu.anchored { position: fixed; right: auto; }
  .pdf-person-menu-heading { display: flex; justify-content: space-between; align-items: center; gap: .5rem; }
  .pdf-person-menu-heading strong { font-size: .85rem; }
  .pdf-person-menu-heading button { border: 0; background: transparent; color: var(--ink); font-size: 1.4rem; }
  .pdf-person-menu > .button { justify-self: start; }
  .tagged-person-link { color: var(--forest-light); font-weight: 750; font-size: .85rem; }
</style>
