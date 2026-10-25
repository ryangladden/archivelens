<script lang="ts">
  import type { Document, Transcription } from '#lib/api.ts';
  import DocumentClassificationSidebar from '#lib/DocumentClassificationSidebar.svelte';

  let { document, transcription, createdDate, normalizationFailure, segmentationFailure }: {
    document: Document;
    transcription: Transcription | null;
    createdDate: string;
    normalizationFailure: string;
    segmentationFailure: string;
  } = $props();
</script>

<details class="processing-details" open>
  <summary>Processing details</summary>
  <dl>
    <dt>{transcription?.method === 'tika' ? 'Text extraction model' : 'OCR model'}</dt>
    <dd>{transcription?.model ?? 'Not available'}</dd>
    <dt>Normalization</dt>
    <dd>{document.normalization_processing_state}{#if document.normalization_processing_state === 'failed'} · {normalizationFailure}{/if}</dd>
    <dt>Segmentation</dt>
    <dd>{document.segmentation_processing_state}{#if document.segmentation_processing_state === 'failed'} · {segmentationFailure}{/if}</dd>
    <dt>Added</dt>
    <dd>{createdDate}</dd>
  </dl>
  <DocumentClassificationSidebar documentId={document.id} permission={document.permission} segmentationState={document.segmentation_processing_state} />
</details>

<style>
  .processing-details {
    margin-top: .9rem;
    border-top: 1px solid var(--line);
    padding-top: .6rem;
  }

  .processing-details summary { color: var(--forest-light); font-size: .73rem; font-weight: 800; cursor: pointer; }
  .processing-details dl { display: grid; gap: .35rem; margin: .75rem 0 0; }
  .processing-details dt { color: var(--muted); font-size: .62rem; font-weight: 800; letter-spacing: .08em; text-transform: uppercase; }
  .processing-details dd { margin: 0 0 .65rem; color: var(--ink); font-size: .82rem; overflow-wrap: anywhere; }
</style>
