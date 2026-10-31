# Domain model

This document defines the concepts that should remain stable across the API, database, workers, and UI.

## Resources

### Users and authentication

A user profile is separate from authentication credentials. Password authentication and
cookie-backed sessions are currently implemented. The first account is an administrator;
accounts created by an administrator must change their temporary password at the next login.
Passkeys and OIDC are planned authentication methods.

### Documents

A document has a stable UUID, source metadata, an owner, and one or more derived artifacts.
The current workflow supports image sets, PDFs, and supported typed documents. The schema reserves
audio media for future support. Documents may have:

- zero or more authors;
- zero or more mentioned Persons;
- zero or more collections (planned);
- zero or more tags and user-created annotations (planned).

The current workflow derives thumbnails, page previews, transcription sources or PDFium/continuous-text
artifacts, visual-line or text-block spans, normalized spans, suggestions, and overlapping segments.
PDFium-readable PDFs are viewed through PDF.js. Segment classification and versioned embeddings are
persisted, and semantic retrieval uses permission-constrained HNSW. Summaries remain planned. Audio
media is reserved in the schema but is not accepted by the current upload workflow.

### Transcription versions

Transcriptions are versioned and the original output of each processing run is retained. A transcription version records the source artifact, transcription method and model version, configuration or prompt version, creation time, and processing status. New models create new versions rather than overwriting previous output.

Spans belong to a transcription version. `visual_line` spans have OCR geometry, while
`text_block` spans contain PDFium-extracted PDF or continuous-text body text, with PDFium spans carrying visual
geometry. The document identifies which version is active for processing and display. Editors
and owners can directly update normalized OCR text; any user with document access can submit a
pending correction. Machine transcription and normalization remain as provenance. Confirmed
missing OCR lines are retained as user-owned spans and carried into later transcription versions.
Other edits and proposals are not automatically reconciled to a later normalization version.

### Persons and relationships

Persons are separate from user accounts. A Person may be represented in the archive without having an account. Relationships connect arbitrary Persons and should be first-class resources rather than columns embedded in a Person record.

Document associations use one of two roles: `author` or `mention`. A document may have
multiple authors and multiple mentioned Persons, but a Person can have only one role on a
given document. A recipient, coauthor, or other contextual association is represented as a
mention for now; the person-to-person relationship model remains available for describing
that context.

### Suggestions

Suggestions may be produced by normalization or submitted by a user. They identify the
document, normalization version, span, type, text range where applicable, proposal, provenance,
and review state (`proposed`, `accepted`, or `rejected`). Rejecting a suggestion leaves text
unchanged. Accepting or customizing a transcription correction writes an auditable span
modification against effective normalized text, rebases other suggestion ranges, and queues
segmentation. Machine output remains unchanged. OCR transcription corrections are reviewable and may be rejected, accepted, or replaced by an
editor. Person and relationship suggestions can be explicitly accepted to link accessible Persons
or create author-specific relationships. Location suggestions remain informational; Person metadata
suggestions are not implemented.

## Authorization and sharing

Access is currently granted directly per Document and Person. A reference to a related
resource does not grant access to that resource. Collection permissions are planned.

Permission values are stored as one grant per resource and user. The exact allowed actions are
checked by each API operation; in particular, proposing a document suggestion requires read
access, while changing transcription text or reviewing a suggestion requires `edit` or `own`.
Some metadata and association updates also accept `share`. See [API design](api-design.md) for
the current operation-specific behavior.

Current creation assigns one owner grant to each Document or Person. Public sharing and
ownership-transfer APIs are planned. When transfer is implemented, it must preserve exactly one
effective owner and authorize the operation from the current owner.

### Document permissions

The schema currently supports `read`, `edit`, `share`, and `own`; API authorization checks are
performed against the protected resource. Current document actions include:

- **Read** allows viewing the document and submitting a pending transcription correction.
- **Edit** allows updating transcription text and reviewing transcription suggestions.
- **Share** is accepted by document metadata and Person-association updates; collaborator
  management is not implemented.
- **Own** includes the document's current edit and metadata actions.

Document edit does not automatically grant edit access to associated Persons. A user who can view a document may see a limited reference to an associated Person, such as the Person's ID and name, without access to that Person's metadata or other documents.

Transcription suggestion submission/review and Person/relationship suggestion acceptance are
implemented. Location suggestions remain informational; user proposals for document date or
location are planned.

### Person permissions

The current Person permission values are `read`, `edit`, `share`, and `own`. These permissions
control the Person record itself. Document access remains independently authorized even when
the Person is associated with a document.

The following role-scoped Person/document capabilities are planned and are not yet present in
the schema or API:

The planned Person permission capabilities are:

- `own_person` — all person permissions and ownership operations.
- `read_person_metadata` — read the person's metadata.
- `write_person_metadata` — update the person's metadata.
- `read_person_documents_author` — read document metadata for documents where the person is an author.
- `read_person_documents_mentioned` — read document metadata for documents where the person is mentioned.
- `read_person_documents_either` — read document metadata for documents where the person is an author or mentioned.
- `write_person_read_documents_author` — write the person metadata and read author documents.
- `write_person_read_documents_mentioned` — write the person metadata and read mentioned documents.
- `write_person_read_documents_either` — write the person metadata and read author or mentioned documents.
- `write_person_write_documents_author` — write the person metadata and write documents where the person is an author.
- `write_person_write_documents_mentioned` — write the person metadata and write documents where the person is mentioned.
- `write_person_write_documents_either` — write the person metadata and write documents where the person is an author or mentioned.

When implemented, the combined capabilities will include the implied lower-level capabilities.
Person document access will remain limited to documents matching the permitted role; it must
not expose unrelated documents associated with the Person.

Planned Person metadata suggestions will not modify the Person directly; write permission will
be required to accept, reject, or apply them.

### Collection permissions

**Planned.** Collections and collection-derived permissions are not implemented yet.

Collections are dynamic. Sharing a collection grants access to documents through the collection, and changes to membership or permissions take effect for all collaborators immediately.

The collection permission scopes are:

- **Collection read** — view the collection and its documents; this implies document read.
- **Collection write** — add or remove documents from the collection, without editing document contents.
- **Document write** — edit documents reached through the collection, without changing collection membership.
- **Document suggestion** — submit change suggestions for documents reached through the collection; this is included by document read.
- **Document-collection write** — edit documents and add or remove documents from the collection.
- **Collection share** — share the collection and grant permissions up to the sharer's own effective permissions.

Collection read and document read are inherited by documents in the collection. Direct document grants and collection-derived grants are combined. Removing a document from a collection removes only the access inherited from that collection; direct access and access inherited from other collections remain.

Collection sharing does not grant access to Persons associated with its documents. It follows the same limited-reference rule as direct document sharing.

The underlying authorization model should represent collection and document capabilities independently. `document-collection write` is the combined behavior of document write and collection write, rather than a separate privilege that cannot be decomposed.

The complete relational schema is described in [data-model.md](data-model.md).

## Text hierarchy

- **Page** represents a user-facing page or visual unit. Pages are for representation and navigation, not processing boundaries.
- **Span** is the smallest transcribed unit. Current spans are visual lines with content,
  optional normalized text, source location, and confidence. Audio sections, timestamps, and
  user-edit behavior are reserved for future functionality.
- **Window segment** is an overlapping group of complete spans. Classification and embeddings consume versioned segments; summaries remain planned.
- **Full text** is a planned user-facing aggregate representation.

Spans should have stable IDs. Segments should reference their first and last span IDs rather than relying only on document-relative positions. Audio navigation initially uses span-level start and end timestamps rather than word-level timestamps.

Window segments are generated from a successful normalized transcription. Their embeddings and classifications identify the segmentation run and source normalization revision; summaries remain a planned consumer.

Emotion classification is single-choice per classification target. Theme classification is multi-label, so a segment may have several active themes. Both results should retain model, prompt, taxonomy, confidence, and source-revision metadata.

## Lifecycle

The current schema exposes upload state and independent stage summaries for artifacts,
transcription, normalization, segmentation, classification, and embeddings. Implemented stages use
`not_started`, `queued`, `processing`, `succeeded`, and `failed` as applicable. Detailed queue
and attempt states remain in `jobs` and `job_attempts`.

The following aggregate lifecycle is a planned user-facing projection rather than a persisted
current enum:

`created → uploaded → artifacts_ready → transcribed → normalized → segmented → enriched → indexed`

Implemented stage summaries may enter `failed`; durable jobs may also be `cancelled` or
`timed_out`. Individual derived operations are retryable without replacing the source document
or earlier attempt-scoped output.
