<script lang="ts">
  import CalendarDateInput from '#lib/CalendarDateInput.svelte';
  import type { Document } from '#lib/api.ts';
  import { formatDocumentDate, saveDocumentDate, saveDocumentYear, saveDocumentLocation, saveDocumentType } from '#lib/document-metadata-presenter.ts';

  let { document, canEdit, onDocumentChange }: {
    document: Document;
    canEdit: boolean;
    onDocumentChange: (document: Document) => void;
  } = $props();

  let editing = $state(false);
  let saving = $state(false);
  let error = $state('');
  let typeDraft = $state<'letter' | 'journal'>('letter');
  let dateDraft = $state('');
  let datePrecisionDraft = $state<'day' | 'year'>('day');
  let locationDraft = $state('');

  function typeLabel(type: string) {
    if (type === 'letter') return 'Letter or correspondence';
    if (type === 'journal') return 'Journal page';
    return type.replaceAll('_', ' ');
  }

  function beginEdit() {
    typeDraft = document.document_type === 'journal' ? 'journal' : 'letter';
    datePrecisionDraft = document.date_precision === 'year' ? 'year' : 'day';
    dateDraft = document.date?.slice(0, datePrecisionDraft === 'year' ? 4 : 10) ?? '';
    locationDraft = document.location ?? '';
    error = '';
    editing = true;
  }

  function cancel() {
    editing = false;
    error = '';
  }

  async function save() {
    if (saving) return;
    saving = true;
    error = '';
    let current = document;
    try {
      if (typeDraft !== current.document_type) {
        const result = await saveDocumentType(current, typeDraft, canEdit);
        if (result.status === 'failed') { error = result.message; return; }
        if (result.status === 'saved') { current = result.document; onDocumentChange(current); }
      }
      if (dateDraft && (dateDraft !== current.date?.slice(0, datePrecisionDraft === 'year' ? 4 : 10) ||
          datePrecisionDraft !== (current.date_precision ?? 'day'))) {
        const result = datePrecisionDraft === 'year'
          ? await saveDocumentYear(current, dateDraft, canEdit)
          : await saveDocumentDate(current, dateDraft, canEdit);
        if (result.status === 'failed') { error = result.message; return; }
        if (result.status === 'saved') { current = result.document; onDocumentChange(current); }
      }
      const location = locationDraft.trim();
      if (location && location !== (current.location ?? '')) {
        const result = await saveDocumentLocation(current, location, canEdit);
        if (result.status === 'failed') { error = result.message; return; }
        if (result.status === 'saved') { current = result.document; onDocumentChange(current); }
      }
      editing = false;
    } finally {
      saving = false;
    }
  }
</script>

<div class="metadata-editor">
  <div class="metadata-editor-heading">{#if canEdit}{#if editing}<button class="button quiet" type="button" disabled={saving} onclick={cancel}>Cancel</button>{:else}<button class="button quiet" type="button" onclick={beginEdit}>Edit</button>{/if}{/if}</div>
  {#if editing}
    <form class="metadata-edit-form" onsubmit={(event) => { event.preventDefault(); void save(); }}>
      <label><span>Type</span><select bind:value={typeDraft} disabled={saving}><option value="letter">Letter or correspondence</option><option value="journal">Journal page</option></select></label>
      <label><span>Date precision</span><select bind:value={datePrecisionDraft} disabled={saving} onchange={() => { dateDraft = ''; }}><option value="day">Exact day</option><option value="year">Year only (day unknown)</option></select></label>
      {#if datePrecisionDraft === 'year'}
        <label><span>Year</span><input aria-label="Document year" bind:value={dateDraft} inputmode="numeric" pattern="[0-9]{4}" maxlength="4" disabled={saving} placeholder="YYYY" /></label>
      {:else}
        <label><span>Date</span><CalendarDateInput id="viewer-document-date" label="Document date" bind:value={dateDraft} disabled={saving} compact /></label>
      {/if}
      <label><span>Location</span><input aria-label="Document location" bind:value={locationDraft} maxlength="255" disabled={saving} placeholder="Location" /></label>
      {#if error}<p class="form-message error" role="alert">{error}</p>{/if}
      <div class="metadata-edit-actions"><button class="button primary" type="submit" disabled={saving}>{saving ? 'Saving…' : 'Save changes'}</button></div>
    </form>
  {:else}
    <dl class="viewer-document-meta">
      <div class="meta-row"><dt>Type</dt><dd class="document-type">{typeLabel(document.document_type)}</dd></div>
      <div class="meta-row"><dt>Date</dt><dd>{#if document.date}{formatDocumentDate(document.date, document.date_precision)}{:else}<span class="meta-empty">Not specified</span>{/if}</dd></div>
      <div class="meta-row"><dt>Location</dt><dd>{#if document.location}{document.location}{:else}<span class="meta-empty">Not specified</span>{/if}</dd></div>
    </dl>
  {/if}
</div>

<style>
  .metadata-editor { display: grid; gap: .55rem; }
  .metadata-editor-heading { display: flex; justify-content: flex-end; min-height: 2rem; }
  .metadata-edit-form { display: grid; gap: .7rem; padding: .85rem; border: 1px solid var(--line); border-radius: .7rem; background: var(--paper); }
  .metadata-edit-form label { display: grid; gap: .35rem; color: var(--muted); font-size: .7rem; font-weight: 700; }
  .metadata-edit-form select, .metadata-edit-form input { box-sizing: border-box; min-width: 0; width: 100%; padding: .5rem; border: 1px solid var(--line); border-radius: .4rem; background: var(--paper); color: var(--ink); font: inherit; font-size: .78rem; }
  .metadata-edit-actions { display: flex; justify-content: flex-end; }
  .viewer-document-meta { display: grid; margin: 0; border: 1px solid var(--line); border-radius: .7rem; padding: .2rem .9rem; background: var(--paper); }
  .meta-row { display: grid; grid-template-columns: 5.5rem minmax(0, 1fr); align-items: start; gap: .7rem; padding: .85rem 0; }
  .meta-row + .meta-row { border-top: 1px solid var(--line); }
  dt { color: var(--muted); font-size: .7rem; font-weight: 700; }
  dd { min-width: 0; margin: 0; color: var(--ink); font-size: .78rem; font-weight: 600; overflow-wrap: anywhere; }
  .document-type { text-transform: capitalize; }
  .meta-empty { color: var(--muted); font-weight: 400; }
</style>
