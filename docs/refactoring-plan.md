# Archive Lens Incremental Refactoring Plan

> Historical implementation plan. The Go, Python, and Svelte refactor phases were reviewed in
> [the Phase 6 report](refactor-phase6-report.md). Do not use the suggested slice order below as
> a live backlog. Current verified issues and the next product work are in the
> [current status and roadmap](current-status-roadmap.md) and
> [deferred bug ledger](refactor-bug-ledger.md).

## Objective

Refine the active Archive Lens codebase in small, reviewable changes that improve
error handling, testability, logging, and maintainability without changing the
system's overall architecture or rewriting working code.

The implementation order is:

1. `apps/server` (Go)
2. `workers/python` (Python)
3. `apps/web/src` (Svelte/TypeScript)

This is the original incremental work plan, not a live implementation-status
checklist. Current failure and logging conventions are documented in
[error handling and logging](error-handling-and-logging.md); verify each slice
against the code and tests rather than assuming a suggested step remains open.

The work is a sequence of vertical slices. For each slice: refactor only what is
needed, test it, analyze the result, adjust if necessary, test again, and then
move to the next slice.

## Non-negotiable constraints

- Do not perform a broad rewrite, framework migration, or architectural overhaul.
- Prefer small local corrections over new abstractions.
- Preserve existing behavior and public API compatibility unless a defect requires
  a change and the change is explicitly documented.
- Preserve routes, successful response shapes, authorization rules, tenant/user
  isolation, job semantics, retry behavior, and data ownership boundaries.
- Preserve existing dependencies and packages. Do not add a dependency unless an
  existing capability demonstrably cannot solve the problem.
- Use interfaces only at real boundaries where they improve substitution or
  testing; do not add interfaces for style or design-score reasons.
- Adjacent files may be changed when required by a focused slice, but unrelated
  cleanup is out of scope.
- Do not modify anything under `old-code/`.
- Do not modify generated, vendored, dependency, build, distribution, cache, or
  temporary files, including `apps/web/.svelte-kit` and `node_modules`.
- Do not change algorithms or data structures without concrete correctness,
  performance, or maintainability evidence.
- Never swallow errors, weaken validation, weaken authorization, or log secrets,
  credentials, document contents, or sensitive personal data.

## Review inputs and scope

`docs/jev-report.md` and `docs/jev-results.json` are useful signals, not an
automatic list of required changes. The Jev review included generated SvelteKit
files and legacy code, so its aggregate statistics must not be treated as active
production metrics. Reassess each candidate in the context of the current code,
tests, and architecture documentation before changing it.

Read the relevant documentation before changing processing or API behavior:

- `docs/overview.md`
- `docs/system-architecture.md`
- `docs/api-design.md`
- `docs/document-processing.md`
- `docs/worker-protocol.md`
- `docs/data-model.md`
- `docs/error-handling-and-logging.md`

## Required workflow for every slice

1. Identify the smallest cohesive behavior or boundary to improve.
2. Read the relevant implementation, tests, and documentation.
3. State the concrete problem, intended boundary, compatibility risks, and files
   expected to change.
4. Add or strengthen focused tests for the current behavior and important failure
   paths before or alongside the refactor.
5. Make the smallest implementation change that addresses the problem.
6. Format the changed files.
7. Run focused tests and checks.
8. Analyze failures and the diff; adjust only within the slice.
9. Run the relevant package/stack checks again.
10. Confirm no unrelated files, generated files, public behavior, authorization
    boundaries, or data semantics changed unintentionally.
11. Record the result before starting another slice.

Each completed slice must report:

- files changed;
- concrete design or correctness problem addressed;
- reason the new boundary is appropriate;
- compatibility and security risks considered;
- tests added or updated;
- commands used for verification;
- remaining issues or intentionally deferred work.

## Git checkpoint policy

Use Git as a safety net throughout the refactoring. Commit frequently at stable
checkpoints rather than accumulating a large batch of unrelated changes.

- Create a baseline commit before implementation begins.
- Make one focused commit per cohesive vertical slice, or smaller commits when a
  slice has clearly separable test and implementation checkpoints.
- Commit formatting-only changes separately only when they are unavoidable and
  clearly labeled.
- Do not mix unrelated cleanup, generated files, secrets, dependency directories,
  or legacy code into a checkpoint.
- Use messages that identify the boundary and stage, for example:
  - `baseline: capture pre-refactor state`
  - `go jobs: add failure-path coverage`
  - `go jobs: refine queue error handling`
  - `python transcription: isolate backend seam`
  - `web api: normalize safe error responses`
- Before each commit, inspect the staged file list and diff, run the relevant
  focused checks, and confirm the working tree contains no accidental files.
- Keep the baseline commit immutable. If a change needs to be abandoned, return
  to a known checkpoint through normal Git history rather than deleting project
  files or rewriting unrelated history.

Stop and reassess if a slice requires widespread signature churn, broad file
movement, a new package, a database migration, or changes across unrelated
domains. Such work needs explicit justification and should be split further.

## Phase 1: Baseline and inventory

Before refactoring:

1. Inspect repository structure, active entry points, public routes, worker
   endpoints, database interfaces, queue interfaces, storage interfaces, and
   frontend API usage.
2. Confirm generated and legacy exclusions.
3. Record the current working tree state and avoid overwriting user changes.
4. Run the existing checks and record failures without attributing pre-existing
   failures to later changes.

Baseline commands:

```bash
make server-test
cd workers/python && python -m compileall -q archive_worker
cd ../..
make web-check
```

If a command cannot run because of a missing service or environment prerequisite,
record the limitation and use the strongest available focused checks. Do not add
production credentials or make tests depend on live services.

## Phase 2: Go server (`apps/server`)

### Go goals

- Make error creation, wrapping, classification, and HTTP translation consistent.
- Preserve useful causes and context without exposing internals or sensitive data.
- Improve error tracking with stable error codes and structured context where the
  existing API contract permits it.
- Keep existing status codes and response fields by default; improve payloads
  additively and document any intentional compatibility change.
- Keep HTTP handlers focused on transport concerns and existing service/use-case
  logic focused on behavior.
- Inject only real external boundaries needed by tests, such as repositories,
  queues, storage, and worker/external clients.
- Use the existing `zerolog` direction for structured logs. Include useful
  operation/job identifiers and outcomes, but never secrets or sensitive content.

### Suggested Go slice order

The baseline determines the exact first slice. Prefer this order unless concrete
evidence supports a smaller or safer alternative:

1. **HTTP error boundary:** inspect `internal/httpapi/errors.go`, context/error
   translation, and one representative handler. Establish or refine the stable
   error-code and safe-message convention without changing successful responses.
2. **Jobs vertical slice:** follow one job lifecycle end to end through
   `internal/jobs`, its handler(s), queue boundary, and persistence boundary.
   Reduce duplicated handling only where encountered and add failure tests for
   missing jobs, stale attempts, invalid state, persistence failures, and queue
   failures.
3. **Documents vertical slice:** improve one document operation through handler,
   service, repository, and storage/queue boundary as applicable. Preserve
   ownership and authorization checks.
4. **Persons/auth vertical slice:** address concrete issues in the selected
   operation across service, PostgreSQL store, handler, and worker validation
   boundary. Add negative authorization and missing-resource tests.
5. **Platform boundaries:** refine `internal/platform/queue` and related storage
   or external-client adapters only when the preceding slices expose a concrete
   testability, error, or logging problem.

Do not refactor all handlers, repositories, or interfaces at once. A slice may
touch adjacent files, but it must have one clear behavior and one reviewable
reason for the change.

### Go verification

Use `gofmt` on changed Go files, focused package tests, then:

```bash
make server-test
```

Include tests for database failures, missing resources, invalid input,
authorization failures, queue failures, malformed external responses, and error
classification/HTTP translation where relevant to the slice.

## Phase 3: Python worker (`workers/python`)

Begin only after the Go phase is complete enough that its worker protocol and
error expectations remain understood and tested.

### Python goals

- Reduce `main.py` only through focused extraction of responsibilities that are
  demonstrably hard to test or duplicated.
- Keep orchestration, models, OCR, PDF text extraction, normalization, backend
  access, configuration, and error types clearly separated.
- Put external calls behind small existing-style adapters or injectable seams
  where fakes materially improve tests.
- Replace broad exception handling only where explicit categories improve retry,
  reporting, or safety; preserve exception context through chaining.
- Use the standard library logging direction already present, with structured
  operation/job identifiers and safe messages.
- Preserve idempotency, stable job IDs, attempt semantics, heartbeats, retry
  behavior, source validation, and the rule that workers do not access the
  database, queue, or object storage with service credentials.

### Suggested Python slice order

1. One artifact or job-acceptance path in `main.py`, including its error mapping
   and backend update behavior.
2. One processing path such as artifact generation or transcription, with fakes
   for the backend and processing dependency only where needed.
3. Normalization/provider failures and retry classification.
4. Remaining orchestration duplication and narrowly scoped logging improvements.

Add tests for malformed PDFs or sources, missing files, OCR failures, backend
failures, retryable versus terminal provider failures, partial processing, and
cleanup behavior as applicable to each slice.

Verify with:

```bash
cd workers/python
python -m compileall -q archive_worker
pytest -q
```

Use the repository's existing test environment and dependencies; do not introduce
live-service requirements.

## Phase 4: Svelte frontend (`apps/web/src`)

Begin only after the worker phase is complete enough that the API error and job
state contracts remain understood.

### Svelte goals

- Separate transport mechanics from domain-level API client behavior without
  creating an unnecessary client framework.
- Centralize response parsing and error normalization in the existing API client
  direction.
- Keep stable TypeScript types for responses and safe errors.
- Make API behavior testable without a live backend using the lightest existing
  project capability.
- Preserve useful server error details while preventing sensitive data from being
  shown to users.
- Ignore `.svelte-kit` and avoid abstraction in simple declarations/configuration.

### Suggested Svelte slice order

1. Refine `apps/web/src/lib/api.ts` request setup, response parsing, and
   `ApiError` behavior while preserving routes, successful response shapes, and
   existing error fields.
2. Refine one API consumer or related behavior in `apps/web/src/lib/index.ts`
   and its immediate caller, keeping UI behavior unchanged.
3. Address additional duplicated request/error handling only when discovered by
   the first two slices.

Verify with:

```bash
make web-check
```

Add focused tests only where the current project setup supports them without a
new dependency; otherwise keep transport logic small and verify through existing
type checking/build checks.

## Completion criteria

The refactoring effort is complete when all three active stacks have received
only justified, incremental improvements; the relevant focused and full checks
pass or have documented pre-existing/environment failures; and each change has a
reviewable record of its purpose, compatibility impact, and verification.

Do not use the Jev score as the completion criterion. The criterion is safer,
clearer, more testable code with fewer concrete maintenance problems, achieved
without a broad rewrite.
