<script lang="ts">
  import { onMount } from 'svelte';

  export let originalText: string;
  export let canUpdate: boolean;
  export let busy: boolean;
  export let error: string;
  export let left: number;
  export let top: number;
  export let onClose: () => void;
  export let onTagPerson: (event: MouseEvent) => void = () => {};
  export let onSubmit: (action: 'update' | 'suggest', replacement: string) => void;

  let replacement = '';
  let options: string[] = [];
  let spellingState: 'loading' | 'ready' | 'error' = 'loading';
  let replacementInput: HTMLInputElement;

  onMount(() => {
    let cancelled = false;
    replacementInput?.focus({ preventScroll: true });
    import('./spelling.ts')
      .then(({ spellingOptions }) => spellingOptions(originalText))
      .then((result) => {
        if (!cancelled) { options = result; spellingState = 'ready'; }
      })
      .catch(() => {
        if (!cancelled) spellingState = 'error';
      });
    return () => { cancelled = true; };
  });

  $: validReplacement = replacement.trim() !== '' && replacement !== originalText && Array.from(replacement).length <= 2000;
</script>

<div class="inline-correction-menu" data-viewer-popup role="dialog" aria-label="Edit selected transcription" style:left={`${left}px`} style:top={`${top}px`}>
  <div class="menu-heading"><strong>Edit transcription</strong><button type="button" aria-label="Close editor" onclick={onClose}>×</button></div>
  <p class="selected-text">Selected: <q>{originalText}</q></p>
  {#if spellingState === 'loading'}<p class="menu-note">Checking spelling…</p>
  {:else if spellingState === 'error'}<p class="menu-note">Spelling choices unavailable; enter your own text.</p>
  {:else if options.length}
    <div class="spelling-options" aria-label="Spelling suggestions">
      {#each options as option}
        <button type="button" disabled={busy} onclick={() => { replacement = option; replacementInput?.focus(); }}>{option}</button>
      {/each}
    </div>
  {:else}<p class="menu-note">No spelling alternatives found.</p>{/if}
  <form onsubmit={(event) => { event.preventDefault(); if (validReplacement) onSubmit(canUpdate ? 'update' : 'suggest', replacement); }}>
    <label for="inline-replacement">Replacement text</label>
    <input id="inline-replacement" type="text" bind:this={replacementInput} bind:value={replacement} required spellcheck="true" />
    <div class="form-actions">
      {#if canUpdate && Array.from(originalText).length <= 200}<button type="button" disabled={busy} onclick={onTagPerson}>Tag Person</button>{/if}
      {#if canUpdate}<button type="button" disabled={busy || !validReplacement} onclick={() => onSubmit('update', replacement)}>Update</button>{/if}
      <button type="button" disabled={busy || !validReplacement} onclick={() => onSubmit('suggest', replacement)}>Add to suggestions</button>
    </div>
  </form>
  {#if error}<p class="form-message error" role="alert">{error}</p>{/if}
</div>

<style>
  .inline-correction-menu { position: fixed; z-index: 51; width: min(17rem, calc(100vw - 1rem)); max-height: min(18rem, calc(100vh - 1rem)); overflow-y: auto; padding: .7rem; border: 1px solid var(--line); border-radius: .65rem; background: var(--paper); color: var(--ink); box-shadow: 0 10px 30px rgba(0,0,0,.22); }
  .menu-heading { display: flex; align-items: center; justify-content: space-between; gap: .4rem; }
  .menu-heading strong { font-family: Georgia, serif; font-size: .98rem; font-weight: 500; }
  .menu-heading button { border: 0; background: transparent; color: var(--ink); font-size: 1.2rem; line-height: 1; cursor: pointer; }
  .selected-text { margin: .55rem 0; font-size: .76rem; overflow-wrap: anywhere; }
  .menu-note { margin: .4rem 0; color: var(--muted); font-size: .72rem; }
  .spelling-options { display: flex; flex-wrap: wrap; gap: .3rem; margin: .55rem 0; }
  .spelling-options button { padding: .27rem .42rem; border: 1px solid var(--forest-light); border-radius: .35rem; background: var(--paper); color: var(--ink); font-size: .72rem; cursor: pointer; }
  form { display: grid; gap: .4rem; margin: .55rem 0 0; }
  label { font-size: .72rem; }
  input { box-sizing: border-box; width: 100%; min-width: 0; padding: .45rem; border: 1px solid var(--line); border-radius: .35rem; background: var(--paper); color: var(--ink); font: inherit; font-size: .78rem; }
  .form-actions { display: flex; flex-wrap: wrap; gap: .3rem; }
  .form-actions button { padding: .35rem .5rem; border: 1px solid var(--line); border-radius: .35rem; background: var(--paper); color: var(--ink); font-size: .72rem; cursor: pointer; }
  .form-actions button:first-child { border-color: var(--forest-light); font-weight: 700; }
  button:disabled { opacity: .5; cursor: default; }
  .form-message { margin: .5rem 0 0; font-size: .72rem; }
</style>
