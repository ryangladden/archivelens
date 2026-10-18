# Architecture decisions

This directory has no formal decision records yet. Current implementation choices
and their contracts are described in the linked architecture documents; this list
tracks choices that need an explicit record before implementation expands them.

## Open decision areas

- Embedding model, vector dimensions, distance metric, and version rollover.
- Exact-search indexing and how normalized, reviewed text is represented in results.
- Collection membership and permission inheritance.
- Collaborator grants and the boundaries between `share`, `edit`, and `own`.
- Reconciliation of user edits when a later normalization or transcription version is promoted.
- Audio source, timestamp, and transcription representation.
- Retention and cleanup for failed attempt artifacts.

When recording a decision, capture its context, options considered, selected approach,
security and data-migration consequences, and the code or contract that enforces it.
