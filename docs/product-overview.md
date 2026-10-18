# Product overview

Archive Lens is an open-source, self-hostable application for making narrative documents searchable by context and theme. It is intended for journals, diaries, interviews, speeches, essays, articles, and similar material.

This document describes both the current product and its planned direction. For exact current
behavior, use [document-processing.md](document-processing.md), [api-design.md](api-design.md),
and [frontend-design.md](frontend-design.md).

The project prioritizes local processing and minimizes dependence on cloud services. Users upload documents, associate them with Persons, and search them using exact text, contextual similarity, or natural-language questions.

## Core concepts

- **Document** — an uploaded source and its derived artifacts, transcription, metadata, tags, and search representations.
- **Person** — a person who may author or be mentioned in a document.
- **Relationship** — a separately modeled relationship between Persons.
- **Collection** — a user-defined grouping of documents.
- **Suggestion** — a proposed correction, entity association, or relationship that a user can accept or reject.

## Available user experiences

- Browse paginated Documents and Persons, including author/mention associations and related
  Person records.
- Upload supported image sets, PDFs, and typed documents; view original pages or continuous
  text alongside normalized transcription where applicable.
- Correct OCR text, submit transcription suggestions, review suggestions, and queue missing-line
  OCR for later confirmation.
- Manage accounts as an administrator and inspect or retry processing jobs.

## Planned user experiences

- Exact, contextual, and natural-language search. Normalized text and segments are prepared, but
  search endpoints, embeddings, and indexes are not implemented.
- Person metadata suggestions and user suggestions for document dates and locations.
- Collections, collaborator management, and shared-resource workflows beyond current direct
  resource permissions.
- Audio processing, summaries, themes, and emotion classification.

The current processing stages are artifacts, transcription, normalization, and segmentation.
Machine source output remains available as provenance; reviewed text is represented separately.
See the [current status and roadmap](current-status-roadmap.md) for planned delivery order and
confirmed open defects.
