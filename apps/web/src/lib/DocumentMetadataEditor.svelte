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

<div class="viewer-title-block">
  <h2 id="viewer-title">{document.title}</h2>
  <div class="viewer-document-meta">
    <span class="viewer-document-type">{document.document_type.replaceAll('_', ' ')}</span>
    <span class="viewer-meta-separator" aria-hidden="true">•</span>
    {#if document.date}
      <span class="viewer-document-date">{formatDocumentDate(document.date)}</span>
    {:else if canEdit}
      {#if dateEditing}
        <form class="viewer-date-form" onsubmit={(event) => { event.preventDefault(); void saveDate(); }}>
          <CalendarDateInput id="viewer-document-date" label="Document date" bind:value={dateDraft} disabled={dateSaving} compact />
          <button class="text-button" type="submit" disabled={dateSaving || !dateDraft}>{dateSaving ? 'Saving…' : 'Save'}</button>
          <button class="text-button" type="button" disabled={dateSaving} onclick={() => { dateEditing = false; dateError = ''; }}>Cancel</button>
        </form>
      {:else}
        <button class="viewer-add-date" type="button" onclick={() => { dateDraft = ''; dateError = ''; dateEditing = true; }}>Add a date</button>
      {/if}
    {:else}
      <button class="viewer-add-date" type="button" disabled title="Not available yet">Suggest Date</button>
    {/if}
    <span class="viewer-meta-separator" aria-hidden="true">•</span>
    {#if document.location}
      <span class="viewer-document-location">{document.location}</span>
    {:else if canEdit}
      {#if locationEditing}
        <form class="viewer-date-form" onsubmit={(event) => { event.preventDefault(); void saveLocation(); }}>
          <input aria-label="Document location" bind:value={locationDraft} maxlength="255" disabled={locationSaving} required placeholder="Location" />
          <button class="text-button" type="submit" disabled={locationSaving || !locationDraft.trim()}>{locationSaving ? 'Saving…' : 'Save'}</button>
          <button class="text-button" type="button" disabled={locationSaving} onclick={() => { locationEditing = false; locationError = ''; }}>Cancel</button>
        </form>
      {:else}
        <button class="viewer-add-date" type="button" onclick={() => { locationDraft = ''; locationError = ''; locationEditing = true; }}>Add Location</button>
      {/if}
    {:else}
      <button class="viewer-add-date" type="button" disabled title="Not available yet">Suggest Location</button>
    {/if}
  </div>
  {#if dateError}<p class="form-message error" role="alert">{dateError}</p>{/if}
  {#if locationError}<p class="form-message error" role="alert">{locationError}</p>{/if}
</div>
