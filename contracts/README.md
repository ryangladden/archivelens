# Service contracts

Versioned public API, internal worker API, job payload, and provider-result schemas
belong here. Worker dispatch payloads use stable `job_id`, `attempt_id`, and
`document_id` UUID fields. At present, no standalone generated schema package is
maintained; the implemented routes and payload contracts are documented in
[`docs/api-design.md`](../docs/api-design.md) and
[`docs/worker-protocol.md`](../docs/worker-protocol.md), with server and worker code
as the executable source of truth.
