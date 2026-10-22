# Deferred bug ledger

Reviewed 2026-10-17 against repository revision `86029a6`. The source-level findings
below remain open unless marked **Recheck**. The three layout findings are based on
the Phase 6 browser inspection and need a fresh visual check before being called
confirmed or fixed. This ledger tracks defects, not planned product features; see the
[current status and roadmap](current-status-roadmap.md) for implementation order.

| Priority / status | Area and evidence | Fix and acceptance criteria |
| --- | --- | --- |
| P1 · Pending container verification | **Typed-document conversion limit** — removed the host-UID-wide `RLIMIT_NPROC` and bounded the development worker container to 1024 PIDs; CPU, file-size, and fd limits remain. Host LibreOffice RTF and FODT→PDF conversion tests pass, and Compose config validates. Docker daemon is unavailable here, so worker-image integration and the full Python suite remain unverified; run both before closing. | Verify RTF and paginated typed conversion in the worker image, including failure-path coverage, then record the resolving commit. |
| P1 · Confirmed | **Bulk retry hides partial progress** — `jobs.Service.RetryJobs` returns the count already retried when a later enqueue fails, but `AdminJobHandler.RetryAll` drops the count and returns only a 503 error. Earlier durable retries remain queued for reconciliation. | Return or safely describe the partial count and affected durable retry; test a queue failure after multiple retries and ensure the response does not imply rollback. |
| P1 · Confirmed | **Reconciliation diagnostics identify only one failed attempt** — `jobs.Service.Reconcile` continues after enqueue errors but returns a `QueueDispatchError` containing only the first job/attempt identifiers. Remaining identifiers occur only in joined error text, which safe logs omit. | Emit bounded structured identifiers for every failed attempt (or one safe event per attempt); verify multiple enqueue failures are discoverable without logging raw queue errors. |
| P1 · Fixed (commit pending) | **Prepared upload page order** — `uploadDocument` now rejects any prepared list other than exactly `1..N` before contacting storage. Web tests cover reordered, duplicate, skipped, missing, and extra entries; `npm test` (131 passed) and `npm run check` pass. | Record the resolving commit before removing this row. |
| P2 · Fixed (commit pending) | **Person gender type** — the client union now matches the four server values; `PersonInput` inherits it. Checked client unions; `npm run check` and `npm test` pass. | Record the resolving commit before removing this row. |
| P2 · Confirmed | **Person search failure is not shown** — `PersonMultiSelect.svelte` calls `listPersons` inside `try/finally` without a catch. A failed request leaves no actionable state and the fire-and-forget search may reject unhandled. | Show a safe search error and retry action; verify loading ends and a later successful retry repopulates results. |
| P2 · Confirmed | **Saved missing line can be reported as failed** — `document-line-recovery-presenter.ts` wraps confirmation and subsequent transcription/document refresh in one `try/catch`. If confirmation succeeds but refresh fails, the result says the line could not be added. | Return a distinct saved-but-refresh-failed result and tell the user to reload; ensure the UI does not invite duplicate confirmation as if the mutation failed. |
| P2 · Confirmed | **Stale missing-line draft has a generic message** — `requestLineTranscription` detects a draft whose transcription version differs, but reports “Adjust the corners or enter the line manually,” which cannot correct the stale version. | Explain that the document changed and ask the user to reload before continuing; test separately from OCR rejection and network failure. |
| P2 · Recheck | **Person-page back link may overlap the navigation toggle** — recorded in the Phase 6 visual inspection at desktop width. Current layout uses the global absolute sidebar toggle and a separate Person page header. | Inspect desktop and narrow layouts. If reproduced, reserve space for the toggle and verify the link remains visible and operable. |
| P2 · Recheck | **Person photo label may crowd its optional marker** — recorded in the earlier dialog inspection. Current markup places “Choose photo” and “Optional” in one line. | Inspect the dialog at desktop and narrow widths; add spacing or wrapping only if the label remains crowded. |
| P2 · Recheck | **Collapsed account menu may clip on narrow viewports** — reproduced at 375 px during Phase 6. Current `.account-menu` has a 12rem minimum width while the collapsed sidebar is 4.8rem wide. | Recheck at 375 px and desktop. Keep the entire menu reachable within the viewport in both expanded and collapsed navigation states. |

## How to close a finding

Record the resolving commit, the focused positive and negative verification, and any
remaining limitation in the row before removing it. For **Recheck** items, record the
viewport and result; promote to **Confirmed** if reproduced or close with the change
that resolved it. Do not treat this list as authorization to make unrelated API or
product changes.
