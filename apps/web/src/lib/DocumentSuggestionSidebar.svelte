<script lang="ts">
  import type { DocumentSuggestion } from './api.ts';

  type CorrectionDraft = { spanId: string; offset: number; originalText: string };

  export let suggestions: DocumentSuggestion[];
  export let activeId: string | null;
  export let draft: CorrectionDraft | null;
  export let availableMessage: string;
  export let interactive: boolean;
  export let submitting: boolean;
  export let error: string;
  export let onSelect: (suggestion: DocumentSuggestion) => void;
  export let onSubmit: (replacement: string) => void;
  export let onCancel: () => void;

  let replacement = '';
  let draftKey = '';
  $: currentDraftKey = draft ? `${draft.spanId}:${draft.offset}:${draft.originalText}` : '';
  $: if (currentDraftKey !== draftKey) { replacement = ''; draftKey = currentDraftKey; }
  $: pending = suggestions.filter((suggestion) => suggestion.type === 'transcription_correction' && suggestion.state === 'proposed');
</script>

<section class="viewer-suggestions" aria-label="Transcription suggestions">
  <h4>Transcription suggestions <span>{pending.length}</span></h4>
  {#if availableMessage}<p class="suggestion-note">{availableMessage}</p>{/if}

  {#if draft}
    <form class="suggestion-proposal" onsubmit={(event) => { event.preventDefault(); onSubmit(replacement); }}>
      <strong>Suggest a transcription change</strong>
      <p>Selected text: <q>{draft.originalText}</q></p>
      <label for="suggested-transcription">Suggested text</label>
      <textarea id="suggested-transcription" bind:value={replacement} rows="3" required></textarea>
      <div class="suggestion-form-actions">
        <button type="submit" disabled={submitting || !replacement.trim() || replacement === draft.originalText || Array.from(replacement).length > 2000}>Submit suggestion</button>
        <button type="button" disabled={submitting} onclick={onCancel}>Cancel</button>
      </div>
      <small>An editor will review this before the text changes. Maximum 2,000 characters.</small>
    </form>
  {/if}
  {#if error}<p class="form-message error" role="alert">{error}</p>{/if}

    <div class="suggestion-group">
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
</section>

<style>
  .viewer-suggestions { display: grid; gap: .4rem; margin: .8rem 0; }
  h4 { display: flex; align-items: center; justify-content: space-between; margin: 0; color: var(--ink); font-size: .76rem; font-weight: 800; }
  h4 span { color: var(--muted); font-size: .7rem; }
  .suggestion-note { margin: .2rem 0 .5rem; color: var(--muted); font-size: .76rem; line-height: 1.5; }
  .suggestion-group { border: 1px solid var(--line); border-radius: .65rem; background: var(--paper); overflow: hidden; }
  .suggestion-group { padding-top: .45rem; }
  .suggestion-items { display: grid; gap: .3rem; padding: 0 .45rem .5rem; max-height: 15rem; overflow-y: auto; }
  .suggestion-items button { display: grid; gap: .2rem; width: 100%; padding: .55rem .6rem; border: 1px solid transparent; border-radius: .4rem; background: transparent; color: var(--ink); text-align: left; cursor: pointer; }
  .suggestion-items button:hover, .suggestion-items button.active { border-color: var(--line); background: var(--cream); }
  .suggestion-items button:disabled { cursor: default; opacity: .75; }
  .suggestion-items button span { font-size: .76rem; overflow-wrap: anywhere; }
  .suggestion-items small, .suggestion-proposal small { color: var(--muted); font-size: .68rem; }
  .suggestion-group > .suggestion-note { padding: 0 .75rem .45rem; }
  .suggestion-proposal { display: grid; gap: .5rem; margin: 0; padding: .7rem; border: 1px solid var(--line); border-radius: .65rem; background: var(--paper); }
  .suggestion-proposal strong { color: var(--ink); font-size: .8rem; }
  .suggestion-proposal p { margin: 0; color: var(--muted); font-size: .75rem; overflow-wrap: anywhere; }
  .suggestion-proposal label { margin: 0; color: var(--ink); font-size: .75rem; }
  textarea { width: 100%; resize: vertical; padding: .55rem; border: 1px solid var(--line); border-radius: .4rem; background: var(--paper); color: var(--ink); font: inherit; font-size: .8rem; }
  .suggestion-form-actions { display: flex; flex-wrap: wrap; gap: .4rem; }
  .suggestion-form-actions button { padding: .4rem .6rem; border: 1px solid var(--line); border-radius: .35rem; background: var(--paper); color: var(--ink); font-size: .72rem; }
  .suggestion-form-actions button:first-child { border-color: var(--forest-light); color: var(--ink); font-weight: 700; }
  .suggestion-form-actions button:disabled { opacity: .5; }
</style>
