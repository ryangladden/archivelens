# Archive Lens architecture

Archive Lens is an open-source, self-hostable system for making narrative documents searchable by text, context, and theme. It favors local processing and separates the web application from asynchronous document-processing workers.

This file is the map for the architecture and product documents:

- [Product overview](product-overview.md) — goals, concepts, and user experiences.
- [Domain model](domain-model.md) — users, documents, Persons, relationships, suggestions, and processing states.
- [Data model](data-model.md) — relational tables, spans, pages, permissions, derived data, and provenance.
- [System architecture](system-architecture.md) — services, storage, and boundaries.
- [Deployment](deployment.md) — container layout, images, networks, volumes, scaling, and recovery.
- [Model providers](model-providers.md) — current OCR and normalization settings plus planned provider configuration.
- [Document processing](document-processing.md) — current artifacts, transcription, normalization, and segmentation plus planned enrichment.
- [Public API design](api-design.md) — browser-facing resources and API conventions.
- [Worker protocol](worker-protocol.md) — job lifecycle and service-to-service communication.
- [Error handling and logging](error-handling-and-logging.md) — safe public errors, diagnostic logs, and retry/reporting conventions.
- [Search design](search-design.md) — strict, contextual, and natural-language search.
- [Frontend design](frontend-design.md) — application areas and document-viewer behavior.
- [Current status and roadmap](current-status-roadmap.md) — verified feature status, open bugs,
  and the proposed implementation order.
- [Architecture decisions](decisions/README.md) — decisions that need explicit tradeoff records.
- [Query prompt](query-prompt.md) — the structured natural-language query extraction prompt.

The documentation distinguishes implemented behavior from planned capabilities. Sections
labelled **Current implementation** are contracts for the running system. Sections labelled
**Planned** describe direction only and must not be used to infer that an API, file type, or
processing stage is available. Open questions should be resolved in the relevant document and
captured as an architecture decision when they affect multiple components.
