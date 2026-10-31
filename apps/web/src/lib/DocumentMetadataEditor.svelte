<script lang="ts">
  import CalendarDateInput from '#lib/CalendarDateInput.svelte';
  import type { Document } from '#lib/api.ts';
  import { formatDocumentDate, saveDocumentDate, saveDocumentLocation } from '#lib/document-metadata-presenter.ts';

  let { document, canEdit, onDocumentChange }: {
    document: Document;
    canEdit: boolean;
    onDocumentChange: (document: Document) => void;
  } = $props();

  let dateEditing = $state(false);
  let dateDraft = $state('');
  let dateSaving = $state(false);
  let dateError = $state('');
  let locationEditing = $state(false);
  let locationDraft = $state('');
  let locationSaving = $state(false);
  let locationError = $state('');

  function permissionLabel(permission?: string) {
    return ({ own: 'Owner', edit: 'Can edit', share: 'Can share', read: 'Read only' } as Record<string, string>)[permission ?? ''] ?? 'Access unavailable';
  }

  async function saveDate() {
    if (dateSaving) return;
    dateSaving = true;
    dateError = '';
    try {
      const result = await saveDocumentDate(document, dateDraft, canEdit);
      if (result.status === 'saved') {
        onDocumentChange(result.document);
        dateEditing = false;
      } else if (result.status === 'failed') {
        dateError = result.message;
      }
    } finally {
      dateSaving = false;
    }
  }

  async function saveLocation() {
    if (locationSaving) return;
    locationSaving = true;
    locationError = '';
    try {
      const result = await saveDocumentLocation(document, locationDraft, canEdit);
      if (result.status === 'saved') {
        onDocumentChange(result.document);
        locationEditing = false;
      } else if (result.status === 'failed') {
        locationError = result.message;
      }
    } finally {
      locationSaving = false;
    }
  }
</script>

<dl class="viewer-document-meta">
  <div class="meta-row"><dt>Type</dt><dd class="document-type">{document.document_type.replaceAll('_', ' ')}</dd></div>
  <div class="meta-row"><dt>Date</dt><dd>
    {#if document.date}
      {formatDocumentDate(document.date)}
    {:else if canEdit}
      {#if dateEditing}
        <form class="meta-form" onsubmit={(event) => { event.preventDefault(); void saveDate(); }}>
          <CalendarDateInput id="viewer-document-date" label="Document date" bind:value={dateDraft} disabled={dateSaving} compact />
          <div class="meta-form-actions"><button class="text-button" type="submit" disabled={dateSaving || !dateDraft}>{dateSaving ? 'Saving…' : 'Save'}</button><button class="text-button" type="button" disabled={dateSaving} onclick={() => { dateEditing = false; dateError = ''; }}>Cancel</button></div>
        </form>
      {:else}<button class="meta-add" type="button" onclick={() => { dateDraft = ''; dateError = ''; dateEditing = true; }}>Add a date</button>{/if}
    {:else}<span class="meta-empty">Not specified</span>{/if}
  </dd></div>
  <div class="meta-row"><dt>Location</dt><dd>
    {#if document.location}
      {document.location}
    {:else if canEdit}
      {#if locationEditing}
        <form class="meta-form" onsubmit={(event) => { event.preventDefault(); void saveLocation(); }}>
          <input aria-label="Document location" bind:value={locationDraft} maxlength="255" disabled={locationSaving} required placeholder="Location" />
          <div class="meta-form-actions"><button class="text-button" type="submit" disabled={locationSaving || !locationDraft.trim()}>{locationSaving ? 'Saving…' : 'Save'}</button><button class="text-button" type="button" disabled={locationSaving} onclick={() => { locationEditing = false; locationError = ''; }}>Cancel</button></div>
        </form>
      {:else}<button class="meta-add" type="button" onclick={() => { locationDraft = ''; locationError = ''; locationEditing = true; }}>Add Location</button>{/if}
    {:else}<span class="meta-empty">Not specified</span>{/if}
  </dd></div>
  {#if document.permission}<div class="meta-row"><dt>Your access</dt><dd>{permissionLabel(document.permission)}</dd></div>{/if}
</dl>
{#if dateError}<p class="form-message error" role="alert">{dateError}</p>{/if}
{#if locationError}<p class="form-message error" role="alert">{locationError}</p>{/if}

<style>
  .viewer-document-meta { display: grid; margin: 0; border: 1px solid var(--line); border-radius: .7rem; padding: .2rem .9rem; background: var(--paper); }
  .meta-row { display: grid; grid-template-columns: 5.5rem minmax(0, 1fr); align-items: start; gap: .7rem; padding: .85rem 0; }
  .meta-row + .meta-row { border-top: 1px solid var(--line); }
  dt { color: var(--muted); font-size: .7rem; font-weight: 700; }
  dd { min-width: 0; margin: 0; color: var(--ink); font-size: .78rem; font-weight: 600; overflow-wrap: anywhere; }
  .document-type { text-transform: capitalize; }
  .meta-empty { color: var(--muted); font-weight: 400; }
  .meta-add { border: 0; padding: 0; background: transparent; color: var(--forest-light); font: inherit; font-weight: 700; text-align: left; cursor: pointer; }
  .meta-add:hover { text-decoration: underline; }
  .meta-form { display: grid; gap: .5rem; margin: 0; }
  .meta-form input { min-width: 0; width: 100%; padding: .4rem .5rem; border: 1px solid var(--line); border-radius: .35rem; background: var(--paper); color: var(--ink); font: inherit; }
  .meta-form-actions { display: flex; flex-wrap: wrap; gap: .5rem; }
  .meta-form-actions .text-button { font-size: .72rem; }
</style>
