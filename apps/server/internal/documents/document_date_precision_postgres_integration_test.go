package documents

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestDocumentDatePrecisionUpdatesRequireEditPermissionAndConsistentStorage(t *testing.T) {
	url := os.Getenv("ARCHIVELENS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("ARCHIVELENS_TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, sql := range []string{
		`CREATE TEMP TABLE documents (id uuid PRIMARY KEY,document_date date,document_date_precision text,updated_at timestamptz DEFAULT now(),
            title text DEFAULT 'Example',document_type text DEFAULT 'letter',medium text DEFAULT 'visual',location text,
            original_filename text DEFAULT 'letter.jpg',declared_mime_type text DEFAULT 'image/jpeg',upload_state text DEFAULT 'uploaded',
            artifact_processing_state text DEFAULT 'succeeded',transcription_processing_state text DEFAULT 'succeeded',
            normalization_processing_state text DEFAULT 'succeeded',segmentation_processing_state text DEFAULT 'succeeded',
            classification_processing_state text DEFAULT 'not_started',embedding_processing_state text DEFAULT 'not_started',created_at timestamptz DEFAULT now(),
            CONSTRAINT documents_date_precision_check CHECK (
              (document_date IS NULL AND document_date_precision IS NULL) OR
              (document_date IS NOT NULL AND document_date_precision IN ('day','year') AND
               (document_date_precision<>'year' OR (extract(month FROM document_date)=1 AND extract(day FROM document_date)=1)))))`,
		`CREATE TEMP TABLE document_permissions (document_id uuid,user_id uuid,permission text)`,
		`CREATE TEMP TABLE persons_documents (document_id uuid,person_id uuid,role text,created_at timestamptz)`,
		`CREATE TEMP TABLE persons (id uuid PRIMARY KEY,first_name text,last_name text,portrait_state text)`,
		`CREATE TEMP TABLE person_permissions (person_id uuid,user_id uuid)`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	user, outsider, id := uuid.New(), uuid.New(), uuid.New()
	if _, err := db.Exec(ctx, `INSERT INTO documents VALUES ($1,NULL,NULL)`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO document_permissions VALUES ($1,$2,'edit'),($1,$3,'read')`, id, user, outsider); err != nil {
		t.Fatal(err)
	}
	store := NewPostgresStore(db)
	if err := store.SetYearDate(ctx, user, id, 1942); err != nil {
		t.Fatal(err)
	}
	var value time.Time
	var precision string
	if err := db.QueryRow(ctx, `SELECT document_date,document_date_precision FROM documents WHERE id=$1`, id).Scan(&value, &precision); err != nil || value.Format("2006-01-02") != "1942-01-01" || precision != "year" {
		t.Fatalf("year precision not persisted: %s %s %v", value, precision, err)
	}
	yearDocument, err := store.Get(ctx, user, id)
	if err != nil || yearDocument.DatePrecision != "year" || yearDocument.Date == nil || yearDocument.Date.Format("2006-01-02") != "1942-01-01" {
		t.Fatalf("authorized document read lost year precision: %+v %v", yearDocument, err)
	}
	if _, err := store.Get(ctx, uuid.New(), id); !errors.Is(err, ErrNotFound) {
		t.Fatal("unauthorized date metadata read", err)
	}
	if err := store.SetYearDate(ctx, outsider, id, 1950); !errors.Is(err, ErrNotFound) {
		t.Fatal("read permission changed date", err)
	}
	day := time.Date(1942, time.March, 17, 0, 0, 0, 0, time.UTC)
	if err := store.SetDate(ctx, user, id, day); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT document_date,document_date_precision FROM documents WHERE id=$1`, id).Scan(&value, &precision); err != nil || value.Format("2006-01-02") != "1942-03-17" || precision != "day" {
		t.Fatalf("day edit retained false year precision: %s %s %v", value, precision, err)
	}
	dayDocument, err := store.Get(ctx, user, id)
	if err != nil || dayDocument.DatePrecision != "day" {
		t.Fatalf("day precision read lost: %+v %v", dayDocument, err)
	}
	items, total, err := store.List(ctx, user, 10, 0)
	if err != nil || total != 1 || len(items) != 1 || items[0].DatePrecision != "day" {
		t.Fatalf("document list lost date precision: %+v %d %v", items, total, err)
	}
	if _, err := db.Exec(ctx, `UPDATE documents SET document_date_precision='year' WHERE id=$1`, id); err == nil {
		t.Fatal("non-January stored year accepted")
	}
	if _, err := db.Exec(ctx, `UPDATE documents SET document_date=NULL WHERE id=$1`, id); err == nil {
		t.Fatal("missing date with precision accepted")
	}
	created, err := store.Create(ctx, user, CreateInput{Title: "New dated document", DocumentType: "letter", Medium: "visual", Date: &day, OriginalFilename: "letter.jpg", DeclaredMIMEType: "image/jpeg"})
	if err != nil || created.DatePrecision != "day" || created.Date == nil {
		t.Fatalf("new document date precision not set: %+v %v", created, err)
	}
	undated, err := store.Create(ctx, user, CreateInput{Title: "Undated", DocumentType: "letter", Medium: "visual", OriginalFilename: "letter.jpg", DeclaredMIMEType: "image/jpeg"})
	if err != nil || undated.Date != nil || undated.DatePrecision != "" {
		t.Fatalf("undated document inferred precision: %+v %v", undated, err)
	}
}
