# Deferred refactor findings

These are separate functionality or presentation fixes, not changes made during
the behavior-preserving refactor. Confirm the desired product behavior before
addressing them. Do not use this ledger as authorization to change API contracts
or legacy code.

| Location | Evidence and impact | Recommended separate fix |
| --- | --- | --- |
| `apps/web/src/lib/api.ts` (`Person.gender`); `apps/server/internal/persons/persons.go` (`validGender`) | The frontend type accepts `nonbinary`, while the server accepts only `unspecified`, `female`, `male`, and `other`. A typed caller can submit a value the API rejects. | Align the client type and controls with the server contract, or make an explicit product/API decision to support another value. |
| `apps/web/src/lib/api.ts` (`isPreparedDocumentUpload`, `uploadDocument`) | Upload preparation accepts reordered or duplicate positive page numbers, but the upload loop pairs each signed URL with a selected file by array position. A malformed successful response such as pages `[2, 1]` could swap the stored page contents. | Verify that prepared page numbers match the selected files in order before uploading, or pair files by page number. Cover reordered and duplicate pages in regression tests. |
| `apps/web/src/lib/PersonMultiSelect.svelte` (`load`) | Person search has `try/finally` but no `catch`; a failed list request is not explained in the dropdown and can become an unhandled rejection. | Show a safe search error and a retry path, with a negative component test. |
| `apps/web/src/lib/document-line-recovery-presenter.ts` (`addRecoveredLine`) | Confirmation and subsequent refresh share one `try/catch`; if confirmation succeeds but refresh fails, the result says the line could not be added. A user might retry an already-saved mutation. | Return a distinct saved-but-refresh-failed result and retain any server request ID. |
| `apps/web/src/lib/document-line-recovery-presenter.ts` (`requestLineTranscription`) | A draft for a different transcription version is reduced to a generic “adjust the corners” message. The stale-version cause is hidden, so changing the selection cannot resolve it. | Surface a safe stale-version message and prompt a reload; test the mismatch separately from OCR rejection. |
| `apps/web/src/routes/person/[id]/+page.svelte` and `apps/web/src/app.css` (`.back-link`, `.person-view-page`) | At the inspected desktop width, the “Back to Persons” link overlaps the navigation-collapse control. The link is partially obscured. | Adjust the page/header spacing without changing navigation behavior; verify desktop and narrow widths. |
| `apps/web/src/lib/PersonModal.svelte` and `apps/web/src/app.css` (`.person-photo-drop strong`) | In the inspected creation dialog, “Choose photo” and “Optional” crowd together. The label is harder to scan. | Add spacing or allow the label to wrap; verify the dialog at representative widths. |
| `apps/web/src/lib/AppShell.svelte` and `apps/web/src/app.css` (`.account-menu`) | A prior narrow-width visual check found the account dropdown extending offscreen at 375 px. Account settings can become hard to reach. | Constrain and reposition the menu within the viewport; recheck 375 px and desktop. |
