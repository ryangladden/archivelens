# Test map

This repository uses tests beside the implementation they cover. The old proposed
`internal/domain`, `backend`, `processor`, and `frontend` tree in this file described
an architecture that was never adopted; the active layout is summarized in
[the repository overview](../docs/overview.md).

## Current test locations

- Go API and services: `apps/server/internal/**` `*_test.go` files.
- Svelte and TypeScript behavior: `apps/web/tests/*.test.mjs`, using Node's test
  runner and Vite's SSR module loader.
- Python worker: `workers/python/tests/test_*.py`, using `unittest`-style test cases
  collected by pytest.

## Repository checks

From the repository root:

```sh
make server-test
make web-check
cd workers/python && python -m compileall -q archive_worker && pytest -q
```

`make web-check` runs Svelte diagnostics and the production build. The web unit tests
can be run with `npm test` from `apps/web`. Some worker integration tests require
system tools such as LibreOffice; they skip when the tool is unavailable and should
also be checked in the worker image when changing document conversion.

For required behavior and failure-case coverage, follow the Testing section in the
root [AGENTS.md](../AGENTS.md). The [bug ledger](../docs/refactor-bug-ledger.md) tracks
known deferred regressions and their acceptance criteria.
