# Archive Lens architecture

Archive Lens is an open-source, self-hostable archive for narrative documents. It separates the browser application from the Go control plane and asynchronous Python workers, and keeps permissions enforced by the API and retrieval SQL.

## Documentation map

- [Product overview](product-overview.md) — product concepts and available experiences.
- [Domain model](domain-model.md) — users, documents, Persons, relationships, suggestions, permissions, and lifecycle.
- [Data model](data-model.md) — current relational tables and versioned derived data.
- [System architecture](system-architecture.md) — services, storage, and trust boundaries.
- [Deployment](deployment.md) — containers, configuration, upgrades, and recovery.
- [Model providers](model-providers.md) — active provider defaults, profiles, and configuration.
- [Document processing](document-processing.md) — accepted formats, artifacts, transcription, normalization, classification, and embeddings.
- [Public API design](api-design.md) — browser-facing resources and API conventions.
- [Worker protocol](worker-protocol.md) — durable job lifecycle and service-to-service communication.
- [Error handling and logging](error-handling-and-logging.md) — safe public errors and diagnostic conventions.
- [Search design](search-design.md) — exact/fuzzy/indexed-semantic search versus confirmed Discovery query.
- [Discovery query v1](discovery-query-v1-spec.md) — active confirmed-query retrieval, scoring, bounds, coverage and citations.
- [Assisted criteria alpha](discovery-assisted-criteria-alpha-spec.md) — proposal-only interpretation, validation and review boundary.
- [Discovery agent handoff](discovery-agent-handoff.md) — concise active-path and deployment/migration boundary.
- [Frontend design](frontend-design.md) — application areas and viewer behavior.
- [Current status and roadmap](current-status-roadmap.md) — current capabilities, operational caveats, and remaining work.
- [Architecture decisions](decisions/README.md) — open cross-cutting decisions.
### Historical and deferred Discovery design

The [older Discovery search plan](discovery-search-plan.md), [execution plan](discovery-execution-plan.md), [general result contract](discovery-result-contract.md), [classified-window witness proposal](discovery-classified-window-witness-proposal.md), and [query prompt](query-prompt.md) preserve earlier design decisions and unsupported paths. They are **not** the current confirmed-query runbook. Keep them as reference when modifying old private readers or planning cursors; avoid copying their outdated feature-status claims into current documentation.

The implementation and migrations are authoritative. These documents distinguish implemented behavior from proposals; planned material must not be read as an available API, file type, processing stage, or user experience.
