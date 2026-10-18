package jobs

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestTranscriptionSpanUpsertWithPostgres(t *testing.T) {
	databaseURL := os.Getenv("ARCHIVELENS_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("ARCHIVELENS_TEST_DATABASE_URL is required for PostgreSQL integration tests")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		t.Fatalf("connect to test PostgreSQL: %v", err)
	}
	defer conn.Close(context.Background())

	_, err = conn.Exec(ctx, `CREATE TEMP TABLE document_spans (
		id uuid PRIMARY KEY,
		transcription_version_id uuid NOT NULL,
		ordinal integer NOT NULL,
		reading_order numeric NOT NULL,
		span_type text NOT NULL,
		original_transcription text NOT NULL,
		content text NOT NULL,
		confidence double precision,
		source_geometry jsonb,
		updated_at timestamptz NOT NULL DEFAULT now(),
		UNIQUE (transcription_version_id, ordinal)
	)`)
	if err != nil {
		t.Fatalf("create isolated document_spans table: %v", err)
	}

	versionID := uuid.New()
	var spanID uuid.UUID
	err = conn.QueryRow(ctx, upsertTranscriptionSpanSQL, uuid.New(), versionID, 4, "visual_line",
		"original", float64(0.9), []byte(`{"points":[]}`)).Scan(&spanID)
	if err != nil {
		t.Fatalf("insert transcription span: %v", err)
	}
	var repeatedID uuid.UUID
	err = conn.QueryRow(ctx, upsertTranscriptionSpanSQL, uuid.New(), versionID, 4, "visual_line",
		"retranscribed", float64(0.8), []byte(`{"points":[]}`)).Scan(&repeatedID)
	if err != nil {
		t.Fatalf("replay transcription span: %v", err)
	}
	if repeatedID != spanID {
		t.Fatalf("replay created a new span: first=%s second=%s", spanID, repeatedID)
	}

	var ordinal int
	var readingOrder, original, content string
	err = conn.QueryRow(ctx, `SELECT ordinal, reading_order::text, original_transcription, content
		FROM document_spans WHERE id=$1`, spanID).Scan(&ordinal, &readingOrder, &original, &content)
	if err != nil {
		t.Fatalf("load replayed span: %v", err)
	}
	if ordinal != 4 || readingOrder != "4" || original != "retranscribed" || content != "original" {
		t.Fatalf("unexpected replayed span: ordinal=%d reading_order=%s original=%q content=%q", ordinal, readingOrder, original, content)
	}
}
