<script lang="ts">
  import type { DocumentSuggestion } from './api.ts';

  type CorrectionDraft = { spanId: string; offset: number; originalText: string };

  export let suggestions: DocumentSuggestion[];
  export let activeId: string | null;
  export let draft: CorrectionDraft | null;
  export let availableMessage: string;
  export let interactive: boolean;
  export let canUpdate: boolean;
  export let submitting: boolean;
  export let error: string;
  export let onSelect: (suggestion: DocumentSuggestion) => void;
  export let onSubmit: (action: 'update' | 'suggest', replacement: string) => void;
  export let onCancel: () => void;
  export let onTagPerson: (event: MouseEvent) => void = () => {};

  let replacement = '';
  let draftKey = '';
  $: currentDraftKey = draft ? `${draft.spanId}:${draft.offset}:${draft.originalText}` : '';
  $: if (currentDraftKey !== draftKey) { replacement = ''; draftKey = currentDraftKey; }
  $: pending = suggestions.filter((suggestion) => suggestion.type === 'transcription_correction' && suggestion.state === 'proposed');
</script>

<section class="viewer-suggestions" aria-label="Transcription suggestions">
  {#if availableMessage}<p class="suggestion-note">{availableMessage}</p>{/if}

  {#if draft}
    <form class="suggestion-proposal" onsubmit={(event) => { event.preventDefault(); onSubmit('suggest', replacement); }}>
      <strong>Change transcription text</strong>
      <p>Selected text: <q>{draft.originalText}</q></p>
      <label for="suggested-transcription">Replacement text</label>
      <textarea id="suggested-transcription" bind:value={replacement} rows="3" required></textarea>
      <div class="suggestion-form-actions">
        {#if canUpdate}<button type="button" disabled={submitting || !draft.originalText.trim() || Array.from(draft.originalText.trim()).length > 200} onclick={onTagPerson}>Tag Person</button><button type="button" disabled={submitting || !replacement.trim() || replacement === draft.originalText || Array.from(replacement).length > 2000} onclick={() => onSubmit('update', replacement)}>Update</button>{/if}
        <button type="submit" disabled={submitting || !replacement.trim() || replacement === draft.originalText || Array.from(replacement).length > 2000}>Suggest</button>
        <button type="button" disabled={submitting} onclick={onCancel}>Cancel</button>
      </div>
      <small>{canUpdate ? 'Update changes the text now; Suggest sends it for review.' : 'An editor will review this before the text changes.'} Maximum 2,000 characters.</small>
    </form>
  {/if}
  {#if error}<p class="form-message error" role="alert">{error}</p>{/if}

  <details class="suggestion-group" open>
    <summary>Suggested Edits <span>{pending.length}</span></summary>
    <div class="suggestion-content">
      {#if pending.length}
        <div class="suggestion-items">
          {#each pending as suggestion (suggestion.id)}
            <button type="button" class:active={activeId === suggestion.id} disabled={!interactive} onclick={() => onSelect(suggestion)}>
              <span>{suggestion.original_text} → {suggestion.suggested_text}</span>
              <small>{suggestion.source === 'user' ? 'Reader suggestion' : 'Model suggestion'}</small>
            </button>
          {/each}
        </div>
      {:else}<p class="suggestion-note">No pending transcription suggestions.</p>{/if}
    </div>
  </details>
</section>

<style>
  .viewer-suggestions { display: grid; gap: .4rem; margin: .8rem 0; }
  .suggestion-note { margin: .2rem 0 .5rem; color: var(--muted); font-size: .76rem; line-height: 1.5; }
  .suggestion-group { border: 1px solid var(--line); border-radius: .55rem; background: var(--paper); }
  .suggestion-group summary { display: flex; align-items: center; gap: .5rem; padding: .8rem .85rem; color: var(--ink); font-size: .85rem; font-weight: 750; cursor: pointer; list-style: none; }
  .suggestion-group summary::-webkit-details-marker { display: none; }
  .suggestion-group summary::before { content: '›'; color: var(--forest-light); font-size: 1rem; }
  .suggestion-group[open] summary::before { content: '⌄'; }
  .suggestion-group summary span { margin-left: auto; color: var(--muted); font-size: .68rem; }
  .suggestion-content { max-height: 10rem; overflow-y: auto; padding: .65rem; border-top: 1px solid var(--line); background: var(--paper); }
  .suggestion-items { display: grid; gap: .45rem; }
  .suggestion-items button { display: grid; gap: .25rem; width: 100%; padding: .7rem .75rem; border: 1px solid transparent; border-radius: .4rem; background: transparent; color: var(--ink); text-align: left; cursor: pointer; }
  .suggestion-items button:hover, .suggestion-items button.active { border-color: var(--line); background: var(--cream); }
  .suggestion-items button:disabled { cursor: default; opacity: .75; }
  .suggestion-items button span { font-size: .76rem; overflow-wrap: anywhere; }
  .suggestion-items small, .suggestion-proposal small { color: var(--muted); font-size: .68rem; }
  .suggestion-content > .suggestion-note { padding: 0 .3rem; }
  .suggestion-proposal { display: grid; gap: .5rem; margin: 0; padding: .7rem; border: 1px solid var(--line); border-radius: .65rem; background: var(--paper); }
  .suggestion-proposal strong { color: var(--ink); font-size: .8rem; }
  .suggestion-proposal p { margin: 0; color: var(--muted); font-size: .75rem; overflow-wrap: anywhere; }
  .suggestion-proposal label { margin: 0; color: var(--ink); font-size: .75rem; }
  textarea { width: 100%; resize: vertical; padding: .55rem; border: 1px solid var(--line); border-radius: .4rem; background: var(--paper); color: var(--ink); font: inherit; font-size: .8rem; }
  .suggestion-form-actions { display: flex; flex-wrap: wrap; gap: .4rem; }
  .suggestion-form-actions button { padding: .4rem .6rem; border: 1px solid var(--line); border-radius: .35rem; background: var(--paper); color: var(--ink); font-size: .72rem; }
  .suggestion-form-actions button:nth-last-child(2) { border-color: var(--forest-light); color: var(--ink); font-weight: 700; }
  .suggestion-form-actions button:disabled { opacity: .5; }
</style>
