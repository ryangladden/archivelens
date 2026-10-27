# Architecture decisions

This directory records cross-cutting decisions that materially constrain implementation. Current implementation contracts are documented in the linked architecture documents; record new decisions before changes that affect multiple components, security boundaries, or historical data.

## Open decision areas

- Collection membership and permission inheritance.
- Collaborator grants and the boundaries between `share`, `edit`, and `own`.
- Reconciliation of user edits when a later transcription/normalization version is promoted.
- Audio source, timestamps, and transcription representation.
- Retention and cleanup for failed-attempt artifacts.
- Whether semantic-index physical isolation is ever required beyond permission-constrained ANN candidate SQL.

The existing default embedding profile, dimensions, cosine metric, exact-search behavior, and text-edit provenance are implemented and documented; they are not open decisions for the current system.

When recording a decision, capture its context, options considered, selected approach, security and data-migration consequences, and the code or contract that enforces it.
