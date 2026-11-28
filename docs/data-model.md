# Data model

This document separates the current relational schema from planned tables. UUIDs identify
user-facing resources. Discovery's planned authorized segment/document evidence and
saved-reference shape are described in the [draft search-result contract](discovery-result-contract.md);
no saved Discovery snapshot table exists yet. Migration `000034` adds **internal, short-lived**
Discovery candidate-window, ordered-reference and cursor-hash tables (not saved searches or
public search grants). They hold owner, bounded ordered document/selected-segment
references and the checked `documents.updated_at` revision for each document, keyed
fingerprints of its ranked metadata (title, type, date and precision) and query, a random cursor nonce, source/cap states and expiry, never document text,
Person names/aliases, query text,
raw vectors, page content or pre-signed URLs. The existing development database has received
000034 explicitly; Compose mounts it only on fresh volumes. Migration 000035
adds only classified run, segmentation run and first/last span IDs to a
`checked_classification` reference, never text/pages/labels. It retires old
classified temporary windows lacking provenance. Migration 000036 stores a keyed,
non-text selected-excerpt fingerprint of full content and a complete linked-page
citation list (only when at most 500 pages) on checked-classification references; it retires older classified
windows without the witness. No raw content/page/hash or Person data is stored.
Migrations 000035–000038 were explicitly applied to the existing development database; migrations 000039–000041 are implemented and tested on disposable PostgreSQL but not yet applied there;
other environments must check their own migration state. Migration 000037 retires classified temporary
windows lacking original-ranking proof and adds an optional 32-byte
`classified_rank_fingerprint` only for classified references. A NULL value is
**not** a ranking witness. Checked private taxonomy-only creation can capture
original rank witnesses. Migration 000038 adds only optional, at-most-4,124-byte
AES-256-GCM sealed taxonomy mapping bytes and a fixed version marker on the
15-minute window. Generic and older windows retain NULL mapping and cannot
use it for continuation. No raw query, phrase or plaintext mapping is stored.
No migration alone authorizes classified cursor pages. A private, ticket-only taxonomy
reader now uses the owner-scoped sealed mapping to rerun the complete bounded rank
and compare each saved document, selected source, excerpt and citation in one
repeatable-read transaction; it invalidates changed windows before returning a
private in-memory page. The separately gated, limited taxonomy route uses these
fields for checked source-linked leads, including a browser lead in the development
pilot. Generic classified cursors, Person/ANN-dependent cursors, and general
`/api/v1/discovery/search` remain unavailable. The ordered SQL migrations in
`apps/server/migrations` remain the executable schema source of truth.

## Users

Users have an `admin` or `user` role. The bootstrap account is an administrator. Accounts created by an administrator receive a temporary password and retain `password_reset_required = true` until the user replaces it. Sessions for users awaiting reset can access only their account and password-reset endpoints.

Account deletion is blocked for the current administrator, the final administrator, and users who still own Documents or Persons.

## Permissions

Current permissions are stored in resource-specific join tables with a unique
`(resource_id, user_id)` pair.

```text
document_permissions
- document_id → documents.id
- user_id → users.id
- permission

person_permissions
- person_id → persons.id
- user_id → users.id
- permission
```

Both current permission columns accept `read`, `edit`, `share`, or `own`. Role-scoped Person
permissions and collection-derived permissions described in [domain-model.md](domain-model.md)
are planned and are not present in the current schema.

## Persons and documents

```text
persons
- id (uuid)
- first_name
- last_name
- gender (unspecified | female | male | other)
- date_of_birth
- date_of_death
- portrait_filename (nullable)
- portrait_mime_type (nullable; image/jpeg | image/png | image/webp)
- portrait_object_key (nullable, unique)
- portrait_state (created | pending | available | rejected)
- created_at
- updated_at

documents
- id (uuid)
- title
- document_type (letter | journal; PostgreSQL enum)
- medium (audio | visual)
- document_date (exposed as `date` in the API; January 1 is a storage start, not an inferred day for an explicit year)
- document_date_precision (nullable `day` | `year`, exposed as `date_precision`; null iff no date)
- location
- original_filename
- declared_mime_type
- upload_state (created | pending | uploaded | rejected)
- artifact_processing_state
- transcription_processing_state
- normalization_processing_state
- segmentation_processing_state
- classification_processing_state
- embedding_processing_state
- created_at
- updated_at
```

Migration `000033_document_date_precision` backfills **existing non-null dates as day precision**;
no January 1 date is retroactively interpreted as a whole year. A year-only date
is accepted only from an explicit `YYYY` plus `date_precision: "year"` edit and
stored as January 1 with an explicit year marker. Both date and precision must
be null when undated. This migration has been applied to the existing development
database; other existing databases must apply it before running the updated API.

The schema can represent `audio` or `visual` media, but current document creation accepts
visual documents only. Processing state is the current stage summary. Durable job attempts,
retry state, heartbeats, and errors belong in `jobs` and `job_attempts`; model provenance and
derived outputs belong in their version/run tables.

Ordered originals and generated pages are stored in `artifacts`. Each row has a positive
`page_number`; original rows retain their relative source filename and declared MIME type.
Generated normalized-PDF, continuous-HTML, extracted-text, thumbnail, preview, and transcription-source rows
also carry `attempt_id`. A PDFium-readable PDF has an extracted-text artifact (serialized page-aware spans) and no page preview;
PDF.js reads the original or normalized PDF through a permission-checked artifact endpoint.
Continuous text documents use an attempt-current, permission-checked `continuous_html` artifact
and an extracted-text artifact, without a normalized PDF or page previews.
Their uniqueness includes document, kind, page, and attempt so retries cannot overwrite or promote
another attempt's partial files.

## Jobs and processing attempts

Jobs are durable records even though Asynq/Valkey manages queue delivery and retry scheduling.

```text
jobs
- id (uuid)
- document_id → documents.id
- job_type
- state (queued | dispatching | accepted | running | succeeded | failed | cancelled | timed_out)
- current_attempt_id
- keep_recovered_lines (boolean; default true, controls whether confirmed add-a-line records appear in a new transcription version)
- created_at
- updated_at

job_attempts
- id (uuid)
- job_id → jobs.id
- attempt_number
- worker_id
- state
- dispatched_at
- accepted_at
- started_at
- last_heartbeat_at
- heartbeat_expires_at
- completed_at
- retryable
- error_code
- error_message
- provider_type
- model
- model_version
```

The job ID remains stable across retries. Each retry receives a new attempt ID. Completion and heartbeat requests must identify the current attempt so late requests from an earlier attempt cannot change the state of a newer attempt.

## Transcriptions and spans

Original transcriptions are versioned. A new model run creates a new transcription version and does not overwrite earlier output.

```text
transcription_versions
- id
- document_id
- source_artifact_id
- job_id
- attempt_id (unique)
- method
- provider_type
- model
- model_version
- configuration_version
- expected_span_count
- status
- created_at
- updated_at

document_spans
- id
- transcription_version_id
- ordinal
- reading_order (numeric; presentation and segmentation order)
- recovered_line_id → document_recovered_lines.id (nullable)
- span_type (visual_line | text_block | audio_section)
- original_transcription
- content
- normalized_content
- confidence
- audio_start
- audio_end
- source_geometry
- created_at
- updated_at
```

For machine visual transcription, `content` is initialized from
`original_transcription`; direct edits update reviewed normalized content without overwriting
the machine original. Visual spans may have geometry and page membership; audio spans and
timestamps are schema provisions for future audio support. `ordinal` retains the machine-run
sequence while `reading_order` allows a confirmed recovered line to sit between machine spans.

```text
document_recovered_lines
- id
- document_id
- page_number
- polygon (relative four-corner page coordinates)
- content (user-confirmed text)
- reading_order
- created_by
- created_at
```

Recovered lines remain independent of machine attempts. Each current or later transcription
version materializes them as user-owned `document_spans` with relative polygon geometry. A line
is inserted into the current normalization as reviewed text and causes segmentation to rebuild;
later normalization attempts process the carried-forward line with the rest of the spans.

`document_line_ocr_drafts` holds durable, per-user missing-line OCR selections before review.
It records the source transcription version, page, canonical polygon, attempt-scoped source
object key, queue state (`queued`, `running`, `ready`, `failed`, or `applied`), bounded attempt
count, lease, and optional OCR text. Only the creating editor can list, dismiss, or confirm a
draft. A draft has no effect on document spans until confirmation.

## Pages

Pages are representation and navigation records, not processing boundaries.

```text
pages
- id
- document_id
- page_number

page_spans
- page_id → pages.id
- span_id → document_spans.id
- ordinal_on_page
```

The page-to-span join table avoids relying on mutable line-number ranges.

## Suggestions

Each suggestion has its own ID because a span may contain multiple suggestions at overlapping or adjacent offsets. Machine suggestions and user proposals share the versioned table. Worker resends replace only pending machine suggestions, preserving user proposals.

```text
document_suggestions
- id
- document_id
- normalization_version_id
- span_id
- suggestion_type (transcription_correction | person | relationship | location)
- source (machine | user)
- created_by (nullable when an account is deleted)
- source_offset (machine only)
- source_length (machine only)
- content_offset
- content_length
- original_text
- suggested_text (legacy/single-choice and primary option)
- options (JSON array of up to eight `{text,source}` replacement choices; source is `spellcheck`, `llm`, or `both`; empty for legacy suggestions)
- confidence (machine only)
- state (proposed | accepted | rejected)
- created_at
- reviewed_by
- reviewed_at
```

Machine `source_offset` and `source_length` address the immutable transcription span. User proposals
address selected normalized text only and carry their creator and the active normalization version. The
`content_offset` and `content_length` address its effective normalized text and are rebased after
accepted or custom replacements. Legacy suggestions whose normalized range cannot be mapped
without guessing have null content ranges and are not reviewable until normalization is rerun.

```text
document_span_modifications
- id
- document_id
- normalization_version_id
- span_id
- source_suggestion_id (nullable)
- created_by (nullable)
- action (accepted_suggestion | custom_replacement)
- content_offset
- content_length
- original_content
- replacement_content
- created_at
```

Suggestion review is document-wide, not a private per-user overlay: users with any document access,
including read-only access, can submit pending proposals; only edit or own permission can review.
Rejecting marks a proposal rejected without changing
text. Accepting marks it accepted and applies its suggested text. A custom replacement marks the
proposal rejected and writes an auditable `custom_replacement` row. Effective reviewed text
is stored separately from machine normalization output, and changed text invalidates and queues a
fresh segmentation run.

```text
person_metadata_suggestions
- id
- person_id → persons.id
- field
- proposed_value
- state (proposed | accepted | rejected)
- source (machine | user)
- submitted_by
- model
- model_version
- prompt_version
- confidence
- created_at
- reviewed_by
- reviewed_at
```

`person_metadata_suggestions` is planned and is not present in the current schema.

The public API exposes machine suggestions and supports `reject`, `accept`, or `change` review
actions. A custom change requires replacement text. Only users with edit or own permission may
review; suggestions and effective text are shared across document editors.
Transcription-correction suggestions are restricted to OCR-sourced transcriptions; PDFium- and Tika-sourced
text can still have Person, relationship, and location suggestions.

```text
transcription_reconciliation_conflicts
- id
- document_id → documents.id
- previous_transcription_version_id
- new_transcription_version_id
- previous_span_id
- new_span_id
- conflict_type
- previous_content
- new_content
- resolution (unresolved | applied | dismissed)
- created_at
- resolved_by
- resolved_at
```

`transcription_reconciliation_conflicts` is planned. When reconciliation is implemented, a
new transcription that cannot confidently receive a prior user edit or accepted suggestion
will retain a conflict for review instead of silently discarding the change.

## Document associations and relationships

```text
persons_documents
- document_id → documents.id
- person_id → persons.id
- role (author | mention)
```

The relationship is unique on `(document_id, person_id)`, so a document may
have zero or more authors and zero or more mentioned Persons. The same Person
cannot be both an author and a mention on one document.

```text
person_person_relationships
- id
- relationship_group_id
- from_person_id → persons.id
- to_person_id → persons.id
- relationship
- inverse_relationship
```

Person-to-person relationships are directional. When the relationship is symmetric or has a meaningful inverse, the reverse row is stored as part of the same transaction and linked by `relationship_group_id`. For example, a `parent` row is paired with a `child` row whose person columns are reversed.

The relationship value is constrained by the `person_relationship_type` PostgreSQL enum and
mirrored by the controlled list in the application. Gendered reciprocal values are selected from
the related Person's gender where available; otherwise the paired row uses an explicit
gender-neutral value such as `child`, `sibling`, or `spouse`. The relationship vocabulary in
`query-prompt.md` is proposed search-parser material and must be reconciled with this enum before
that prompt is used.

`user_person_relationships` stores one optional relationship per `(user_id, person_id)`,
from the signed-in user's perspective (for example, `brother` means this Person is my
brother). The optional value can be set when creating a Person. It is private to that
user and does not create a reciprocal Person-to-Person relationship. The user
may also edit or clear it in the Person viewer. `user_self_persons` (migration
000032) stores at most one explicit, private `(user_id, person_id)` designation
of "me"; the chosen Person must be accessible at selection time and on every
read. It is not a `self` relationship term or a document identity grant. One
confirmed directed edge from that accessible self Person to an accessible
related Person appears as a separate, read-only derived relationship to the
user. Neither the direct value nor the graph edge is overwritten on inference;
conflicts are displayed rather than auto-resolved. Revoking either Person's
permission or removing the edge suppresses the derived value. Search parsing
of phrases like “my brother” remains future work.

`person_aliases` stores user-scoped names learned when a reviewer explicitly links a
Person suggestion to an accessible Person. The suggested name is saved if it differs
from the Person's first, last, and full name; repeat reviews are idempotent. Other
users do not inherit the alias. Alias matches appear as candidates in future Person
suggestion pickers and in the Person library's name search; ambiguous names never
silently resolve to one Person.

## Discovery review drafts (Phase 1; preview-gated)

`discovery_review_drafts` stores one user-owned `discovery-review-assembly-v3`
JSON review input per opaque UUID with `user_id` (cascades when the user is
deleted), `assembly_version` and creation time. A bounded, owner-scoped keyset list
selects only draft IDs and timestamps, never this private payload. The payload can contain the
user's query, selected Person names and IDs, explicit eight-category decisions,
and user-edited criteria. It is **untrusted private data**, not a saved search,
not a document match, and never a grant. The Go API requires the owner on
read/delete and revalidates all stored fields, current taxonomy labels, and
current permission for every Person name/ID **before** returning the payload.
Revocation or an incompatible old version yields a safe conflict without
revealing the stored query or identity; deletion remains possible. The saved
UTC reference date is frozen across reopening. No background worker or hosted
provider receives these drafts, and no Discovery retrieval route consumes them.

## Normalization and segmentation

Normalization and segmentation are attempt-scoped, versioned derived data.

```text
normalization_versions
- id
- document_id → documents.id
- transcription_version_id → transcription_versions.id
- job_id → jobs.id
- attempt_id → job_attempts.id (unique)
- provider_type
- model
- model_version
- configuration_version
- prompt_version
- expected_span_count
- status (processing | succeeded | failed)
- created_at
- updated_at

span_normalizations
- normalization_version_id → normalization_versions.id
- span_id → document_spans.id
- normalized_content
- reviewed_content (nullable effective text after user review; machine value remains immutable)
- created_at
- updated_at

segmentation_runs
- id
- document_id → documents.id
- normalization_version_id → normalization_versions.id
- job_id → jobs.id
- attempt_id → job_attempts.id (unique)
- configuration_version
- target_token_count
- overlap_token_count
- expected_segment_count
- status (processing | succeeded | failed | stale)
- created_at
- updated_at

document_segments
- id
- segmentation_run_id → segmentation_runs.id
- ordinal
- first_span_id → document_spans.id
- last_span_id → document_spans.id
- content
- estimated_token_count
- created_at
```

Successful normalization also copies the active normalized value to
`document_spans.normalized_content` for the current transcription response. Segmentation always
reads the successful versioned `span_normalizations`, not an unversioned mixture of spans.

## Collections

**Planned.** The following tables are not implemented yet.

```text
collections
- id (uuid)
- name
- created_at
- updated_at

collection_membership
- collection_id → collections.id
- document_id → documents.id
```

Membership should be unique per collection and document. Collection permissions dynamically grant document access according to the collection permission scope; membership changes therefore change inherited access immediately.

## Embeddings and summaries

Segment embedding generation and persistence are implemented; summaries and summary embeddings
remain planned. Segments are generated from normalized transcription and reference stable segment
IDs within a segmentation run.

```text
embedding_runs
- id, document_id, segmentation_run_id, job_id, attempt_id
- provider_type, model, model_version, configuration_version, embedding_space_id
- dimensions, metric (cosine), expected_segment_count, status

segment_embeddings
- id, embedding_run_id, segment_id, content_sha256, dimensions, embedding, is_current
- created_at
```

Embeddings are versioned by run and tied to a source segmentation. Content hashes and dimensions
are validated before writes; superseded vectors remain historical and are not silently reused.
Partial HNSW cosine indexes cover 768-, 1024-, and 1536-dimensional cosine vectors. Semantic
retrieval selects only the latest eligible normalization/segmentation and matching successful
embedding profile, including the operator-managed embedding-space identity, with document permission enforced inside candidate SQL. Migration 000039 backfills existing runs with a deterministic legacy provider/model ID; explicit YAML `space_id` values are persisted on new runs and must match exactly for semantic and Discovery context retrieval.

Planned summary records will retain model, prompt version, source revision, and confidence. If the
normalized transcription changes, dependent summaries must be regenerated.

## Segment classification

Classification is versioned by run and references the exact segmentation run and job attempt.
The controlled taxonomies are application data; persisted labels and scores are JSON values so
historical results remain readable when catalogs change.

```text
classification_runs
- id, document_id, segmentation_run_id, job_id, attempt_id (unique)
- provider_type, model, model_version
- emotion_taxonomy_version, theme_taxonomy_version, configuration_version
- base_threshold, theme_threshold, taxonomy_manifest (migration 000040)
- expected_segment_count
- status (processing | succeeded | failed)
- created_at, updated_at

segment_classifications
- id, classification_run_id, segment_id
- content_sha256
- base_emotions, base_scores
- secondary_emotion, secondary_bases, secondary_scores (nullable legacy column; migration 000041)
- themes, theme_scores
- created_at
```

Each run retains segment-level base emotion scores, the selected nuanced/secondary emotion,
its parent bases, the bounded scores for every eligible secondary candidate, selected themes,
evaluated theme scores, provider/model provenance, thresholds, taxonomy versions, and the source
segmentation identity. `secondary_scores` is nullable: SQL NULL means a legacy row whose candidate
scores were never persisted; `{}` is a genuine new assessment with no eligible candidates. Never
backfill NULL from the selected winner. The run-level `taxonomy_manifest` records the canonical
configuration hash, emotion/theme catalog keys and per-label definition hashes, plus a `complete`
set for keys scored on every segment. New secondary-label completeness is derived only from the
persisted candidate scores across the full expected run. `neutral` is not a scored candidate; its
fallback is complete only when every segment has a persisted, valid map for its eligible candidates.
Discovery may call a miss a nonmatch only if every requested key is in that complete set; otherwise
its status is unknown. Same-key positive evidence remains compatible across definition revisions;
manifest hashes preserve provenance. Migration 000040 added the manifest and backfilled coverage
derivable from historical base/theme maps. Migration 000041 adds nullable secondary-score storage
and repairs `complete.emotions` to retain only coverage established by persisted base score maps.
Historical selected secondary labels and definition identities are unchanged, but missing legacy
candidate scores cannot be reconstructed, so historical secondary absences—including neutral—remain
unknown. Neither migration has been applied to an existing database. Classification can be retried
independently of embeddings; older runs are retained. Taxonomy changes never trigger automatic
reclassification.
