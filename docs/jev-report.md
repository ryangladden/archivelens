# Jev Project Design Review

> Historical automated review snapshot. The report included generated and legacy files and is
> not a current quality score or implementation checklist. Use the
> [current status and roadmap](current-status-roadmap.md) and
> [deferred bug ledger](refactor-bug-ledger.md) for present priorities; re-check any finding
> against the active source before acting on it.

## Quick statistics

- Files analyzed: **231**
- Successful reviews: **230**
- Failed reviews: **1**

### Decision distribution

- **Simplicity**: `complex` (17), `mixed` (39), `simple` (174)
- **Duplication**: `minor` (53), `none` (166), `significant` (11)
- **Responsibility**: `mostly` (45), `no` (19), `yes` (166)
- **Dependencies**: `acceptable` (61), `tightly_coupled` (49), `well_isolated` (120)
- **Abstraction**: `high_quality` (97), `mixed` (103), `poor` (30)
- **Change Isolation**: `isolated` (152), `not_isolated` (4), `partial` (74)
- **Testability**: `difficult` (69), `partial` (66), `testable` (95)
- **Error Handling**: `inconsistent` (73), `poor` (135), `robust` (22)
- **Algorithm And Data Structures**: `acceptable` (15), `appropriate` (211), `inappropriate` (4)
- **Logging**: `appropriate` (21), `insufficient` (18), `not_applicable` (181), `unsafe_or_excessive` (10)

## Human-readable findings

- **Simplicity** — complex: 17, mixed: 39, simple: 174.
- **Duplication** — minor: 53, none: 166, significant: 11.
- **Responsibility** — mostly: 45, no: 19, yes: 166.
- **Dependencies** — acceptable: 61, tightly_coupled: 49, well_isolated: 120.
- **Abstraction** — high_quality: 97, mixed: 103, poor: 30.
- **Change Isolation** — isolated: 152, not_isolated: 4, partial: 74.
- **Testability** — difficult: 69, partial: 66, testable: 95.
- **Error Handling** — inconsistent: 73, poor: 135, robust: 22.
- **Algorithm And Data Structures** — acceptable: 15, appropriate: 211, inappropriate: 4.
- **Logging** — appropriate: 21, insufficient: 18, not_applicable: 181, unsafe_or_excessive: 10.

## Per-file results

### `apps/server/cmd/archivelens/main.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `no`
- Dependencies: `acceptable`
- Abstraction: `high_quality`
- Change Isolation: `partial`
- Testability: `difficult`
- Error Handling: `robust`
- Algorithm And Data Structures: `appropriate`
- Logging: `appropriate`

### `apps/server/cmd/archivelens-user/main.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `no`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `appropriate`

### `apps/server/internal/auth/auth.go` — ok
- Simplicity: `simple`
- Duplication: `minor`
- Responsibility: `mostly`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `partial`
- Testability: `testable`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/server/internal/auth/auth_test.go` — ok
- Simplicity: `simple`
- Duplication: `minor`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/server/internal/auth/postgres.go` — ok
- Simplicity: `mixed`
- Duplication: `minor`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/server/internal/documents/documents.go` — ok
- Simplicity: `mixed`
- Duplication: `minor`
- Responsibility: `mostly`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `partial`
- Testability: `testable`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `insufficient`

### `apps/server/internal/documents/documents_test.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `robust`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/server/internal/documents/postgres.go` — ok
- Simplicity: `mixed`
- Duplication: `minor`
- Responsibility: `mostly`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `insufficient`

### `apps/server/internal/httpapi/admin_jobs.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/server/internal/httpapi/auth.go` — ok
- Simplicity: `simple`
- Duplication: `minor`
- Responsibility: `mostly`
- Dependencies: `acceptable`
- Abstraction: `high_quality`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `robust`
- Algorithm And Data Structures: `appropriate`
- Logging: `insufficient`

### `apps/server/internal/httpapi/context.go` — ok
- Simplicity: `simple`
- Duplication: `minor`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `testable`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `insufficient`

### `apps/server/internal/httpapi/documents.go` — ok
- Simplicity: `simple`
- Duplication: `minor`
- Responsibility: `mostly`
- Dependencies: `acceptable`
- Abstraction: `high_quality`
- Change Isolation: `partial`
- Testability: `testable`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `insufficient`

### `apps/server/internal/httpapi/errors.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/server/internal/httpapi/internal_jobs.go` — ok
- Simplicity: `simple`
- Duplication: `significant`
- Responsibility: `mostly`
- Dependencies: `acceptable`
- Abstraction: `high_quality`
- Change Isolation: `partial`
- Testability: `testable`
- Error Handling: `robust`
- Algorithm And Data Structures: `appropriate`
- Logging: `insufficient`

### `apps/server/internal/httpapi/persons.go` — ok
- Simplicity: `simple`
- Duplication: `minor`
- Responsibility: `mostly`
- Dependencies: `acceptable`
- Abstraction: `high_quality`
- Change Isolation: `partial`
- Testability: `testable`
- Error Handling: `robust`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/server/internal/httpapi/router.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `high_quality`
- Change Isolation: `partial`
- Testability: `testable`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/server/internal/jobs/jobs.go` — ok
- Simplicity: `mixed`
- Duplication: `significant`
- Responsibility: `mostly`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `testable`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `insufficient`

### `apps/server/internal/jobs/jobs_test.go` — ok
- Simplicity: `simple`
- Duplication: `minor`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `robust`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/server/internal/jobs/postgres.go` — ok
- Simplicity: `mixed`
- Duplication: `significant`
- Responsibility: `mostly`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `difficult`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `insufficient`

### `apps/server/internal/persons/persons.go` — ok
- Simplicity: `mixed`
- Duplication: `minor`
- Responsibility: `mostly`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `partial`
- Testability: `testable`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/server/internal/persons/persons_test.go` — ok
- Simplicity: `simple`
- Duplication: `minor`
- Responsibility: `mostly`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `robust`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/server/internal/persons/postgres.go` — ok
- Simplicity: `mixed`
- Duplication: `significant`
- Responsibility: `mostly`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/server/internal/persons/worker.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `partial`
- Error Handling: `robust`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/server/internal/persons/worker_test.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `robust`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/server/internal/platform/config/config.go` — ok
- Simplicity: `simple`
- Duplication: `minor`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/server/internal/platform/database/database.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `robust`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/server/internal/platform/queue/asynq.go` — ok
- Simplicity: `simple`
- Duplication: `significant`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `insufficient`

### `apps/server/internal/platform/queue/dispatcher.go` — ok
- Simplicity: `simple`
- Duplication: `minor`
- Responsibility: `mostly`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `insufficient`

### `apps/server/internal/platform/storage/s3.go` — ok
- Simplicity: `simple`
- Duplication: `minor`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/ambient.d.ts` — ok
- Simplicity: `simple`
- Duplication: `significant`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/build/app-manifest.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/build/client/app.js` — ok
- Simplicity: `simple`
- Duplication: `minor`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `appropriate`

### `apps/web/.svelte-kit/generated/build/client/matchers.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/build/client/nodes/0.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/build/client/nodes/1.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `tightly_coupled`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/build/client/nodes/2.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/build/client/nodes/3.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/build/client/nodes/4.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/build/client/nodes/5.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/build/client/nodes/6.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/build/client/nodes/7.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/build/client/nodes/8.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/build/client-optimized/app.js` — ok
- Simplicity: `simple`
- Duplication: `minor`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `appropriate`

### `apps/web/.svelte-kit/generated/build/client-optimized/matchers.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/build/client-optimized/nodes/0.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/build/client-optimized/nodes/1.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `tightly_coupled`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/build/client-optimized/nodes/2.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/build/client-optimized/nodes/3.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/build/client-optimized/nodes/4.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/build/client-optimized/nodes/5.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/build/client-optimized/nodes/6.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/build/client-optimized/nodes/7.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/build/client-optimized/nodes/8.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/build/env/config.js` — ok
- Simplicity: `mixed`
- Duplication: `minor`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `poor`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/build/env/private/server.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `poor`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `acceptable`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/build/env/public/client.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `poor`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `acceptable`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/build/env/public/server.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `poor`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `acceptable`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/build/env/service-worker.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `poor`
- Change Isolation: `isolated`
- Testability: `partial`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/build/server.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/build/shared/error-template.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/client/app.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `partial`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `appropriate`

### `apps/web/.svelte-kit/generated/client/matchers.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/client/nodes/0.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/client/nodes/1.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `tightly_coupled`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/client/nodes/2.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/client-optimized/app.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `partial`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `appropriate`

### `apps/web/.svelte-kit/generated/client-optimized/matchers.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/client-optimized/nodes/0.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/client-optimized/nodes/1.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `tightly_coupled`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/client-optimized/nodes/2.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/dev/app-manifest.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/root.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/generated/server/internal.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/non-ambient.d.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/client/_app/immutable/chunks/-Uzb4U8y.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `tightly_coupled`
- Abstraction: `poor`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/client/_app/immutable/chunks/B17xhfKo.js` — ok
- Simplicity: `complex`
- Duplication: `minor`
- Responsibility: `no`
- Dependencies: `tightly_coupled`
- Abstraction: `poor`
- Change Isolation: `not_isolated`
- Testability: `difficult`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/client/_app/immutable/chunks/B4RKyFgo.js` — ok
- Simplicity: `mixed`
- Duplication: `minor`
- Responsibility: `mostly`
- Dependencies: `well_isolated`
- Abstraction: `poor`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/client/_app/immutable/chunks/BFoik65_.js` — ok
- Simplicity: `complex`
- Duplication: `minor`
- Responsibility: `no`
- Dependencies: `tightly_coupled`
- Abstraction: `poor`
- Change Isolation: `not_isolated`
- Testability: `difficult`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/client/_app/immutable/chunks/BaNbYf_w.js` — ok
- Simplicity: `complex`
- Duplication: `none`
- Responsibility: `mostly`
- Dependencies: `tightly_coupled`
- Abstraction: `poor`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/client/_app/immutable/chunks/Bjy-W4x2.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `poor`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/client/_app/immutable/chunks/CR-uttUq.js` — ok
- Simplicity: `complex`
- Duplication: `none`
- Responsibility: `no`
- Dependencies: `tightly_coupled`
- Abstraction: `poor`
- Change Isolation: `not_isolated`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/client/_app/immutable/chunks/CbrE70vl.js` — ok
- Simplicity: `complex`
- Duplication: `minor`
- Responsibility: `no`
- Dependencies: `tightly_coupled`
- Abstraction: `poor`
- Change Isolation: `partial`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/client/_app/immutable/chunks/CcIfl4GR.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `poor`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/client/_app/immutable/chunks/DSJK8jMB.js` — ok
- Simplicity: `complex`
- Duplication: `minor`
- Responsibility: `no`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `difficult`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/client/_app/immutable/chunks/R_B06k8z.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `poor`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/client/_app/immutable/entry/app.CoELvtwI.js` — ok
- Simplicity: `complex`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `partial`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/client/_app/immutable/entry/payload.DSmR2FwN.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `poor`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/client/_app/immutable/entry/start.D09No7fc.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `tightly_coupled`
- Abstraction: `poor`
- Change Isolation: `isolated`
- Testability: `partial`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/client/_app/immutable/nodes/0.GWpa5oIZ.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `tightly_coupled`
- Abstraction: `poor`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/client/_app/immutable/nodes/1.CT89WuPB.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `tightly_coupled`
- Abstraction: `poor`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/client/_app/immutable/nodes/2.cvZSoSv3.js` — ok
- Simplicity: `complex`
- Duplication: `none`
- Responsibility: `no`
- Dependencies: `tightly_coupled`
- Abstraction: `poor`
- Change Isolation: `partial`
- Testability: `difficult`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/client/_app/immutable/nodes/3.B6kBfLrd.js` — ok
- Simplicity: `complex`
- Duplication: `none`
- Responsibility: `mostly`
- Dependencies: `tightly_coupled`
- Abstraction: `poor`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/client/_app/immutable/nodes/4.Dt9Tr2Da.js` — ok
- Simplicity: `complex`
- Duplication: `minor`
- Responsibility: `no`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/client/_app/immutable/nodes/5.DOfQvszx.js` — ok
- Simplicity: `complex`
- Duplication: `minor`
- Responsibility: `no`
- Dependencies: `tightly_coupled`
- Abstraction: `poor`
- Change Isolation: `partial`
- Testability: `difficult`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/client/_app/immutable/nodes/6.BERfbq1s.js` — ok
- Simplicity: `complex`
- Duplication: `minor`
- Responsibility: `no`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `difficult`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/client/_app/immutable/nodes/7.DIFUNcdE.js` — ok
- Simplicity: `complex`
- Duplication: `minor`
- Responsibility: `no`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `difficult`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/client/_app/immutable/nodes/8.yKDs0awD.js` — ok
- Simplicity: `complex`
- Duplication: `none`
- Responsibility: `no`
- Dependencies: `tightly_coupled`
- Abstraction: `poor`
- Change Isolation: `partial`
- Testability: `difficult`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/chunks/AppShell.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `mostly`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/chunks/UploadModal.js` — ok
- Simplicity: `mixed`
- Duplication: `minor`
- Responsibility: `mostly`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/chunks/api.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/chunks/functions.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/chunks/index-server.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `partial`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/chunks/instance.js` — error
- Error: file is 117370 bytes; limit is 100000

### `apps/web/.svelte-kit/output/server/chunks/internal.js` — ok
- Simplicity: `complex`
- Duplication: `minor`
- Responsibility: `no`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `robust`
- Algorithm And Data Structures: `appropriate`
- Logging: `appropriate`

### `apps/web/.svelte-kit/output/server/chunks/navigation.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `poor`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/chunks/server-errors.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `robust`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/chunks/server.js` — ok
- Simplicity: `complex`
- Duplication: `minor`
- Responsibility: `no`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `not_isolated`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/chunks/state.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `partial`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/entries/fallbacks/error.svelte.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `partial`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/entries/pages/_layout.svelte.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/entries/pages/_page.svelte.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/entries/pages/account/_page.svelte.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/entries/pages/admin/_page.svelte.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `tightly_coupled`
- Abstraction: `poor`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/entries/pages/document/_id_/_page.svelte.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/entries/pages/documents/_page.svelte.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/entries/pages/person/_id_/_page.svelte.js` — ok
- Simplicity: `simple`
- Duplication: `minor`
- Responsibility: `yes`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/entries/pages/persons/_page.svelte.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `tightly_coupled`
- Abstraction: `poor`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/env.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `poor`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/index.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `high_quality`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/manifest-full.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/manifest.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/nodes/0.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `partial`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/nodes/1.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `partial`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/nodes/2.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `partial`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/nodes/3.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `partial`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/nodes/4.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `partial`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/nodes/5.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `partial`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/nodes/6.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `partial`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/nodes/7.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `partial`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/nodes/8.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `partial`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/output/server/remote-entry.js` — ok
- Simplicity: `complex`
- Duplication: `minor`
- Responsibility: `no`
- Dependencies: `tightly_coupled`
- Abstraction: `high_quality`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/types/src/routes/$types.d.ts` — ok
- Simplicity: `mixed`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/types/src/routes/account/$types.d.ts` — ok
- Simplicity: `mixed`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/types/src/routes/admin/$types.d.ts` — ok
- Simplicity: `mixed`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/types/src/routes/document/[id]/$types.d.ts` — ok
- Simplicity: `mixed`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/types/src/routes/documents/$types.d.ts` — ok
- Simplicity: `mixed`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/types/src/routes/person/[id]/$types.d.ts` — ok
- Simplicity: `mixed`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/.svelte-kit/types/src/routes/persons/$types.d.ts` — ok
- Simplicity: `mixed`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/src/app.d.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/src/chop-chop.d.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/src/lib/api.ts` — ok
- Simplicity: `mixed`
- Duplication: `minor`
- Responsibility: `mostly`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `robust`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/src/lib/index.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `poor`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `apps/web/vite.config.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `partial`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-go/db/auth_dao.go` — ok
- Simplicity: `simple`
- Duplication: `minor`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `unsafe_or_excessive`

### `old-code/archivelens-go/db/connection_manager.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `mostly`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `difficult`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `appropriate`

### `old-code/archivelens-go/db/document_dao.go` — ok
- Simplicity: `mixed`
- Duplication: `minor`
- Responsibility: `mostly`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `inappropriate`
- Logging: `unsafe_or_excessive`

### `old-code/archivelens-go/db/person_dao.go` — ok
- Simplicity: `mixed`
- Duplication: `minor`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `inappropriate`
- Logging: `unsafe_or_excessive`

### `old-code/archivelens-go/db/schema.go` — ok
- Simplicity: `simple`
- Duplication: `significant`
- Responsibility: `yes`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `robust`
- Algorithm And Data Structures: `appropriate`
- Logging: `appropriate`

### `old-code/archivelens-go/db/user_dao.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `inappropriate`
- Logging: `appropriate`

### `old-code/archivelens-go/db/user_dao_test.go` — ok
- Simplicity: `simple`
- Duplication: `significant`
- Responsibility: `yes`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `robust`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-go/err/error.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-go/handler/auth_handler.go` — ok
- Simplicity: `mixed`
- Duplication: `minor`
- Responsibility: `mostly`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `unsafe_or_excessive`

### `old-code/archivelens-go/handler/document_handler.go` — ok
- Simplicity: `simple`
- Duplication: `minor`
- Responsibility: `mostly`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `unsafe_or_excessive`

### `old-code/archivelens-go/handler/middleware/auth.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `unsafe_or_excessive`

### `old-code/archivelens-go/handler/person_handler.go` — ok
- Simplicity: `mixed`
- Duplication: `minor`
- Responsibility: `mostly`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `testable`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `appropriate`

### `old-code/archivelens-go/handler/user_handler.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `appropriate`

### `old-code/archivelens-go/main.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `mostly`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `acceptable`
- Logging: `insufficient`

### `old-code/archivelens-go/microservices/document_tasks.go` — ok
- Simplicity: `mixed`
- Duplication: `significant`
- Responsibility: `mostly`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `appropriate`

### `old-code/archivelens-go/microservices/preview_generator.go` — ok
- Simplicity: `mixed`
- Duplication: `minor`
- Responsibility: `mostly`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `difficult`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `inappropriate`
- Logging: `appropriate`

### `old-code/archivelens-go/microservices/thumbnail_generator.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `mostly`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `acceptable`
- Logging: `appropriate`

### `old-code/archivelens-go/model/auth.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-go/model/authorship.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-go/model/document.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `acceptable`
- Logging: `not_applicable`

### `old-code/archivelens-go/model/list_documents.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-go/model/list_persons.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `partial`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-go/model/person.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-go/model/user.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-go/redis/redis_client.go` — ok
- Simplicity: `simple`
- Duplication: `significant`
- Responsibility: `yes`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `appropriate`

### `old-code/archivelens-go/redis/redis_server.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `mostly`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `insufficient`

### `old-code/archivelens-go/request/request.go` — ok
- Simplicity: `simple`
- Duplication: `minor`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-go/response/error.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-go/response/response.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-go/routes/v1/router.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `mostly`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-go/server/server.go` — ok
- Simplicity: `mixed`
- Duplication: `none`
- Responsibility: `no`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `insufficient`

### `old-code/archivelens-go/service/auth_service.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `mostly`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `unsafe_or_excessive`

### `old-code/archivelens-go/service/document_service.go` — ok
- Simplicity: `mixed`
- Duplication: `minor`
- Responsibility: `mostly`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `testable`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `acceptable`
- Logging: `insufficient`

### `old-code/archivelens-go/service/document_utils.go` — ok
- Simplicity: `mixed`
- Duplication: `minor`
- Responsibility: `mostly`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `acceptable`
- Logging: `unsafe_or_excessive`

### `old-code/archivelens-go/service/person_service.go` — ok
- Simplicity: `mixed`
- Duplication: `minor`
- Responsibility: `mostly`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `testable`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `unsafe_or_excessive`

### `old-code/archivelens-go/service/service_helpers.go` — ok
- Simplicity: `simple`
- Duplication: `minor`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `acceptable`
- Logging: `appropriate`

### `old-code/archivelens-go/service/user_service.go` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `mostly`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `robust`
- Algorithm And Data Structures: `appropriate`
- Logging: `unsafe_or_excessive`

### `old-code/archivelens-go/storage/storage.go` — ok
- Simplicity: `mixed`
- Duplication: `none`
- Responsibility: `mostly`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `difficult`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `acceptable`
- Logging: `appropriate`

### `old-code/archivelens-go/storage/storage_manager.go` — ok
- Simplicity: `mixed`
- Duplication: `none`
- Responsibility: `no`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `difficult`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `acceptable`
- Logging: `appropriate`

### `old-code/archivelens-go/storage/storage_test.go` — ok
- Simplicity: `mixed`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `acceptable`
- Logging: `not_applicable`

### `old-code/archivelens-go/utils/parse_request.go` — ok
- Simplicity: `simple`
- Duplication: `minor`
- Responsibility: `mostly`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `acceptable`
- Logging: `appropriate`

### `old-code/archivelens-web/src/app.d.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-web/src/lib/components/ui/avatar/index.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-web/src/lib/components/ui/button/index.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-web/src/lib/components/ui/calendar/index.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-web/src/lib/components/ui/card/index.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-web/src/lib/components/ui/command/index.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-web/src/lib/components/ui/dialog/index.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-web/src/lib/components/ui/dropdown-menu/index.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-web/src/lib/components/ui/input/index.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-web/src/lib/components/ui/label/index.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-web/src/lib/components/ui/popover/index.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-web/src/lib/components/ui/scroll-area/index.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-web/src/lib/components/ui/separator/index.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-web/src/lib/components/ui/sheet/index.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-web/src/lib/components/ui/sidebar/constants.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-web/src/lib/components/ui/sidebar/context.svelte.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `mostly`
- Dependencies: `acceptable`
- Abstraction: `high_quality`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-web/src/lib/components/ui/sidebar/index.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-web/src/lib/components/ui/skeleton/index.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-web/src/lib/components/ui/sonner/index.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-web/src/lib/components/ui/tabs/index.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-web/src/lib/components/ui/tooltip/index.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-web/src/lib/hooks/is-mobile.svelte.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `partial`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-web/src/lib/index.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `poor`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-web/src/lib/utils.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-web/src/routes/(app)/documents/+page.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-web/src/routes/(app)/documents/[id]/+page.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-web/src/routes/(app)/persons/+page.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-web/svelte.config.js` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `old-code/archivelens-web/vite.config.ts` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `workers/python/archive_worker/__init__.py` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `poor`
- Change Isolation: `isolated`
- Testability: `difficult`
- Error Handling: `poor`
- Algorithm And Data Structures: `acceptable`
- Logging: `not_applicable`

### `workers/python/archive_worker/artifacts.py` — ok
- Simplicity: `mixed`
- Duplication: `minor`
- Responsibility: `mostly`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `robust`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `workers/python/archive_worker/backend.py` — ok
- Simplicity: `simple`
- Duplication: `minor`
- Responsibility: `mostly`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `insufficient`

### `workers/python/archive_worker/config.py` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `workers/python/archive_worker/errors.py` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `workers/python/archive_worker/main.py` — ok
- Simplicity: `mixed`
- Duplication: `significant`
- Responsibility: `no`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `robust`
- Algorithm And Data Structures: `appropriate`
- Logging: `appropriate`

### `workers/python/archive_worker/models.py` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `mostly`
- Dependencies: `well_isolated`
- Abstraction: `high_quality`
- Change Isolation: `partial`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `workers/python/archive_worker/normalization.py` — ok
- Simplicity: `mixed`
- Duplication: `none`
- Responsibility: `mostly`
- Dependencies: `acceptable`
- Abstraction: `high_quality`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `insufficient`

### `workers/python/archive_worker/ocr.py` — ok
- Simplicity: `mixed`
- Duplication: `none`
- Responsibility: `mostly`
- Dependencies: `tightly_coupled`
- Abstraction: `mixed`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `insufficient`

### `workers/python/archive_worker/pdf_text.py` — ok
- Simplicity: `mixed`
- Duplication: `none`
- Responsibility: `mostly`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `partial`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `insufficient`

### `workers/python/archive_worker/portraits.py` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `robust`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `workers/python/archive_worker/segmentation.py` — ok
- Simplicity: `mixed`
- Duplication: `minor`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `poor`
- Algorithm And Data Structures: `acceptable`
- Logging: `not_applicable`

### `workers/python/archive_worker/typed_documents.py` — ok
- Simplicity: `mixed`
- Duplication: `minor`
- Responsibility: `mostly`
- Dependencies: `acceptable`
- Abstraction: `high_quality`
- Change Isolation: `partial`
- Testability: `partial`
- Error Handling: `robust`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `workers/python/tests/test_artifacts.py` — ok
- Simplicity: `simple`
- Duplication: `minor`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `workers/python/tests/test_pdf_text.py` — ok
- Simplicity: `mixed`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `well_isolated`
- Abstraction: `mixed`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `workers/python/tests/test_portraits.py` — ok
- Simplicity: `simple`
- Duplication: `minor`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `robust`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `workers/python/tests/test_segmentation.py` — ok
- Simplicity: `simple`
- Duplication: `none`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `testable`
- Error Handling: `inconsistent`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`

### `workers/python/tests/test_typed_documents.py` — ok
- Simplicity: `simple`
- Duplication: `minor`
- Responsibility: `yes`
- Dependencies: `acceptable`
- Abstraction: `high_quality`
- Change Isolation: `isolated`
- Testability: `partial`
- Error Handling: `robust`
- Algorithm And Data Structures: `appropriate`
- Logging: `not_applicable`
