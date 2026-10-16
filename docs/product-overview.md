# Product overview

Archive Lens is an open-source, self-hostable application for making narrative documents searchable by context and theme. It is intended for journals, diaries, interviews, speeches, essays, articles, and similar material.

This document describes product direction. For currently implemented behavior, use
[document-processing.md](document-processing.md), [api-design.md](api-design.md), and
[frontend-design.md](frontend-design.md).

The project prioritizes local processing and minimizes dependence on cloud services. Users upload documents, associate them with Persons, and search them using exact text, contextual similarity, or natural-language questions.

## Core concepts

- **Document** — an uploaded source and its derived artifacts, transcription, metadata, tags, and search representations.
- **Person** — a person who may author or be mentioned in a document.
- **Relationship** — a separately modeled relationship between Persons.
- **Collection** — a user-defined grouping of documents.
- **Suggestion** — a proposed correction, entity association, or relationship that a user can accept or reject.

## Main user experiences

- Browse, filter, share, and inspect documents.
- Browse and edit Persons and their relationships.
- Organize documents into collections.
- View original media beside transcription and metadata.
- Navigate audio by timestamp and visual documents by page or region.
- Review suggested transcription edits and person/entity associations.
- Search with strict text, context-aware similarity, or natural language.
- Share documents, Persons, and collections with permission controls.
- Administrators monitor users and processing jobs.

## Current slice and planned scope

The current processing path covers supported images, PDFs, and typed documents through artifacts,
Tika extraction and PDF.js viewing for text-bearing PDFs, PaddleOCR transcription for scanned
documents, Ollama normalization, and segmentation. Audio, enrichment, and
search are planned. The system keeps source documents and
user-facing transcription distinct from derived representations.
