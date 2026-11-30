# Product overview

Archive Lens is an open-source, self-hostable application for organizing and searching narrative documents. It supports journals, letters, interviews, speeches, essays, articles, and similar material, with local-first processing where practical.

Users upload documents, associate them with Persons, inspect transcriptions and processing results, review suggested corrections, and search accessible content. See [document processing](document-processing.md), [API design](api-design.md), and [frontend design](frontend-design.md) for current behavior.

## Core concepts

- **Document** — an uploaded source, metadata, permissions, derived artifacts, transcription history, suggestions, segments, classifications, and search representations.
- **Person** — an archive entity that can author or be mentioned in Documents and can have portrait, life dates, gender, and relationships.
- **Relationship** — a directional, controlled relationship between two Persons; reciprocal terms are persisted as a linked pair.
- **Suggestion** — a reviewable proposal for transcription or entity association. Machine suggestions do not silently change source text.
- **Segment** — an overlapping, versioned text window used for classification and semantic embeddings.

## Available experiences

- Browse and upload supported images, PDFs, and typed documents; view source pages or continuous text beside transcription where applicable.
- Manage Persons, author/mention associations, portraits, and gender-aware relationships.
- Review OCR corrections, update text where authorized, accept or reject Person/relationship suggestions, recover omitted OCR lines, and re-transcribe while retaining history.
- Inspect classification and processing stages, retry/administer jobs, and search using exact, optional fuzzy, or separate indexed semantic modes.
- In deployments with Discovery enabled, describe a search for editable LLM-assisted criteria or use Manual Search, confirm the final criteria explicitly, and inspect checked document evidence, scores in points and source-linked passages. Assistance alone never searches documents.

## Planned experiences

Saved Discovery searches, generic page-two cursors, calibrated relevance, document date/location suggestions, collaboration, collections, audio processing, and summarization remain future work. Confirmed Discovery queries can use current classification as checked evidence within the currently classified cohort; unassessed documents are not verified nonmatches. See [current status and roadmap](current-status-roadmap.md).
