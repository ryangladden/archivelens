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
  {#if canReclassify}<button type="button" class="button quiet" disabled={busy || loading || data?.state === 'queued' || data?.state === 'processing'} onclick={reclassify}>{busy ? 'Queuing…' : 'Reclassify document'}</button>{/if}
  {#if error}<p class="form-message error" role="alert">{error}</p>{/if}
  {#if message}<p class="form-message" role="status">{message}</p>{/if}
  {#if loading && !data}<p class="muted">Loading segment tags…</p>{/if}
  {#if data}
    <p class="tag-state">Classification: {label(data.state)}{#if data.state === 'failed'} · Check the admin jobs page for the failure and retry options.{/if}</p>
    {#if !data.segments.length}<p class="muted">No completed segment tags yet.</p>{/if}
    {#each data.segments as segment (segment.segment_id)}
      <article class="segment-tag">
        <h4>{#if segment.page_number}<a href={`#page=${segment.page_number}`}>Page {segment.page_number}, segment {segment.ordinal + 1}</a>{:else}Segment {segment.ordinal + 1}{/if}</h4>
        <dl><dt>Base emotion</dt><dd>{segment.base_emotions.length ? segment.base_emotions.map(label).join(', ') : 'None detected'}</dd>
          <dt>Secondary emotion</dt><dd>{label(segment.secondary_emotion)}</dd></dl>
        <details class="segment-themes"><summary>Themes ({segment.themes.length})</summary>
          {#if segment.themes.length}<ul>{#each segment.themes as theme}<li>{label(theme)}</li>{/each}</ul>{:else}<p>None detected.</p>{/if}
        </details>
      </article>
    {/each}
  {/if}
</section>

<style>
  .classification-tags { display: grid; gap: .4rem; margin-top: .75rem; border-top: 1px solid var(--line); padding-top: .6rem; }
  .tag-actions { display: flex; align-items: center; justify-content: space-between; gap: .5rem; }
  .tag-actions strong { font-size: .78rem; }
  .classification-tags > button { justify-self: start; }
  .tag-state { margin: 0; color: var(--muted); font-size: .7rem; }
  .segment-tag { padding: .45rem; border: 1px solid var(--line); border-radius: .4rem; }
  .segment-tag h4 { margin: 0 0 .3rem; font-size: .73rem; }
  .segment-tag a { color: var(--forest-light); }
  .segment-tag dl { display: grid; grid-template-columns: 6.5rem 1fr; gap: .2rem; margin: 0; font-size: .7rem; }
  .segment-tag dt { color: var(--muted); }
  .segment-tag dd { margin: 0; text-transform: capitalize; }
  .segment-themes { margin-top: .45rem; font-size: .7rem; }
  .segment-themes summary { cursor: pointer; }
  .segment-themes ul { margin: .4rem 0 0; padding-left: 1.2rem; }
  .segment-themes li { margin: .2rem 0; text-transform: capitalize; }
</style>
