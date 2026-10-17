<script lang="ts">
  import type { DocumentSuggestion } from './api.ts';
  import { suggestionLabel } from './document-suggestions.ts';

  type CorrectionDraft = { spanId: string; offset: number; originalText: string };

  export let suggestions: DocumentSuggestion[];
  export let activeId: string | null;
  export let draft: CorrectionDraft | null;
  export let availableMessage: string;
  export let interactive: boolean;
  export let showInline: boolean;
  export let onToggleInline: (enabled: boolean) => void;
  export let submitting: boolean;
  export let error: string;
  export let message: string;
  export let onSelect: (suggestion: DocumentSuggestion) => void;
  export let onSubmit: (replacement: string) => void;
  export let onCancel: () => void;

  let replacement = '';
  let draftKey = '';
  $: currentDraftKey = draft ? `${draft.spanId}:${draft.offset}:${draft.originalText}` : '';
  $: if (currentDraftKey !== draftKey) { replacement = ''; draftKey = currentDraftKey; }
  $: pending = suggestions.filter((suggestion) => suggestion.state === 'proposed');
  $: groups = (['transcription_correction', 'person', 'relationship', 'location'] as const)
    .map((type) => ({ type, items: pending.filter((suggestion) => suggestion.type === type) }))
    .filter((group) => group.type === 'transcription_correction' || group.type === 'person' || group.items.length > 0);
</script>

<section class="viewer-suggestions" aria-label="Document suggestions">
  <h3>Suggestions</h3>
  <label class="inline-visibility-toggle">
    <span>Show inline</span>
    <input type="checkbox" role="switch" checked={showInline} disabled={!interactive} onchange={(event) => onToggleInline(event.currentTarget.checked)} />
  </label>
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
  {#if message}<p class="form-message" role="status">{message}</p>{/if}

  {#each groups as group}
    <details class="suggestion-group" open={group.type === 'transcription_correction'}>
      <summary>{suggestionLabel(group.type)} <span>{group.items.length}</span></summary>
      {#if group.items.length}
        <div class="suggestion-items">
          {#each group.items as suggestion (suggestion.id)}
            <button type="button" class:active={activeId === suggestion.id} disabled={!interactive} onclick={() => onSelect(suggestion)}>
              <span>{suggestion.original_text} → {suggestion.suggested_text}</span>
              <small>{suggestion.source === 'user' ? 'Reader suggestion' : 'Model suggestion'}</small>
            </button>
          {/each}
        </div>
      {:else}<p class="suggestion-note">No pending {suggestionLabel(group.type).toLowerCase()} suggestions.</p>{/if}
    </details>
  {/each}
</section>

<style>
  .viewer-suggestions { display: grid; gap: .4rem; margin: 1.2rem 0; }
  h3 { margin: 0; color: var(--ink); font-family: Georgia, serif; font-size: 1.15rem; font-weight: 500; }
  .inline-visibility-toggle { display: flex; align-items: center; justify-content: space-between; gap: .5rem; color: var(--ink); font-size: .78rem; font-weight: 700; cursor: pointer; }
  .inline-visibility-toggle:has(input:disabled) { opacity: .55; cursor: default; }
  .inline-visibility-toggle input { appearance: none; box-sizing: border-box; position: relative; flex: 0 0 auto; width: 2.15rem; height: 1.15rem; min-height: 0; margin: 0; padding: 0; border: 1px solid var(--line); border-radius: 99px; background: var(--cream); cursor: pointer; transition: background .15s; }
  .inline-visibility-toggle input::before { content: ''; position: absolute; top: 50%; left: .14rem; width: .78rem; height: .78rem; border-radius: 50%; background: var(--muted); transform: translateY(-50%); transition: transform .15s, background .15s; }
  .inline-visibility-toggle input:checked { border-color: var(--forest-light); background: var(--forest); }
  :global(:root[data-theme="dark"]) .inline-visibility-toggle input:checked { background: var(--forest-light); }
  .inline-visibility-toggle input:checked::before { transform: translate(.92rem, -50%); background: white; }
  .inline-visibility-toggle input:focus-visible { outline: 2px solid var(--forest-light); outline-offset: 2px; }
  .inline-visibility-toggle input:disabled { cursor: default; }
  .suggestion-note { margin: .2rem 0 .5rem; color: var(--muted); font-size: .76rem; line-height: 1.5; }
  .suggestion-group { border: 1px solid var(--line); border-radius: .65rem; background: var(--paper); overflow: hidden; }
  summary { display: flex; align-items: center; justify-content: space-between; gap: .5rem; padding: .65rem .75rem; color: var(--ink); font-size: .8rem; font-weight: 700; cursor: pointer; list-style: none; }
  summary::-webkit-details-marker { display: none; }
  summary::before { content: '▸'; color: var(--muted); margin-right: .1rem; }
  details[open] summary::before { content: '▾'; }
  summary span { margin-left: auto; border-radius: 1rem; padding: .1rem .45rem; background: var(--cream); color: var(--muted); font-size: .7rem; }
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
