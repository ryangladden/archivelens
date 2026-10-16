<script lang="ts">
  import { onMount } from 'svelte';
  import type { DocumentSuggestion } from './api.ts';
  import { suggestionLabel } from './document-suggestions.ts';

  export let suggestion: DocumentSuggestion;
  export let canReview: boolean;
  export let busy: boolean;
  export let error: string;
  export let left: number;
  export let top: number;
  export let onClose: () => void;
  export let onReview: (action: 'accept' | 'reject' | 'change', replacement?: string) => void;

  let changing = false;
  let replacement = '';
  let closeButton: HTMLButtonElement;
  onMount(() => closeButton?.focus({ preventScroll: true }));
</script>

<div class="inline-suggestion-menu" role="dialog" aria-label="Suggestion review" style:left={`${left}px`} style:top={`${top}px`}>
  <div class="menu-heading"><strong>Suggestion</strong><button bind:this={closeButton} type="button" aria-label="Close suggestion" onclick={onClose}>×</button></div>
  <dl>
    <dt>Suggestion type</dt><dd>{suggestionLabel(suggestion.type)}</dd>
    <dt>Suggestion</dt><dd><q>{suggestion.original_text}</q> → <q>{suggestion.suggested_text}</q></dd>
  </dl>
  {#if suggestion.type === 'transcription_correction' && canReview && suggestion.state === 'proposed'}
    <div class="review-actions">
      <button type="button" disabled={busy} onclick={() => onReview('accept')}>Accept</button>
      <button type="button" disabled={busy} onclick={() => onReview('reject')}>Reject</button>
      <button type="button" disabled={busy} aria-expanded={changing} onclick={() => { changing = !changing; if (changing) replacement = suggestion.suggested_text; }}>Change</button>
    </div>
    {#if changing}
      <form onsubmit={(event) => { event.preventDefault(); onReview('change', replacement); }}>
        <label for="replacement-text">Use this text instead</label>
        <textarea id="replacement-text" bind:value={replacement} rows="2" required></textarea>
        <button type="submit" disabled={busy || !replacement.trim() || replacement === suggestion.suggested_text || replacement === suggestion.original_text || Array.from(replacement).length > 2000}>Save change</button>
      </form>
    {/if}
  {:else if suggestion.type !== 'transcription_correction'}
    <p class="menu-note">Reviewing {suggestionLabel(suggestion.type).toLowerCase()} suggestions is coming later.</p>
  {:else}
    <p class="menu-note">Waiting for an editor to review this suggestion.</p>
  {/if}
  {#if error}<p class="form-message error" role="alert">{error}</p>{/if}
</div>

<style>
  .inline-suggestion-menu { position: fixed; z-index: 50; width: min(19rem, calc(100vw - 1rem)); max-height: min(24rem, calc(100vh - 1rem)); overflow-y: auto; padding: .85rem; border: 1px solid var(--line); border-radius: .7rem; background: var(--paper); color: var(--ink); box-shadow: 0 12px 38px rgba(0,0,0,.24); }
  .menu-heading { display: flex; align-items: center; justify-content: space-between; gap: .5rem; }
  .menu-heading strong { font-family: Georgia, serif; font-size: 1.05rem; font-weight: 500; }
  .menu-heading button { border: 0; background: transparent; color: var(--ink); font-size: 1.35rem; line-height: 1; }
  dl { display: grid; gap: .2rem; margin: .8rem 0; }
  dt { color: var(--muted); font-size: .66rem; font-weight: 700; text-transform: uppercase; }
  dd { margin: 0 0 .4rem; font-size: .82rem; overflow-wrap: anywhere; }
  .review-actions { display: flex; flex-wrap: wrap; gap: .4rem; }
  .review-actions button, form button { padding: .42rem .55rem; border: 1px solid var(--line); border-radius: .35rem; background: var(--paper); color: var(--ink); font-size: .73rem; }
  .review-actions button:first-child, form button { border-color: var(--forest-light); color: var(--ink); font-weight: 700; }
  button:disabled { opacity: .5; }
  .menu-note { margin: .7rem 0 0; color: var(--muted); font-size: .76rem; line-height: 1.45; }
  form { display: grid; gap: .45rem; margin: .7rem 0 0; }
  label { margin: 0; color: var(--ink); font-size: .73rem; }
  textarea { width: 100%; padding: .5rem; border: 1px solid var(--line); border-radius: .35rem; resize: vertical; background: var(--paper); color: var(--ink); font: inherit; font-size: .8rem; }
  form button { justify-self: start; }
  .form-message { margin: .7rem 0 0; font-size: .72rem; }
</style>
