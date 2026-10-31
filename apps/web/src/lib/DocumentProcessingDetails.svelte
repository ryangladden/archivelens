<script lang="ts">
  import type { Document, DocumentJob, Transcription } from '#lib/api.ts';

  let { document, transcription, jobs, pageCount = 0 }: {
    document: Document;
    transcription: Transcription | null;
    jobs: DocumentJob[];
    pageCount?: number;
  } = $props();

  const artifactJob = $derived([...jobs].reverse().find((job) => job.job_type === 'artifacts'));
  const transcriptionJob = $derived([...jobs].reverse().find((job) => job.job_type === 'transcription'));
  const normalizationJob = $derived([...jobs].reverse().find((job) => job.job_type === 'normalization'));
  const segmentationJob = $derived([...jobs].reverse().find((job) => job.job_type === 'segmentation'));
  const classificationJob = $derived([...jobs].reverse().find((job) => job.job_type === 'classification'));
  const embeddingJob = $derived([...jobs].reverse().find((job) => job.job_type === 'embedding'));

  function providerName(provider?: string) {
    if (!provider) return '';
    const labels: Record<string, string> = {
      ollama: 'Ollama',
      openai: 'OpenAI-compatible',
      jev: 'TypeSafe AI',
      paddleocr_local: 'PaddleOCR',
      pdfium_local: 'PDFium',
      apache_tika: 'Apache Tika',
      hunspell_local: 'Local spellcheck',
      identity: 'No language model'
    };
    return labels[provider] ?? provider.replaceAll('_', ' ');
  }

  function jobFootnote(job?: DocumentJob) {
    if (!job) return '';
    const details: string[] = [];
    if ((job.attempt_number ?? 0) > 1) details.push(`Attempt ${job.attempt_number}`);
    if (job.state === 'failed' && job.error_code) details.push(`Issue: ${job.error_code.replaceAll('_', ' ')}`);
    return details.join(' · ');
  }

  function statusLabel(status?: string) {
    const labels: Record<string, string> = {
      not_started: 'Not started',
      queued: 'Queued',
      dispatching: 'Queued',
      accepted: 'Accepted',
      processing: 'Running',
      running: 'Running',
      succeeded: 'Complete',
      failed: 'Failed',
      stale: 'Out of date'
    };
    return labels[status ?? ''] ?? status ?? 'Unknown';
  }
</script>

<div class="processing-stage-list" aria-label="Processing stages">
  <article class="processing-stage">
    <header><h4>Artifacts</h4><span class="stage-status" class:failed={document.artifact_processing_state === 'failed'}>{statusLabel(document.artifact_processing_state || artifactJob?.state)}</span></header>
    <p>{document.original_filename || 'Original file'} · {document.declared_mime_type || 'Unknown format'}</p>
    <small>{pageCount ? `${pageCount} pages · ` : ''}Upload {statusLabel(document.upload_state)}</small>
    {#if jobFootnote(artifactJob)}<small>{jobFootnote(artifactJob)}</small>{/if}
  </article>

  <article class="processing-stage">
    <header><h4>OCR / extraction</h4><span class="stage-status" class:failed={document.transcription_processing_state === 'failed'}>{statusLabel(document.transcription_processing_state || transcriptionJob?.state)}</span></header>
    <p>{transcription?.model || transcriptionJob?.model || 'Model not recorded'}{#if transcription?.provider_type || transcriptionJob?.provider_type}<span> · {providerName(transcription?.provider_type || transcriptionJob?.provider_type)}</span>{/if}</p>
    {#if transcription?.model_version}<small>Version {transcription.model_version}</small>{/if}
    {#if jobFootnote(transcriptionJob)}<small>{jobFootnote(transcriptionJob)}</small>{/if}
  </article>

  <article class="processing-stage">
    <header><h4>Normalization</h4><span class="stage-status" class:failed={document.normalization_processing_state === 'failed'}>{statusLabel(document.normalization_processing_state || normalizationJob?.state)}</span></header>
    <p>{normalizationJob?.model || transcription?.normalization?.model || 'Model not recorded'}{#if normalizationJob?.provider_type || transcription?.normalization?.provider_type}<span> · {providerName(normalizationJob?.provider_type || transcription?.normalization?.provider_type)}</span>{/if}</p>
    {#if normalizationJob?.model_version || transcription?.normalization?.model_version}<small>Version {normalizationJob?.model_version || transcription?.normalization?.model_version}</small>{/if}
    {#if jobFootnote(normalizationJob)}<small>{jobFootnote(normalizationJob)}</small>{/if}
  </article>

  <article class="processing-stage">
    <header><h4>Segmentation</h4><span class="stage-status" class:failed={document.segmentation_processing_state === 'failed'}>{statusLabel(document.segmentation_processing_state || segmentationJob?.state)}</span></header>
    <p>Whole-span text segmentation</p>
    {#if segmentationJob?.configuration_version}<small>{segmentationJob.configuration_version}</small>{/if}
    {#if jobFootnote(segmentationJob)}<small>{jobFootnote(segmentationJob)}</small>{/if}
  </article>

  <article class="processing-stage">
    <header><h4>Classification</h4><span class="stage-status" class:failed={document.classification_processing_state === 'failed'}>{statusLabel(document.classification_processing_state || classificationJob?.state)}</span></header>
    <p>{classificationJob?.model || 'Model not recorded'}{#if classificationJob?.provider_type}<span> · {providerName(classificationJob.provider_type)}</span>{/if}</p>
    {#if classificationJob?.model_version}<small>Version {classificationJob.model_version}</small>{/if}
    {#if jobFootnote(classificationJob)}<small>{jobFootnote(classificationJob)}</small>{/if}
  </article>

  <article class="processing-stage">
    <header><h4>Embeddings</h4><span class="stage-status" class:failed={document.embedding_processing_state === 'failed'}>{statusLabel(document.embedding_processing_state || embeddingJob?.state)}</span></header>
    <p>{embeddingJob?.model || 'Model not recorded'}{#if embeddingJob?.provider_type}<span> · {providerName(embeddingJob.provider_type)}</span>{/if}</p>
    {#if embeddingJob?.model_version}<small>Version {embeddingJob.model_version}</small>{/if}
    {#if jobFootnote(embeddingJob)}<small>{jobFootnote(embeddingJob)}</small>{/if}
  </article>
</div>

<style>
  .processing-stage-list { display: grid; gap: .55rem; max-height: 24rem; overflow-y: auto; padding-right: .15rem; }
  .processing-stage { display: grid; gap: .25rem; padding: .65rem .7rem; border: 1px solid var(--line); border-radius: .55rem; background: var(--paper); }
  .processing-stage header { display: flex; align-items: center; justify-content: space-between; gap: .6rem; }
  .processing-stage h4 { margin: 0; color: var(--ink); font-size: .78rem; font-weight: 750; }
  .processing-stage p { margin: 0; color: var(--muted); font-size: .72rem; line-height: 1.45; overflow-wrap: anywhere; }
  .processing-stage small { color: var(--muted); font-size: .64rem; overflow-wrap: anywhere; }
  .stage-status { flex: 0 0 auto; padding: .18rem .5rem; border-radius: 99px; background: color-mix(in srgb, var(--forest-light) 11%, var(--paper)); color: var(--forest-light); font-size: .62rem; font-weight: 800; }
  .stage-status.failed { background: #f8e7e0; color: #7f2e20; }
</style>
