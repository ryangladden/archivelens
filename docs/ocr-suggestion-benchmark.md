# OCR suggestion benchmark

The benchmark is opt-in and separate from worker job execution. It sends only the fixture text in
`workers/python/benchmarks/ocr_correction_fixtures.json` to the provider selected by the worker's
YAML routing. Provider credentials remain in the environment. The runner prints aggregate metadata,
not source text or raw provider responses.

Run from `workers/python` with the worker's provider config and credentials available in the
process environment:

```sh
python -m benchmarks.ocr_correction_benchmark \
  --provider-config ./model-providers.yaml \
  --targets 20,10,5 --context 5 --thinking false,true
```

`OCR_OLLAMA_NUM_CTX`, `OCR_OLLAMA_NUM_PREDICT`, `OCR_OUTPUT_RETRIES`, and
`OCR_INPUT_TOKEN_BUDGET` are read from the environment. The default fixture contains the two
user-supplied Faddis excerpts. They are explicitly unverified because no source image or confirmed
transcription is available. Therefore precision, recall, and false-positive rate remain `null`;
model proposals are not silently promoted to labels. Add verified examples only when the source
reading has been checked. For false-positive rate, each verified fixture must also provide a
complete `verified_negative_opportunities` inventory and set
`negative_opportunities_complete: true`.

The runner reports model/backend, requested and effective thinking mode, target/context sizes,
expected window count, total latency, request attempts, prompt/completion token totals when
reported, structured-schema validity, truncation count/frequency, accepted correction count,
anchor rejections, and structured-response failures. It does not treat accepted suggestions as
correct unless they match verified gold labels.

The included excerpts contain only three line spans each. They exercise thinking-mode comparisons,
but all three tested target sizes fit each excerpt in one window; they cannot establish which window
size is best at archive scale. Add representative, permission-cleared fixtures with longer span
sequences before drawing conclusions about window-size quality or throughput. The runner is
sequential and is not an archive-scale concurrency benchmark.
