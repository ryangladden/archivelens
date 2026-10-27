<script lang="ts">
  import { onMount } from 'svelte';
  import { ApiError, formatApiError, getDocumentClassifications, reclassifyDocument, type ClassificationView } from './api.ts';

  let { documentId, permission, segmentationState }: {
    documentId: string; permission?: string; segmentationState: string;
  } = $props();
  let data = $state<ClassificationView | null>(null);
  let loading = $state(false);
  let busy = $state(false);
  let error = $state('');
  let message = $state('');
  let loadVersion = 0;
  const canReclassify = $derived((permission === 'edit' || permission === 'own') && segmentationState === 'succeeded');

  onMount(() => {
    void refresh();
    return () => { loadVersion++; };
  });
  async function refresh() {
    const version = ++loadVersion;
    loading = true;
    error = '';
    try {
      const result = await getDocumentClassifications(documentId);
      if (version === loadVersion) data = result;
    } catch (reason) {
      if (version === loadVersion) error = formatApiError(reason, 'Tags could not be loaded.');
    } finally { if (version === loadVersion) loading = false; }
  }
  async function reclassify() {
    if (!canReclassify || busy) return;
    busy = true;
    error = '';
    message = '';
    try {
      await reclassifyDocument(documentId);
      message = 'Reclassification queued. Existing tags remain visible until the new run completes.';
    } catch (reason) {
      if (reason instanceof ApiError && reason.code === 'queue_unavailable') {
        message = 'The job may have been saved, but dispatch is unavailable. Refresh to check its status; do not submit it again yet.';
      } else error = formatApiError(reason, 'Reclassification could not be started.');
    } finally { busy = false; await refresh(); }
  }
  function label(value: string) { return value.replaceAll('_', ' '); }
</script>

<section class="classification-tags" aria-label="Segment emotions and themes">
  <div class="tag-actions"><strong>Segment tags</strong><button type="button" class="text-button" disabled={loading || busy} onclick={refresh}>Refresh</button></div>
  {#if canReclassify}
    <details class="classification-actions">
      <summary>Classification actions</summary>
      <div class="classification-action-menu">
        <button type="button" class="button quiet" disabled={busy || loading || data?.state === 'queued' || data?.state === 'processing'} onclick={reclassify}>{busy ? 'Queuing…' : 'Reclassify document'}</button>
        {#if message}<p class="form-message" role="status">{message}</p>{/if}
      </div>
    </details>
  {/if}
  {#if error}<p class="form-message error" role="alert">{error}</p>{/if}
  {#if loading && !data}<p class="muted">Loading segment tags…</p>{/if}
  {#if data}
    <p class="tag-state">Classification: {label(data.state)}{#if data.state === 'failed'} · Check the admin jobs page for the failure and retry options.{/if}</p>
    {#if !data.segments.length}<p class="muted">No completed segment tags yet.</p>{/if}
    <div class="segment-tag-list">
    {#each data.segments as segment (segment.segment_id)}
      <article class="segment-tag">
        <h4>{#if segment.page_number}<a href={`#page=${segment.page_number}`}>Page {segment.page_number}, segment {segment.ordinal + 1}</a>{:else}Segment {segment.ordinal + 1}{/if}</h4>
        <dl><dt>Primary emotions</dt><dd>{segment.base_emotions.length ? segment.base_emotions.map(label).join(', ') : 'None detected'}</dd>
          <dt>Secondary emotion</dt><dd>{label(segment.secondary_emotion)}</dd></dl>
        <details class="segment-themes"><summary>Themes ({segment.themes.length})</summary>
          {#if segment.themes.length}<ul>{#each segment.themes as theme}<li>{label(theme)}</li>{/each}</ul>{:else}<p>None detected.</p>{/if}
        </details>
      </article>
    {/each}
    </div>
  {/if}
</section>

<style>
  .classification-tags { position: relative; display: grid; gap: .55rem; }
  .tag-actions { display: flex; align-items: center; justify-content: space-between; gap: .5rem; }
  .tag-actions strong { font-size: .78rem; }
  .classification-actions { position: relative; }
  .classification-actions > summary { padding: .45rem .6rem; border: 1px solid var(--line); border-radius: .45rem; background: var(--cream); color: var(--ink); font-size: .72rem; font-weight: 750; cursor: pointer; list-style: none; }
  .classification-actions > summary::-webkit-details-marker { display: none; }
  .classification-actions > summary::before { content: '›'; margin-right: .4rem; color: var(--forest-light); }
  .classification-actions[open] > summary::before { content: '⌄'; }
  .classification-action-menu { position: absolute; z-index: 8; top: calc(100% + .25rem); right: 0; left: 0; display: grid; gap: .45rem; padding: .6rem; border: 1px solid var(--line); border-radius: .55rem; background: var(--paper); box-shadow: 0 12px 28px rgba(23, 38, 28, .16); }
  .classification-action-menu .button { justify-self: start; }
  .tag-state { margin: 0; color: var(--muted); font-size: .7rem; }
  .classification-tags > :global(.segment-tag-list) { display: grid; gap: .45rem; max-height: 24rem; overflow-y: auto; }
  .segment-tag { position: relative; padding: .6rem; border: 1px solid var(--line); border-radius: .5rem; background: var(--paper); }
  .segment-tag h4 { margin: 0 0 .3rem; font-size: .73rem; }
  .segment-tag a { color: var(--forest-light); }
  .segment-tag dl { display: grid; grid-template-columns: 6.5rem 1fr; gap: .2rem; margin: 0; font-size: .7rem; }
  .segment-tag dt { color: var(--muted); }
  .segment-tag dd { margin: 0; text-transform: capitalize; }
  .segment-themes { position: relative; margin-top: .45rem; font-size: .7rem; }
  .segment-themes summary { cursor: pointer; color: var(--forest-light); font-weight: 700; }
  .segment-themes ul, .segment-themes p { position: absolute; z-index: 5; top: calc(100% + .3rem); left: 0; min-width: min(100%, 14rem); max-height: 12rem; overflow: auto; margin: 0; padding: .65rem .8rem .65rem 1.8rem; border: 1px solid var(--line); border-radius: .45rem; background: var(--paper); box-shadow: 0 10px 25px rgba(23,38,28,.14); }
  .segment-themes p { padding-left: .8rem; }
  .segment-themes li { margin: .2rem 0; text-transform: capitalize; }
</style>
