<script lang="ts">
  import { onMount, tick } from 'svelte';
  import type { DocumentSuggestion } from './api.ts';
  import { suggestionLabel } from './document-suggestions.ts';

  export let suggestion: DocumentSuggestion;
  export let canReview: boolean;
  export let busy: boolean;
  export let error: string;
  export let left: number;
  export let top: number;
  export let onClose: () => void;
  export let onReview: (action: 'accept' | 'reject' | 'change', replacement?: string, optionText?: string) => void;

  let enteringOther = false;
  let replacement = '';
  let closeButton: HTMLButtonElement;
  let replacementInput: HTMLInputElement;
  onMount(() => closeButton?.focus({ preventScroll: true }));

  async function showOther() {
    enteringOther = true;
    replacement = '';
    await tick();
    replacementInput?.focus();
  }
</script>

<div class="inline-suggestion-menu" data-viewer-popup role="dialog" aria-label={`${suggestionLabel(suggestion.type)} suggestion`} style:left={`${left}px`} style:top={`${top}px`}>
  <div class="menu-heading"><strong>{suggestionLabel(suggestion.type)} suggestion</strong><button bind:this={closeButton} type="button" aria-label="Close suggestion" onclick={onClose}>×</button></div>
  <p class="suggestion-text">
    {#if canReview && suggestion.type === 'transcription_correction'}Original: <q>{suggestion.original_text}</q>
    {:else}<q>{suggestion.original_text}</q> → <q>{suggestion.suggested_text}</q>{/if}
  </p>
  {#if suggestion.type === 'transcription_correction' && canReview && suggestion.state === 'proposed'}
    {#if enteringOther}
      <form onsubmit={(event) => { event.preventDefault(); onReview('change', replacement); }}>
        <label for="replacement-text">Other wording</label>
        <input id="replacement-text" type="text" bind:this={replacementInput} bind:value={replacement} required />
        <div class="other-actions">
          <button type="submit" disabled={busy || !replacement.trim() || replacement === suggestion.suggested_text || replacement === suggestion.original_text || Array.from(replacement).length > 2000}>Save</button>
          <button type="button" disabled={busy} onclick={() => enteringOther = false}>Cancel</button>
        </div>
      </form>
    {:else}
      <div class="review-actions">
        <button type="button" disabled={busy} onclick={() => onReview('reject')}>Reject</button>
        {#each suggestion.options?.length ? suggestion.options : [{ text: suggestion.suggested_text, source: 'llm' }] as option}
          <button class="accept-option" type="button" disabled={busy} aria-label={`Use ${option.text}`} onclick={() => onReview('accept', undefined, suggestion.options?.length ? option.text : undefined)}>{option.text}</button>
        {/each}
        <button type="button" disabled={busy} onclick={showOther}>Other</button>
      </div>
    {/if}
  {:else if suggestion.type !== 'transcription_correction'}
    <p class="menu-note">Reviewing {suggestionLabel(suggestion.type).toLowerCase()} suggestions is coming later.</p>
  {:else}
    <p class="menu-note">Waiting for an editor to review this suggestion.</p>
  {/if}
  {#if error}<p class="form-message error" role="alert">{error}</p>{/if}
</div>

<style>
  .inline-suggestion-menu { position: fixed; z-index: 50; width: min(16.5rem, calc(100vw - 1rem)); max-height: min(16rem, calc(100vh - 1rem)); overflow-y: auto; padding: .7rem; border: 1px solid var(--line); border-radius: .65rem; background: var(--paper); color: var(--ink); box-shadow: 0 10px 30px rgba(0,0,0,.22); }
  .menu-heading { display: flex; align-items: center; justify-content: space-between; gap: .4rem; }
  .menu-heading strong { font-family: Georgia, serif; font-size: .98rem; font-weight: 500; }
  .menu-heading button { border: 0; background: transparent; color: var(--ink); font-size: 1.2rem; line-height: 1; cursor: pointer; }
  .suggestion-text { margin: .55rem 0 .65rem; font-size: .76rem; line-height: 1.4; overflow-wrap: anywhere; }
  .review-actions, .other-actions { display: flex; flex-wrap: wrap; gap: .3rem; }
  .review-actions button, .other-actions button { padding: .35rem .5rem; border: 1px solid var(--line); border-radius: .35rem; background: var(--paper); color: var(--ink); font-size: .73rem; cursor: pointer; }
  .review-actions .accept-option { max-width: 100%; border-color: var(--forest-light); font-weight: 700; overflow-wrap: anywhere; text-align: left; }
  button:disabled { opacity: .5; cursor: default; }
  .menu-note { margin: .6rem 0 0; color: var(--muted); font-size: .73rem; line-height: 1.4; }
  form { display: grid; gap: .4rem; margin: 0; }
  label { color: var(--ink); font-size: .72rem; }
  input { display: block; box-sizing: border-box; width: 100%; min-width: 0; padding: .45rem; border: 1px solid var(--line); border-radius: .35rem; background: var(--paper); color: var(--ink); font: inherit; font-size: .78rem; }
  .form-message { margin: .6rem 0 0; font-size: .72rem; }
</style>
