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
    {#if document.permission}<span class="viewer-access">{permissionLabel(document.permission)}</span>{/if}
</div>
{#if dateError}<p class="form-message error" role="alert">{dateError}</p>{/if}
{#if locationError}<p class="form-message error" role="alert">{locationError}</p>{/if}

<style>
  .viewer-document-meta { display: flex; align-items: center; flex-wrap: wrap; gap: .3rem; color: var(--muted); font-size: .76rem; }
  .viewer-document-type { border: 0; border-radius: 0; padding: 0; background: transparent; color: var(--ink); font-size: .68rem; font-weight: 800; text-transform: capitalize; }
  .viewer-document-date { color: var(--ink); font-weight: 750; }
  .viewer-document-location { color: var(--ink); font-weight: 600; }
  .viewer-meta-separator { color: var(--forest-light); font-size: .9rem; font-weight: 900; }
  .viewer-access { margin-left: .3rem; border-radius: 99px; padding: .18rem .45rem; background: var(--cream); color: var(--muted); font-size: .62rem; font-weight: 750; }
  .viewer-add-date { border: 0; padding: 0; background: transparent; color: var(--forest-light); font: inherit; font-weight: 700; text-decoration: underline; cursor: pointer; }
  .viewer-add-date:disabled { color: var(--muted); cursor: not-allowed; text-decoration: none; }
  .viewer-date-form { display: inline-flex; align-items: center; flex-wrap: wrap; gap: .4rem; margin: 0; }
  .viewer-date-form input { min-width: 9rem; max-width: 13rem; padding: .3rem .45rem; border: 1px solid var(--line); border-radius: .35rem; background: var(--paper); color: var(--ink); font: inherit; font-size: .75rem; }
  .viewer-date-form .text-button { padding: .2rem; font-size: .75rem; }
</style>
