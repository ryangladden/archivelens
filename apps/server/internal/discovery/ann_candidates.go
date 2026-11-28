package discovery

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/documents"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

// The ANN candidate window is independent of the structured metadata and
// classification budgets. It is a bounded internal source, not a ranking or
// evidence-calibration policy. A full window must NOT mean complete recall.
const MaxANNCandidateSegments = 256

var ErrANNUnavailable = errors.New("Discovery ANN source unavailable")

type ANNCandidate struct {
	DocumentID        uuid.UUID
	SegmentID         uuid.UUID
	EmbeddingID       uuid.UUID
	SegmentationRunID uuid.UUID
	EmbeddingRunID    uuid.UUID
	FirstSpanID       uuid.UUID
	LastSpanID        uuid.UUID
	ContentSHA256     string
	Cosine            float64 // raw similarity, NOT a match percentage or verified query text
}

type ANNWindow struct {
	Segments []ANNCandidate
	Limited  bool // bounded candidate window; never proof no further documents exist
}

type ANNQuery struct {
	Embedding documents.QueryEmbedding // worker-generated from query only, never archive content
	Date      *DateIntent              // only an explicitly hard date excludes in SQL; soft date is ranking data
}

type ANNCandidateStore interface {
	FindANN(context.Context, uuid.UUID, ANNQuery) (ANNWindow, error)
}

type PostgresANNCandidates struct{ DB *pgxpool.Pool }

func (q ANNQuery) validate() error {
	e := q.Embedding
	if (e.ProviderType != "ollama" && e.ProviderType != "openai") || !documents.ValidEmbeddingSpaceID(e.EmbeddingSpaceID) || !validText(e.Model, 120) || e.Model == "" ||
		!validText(e.ModelVersion, 120) || e.ModelVersion == "" ||
		e.ConfigurationVersion != "segment-content-v1" || e.Metric != "cosine" ||
		(e.Dimensions != 768 && e.Dimensions != 1024 && e.Dimensions != 1536) || len(e.Embedding) != e.Dimensions {
		return ErrANNUnavailable
	}
	norm := 0.0
	for _, v := range e.Embedding {
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > math.MaxFloat32 {
			return ErrANNUnavailable
		}
		norm += v * v
	}
	if norm == 0 || math.IsInf(norm, 0) {
		return ErrANNUnavailable
	}
	if _, _, _, err := structuredHardDateBounds(q.Date); err != nil {
		return ErrANNUnavailable
	}
	return nil
}

// FindANN applies document permission, current revision/hash, exact embedding
// profile and explicit hard dates BEFORE the HNSW limit. It never retrieves
// global top-k and filters private documents afterward. Unsupported dimensions
// do not fall back to another vector profile or lexical search. An approximate
// index and a bounded window cannot prove that other matches do not exist.
func (s PostgresANNCandidates) FindANN(ctx context.Context, user uuid.UUID, q ANNQuery) (ANNWindow, error) {
	if user == uuid.Nil || q.validate() != nil {
		return ANNWindow{}, ErrANNUnavailable
	}
	if s.DB == nil {
		return ANNWindow{}, ErrANNUnavailable
	}
	var vectorType string
	switch q.Embedding.Dimensions {
	case 768:
		vectorType = "vector(768)"
	case 1024:
		vectorType = "vector(1024)"
	case 1536:
		vectorType = "vector(1536)"
	}
	var vector strings.Builder
	vector.Grow(q.Embedding.Dimensions * 8)
	vector.WriteByte('[')
	for i, v := range q.Embedding.Embedding {
		if i > 0 {
			vector.WriteByte(',')
		}
		vector.WriteString(strconv.FormatFloat(v, 'g', 9, 64))
	}
	vector.WriteByte(']')
	hard, before, after, _ := structuredHardDateBounds(q.Date)
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return ANNWindow{}, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SET LOCAL hnsw.ef_search = '100'`); err != nil {
		return ANNWindow{}, diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `SET LOCAL hnsw.iterative_scan = 'strict_order'`); err != nil {
		return ANNWindow{}, diagnostics.At(err)
	}
	query := fmt.Sprintf(`SELECT document.id,segment.id,e.id,segmentation.id,run.id,
          segment.first_span_id,segment.last_span_id,e.content_sha256,
          1-((e.embedding::%[1]s) <=> $7::%[1]s) AS similarity
        FROM segment_embeddings e
        JOIN embedding_runs run ON run.id=e.embedding_run_id AND run.status='succeeded'
          AND run.provider_type=$2 AND run.model=$3 AND run.model_version=$4
          AND run.configuration_version=$5 AND run.dimensions=$6 AND run.metric='cosine'
          AND run.embedding_space_id=$12
        JOIN documents document ON document.id=run.document_id AND document.upload_state='uploaded' AND document.medium='visual'
        JOIN document_permissions access ON access.document_id=document.id AND access.user_id=$1
        JOIN segmentation_runs segmentation ON segmentation.id=run.segmentation_run_id AND segmentation.status='succeeded'
          AND segmentation.document_id=document.id
        JOIN normalization_versions normalized ON normalized.id=segmentation.normalization_version_id
          AND normalized.document_id=document.id AND normalized.status='succeeded'
        JOIN document_segments segment ON segment.id=e.segment_id AND segment.segmentation_run_id=segmentation.id
        WHERE e.dimensions=$6 AND e.is_current
          AND e.content_sha256=encode(sha256(convert_to(segment.content,'UTF8')),'hex')
          AND normalized.id=(SELECT latest.id FROM normalization_versions latest
               JOIN transcription_versions transcription ON transcription.id=latest.transcription_version_id
                 AND transcription.status='succeeded' AND transcription.document_id=document.id
               WHERE latest.document_id=document.id AND latest.status='succeeded'
                 AND transcription.id=(SELECT t.id FROM transcription_versions t
                     WHERE t.document_id=document.id AND t.status='succeeded'
                     ORDER BY t.updated_at DESC,t.id DESC LIMIT 1)
               ORDER BY latest.updated_at DESC,latest.id DESC LIMIT 1)
          AND segmentation.id=(SELECT latest.id FROM segmentation_runs latest
               WHERE latest.document_id=document.id AND latest.status='succeeded'
                 AND latest.normalization_version_id=normalized.id
               ORDER BY latest.updated_at DESC,latest.id DESC LIMIT 1)
          AND (NOT $9::boolean OR (document.document_date IS NOT NULL
               AND ($10::date IS NULL OR (CASE WHEN document.document_date_precision='year'
                   THEN make_date(extract(year FROM document.document_date)::int,12,31)
                   ELSE document.document_date END) < $10::date)
               AND ($11::date IS NULL OR document.document_date > $11::date)))
        ORDER BY (e.embedding::%[1]s) <=> $7::%[1]s
        LIMIT $8`, vectorType)
	rows, err := tx.Query(ctx, query, user, q.Embedding.ProviderType, q.Embedding.Model, q.Embedding.ModelVersion,
		q.Embedding.ConfigurationVersion, q.Embedding.Dimensions, vector.String(), MaxANNCandidateSegments+1, hard, before, after, q.Embedding.EmbeddingSpaceID)
	if err != nil {
		return ANNWindow{}, diagnostics.At(err)
	}
	result := ANNWindow{Segments: []ANNCandidate{}}
	seen := map[uuid.UUID]bool{}
	for rows.Next() {
		var candidate ANNCandidate
		if err := rows.Scan(&candidate.DocumentID, &candidate.SegmentID, &candidate.EmbeddingID, &candidate.SegmentationRunID, &candidate.EmbeddingRunID,
			&candidate.FirstSpanID, &candidate.LastSpanID, &candidate.ContentSHA256, &candidate.Cosine); err != nil {
			rows.Close()
			return ANNWindow{}, diagnostics.At(err)
		}
		if candidate.DocumentID == uuid.Nil || candidate.SegmentID == uuid.Nil || candidate.EmbeddingID == uuid.Nil || seen[candidate.SegmentID] ||
			math.IsNaN(candidate.Cosine) || math.IsInf(candidate.Cosine, 0) || candidate.Cosine < -1.001 || candidate.Cosine > 1.001 {
			rows.Close()
			return ANNWindow{}, ErrANNUnavailable
		}
		seen[candidate.SegmentID] = true
		if len(result.Segments) == MaxANNCandidateSegments {
			result.Limited = true
			continue
		}
		result.Segments = append(result.Segments, candidate)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return ANNWindow{}, diagnostics.At(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return ANNWindow{}, diagnostics.At(err)
	}
	return result, nil
}
