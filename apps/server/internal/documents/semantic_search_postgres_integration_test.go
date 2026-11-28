package documents

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestSemanticSearchAuthorizationAndActiveRevisionWithPostgres(t *testing.T) {
	url := os.Getenv("ARCHIVELENS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("ARCHIVELENS_TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	config.MaxConns = 1 // keep temporary tables visible across search transactions
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	for _, sql := range []string{
		`CREATE TEMP TABLE documents (id uuid PRIMARY KEY,title text)`,
		`CREATE TEMP TABLE document_permissions (document_id uuid,user_id uuid)`,
		`CREATE TEMP TABLE normalization_versions (id uuid PRIMARY KEY,document_id uuid,status text,updated_at timestamptz)`,
		`CREATE TEMP TABLE segmentation_runs (id uuid PRIMARY KEY,document_id uuid,normalization_version_id uuid,status text,updated_at timestamptz)`,
		`CREATE TEMP TABLE embedding_runs (id uuid PRIMARY KEY,document_id uuid,segmentation_run_id uuid,status text,provider_type text,model text,model_version text,configuration_version text,embedding_space_id text,dimensions int,metric text)`,
		`CREATE TEMP TABLE document_segments (id uuid PRIMARY KEY,segmentation_run_id uuid,first_span_id uuid,content text)`,
		`CREATE TEMP TABLE segment_embeddings (id uuid PRIMARY KEY,segment_id uuid,embedding_run_id uuid,dimensions int,is_current bool,embedding vector(768))`,
		`CREATE TEMP TABLE page_spans (span_id uuid,page_id uuid)`,
		`CREATE TEMP TABLE pages (id uuid,page_number int)`,
	} {
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	user, other := uuid.New(), uuid.New()
	accessible, hidden := uuid.New(), uuid.New()
	oldNorm, latestNorm, hiddenNorm := uuid.New(), uuid.New(), uuid.New()
	oldSeg, latestSeg, hiddenSeg := uuid.New(), uuid.New(), uuid.New()
	vectors := make([]float64, 768)
	vectors[0] = 1
	profile := QueryEmbedding{ProviderType: "ollama", EmbeddingSpaceID: "archive-embed-v1", Model: "nomic-embed-text", ModelVersion: "digest", ConfigurationVersion: "segment-content-v1", Dimensions: 768, Embedding: vectors}
	vector := "[" + "1" + strings.Repeat(",0", 767) + "]"
	for _, doc := range []uuid.UUID{accessible, hidden} {
		if _, err := pool.Exec(ctx, `INSERT INTO documents (id,title) VALUES ($1,'example')`, doc); err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range [][2]uuid.UUID{{accessible, user}, {hidden, other}} {
		if _, err := pool.Exec(ctx, `INSERT INTO document_permissions VALUES ($1,$2)`, row[0], row[1]); err != nil {
			t.Fatal(err)
		}
	}
	for _, item := range []struct {
		id, doc uuid.UUID
		updated string
	}{{oldNorm, accessible, "2020-01-01"}, {latestNorm, accessible, "2021-01-01"}, {hiddenNorm, hidden, "2021-01-01"}} {
		if _, err := pool.Exec(ctx, `INSERT INTO normalization_versions VALUES ($1,$2,'succeeded',$3::timestamptz)`, item.id, item.doc, item.updated); err != nil {
			t.Fatal(err)
		}
	}
	for _, item := range []struct {
		id, doc, norm uuid.UUID
		updated       string
	}{{oldSeg, accessible, oldNorm, "2020-01-01"}, {latestSeg, accessible, latestNorm, "2021-01-01"}, {hiddenSeg, hidden, hiddenNorm, "2021-01-01"}} {
		if _, err := pool.Exec(ctx, `INSERT INTO segmentation_runs VALUES ($1,$2,$3,'succeeded',$4::timestamptz)`, item.id, item.doc, item.norm, item.updated); err != nil {
			t.Fatal(err)
		}
	}
	for _, item := range []struct {
		doc, seg                       uuid.UUID
		modelVersion, spaceID, content string
	}{
		{accessible, oldSeg, "digest", "archive-embed-v1", "superseded text"},
		{accessible, latestSeg, "digest", "archive-embed-v1", "accessible latest passage"},
		{accessible, latestSeg, "other-digest", "archive-embed-v1", "wrong embedding model version"},
		{accessible, latestSeg, "digest", "other-embed-space", "wrong embedding space"},
		{hidden, hiddenSeg, "digest", "archive-embed-v1", "private passage"},
	} {
		run, segment := uuid.New(), uuid.New()
		if _, err := pool.Exec(ctx, `INSERT INTO embedding_runs VALUES ($1,$2,$3,'succeeded','ollama','nomic-embed-text',$4,'segment-content-v1',$5,768,'cosine')`, run, item.doc, item.seg, item.modelVersion, item.spaceID); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO document_segments VALUES ($1,$2,$3,$4)`, segment, item.seg, uuid.New(), item.content); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO segment_embeddings VALUES ($1,$2,$3,768,true,$4::vector)`, uuid.New(), segment, run, vector); err != nil {
			t.Fatal(err)
		}
	}
	store := NewPostgresStore(pool)
	results, err := store.SemanticSearch(ctx, user, profile, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].DocumentID != accessible || results[0].Snippet != "accessible latest passage" || results[0].MatchType != "semantic" {
		t.Fatalf("unexpected authorized ANN results: %+v", results)
	}
	profile.ModelVersion = "other-digest"
	results, err = store.SemanticSearch(ctx, user, profile, 10)
	if err != nil || len(results) != 1 || results[0].Snippet != "wrong embedding model version" {
		t.Fatalf("model-version filtering failed: %+v, %v", results, err)
	}
	profile.ModelVersion = "digest"
	profile.EmbeddingSpaceID = "other-embed-space"
	results, err = store.SemanticSearch(ctx, user, profile, 10)
	if err != nil || len(results) != 1 || results[0].Snippet != "wrong embedding space" {
		t.Fatalf("embedding-space filtering failed: %+v, %v", results, err)
	}
	profile.EmbeddingSpaceID = "archive-embed-v1"
	if _, err := pool.Exec(ctx, `INSERT INTO document_permissions VALUES ($1,$2)`, hidden, user); err != nil {
		t.Fatal(err)
	}
	results, err = store.SemanticSearch(ctx, user, profile, 10)
	if err != nil || len(results) != 2 {
		t.Fatalf("grant did not make passage accessible: %+v, %v", results, err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, accessible, user); err != nil {
		t.Fatal(err)
	}
	results, err = store.SemanticSearch(ctx, user, profile, 10)
	if err != nil || len(results) != 1 || results[0].DocumentID != hidden || results[0].Snippet != "private passage" {
		t.Fatalf("revoked permission returned unexpected results: %+v, %v", results, err)
	}
}
