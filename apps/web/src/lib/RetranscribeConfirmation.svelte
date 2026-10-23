<script lang="ts">
  import { onMount } from 'svelte';

  export let busy = false;
  export let error = '';
  export let onCancel: () => void;
  export let onConfirm: (keepRecoveredLines: boolean, skipFutureWarnings: boolean) => void;

  let keepRecoveredLines = true;
  let skipFutureWarnings = false;
  let cancelButton: HTMLButtonElement;
  onMount(() => cancelButton?.focus());

  function handleKeydown(event: KeyboardEvent) {
    if (event.key === 'Escape' && !busy) {
      event.preventDefault();
      onCancel();
    }
  }
</script>

<svelte:window onkeydown={handleKeydown} />
<div class="modal-backdrop">
  <div class="confirmation" role="alertdialog" tabindex="-1" aria-modal="true" aria-labelledby="retranscribe-title" aria-describedby="retranscribe-warning">
    <h2 id="retranscribe-title">Re-transcribe document?</h2>
    <p id="retranscribe-warning">The new transcription will not include any accepted suggestions or edits.</p>
    <p>Earlier transcriptions, suggestions, and edits remain in history.</p>
    <label><input type="checkbox" bind:checked={keepRecoveredLines} disabled={busy} /> Keep add-a-line changes in the new transcription (recommended)</label>
    <label><input type="checkbox" bind:checked={skipFutureWarnings} disabled={busy} /> Don’t show this warning again</label>
    {#if error}<p class="form-message error" role="alert">{error}</p>{/if}
    <div class="actions">
      <button bind:this={cancelButton} type="button" disabled={busy} onclick={onCancel}>Cancel</button>
      <button class="button primary" type="button" disabled={busy} onclick={() => onConfirm(keepRecoveredLines, skipFutureWarnings)}>{busy ? 'Starting…' : 'Re-transcribe'}</button>
    </div>
  </div>
</div>

<style>
  .modal-backdrop { position: fixed; inset: 0; z-index: 100; display: grid; place-items: center; padding: 1rem; background: rgba(0,0,0,.55); }
  .confirmation { box-sizing: border-box; width: min(100%, 30rem); max-height: 90vh; overflow-y: auto; padding: 1.5rem; border-radius: .75rem; background: var(--paper); color: var(--ink); box-shadow: 0 1rem 3rem rgba(0,0,0,.25); }
  h2 { margin: 0 0 .75rem; }
  p { line-height: 1.5; }
  label { display: flex; align-items: flex-start; gap: .6rem; margin-top: 1rem; line-height: 1.4; }
  input { flex: none; margin-top: .2rem; }
  .actions { display: flex; justify-content: flex-end; gap: .75rem; margin-top: 1.5rem; }
  button:disabled { opacity: .6; cursor: not-allowed; }
</style>
