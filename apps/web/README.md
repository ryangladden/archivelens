# Archive Lens web application

This SvelteKit application implements account bootstrap/sign-in, document and
Person browsing, supported document/portrait uploads through pre-signed storage
URLs, document viewing, and administration screens. Processing now includes
artifacts, transcription, normalization, and segmentation; search and suggestion
review remain planned.

The shared API client shows safe errors with a request ID when available. Direct
storage failures use a known resource ID for support. See
[error handling and logging](../../docs/error-handling-and-logging.md).

From the repository root, start the development stack with `make dev-app`. For a
local frontend process instead, run `npm install` and `npm run dev` in this
directory while the API is listening on port 8080.
