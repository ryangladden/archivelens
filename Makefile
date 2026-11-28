.PHONY: server-test server-run web-check web-run migrate-initial migrate-transcription migrate-document-types migrate-document-type-enum migrate-transcription-attempts migrate-persons migrate-person-portrait-webp migrate-optional-person-portraits migrate-user-management migrate-person-gender-relationships migrate-remove-nonbinary-person-gender migrate-normalization-segmentation migrate-multi-page-documents migrate-normalized-pdf-artifact migrate-tika-text-artifact migrate-continuous-html-artifact migrate-reviewable-document-suggestions migrate-user-document-suggestions migrate-recovered-document-lines migrate-line-ocr-drafts migrate-retranscription-line-policy migrate-suggestion-options migrate-segment-classification migrate-person-suggestion-references migrate-segment-embeddings migrate-embedding-metric migrate-segment-embedding-hnsw migrate-active-segment-embeddings migrate-bge-m3-hnsw migrate-person-user-context migrate-discovery-review-drafts migrate-user-self-person migrate-document-date-precision migrate-discovery-result-windows migrate-discovery-classified-window-refs migrate-discovery-classified-excerpt-witness migrate-discovery-classified-rank-witness migrate-discovery-taxonomy-mapping-seal migrate-embedding-space-identity migrate-classification-taxonomy-manifest migrate-secondary-classification-scores migrate-up reembed-bge-m3-existing resegment-existing-documents create-user dev-up dev-api dev-app dev-up-nvidia dev-down dev-logs

COMPOSE ?= docker compose
DATABASE_URL ?= postgres://archivelens:archivelens-dev-password@localhost:5432/archivelens

server-test:
	cd apps/server && go test ./...

server-run:
	cd apps/server && go run ./cmd/archivelens

web-check:
	cd apps/web && npm run check && npm run build

web-run:
	cd apps/web && npm run dev

migrate-initial:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000001_initial_slice.up.sql

migrate-transcription:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000002_transcription.up.sql

migrate-document-types:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000003_document_types.up.sql

migrate-document-type-enum:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000004_document_type_enum.up.sql

migrate-transcription-attempts:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000005_transcription_attempts.up.sql

migrate-persons:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000006_persons.up.sql

migrate-person-portrait-webp:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000007_person_portrait_webp.up.sql

migrate-optional-person-portraits:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000008_optional_person_portraits.up.sql

migrate-user-management:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000009_user_management.up.sql

migrate-person-gender-relationships:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000010_person_gender_relationships.up.sql

migrate-remove-nonbinary-person-gender:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000011_remove_nonbinary_person_gender.up.sql

migrate-normalization-segmentation:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000012_normalization_segmentation.up.sql

migrate-multi-page-documents:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000013_multi_page_documents.up.sql

migrate-normalized-pdf-artifact:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000014_normalized_pdf_artifact.up.sql

migrate-tika-text-artifact:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000015_tika_text_artifact.up.sql

migrate-continuous-html-artifact:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000016_continuous_html_artifact.up.sql

migrate-reviewable-document-suggestions:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000017_reviewable_document_suggestions.up.sql

migrate-user-document-suggestions:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000018_user_document_suggestions.up.sql

migrate-recovered-document-lines:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000019_recovered_document_lines.up.sql

migrate-line-ocr-drafts:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000020_line_ocr_drafts.up.sql

migrate-retranscription-line-policy:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000021_retranscription_line_policy.up.sql

migrate-suggestion-options:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000022_suggestion_options.up.sql

migrate-segment-classification:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000023_segment_classification.up.sql

migrate-person-suggestion-references:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000024_person_suggestion_references.up.sql

migrate-segment-embeddings:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000025_segment_embeddings.up.sql

migrate-embedding-metric:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000026_embedding_metric.up.sql

migrate-segment-embedding-hnsw:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000027_segment_embedding_hnsw.up.sql

migrate-active-segment-embeddings:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000028_active_segment_embeddings.up.sql

migrate-bge-m3-hnsw:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000029_bge_m3_hnsw.up.sql

migrate-person-user-context:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000030_person_user_context.up.sql

migrate-discovery-review-drafts:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000031_discovery_review_drafts.up.sql

reembed-bge-m3-existing:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/scripts/requeue_bge_m3_embeddings.sql

resegment-existing-documents:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/scripts/resegment_existing_documents.sql

migrate-user-self-person:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000032_user_self_person.up.sql

migrate-document-date-precision:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000033_document_date_precision.up.sql

migrate-discovery-result-windows:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000034_discovery_result_windows.up.sql

migrate-discovery-classified-window-refs:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000035_discovery_classified_window_refs.up.sql

migrate-discovery-classified-excerpt-witness:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000036_discovery_classified_excerpt_witness.up.sql

migrate-discovery-classified-rank-witness:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000037_discovery_classified_rank_witness.up.sql

migrate-discovery-taxonomy-mapping-seal:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000038_discovery_taxonomy_mapping_seal.up.sql

migrate-embedding-space-identity:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000039_embedding_space_identity.up.sql

migrate-classification-taxonomy-manifest:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000040_classification_taxonomy_manifest.up.sql

migrate-secondary-classification-scores:
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f apps/server/migrations/000041_secondary_classification_scores.up.sql

migrate-up: migrate-initial migrate-transcription migrate-document-types migrate-document-type-enum migrate-transcription-attempts migrate-persons migrate-person-portrait-webp migrate-optional-person-portraits migrate-user-management migrate-person-gender-relationships migrate-remove-nonbinary-person-gender migrate-normalization-segmentation migrate-multi-page-documents migrate-normalized-pdf-artifact migrate-tika-text-artifact migrate-continuous-html-artifact migrate-reviewable-document-suggestions migrate-user-document-suggestions migrate-recovered-document-lines migrate-line-ocr-drafts migrate-retranscription-line-policy migrate-suggestion-options migrate-segment-classification migrate-person-suggestion-references migrate-segment-embeddings migrate-embedding-metric migrate-segment-embedding-hnsw migrate-active-segment-embeddings migrate-bge-m3-hnsw migrate-person-user-context migrate-discovery-review-drafts migrate-user-self-person migrate-document-date-precision migrate-discovery-result-windows migrate-discovery-classified-window-refs migrate-discovery-classified-excerpt-witness migrate-discovery-classified-rank-witness migrate-discovery-taxonomy-mapping-seal migrate-embedding-space-identity migrate-classification-taxonomy-manifest migrate-secondary-classification-scores

create-user:
	cd apps/server && go run ./cmd/archivelens-user $(ARGS)

dev-up:
	$(COMPOSE) -f deploy/compose.dev.yaml up -d

dev-api:
	$(COMPOSE) -f deploy/compose.dev.yaml --profile app up -d --build

dev-app:
	$(COMPOSE) -f deploy/compose.dev.yaml --profile web up -d --build

dev-up-nvidia:
	$(COMPOSE) -f deploy/compose.dev.yaml -f deploy/compose.dev.nvidia.yaml --profile web up -d --build

dev-down:
	$(COMPOSE) -f deploy/compose.dev.yaml down

dev-logs:
	$(COMPOSE) -f deploy/compose.dev.yaml logs -f
