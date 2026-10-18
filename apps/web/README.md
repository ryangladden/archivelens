# Archive Lens web application

This SvelteKit application implements account bootstrap/sign-in, paginated Documents
and Persons, supported document and portrait uploads through pre-signed storage URLs,
document viewing and metadata editing, transcription suggestions and OCR text
corrections, missing-line recovery, and administration screens. Processing includes
artifacts, transcription, normalization, and segmentation. Search, Person metadata
suggestion review, and collections remain planned.

The shared API client shows safe errors with a request ID when available. Direct
storage failures use a known resource ID for support. See
[error handling and logging](../../docs/error-handling-and-logging.md).

From the repository root, start the development stack with `make dev-app`. For a
local frontend process instead, run `npm install` and `npm run dev` in this
directory while the API is listening on port 8080.
