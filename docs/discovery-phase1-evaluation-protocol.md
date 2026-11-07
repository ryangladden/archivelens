# Phase 1 evaluation protocol (draft; gate not approved)

The v8 interpretation worker now receives all public relationship labels from
Go and emits separate quoted-source mapping proposals. **The existing direct
probe does not supply these Go labels** and must not be used as evidence of
production v8 behavior; a future independent v8 evaluation must exercise the
same Go→worker vocabulary and annotated proposed mappings before any
quality claims. Internal Phase 2 to-user retrieval now checks user-owned direct
labels as well as current, permitted self-Person edges (direct labels take
precedence for the same Person); this is not a public search grant. Prior v7 probes remain spent.

The [Discovery plan](discovery-search-plan.md) controls whether Phase 1 is
accepted. This document prevents small, prompt-visible development probes from
being mistaken for evidence that interpretations are complete or search-ready.

## Freeze a genuinely independent corpus before evaluating it

- Collect representative, consented or synthetic queries across explicit and
  absent author/mention roles, **multiple requested authors/mentions** (the
  v7 interpreter proposes only one author; extra authors require explicit
  manual review), private aliases, kinship direction, document
  type, media-as-target versus media-as-topic, absolute/relative/decade dates,
  hard/soft date exclusions, themes, emotions, residual subject, paraphrases,
  mixed criteria, prompt injection, and deliberately unsupported requests.
  Do not include archive text or permission-scoped Person candidates in hosted
  provider prompts. Query text itself can contain personal data.
- Two reviewers independently annotate **all ten** worker dimensions for
  every query, including explicit empty/absent values; adjudicate disagreements
  without looking at model answers. Annotate requested source phrases and
  ambiguous cases separately. Do not silently discard difficult or failed
  queries. Freeze case IDs, expectations and the provider/configuration before
  running the model. Freeze the UTC query `reference_date` as part of every
  case, especially near month/year rollover; do not score relative-date
  answers against an evaluator machine's current clock. Keep private queries
  and raw model output in restricted
  local files; report only aggregate metrics and safe case IDs.
- The existing development, paraphrase and adversarial fixtures are spent.
  Their selected-field agreement is not an estimate of overall accuracy.
  `evaluate_discovery_phase1.py --require-full-annotations` refuses to run
  incomplete fixtures; it does **not** establish that annotations are correct,
  representative or permission-safe. For a separately prepared private corpus,
  use `--independent-fixture /restricted/path/cases.json`: each case needs a
  unique opaque `case_id`, unique bounded `query`, independently annotated
  **all ten** worker `expected` dimensions **plus** explicit ordered
  `(requested_term, label, exact/adjacent)` emotion and theme mappings,
  a canonical per-case UTC `reference_date`,
  and explicit `go_expected` annotations for all post-Go author/mention names
  and statuses, direction-specific relationships, type, date, unsupported
  medium, unresolved time, self-authorship, emotion/theme labels **and
  exact/adjacent mappings**, residual
  context, relative periods and the **exact** clarification-code set
  (including explicit `null`/`[]` absence). The runner refuses to contact a provider if
  these are missing, and refuses a CLI date override. The sample date fixture
  shows the annotation format, **not** an independent holdout. This is an
  opt-in hosted query-text disclosure: obtain appropriate consent and do not
  place archive contents, Person candidates, or private queries in git. No
  independent corpus has yet been collected or run.

## Measure the *Go-validated* interpretation

- Run the worker probe and authenticated Go replay together (private
  `--output` file, then `DISCOVERY_PHASE1_EVAL_FILE=... go test ./internal/discovery -run '^TestPhase1AnnotatedWorkerObservations$' -count=1` from `apps/server`).
  The export uses mode 0600 and no-overwrite creation; keep both it and the
  independently annotated fixture in restricted storage. The Go replay now
  uses each case's frozen UTC date rather than the evaluator's current date;
  the independent replay now checks those full Go-visible expectations, not
  just a few selected fields. Its synthetic `Ada` Person stub is **not** a
  database permission or private-alias accuracy audit. Report for each
  dimension: annotated denominator, unexpected/omitted/wrong proposals, hard
  versus soft date errors, role/direction swaps, false supported-media hints,
  missed unsupported requests, and taxonomy exact versus adjacent mistakes.
  Count failed attempts by exception type and record p50/p95 elapsed time for
  **all** attempts, including failures; the runner does not identify whether
  an exception arose in the provider, worker validation or probe. Investigate
  those causes separately without logging dependency exception messages.
  A schema-valid or clarification-free result is not a success by itself.
  Audit unannotated fields explicitly.
- Re-run the frozen corpus for repeatability and tail latency. Separate
  requested-phrase drift from harmless free-form explanation changes; retain
  model/provider provenance. Hosted aliases do not provide immutable digests.
- Test worker failures, Go parser failures, permission-scoped Person lookup,
  private alias changes, revocation on a later request, and password-reset
  protections with a configured test database. No archive document or private
  candidate may be sent to the hosted parser or decision model.
- Review the 0.5 gate and 0.6/0.85 label cutoffs as decision signals, **not**
  calibrated probabilities. Approve numerical acceptance thresholds and
  unacceptable safety-failure categories **before** examining the frozen
  evaluation results. Do not select thresholds or a prompt on the holdout and
  then reuse that same holdout as independent evidence.

## Current gate status

No representative, fully annotated independent corpus or approved acceptance
thresholds exist. The three-repeat development probe showed medium-quote and
semantic-context drift. The initial audit lacked `ARCHIVELENS_TEST_DATABASE_URL`;
the focused preview Person/alias revocation integration tests were later run
against the existing development PostgreSQL instance using only temporary
tables and passed. This does not establish document search authorization.
The preview therefore
continues to report `criterion_coverage: "unverified"`,
`search_ready: false`, and a proposal-only review checklist; it remains off by
default. This protocol does not enable Discovery retrieval or release.
