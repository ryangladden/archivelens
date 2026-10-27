import assert from 'node:assert/strict';
import { test } from 'node:test';
import { createServer } from 'vite';

test('processing details summarize stage status, provider/model versions, configuration and safe failure metadata', async (t) => {
  const server = await createServer({ server: { middlewareMode: true, hmr: false }, appType: 'custom' });
  t.after(() => server.close());
  const { render } = await server.ssrLoadModule('svelte/server');
  const { default: ProcessingDetails } = await server.ssrLoadModule('/src/lib/DocumentProcessingDetails.svelte');

  const html = render(ProcessingDetails, {
    props: {
      document: {
        artifact_processing_state: 'succeeded',
        transcription_processing_state: 'succeeded',
        normalization_processing_state: 'failed',
        segmentation_processing_state: 'succeeded',
        classification_processing_state: 'queued',
        embedding_processing_state: 'succeeded'
      },
      transcription: { model: 'paddleocr-vl', provider_type: 'paddleocr_local', model_version: '3.1' },
      jobs: [
        { id: 'norm', job_type: 'normalization', state: 'failed', current_attempt_id: 'a1', attempt_number: 2, error_code: 'model_timeout', provider_type: 'ollama', model: 'qwen3', model_version: '4.1' },
        { id: 'segment', job_type: 'segmentation', state: 'succeeded', current_attempt_id: 'a2', configuration_version: 'whole-span-375-100-v2' },
        { id: 'embedding', job_type: 'embedding', state: 'succeeded', current_attempt_id: 'a3', model: 'bge-m3', model_version: 'latest' }
      ]
    }
  }).body;

  assert.match(html, /OCR \/ extraction/);
  assert.match(html, /paddleocr-vl/);
  assert.match(html, /Normalization/);
  assert.match(html, /Ollama/);
  assert.match(html, /Attempt 2/);
  assert.match(html, /Issue: model timeout/);
  assert.match(html, /whole-span-375-100-v2/);
  assert.match(html, /bge-m3/);
  assert.match(html, /Classification/);
  assert.match(html, /Queued/);
});
