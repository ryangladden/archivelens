package documents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
	platformstorage "github.com/ryangladden/archivelens/apps/server/internal/platform/storage"
)

type PostgresStore struct {
	db *pgxpool.Pool
}

func NewPostgresStore(db *pgxpool.Pool) *PostgresStore { return &PostgresStore{db: db} }

func (s *PostgresStore) Create(ctx context.Context, ownerID uuid.UUID, input CreateInput) (Document, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Document{}, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)

	document := Document{ID: uuid.New()}
	err = tx.QueryRow(ctx, `
		INSERT INTO documents (
			id, title, document_type, medium, document_date, document_date_precision, location,
			original_filename, declared_mime_type
		) VALUES ($1,$2,$3,$4,$5,CASE WHEN $5::date IS NULL THEN NULL ELSE 'day' END,$6,$7,$8)
		RETURNING id, title, document_type, medium, document_date, coalesce(document_date_precision,''), location,
			original_filename, declared_mime_type, upload_state,
			artifact_processing_state, transcription_processing_state,
			normalization_processing_state, segmentation_processing_state,
			classification_processing_state, embedding_processing_state, created_at, updated_at`,
		document.ID, input.Title, input.DocumentType, input.Medium, input.Date,
		input.Location, input.OriginalFilename, input.DeclaredMIMEType,
	).Scan(documentScan(&document)...)
	if err != nil {
		return Document{}, diagnostics.At(err)
	}
	for index, source := range input.Sources {
		extension := strings.ToLower(filepath.Ext(source.Filename))
		key := fmt.Sprintf("documents/%s/original/%04d%s", document.ID, index+1, extension)
		_, err = tx.Exec(ctx, `INSERT INTO artifacts
			(id,document_id,kind,object_key,state,page_number,source_filename,declared_mime_type)
			VALUES ($1,$2,'original',$3,'pending',$4,$5,$6)`, uuid.New(), document.ID, key, index+1, source.Filename, source.DeclaredMIMEType)
		if err != nil {
			return Document{}, diagnostics.At(err)
		}
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO document_permissions (document_id, user_id, permission)
		VALUES ($1, $2, 'own')`, document.ID, ownerID)
	if err != nil {
		return Document{}, diagnostics.At(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Document{}, diagnostics.At(err)
	}
	return document, nil
}

func (s *PostgresStore) List(ctx context.Context, userID uuid.UUID, limit, offset int) ([]Document, int, error) {
	var total int
	if err := s.db.QueryRow(ctx, `
		SELECT count(*) FROM document_permissions WHERE user_id = $1`, userID).Scan(&total); err != nil {
		return nil, 0, diagnostics.At(err)
	}
	rows, err := s.db.Query(ctx, `
		SELECT d.id, d.title, d.document_type, d.medium, d.document_date, coalesce(d.document_date_precision,''), d.location,
			d.original_filename, d.declared_mime_type, d.upload_state,
			d.artifact_processing_state, d.transcription_processing_state,
			d.normalization_processing_state, d.segmentation_processing_state,
			d.classification_processing_state, d.embedding_processing_state, d.created_at, d.updated_at
		FROM documents d
		JOIN document_permissions p ON p.document_id = d.id
		WHERE p.user_id = $1
		ORDER BY d.created_at DESC, d.id
		LIMIT $2 OFFSET $3`, userID, limit, offset)
	if err != nil {
		return nil, 0, diagnostics.At(err)
	}
	defer rows.Close()
	documents := make([]Document, 0, limit)
	for rows.Next() {
		var document Document
		if err := rows.Scan(documentScan(&document)...); err != nil {
			return nil, 0, diagnostics.At(err)
		}
		documents = append(documents, document)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, diagnostics.At(err)
	}
	if err := s.loadAuthors(ctx, userID, documents); err != nil {
		return nil, 0, diagnostics.At(err)
	}
	return documents, total, nil
}

const exactSearchMatches = `
	WITH latest_normalizations AS (
		SELECT DISTINCT ON (document_id) id, document_id
		FROM normalization_versions
		WHERE status='succeeded'
		ORDER BY document_id, updated_at DESC, id DESC
	), candidates AS (
		SELECT d.id AS document_id, d.title, span.id AS span_id, span.ordinal,
			COALESCE(page.page_number,1) AS page_number, text.content,
			regexp_instr(lower(text.content),$2) AS exact_position,
			CASE WHEN $4 AND char_length($3)>=4 THEN word_similarity(lower($3),lower(text.content)) ELSE 0 END AS fuzzy_score, d.created_at
		FROM document_permissions access
		JOIN documents d ON d.id=access.document_id
		JOIN latest_normalizations latest ON latest.document_id=d.id
		JOIN span_normalizations normalized ON normalized.normalization_version_id=latest.id
		JOIN document_spans span ON span.id=normalized.span_id
		CROSS JOIN LATERAL (SELECT COALESCE(normalized.reviewed_content,normalized.normalized_content) AS content) text
		LEFT JOIN LATERAL (
			SELECT min(p.page_number) AS page_number
			FROM page_spans page_span JOIN pages p ON p.id=page_span.page_id
			WHERE page_span.span_id=span.id
		) page ON true
		WHERE access.user_id=$1
	), matches AS (
		SELECT document_id,title,span_id,ordinal,page_number,content,created_at,
			CASE WHEN exact_position>0 THEN 'exact' ELSE 'fuzzy' END AS match_type,
			CASE WHEN exact_position>0 THEN exact_position-1 ELSE 0 END AS match_offset,
			CASE WHEN exact_position>0 THEN 1.0 ELSE fuzzy_score END AS similarity
		FROM candidates
		WHERE exact_position>0 OR ($4 AND char_length($3)>=4 AND fuzzy_score>=0.4)
	)
`

func exactWordPattern(query string) string {
	quoted := regexp.QuoteMeta(strings.ToLower(query))
	runes := []rune(query)
	if len(runes) > 0 && (unicode.IsLetter(runes[0]) || unicode.IsNumber(runes[0]) || runes[0] == '_') {
		quoted = `\m` + quoted
	}
	if len(runes) > 0 && (unicode.IsLetter(runes[len(runes)-1]) || unicode.IsNumber(runes[len(runes)-1]) || runes[len(runes)-1] == '_') {
		quoted += `\M`
	}
	return quoted
}

func (s *PostgresStore) Search(ctx context.Context, userID uuid.UUID, query string, fuzzy bool, limit, offset int) ([]SearchResult, int, error) {
	pattern := exactWordPattern(query)
	var total int
	if err := s.db.QueryRow(ctx, exactSearchMatches+` SELECT count(*) FROM matches`, userID, pattern, query, fuzzy).Scan(&total); err != nil {
		return nil, 0, diagnostics.At(err)
	}
	rows, err := s.db.Query(ctx, exactSearchMatches+`
		SELECT document_id,title,span_id,page_number,
			CASE WHEN match_type='exact' THEN substring(content FROM GREATEST(match_offset-50,0)+1 FOR char_length($3)+100) ELSE content END,match_offset,
			CASE WHEN match_type='exact' THEN match_offset-GREATEST(match_offset-50,0) ELSE 0 END,
			match_type,similarity
		FROM matches
		ORDER BY CASE WHEN match_type='exact' THEN 0 ELSE 1 END,similarity DESC,created_at DESC,page_number,ordinal,document_id,span_id
		LIMIT $5 OFFSET $6`, userID, pattern, query, fuzzy, limit, offset)
	if err != nil {
		return nil, 0, diagnostics.At(err)
	}
	defer rows.Close()
	results := make([]SearchResult, 0, limit)
	for rows.Next() {
		var result SearchResult
		if err := rows.Scan(&result.DocumentID, &result.Title, &result.SpanID, &result.PageNumber, &result.Snippet, &result.MatchOffset, &result.SnippetMatchOffset, &result.MatchType, &result.Similarity); err != nil {
			return nil, 0, diagnostics.At(err)
		}
		results = append(results, result)
	}
	return results, total, diagnostics.At(rows.Err())
}

func (s *PostgresStore) SemanticSearch(ctx context.Context, userID uuid.UUID, embedding QueryEmbedding, limit int) ([]SearchResult, error) {
	var vectorType string
	switch embedding.Dimensions {
	case 768:
		vectorType = "vector(768)"
	case 1024:
		vectorType = "vector(1024)"
	case 1536:
		vectorType = "vector(1536)"
	default:
		return nil, ErrSemanticSearchUnavailable
	}
	vector := pgQueryVectorLiteral(embedding.Embedding)
	candidateLimit := limit * 5
	if candidateLimit > 100 {
		candidateLimit = 100
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SET LOCAL hnsw.ef_search = '100'`); err != nil {
		return nil, diagnostics.At(err)
	}
	if _, err := tx.Exec(ctx, `SET LOCAL hnsw.iterative_scan = 'strict_order'`); err != nil {
		return nil, diagnostics.At(err)
	}
	query := fmt.Sprintf(`
		WITH candidates AS MATERIALIZED (
			SELECT e.id,1-((e.embedding::%[1]s) <=> $7::%[1]s) AS similarity
			FROM segment_embeddings e
			WHERE e.dimensions=$6 AND e.is_current AND EXISTS (
				SELECT 1
				FROM embedding_runs run
				JOIN segmentation_runs segmentation ON segmentation.id=run.segmentation_run_id AND segmentation.status='succeeded'
				JOIN documents document ON document.id=run.document_id
				JOIN document_permissions access ON access.document_id=document.id AND access.user_id=$1
				WHERE run.id=e.embedding_run_id AND run.status='succeeded'
					AND run.provider_type=$2 AND run.model=$3 AND run.model_version=$4
					AND run.configuration_version=$5 AND run.dimensions=$6 AND run.metric='cosine'
					AND run.embedding_space_id=$10
					AND segmentation.id=(
						SELECT latest.id FROM segmentation_runs latest
						WHERE latest.document_id=document.id AND latest.status='succeeded'
							AND latest.normalization_version_id=(
								SELECT normalized.id FROM normalization_versions normalized
								WHERE normalized.document_id=document.id AND normalized.status='succeeded'
								ORDER BY normalized.updated_at DESC,normalized.id DESC LIMIT 1
							)
						ORDER BY latest.updated_at DESC,latest.id DESC LIMIT 1
					)
			)
			ORDER BY (e.embedding::%[1]s) <=> $7::%[1]s
			LIMIT $8
		)
		SELECT seg.id,document.id,document.title,seg.first_span_id,COALESCE(page.page_number,1),seg.content,candidates.similarity
		FROM candidates
		JOIN segment_embeddings e ON e.id=candidates.id
		JOIN embedding_runs run ON run.id=e.embedding_run_id AND run.status='succeeded'
		JOIN segmentation_runs segmentation ON segmentation.id=run.segmentation_run_id AND segmentation.status='succeeded'
		JOIN documents document ON document.id=run.document_id
		JOIN document_permissions access ON access.document_id=document.id AND access.user_id=$1
		JOIN document_segments seg ON seg.id=e.segment_id AND seg.segmentation_run_id=segmentation.id
		LEFT JOIN LATERAL (
			SELECT min(p.page_number) AS page_number
			FROM page_spans ps JOIN pages p ON p.id=ps.page_id
			WHERE ps.span_id=seg.first_span_id
		) page ON true
		ORDER BY candidates.similarity DESC,document.id,seg.id
		LIMIT $9`, vectorType)
	rows, err := tx.Query(ctx, query, userID, embedding.ProviderType, embedding.Model, embedding.ModelVersion,
		embedding.ConfigurationVersion, embedding.Dimensions, vector, candidateLimit, limit, embedding.EmbeddingSpaceID)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	defer rows.Close()
	results := make([]SearchResult, 0, limit)
	for rows.Next() {
		var result SearchResult
		var segmentID uuid.UUID
		if err := rows.Scan(&segmentID, &result.DocumentID, &result.Title, &result.SpanID, &result.PageNumber, &result.Snippet, &result.Similarity); err != nil {
			return nil, diagnostics.At(err)
		}
		result.SegmentID = &segmentID
		result.MatchType = "semantic"
		results = append(results, result)
	}
	if err := rows.Err(); err != nil {
		return nil, diagnostics.At(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, diagnostics.At(err)
	}
	return results, nil
}

func pgQueryVectorLiteral(values []float64) string {
	var builder strings.Builder
	builder.Grow(len(values) * 8)
	builder.WriteByte('[')
	for index, value := range values {
		if index > 0 {
			builder.WriteByte(',')
		}
		builder.WriteString(strconv.FormatFloat(value, 'g', 9, 64))
	}
	builder.WriteByte(']')
	return builder.String()
}

func (s *PostgresStore) loadAuthors(ctx context.Context, userID uuid.UUID, documents []Document) error {
	if len(documents) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(documents))
	byID := make(map[uuid.UUID]*Document, len(documents))
	for index := range documents {
		documents[index].Authors = []DocumentAuthor{}
		ids[index] = documents[index].ID
		byID[documents[index].ID] = &documents[index]
	}
	rows, err := s.db.Query(ctx, `
		SELECT association.document_id, person.id, person.first_name, person.last_name, person.portrait_state
		FROM persons_documents association
		JOIN persons person ON person.id=association.person_id
		JOIN person_permissions access ON access.person_id=person.id AND access.user_id=$1
		WHERE association.document_id=ANY($2) AND association.role='author'
		ORDER BY association.document_id, association.created_at, person.id`, userID, ids)
	if err != nil {
		return diagnostics.At(err)
	}
	defer rows.Close()
	for rows.Next() {
		var documentID uuid.UUID
		var author DocumentAuthor
		if err := rows.Scan(&documentID, &author.ID, &author.FirstName, &author.LastName, &author.PortraitState); err != nil {
			return diagnostics.At(err)
		}
		if document := byID[documentID]; document != nil {
			document.Authors = append(document.Authors, author)
		}
	}
	return diagnostics.At(rows.Err())
}

func (s *PostgresStore) Get(ctx context.Context, userID, documentID uuid.UUID) (Document, error) {
	var document Document
	err := s.db.QueryRow(ctx, `
		SELECT d.id, d.title, d.document_type, d.medium, d.document_date, coalesce(d.document_date_precision,''), d.location,
			d.original_filename, d.declared_mime_type, d.upload_state,
			d.artifact_processing_state, d.transcription_processing_state,
			d.normalization_processing_state, d.segmentation_processing_state,
			d.classification_processing_state, d.embedding_processing_state, d.created_at, d.updated_at, p.permission
		FROM documents d
		JOIN document_permissions p ON p.document_id = d.id
		WHERE d.id = $1 AND p.user_id = $2`, documentID, userID,
	).Scan(append(documentScan(&document), &document.Permission)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return Document{}, ErrNotFound
	}
	if err != nil {
		return Document{}, diagnostics.At(err)
	}
	document.Persons = []DocumentPerson{}
	rows, err := s.db.Query(ctx, `
		SELECT person.id, person.first_name, person.last_name, person.portrait_state, association.role
		FROM persons_documents association
		JOIN persons person ON person.id=association.person_id
		JOIN person_permissions access ON access.person_id=person.id AND access.user_id=$2
		JOIN document_permissions document_access ON document_access.document_id=association.document_id AND document_access.user_id=$2
		WHERE association.document_id=$1
		ORDER BY association.role, association.created_at, person.id`, documentID, userID)
	if err != nil {
		return Document{}, diagnostics.At(err)
	}
	defer rows.Close()
	for rows.Next() {
		var person DocumentPerson
		if err := rows.Scan(&person.ID, &person.FirstName, &person.LastName, &person.PortraitState, &person.Role); err != nil {
			return Document{}, diagnostics.At(err)
		}
		document.Persons = append(document.Persons, person)
	}
	if err := rows.Err(); err != nil {
		return Document{}, diagnostics.At(err)
	}
	return document, nil
}

func (s *PostgresStore) CanEdit(ctx context.Context, userID, documentID uuid.UUID) (bool, error) {
	var allowed bool
	err := s.db.QueryRow(ctx, `
		SELECT permission IN ('edit', 'share', 'own')
		FROM document_permissions WHERE document_id = $1 AND user_id = $2`,
		documentID, userID).Scan(&allowed)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return allowed, diagnostics.At(err)
}

func (s *PostgresStore) SetDate(ctx context.Context, userID, documentID uuid.UUID, date time.Time) error {
	return s.setDateWithPrecision(ctx, userID, documentID, date, "day")
}

func (s *PostgresStore) SetYearDate(ctx context.Context, userID, documentID uuid.UUID, year int) error {
	return s.setDateWithPrecision(ctx, userID, documentID, time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC), "year")
}

func (s *PostgresStore) setDateWithPrecision(ctx context.Context, userID, documentID uuid.UUID, date time.Time, precision string) error {
	result, err := s.db.Exec(ctx, `
		UPDATE documents document SET document_date=$3,document_date_precision=$4,updated_at=now()
		FROM document_permissions access
		WHERE document.id=$1 AND access.document_id=document.id AND access.user_id=$2
			AND access.permission IN ('edit','share','own')`, documentID, userID, date, precision)
	if err != nil {
		return diagnostics.At(err)
	}
	if result.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) SetType(ctx context.Context, userID, documentID uuid.UUID, documentType string) error {
	result, err := s.db.Exec(ctx, `
		UPDATE documents d SET document_type=$3::document_type, updated_at=now()
		FROM document_permissions p
		WHERE d.id=$1 AND p.document_id=d.id AND p.user_id=$2 AND p.permission IN ('edit','own')`, documentID, userID, documentType)
	if err != nil {
		return diagnostics.At(err)
	}
	if result.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) SetLocation(ctx context.Context, userID, documentID uuid.UUID, location string) error {
	result, err := s.db.Exec(ctx, `
		UPDATE documents document SET location=$3, updated_at=now()
		FROM document_permissions access
		WHERE document.id=$1 AND access.document_id=document.id AND access.user_id=$2
			AND access.permission IN ('edit','share','own')`, documentID, userID, location)
	if err != nil {
		return diagnostics.At(err)
	}
	if result.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) PrepareOriginalArtifacts(ctx context.Context, documentID uuid.UUID) ([]Artifact, error) {
	if _, err := s.db.Exec(ctx, `UPDATE documents SET upload_state='pending',updated_at=now() WHERE id=$1`, documentID); err != nil {
		return nil, diagnostics.At(err)
	}
	return s.OriginalArtifacts(ctx, documentID)
}

func (s *PostgresStore) OriginalArtifacts(ctx context.Context, documentID uuid.UUID) ([]Artifact, error) {
	rows, err := s.db.Query(ctx, `SELECT id,document_id,kind,object_key,coalesce(mime_type,''),coalesce(byte_size,0),coalesce(etag,''),state,page_number,coalesce(source_filename,''),coalesce(declared_mime_type,'') FROM artifacts WHERE document_id=$1 AND kind='original' ORDER BY page_number`, documentID)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	defer rows.Close()
	items := []Artifact{}
	for rows.Next() {
		var a Artifact
		if err := rows.Scan(&a.ID, &a.DocumentID, &a.Kind, &a.ObjectKey, &a.MIMEType, &a.ByteSize, &a.ETag, &a.State, &a.PageNumber, &a.Filename, &a.DeclaredMIMEType); err != nil {
			return nil, diagnostics.At(err)
		}
		items = append(items, a)
	}
	return items, diagnostics.At(rows.Err())
}

func (s *PostgresStore) ArtifactJob(ctx context.Context, documentID uuid.UUID) (Job, error) {
	var job Job
	err := s.db.QueryRow(ctx, `
		SELECT j.id, j.document_id, j.job_type, j.state, j.current_attempt_id,
			a.attempt_number, a.last_heartbeat_at, a.error_code, a.error_message
		FROM jobs j
		JOIN job_attempts a ON a.id = j.current_attempt_id
		WHERE j.document_id = $1 AND j.job_type = 'artifacts'
		ORDER BY j.created_at DESC LIMIT 1`, documentID,
	).Scan(&job.ID, &job.DocumentID, &job.Type, &job.State,
		&job.CurrentAttemptID, &job.AttemptNumber, &job.LastHeartbeatAt,
		&job.ErrorCode, &job.ErrorMessage)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, ErrNotFound
	}
	return job, diagnostics.At(err)
}

func (s *PostgresStore) CompleteUploadAndCreateJob(ctx context.Context, documentID uuid.UUID, infos []platformstorage.ObjectInfo, detectedMIMEs []string) (Job, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Job{}, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)

	for index, info := range infos {
		command, updateErr := tx.Exec(ctx, `UPDATE artifacts SET state='available',mime_type=$3,byte_size=$4,etag=$5,updated_at=now() WHERE document_id=$1 AND kind='original' AND page_number=$2`, documentID, index+1, detectedMIMEs[index], info.Size, info.ETag)
		if updateErr != nil {
			return Job{}, updateErr
		}
		if command.RowsAffected() != 1 {
			return Job{}, ErrInvalidUpload
		}
	}
	_, err = tx.Exec(ctx, `
		UPDATE documents SET upload_state = 'uploaded', artifact_processing_state = 'queued',
			updated_at = now() WHERE id = $1`, documentID)
	if err != nil {
		return Job{}, diagnostics.At(err)
	}

	job := Job{ID: uuid.New(), DocumentID: documentID, Type: "artifacts", State: "queued"}
	var currentAttemptID *uuid.UUID
	err = tx.QueryRow(ctx, `
		INSERT INTO jobs (id, document_id, job_type, state)
		VALUES ($1, $2, $3, 'queued')
		ON CONFLICT (document_id, job_type)
			WHERE state IN ('queued', 'dispatching', 'accepted', 'running')
		DO UPDATE SET updated_at = now()
		RETURNING id, state, current_attempt_id`,
		job.ID, documentID, job.Type,
	).Scan(&job.ID, &job.State, &currentAttemptID)
	if err != nil {
		return Job{}, diagnostics.At(err)
	}

	if currentAttemptID == nil {
		job.CurrentAttemptID = uuid.New()
		err = tx.QueryRow(ctx, `
			INSERT INTO job_attempts (id, job_id, attempt_number, state)
			VALUES ($1, $2, 1, 'queued') RETURNING attempt_number`,
			job.CurrentAttemptID, job.ID,
		).Scan(&job.AttemptNumber)
		if err != nil {
			return Job{}, diagnostics.At(err)
		}
		_, err = tx.Exec(ctx, `UPDATE jobs SET current_attempt_id = $2 WHERE id = $1`, job.ID, job.CurrentAttemptID)
		if err != nil {
			return Job{}, diagnostics.At(err)
		}
	} else {
		job.CurrentAttemptID = *currentAttemptID
		err = tx.QueryRow(ctx, `SELECT attempt_number FROM job_attempts WHERE id = $1`, *currentAttemptID).Scan(&job.AttemptNumber)
		if err != nil {
			return Job{}, diagnostics.At(err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return Job{}, diagnostics.At(err)
	}
	return job, nil
}

func (s *PostgresStore) Processing(ctx context.Context, userID, documentID uuid.UUID) ([]Job, error) {
	rows, err := s.db.Query(ctx, `
		SELECT j.id, j.document_id, j.job_type, j.state, j.current_attempt_id,
			a.attempt_number, a.last_heartbeat_at, a.error_code, a.error_message,
			COALESCE(tv.provider_type,nv.provider_type,cr.provider_type,er.provider_type,''),
			COALESCE(tv.model,nv.model,cr.model,er.model,''),
			COALESCE(tv.model_version,nv.model_version,cr.model_version,er.model_version,''),
			COALESCE(tv.configuration_version,nv.configuration_version,sr.configuration_version,cr.configuration_version,er.configuration_version,'')
		FROM jobs j
		JOIN job_attempts a ON a.id = j.current_attempt_id
		JOIN document_permissions p ON p.document_id = j.document_id
		LEFT JOIN transcription_versions tv ON tv.attempt_id=j.current_attempt_id
		LEFT JOIN normalization_versions nv ON nv.attempt_id=j.current_attempt_id
		LEFT JOIN segmentation_runs sr ON sr.attempt_id=j.current_attempt_id
		LEFT JOIN classification_runs cr ON cr.attempt_id=j.current_attempt_id
		LEFT JOIN embedding_runs er ON er.attempt_id=j.current_attempt_id
		WHERE j.document_id = $1 AND p.user_id = $2
		ORDER BY j.created_at`, documentID, userID)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	defer rows.Close()
	result := []Job{}
	for rows.Next() {
		var job Job
		if err := rows.Scan(&job.ID, &job.DocumentID, &job.Type, &job.State,
			&job.CurrentAttemptID, &job.AttemptNumber, &job.LastHeartbeatAt,
			&job.ErrorCode, &job.ErrorMessage, &job.ProviderType, &job.Model,
			&job.ModelVersion, &job.ConfigurationVersion); err != nil {
			return nil, diagnostics.At(err)
		}
		result = append(result, job)
	}
	return result, diagnostics.At(rows.Err())
}

func (s *PostgresStore) AvailableArtifact(ctx context.Context, userID, documentID uuid.UUID, kind string) (Artifact, error) {
	var artifact Artifact
	err := s.db.QueryRow(ctx, `
		SELECT a.id, a.document_id, a.kind, a.object_key, coalesce(a.mime_type,''),
			coalesce(a.byte_size,0), coalesce(a.etag,''), a.state
		FROM artifacts a
		JOIN documents d ON d.id = a.document_id
		JOIN document_permissions p ON p.document_id = a.document_id
		LEFT JOIN jobs j ON j.document_id=a.document_id AND j.job_type='artifacts' AND j.state='succeeded'
		WHERE a.document_id = $1 AND p.user_id = $2 AND a.state = 'available' AND a.page_number=1
			AND (a.kind = $3 OR ($3='pdf' AND (
				(a.kind='normalized_pdf' AND a.attempt_id=j.current_attempt_id) OR
				(a.kind='original' AND coalesce(nullif(a.mime_type,''),d.declared_mime_type)='application/pdf')
			)))
			AND (a.kind='original' OR a.attempt_id=j.current_attempt_id OR a.attempt_id IS NULL)
		ORDER BY CASE WHEN $3='pdf' AND a.kind='normalized_pdf' THEN 0 ELSE 1 END, a.updated_at DESC LIMIT 1`,
		documentID, userID, kind,
	).Scan(artifactScan(&artifact)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return Artifact{}, ErrNotFound
	}
	return artifact, diagnostics.At(err)
}

func (s *PostgresStore) AvailablePages(ctx context.Context, userID, documentID uuid.UUID) ([]Artifact, error) {
	rows, err := s.db.Query(ctx, `SELECT DISTINCT ON (a.page_number) a.id,a.document_id,a.kind,a.object_key,coalesce(a.mime_type,''),coalesce(a.byte_size,0),coalesce(a.etag,''),a.state,a.page_number FROM artifacts a JOIN document_permissions p ON p.document_id=a.document_id LEFT JOIN jobs j ON j.document_id=a.document_id AND j.job_type='artifacts' AND j.state='succeeded' WHERE a.document_id=$1 AND p.user_id=$2 AND a.kind='preview' AND a.state='available' AND (a.attempt_id=j.current_attempt_id OR a.attempt_id IS NULL) ORDER BY a.page_number,(a.attempt_id IS NOT NULL) DESC,a.updated_at DESC`, documentID, userID)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	defer rows.Close()
	items := []Artifact{}
	for rows.Next() {
		var a Artifact
		if err := rows.Scan(&a.ID, &a.DocumentID, &a.Kind, &a.ObjectKey, &a.MIMEType, &a.ByteSize, &a.ETag, &a.State, &a.PageNumber); err != nil {
			return nil, diagnostics.At(err)
		}
		items = append(items, a)
	}
	if err := rows.Err(); err != nil {
		return nil, diagnostics.At(err)
	}
	rows.Close()
	if len(items) == 0 {
		var authorized bool
		if err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM documents d JOIN document_permissions p ON p.document_id=d.id WHERE d.id=$1 AND p.user_id=$2)`, documentID, userID).Scan(&authorized); err != nil {
			return nil, diagnostics.At(err)
		}
		if !authorized {
			return nil, ErrNotFound
		}
	}
	return items, nil
}

func (s *PostgresStore) Transcription(ctx context.Context, userID, documentID uuid.UUID) (Transcription, error) {
	var transcription Transcription
	err := s.db.QueryRow(ctx, `
		SELECT v.id, v.method, v.provider_type, v.model, v.model_version,
			v.configuration_version, v.status
		FROM transcription_versions v
		JOIN document_permissions p ON p.document_id = v.document_id
		WHERE v.document_id = $1 AND p.user_id = $2 AND v.status = 'succeeded'
		ORDER BY v.created_at DESC LIMIT 1`, documentID, userID).Scan(
		&transcription.ID, &transcription.Method, &transcription.ProviderType,
		&transcription.Model, &transcription.ModelVersion,
		&transcription.ConfigurationVersion, &transcription.Status)
	if errors.Is(err, pgx.ErrNoRows) {
		return Transcription{}, ErrNotFound
	}
	if err != nil {
		return Transcription{}, diagnostics.At(err)
	}
	var normalizationID uuid.UUID
	var normalizationModel InferenceModel
	err = s.db.QueryRow(ctx, `SELECT id,provider_type,model,model_version,configuration_version FROM normalization_versions WHERE document_id=$1 AND transcription_version_id=$2 AND status='succeeded'
		AND id=(SELECT id FROM normalization_versions WHERE document_id=$1 AND status='succeeded' ORDER BY updated_at DESC LIMIT 1)`, documentID, transcription.ID).Scan(&normalizationID, &normalizationModel.ProviderType, &normalizationModel.Model, &normalizationModel.ModelVersion, &normalizationModel.ConfigurationVersion)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Transcription{}, diagnostics.At(err)
	}
	if err == nil {
		transcription.NormalizationVersionID = &normalizationID
		transcription.Normalization = &normalizationModel
	}
	rows, err := s.db.Query(ctx, `
		SELECT s.id, s.ordinal, s.span_type, s.original_transcription, s.content,
			COALESCE(current_normalization.normalized_content,s.normalized_content), s.confidence, coalesce(p.page_number, 1),
			coalesce(s.source_geometry, 'null'::jsonb)
		FROM document_spans s
		JOIN transcription_versions v ON v.id = s.transcription_version_id
		LEFT JOIN LATERAL (
			SELECT COALESCE(span_normalization.reviewed_content,span_normalization.normalized_content) AS normalized_content
			FROM normalization_versions normalization
			JOIN span_normalizations span_normalization ON span_normalization.normalization_version_id=normalization.id
				AND span_normalization.span_id=s.id
			WHERE normalization.transcription_version_id=v.id AND normalization.status='succeeded'
			ORDER BY normalization.updated_at DESC LIMIT 1
		) current_normalization ON true
		LEFT JOIN page_spans ps ON ps.span_id = s.id
		LEFT JOIN pages p ON p.id = ps.page_id
		WHERE v.id = $1 ORDER BY s.reading_order,s.ordinal`, transcription.ID)
	if err != nil {
		return Transcription{}, diagnostics.At(err)
	}
	defer rows.Close()
	transcription.Spans = []TranscriptionSpan{}
	for rows.Next() {
		var span TranscriptionSpan
		if err := rows.Scan(&span.ID, &span.Ordinal, &span.SpanType,
			&span.OriginalTranscription, &span.Content, &span.NormalizedContent,
			&span.Confidence, &span.PageNumber, &span.SourceGeometry); err != nil {
			return Transcription{}, diagnostics.At(err)
		}
		transcription.Spans = append(transcription.Spans, span)
	}
	return transcription, diagnostics.At(rows.Err())
}

func (s *PostgresStore) Suggestions(ctx context.Context, userID, documentID uuid.UUID) ([]Suggestion, error) {
	rows, err := s.db.Query(ctx, `
		SELECT suggestion.id,suggestion.span_id,suggestion.suggestion_type::text,suggestion.source,
			suggestion.source_offset,suggestion.source_length,suggestion.content_offset,
			suggestion.content_length,suggestion.original_text,
			suggestion.suggested_text,suggestion.confidence,suggestion.state::text,suggestion.options,suggestion.person_id
		FROM document_suggestions suggestion
		JOIN normalization_versions normalization ON normalization.id=suggestion.normalization_version_id
		JOIN transcription_versions transcription ON transcription.id=normalization.transcription_version_id
		JOIN document_permissions permission ON permission.document_id=suggestion.document_id AND permission.user_id=$2
		WHERE suggestion.document_id=$1 AND suggestion.normalization_version_id=(
			SELECT id FROM normalization_versions WHERE document_id=$1 AND status='succeeded' ORDER BY updated_at DESC LIMIT 1
		)
		AND (suggestion.source='user' OR transcription.method NOT IN ('tika','pdfium') OR suggestion.suggestion_type <> 'transcription_correction')
		ORDER BY suggestion.span_id,suggestion.content_offset,suggestion.id`, documentID, userID)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	defer rows.Close()
	items := []Suggestion{}
	for rows.Next() {
		var item Suggestion
		var options []byte
		var personID *uuid.UUID
		if err := rows.Scan(&item.ID, &item.SpanID, &item.Type, &item.Source, &item.SourceOffset, &item.SourceLength, &item.ContentOffset, &item.ContentLength, &item.OriginalText, &item.SuggestedText, &item.Confidence, &item.State, &options, &personID); err != nil {
			return nil, diagnostics.At(err)
		}
		if err := json.Unmarshal(options, &item.Options); err != nil {
			return nil, diagnostics.At(err)
		}
		item.PersonID = personID
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, diagnostics.At(err)
	}
	if len(items) == 0 {
		var allowed bool
		err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM document_permissions WHERE document_id=$1 AND user_id=$2)`, documentID, userID).Scan(&allowed)
		if err != nil {
			return nil, diagnostics.At(err)
		}
		if !allowed {
			return nil, ErrNotFound
		}
	}
	return items, nil
}

func documentScan(document *Document) []any {
	return []any{&document.ID, &document.Title, &document.DocumentType, &document.Medium,
		&document.Date, &document.DatePrecision, &document.Location, &document.OriginalFilename, &document.DeclaredMIMEType,
		&document.UploadState, &document.ArtifactProcessingState,
		&document.TranscriptionProcessingState, &document.NormalizationProcessingState,
		&document.SegmentationProcessingState, &document.ClassificationProcessingState,
		&document.EmbeddingProcessingState, &document.CreatedAt, &document.UpdatedAt}
}

func artifactScan(artifact *Artifact) []any {
	return []any{&artifact.ID, &artifact.DocumentID, &artifact.Kind, &artifact.ObjectKey,
		&artifact.MIMEType, &artifact.ByteSize, &artifact.ETag, &artifact.State}
}
