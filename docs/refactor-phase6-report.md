# Phase 6 cross-system verification

> Point-in-time verification record. The current source review and implementation plan are
> maintained in [current status and roadmap](current-status-roadmap.md) and
> [deferred bug ledger](refactor-bug-ledger.md).

Verified on 2026-10-17 against the second refactor's starting revision
`2feb7f9` and final implementation revision `54b6bda`. That interval contains
47 focused commits and changes 68 tracked files. This report records the checks
and review outcome; it does not close the deferred findings in
[the bug ledger](refactor-bug-ledger.md).

## Checks

| Area | Check | Result |
| --- | --- | --- |
| Go | `make server-test`, then `go test -count=1 ./...` in `apps/server` | Passed, including an uncached run outside the sandbox. The sandbox denies the local socket used by a queue test. |
| Go | `go vet ./...` in `apps/server` | Passed. |
| Go | `gofmt -l` across tracked Go source | No unformatted files reported. |
| Web | `npm test` in `apps/web` | 26 passed. |
| Web | `make web-check` | Svelte check: 0 errors, 0 warnings; production build passed. Adapter auto reported that no deployment platform was selected. |
| Python | Full `pytest -q` in `workers/python` with the declared test tokens and installed project dependencies | 102 passed, 1 failed: `test_rtf_conversion_preserves_emphasis_without_pdf`. |
| Python | `python -m compileall -q archive_worker` | Passed. |
| Repository | `git diff --check 2feb7f9..HEAD` | Passed. |

No separate Python or web lint command is configured for this project; the
repository's configured checks are listed above.

The LibreOffice test fails because its conversion subprocess cannot fork under
the existing `RLIMIT_NPROC=512` cap. The same failure occurred through both the
provided and system LibreOffice launchers. A diagnostic run that disabled only
that cap in memory passed the test; it was **not** counted as a normal suite
pass. The cap was present in the baseline commit. The finding is recorded in
the bug ledger for a separate, deployment-aware correction.

## Refactor and compatibility review

- Web: shared controls and page headings were aligned; complex document and
  Person workflows were moved into focused presenter modules; API responses at
  selected external-data boundaries gained runtime validation and safe errors.
- Go: queue and job failure context now carries safe request, job, and attempt
  identifiers; enqueue duplication was consolidated; logging avoids raw
  dependency errors. A durable retry enqueue failure now returns the documented
  `queue_unavailable` response.
- Python: source preparation, failure reporting, and artifact generation were
  separated from endpoint orchestration; attempt cleanup, total transcription
  source size, Tika retry classification, and Tika HTTP testability were refined.
- Review of the changed files found no new server authorization or data-isolation
  bypass. No migrations, dependency manifests, worker message formats, legacy
  code, or generated files changed in this refactor. Intentional failure-path
  changes are covered by focused tests and the worker-protocol documentation.

## Visual checks

The signed-in document viewer, Documents library, and Persons list were
inspected in the running local app at the default viewport. Their headings,
actions, cards, and viewer panes rendered. The viewer showed a processing
failure with job and attempt IDs suitable for administrator lookup. At a
375-pixel viewport, the Persons layout remained usable, but the expanded
account menu clipped outside the left edge. That issue was already in the bug
ledger and was reproduced during this phase. These are representative visual
checks, not exhaustive interaction testing.

## Handoff

The normal Python suite is not fully green on this host because of the
LibreOffice process-cap failure. The ledger now has 11 deferred findings:
two Go job-reporting issues, eight web behavior or layout issues, and the
LibreOffice conversion limit. Resolve them as separately scoped fixes; the
refactor verification did not change their product behavior.
