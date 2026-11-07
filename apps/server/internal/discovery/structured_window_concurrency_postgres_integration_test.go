package discovery

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Opt-in: this test creates a uniquely named, isolated PostgreSQL schema and
// needs CREATE SCHEMA permission. It never changes public documents or users.
// Two distinct pool connections expose a real committed permission revocation
// between the evidence snapshot and its final reauthorization.
func TestStructuredWindowRejectsConcurrentDocumentRevocation(t *testing.T) {
	url := os.Getenv("ARCHIVELENS_TEST_DATABASE_URL")
	if url == "" || os.Getenv("ARCHIVELENS_TEST_CONCURRENCY_SCHEMA") != "1" {
		t.Skip("isolated PostgreSQL concurrency test is opt-in")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	admin, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := "discovery_concurrency_" + uuid.NewString()[:8]
	// The schema name is generated locally and contains only ASCII identifier characters.
	if _, err := admin.Exec(ctx, `CREATE SCHEMA `+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, c := context.WithTimeout(context.Background(), 10*time.Second)
		defer c()
		if _, err := admin.Exec(cleanup, `DROP SCHEMA IF EXISTS `+schema+` CASCADE`); err != nil {
			t.Errorf("isolated test schema cleanup failed: %v", err)
		}
	}()
	open := func() *pgxpool.Pool {
		t.Helper()
		cfg, err := pgxpool.ParseConfig(url)
		if err != nil {
			t.Fatal(err)
		}
		cfg.MaxConns = 1
		cfg.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
		db, err := pgxpool.NewWithConfig(ctx, cfg)
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	reader, revoker := open(), open()
	defer reader.Close()
	defer revoker.Close()
	for _, sql := range []string{
		`CREATE TABLE documents (id uuid PRIMARY KEY,title text,document_type text,document_date date,document_date_precision text,upload_state text,medium text,updated_at timestamptz)`,
		`CREATE TABLE document_permissions (document_id uuid,user_id uuid)`,
		`CREATE TABLE persons_documents (document_id uuid,person_id uuid,role public.person_document_role)`,
		`CREATE TABLE persons (id uuid PRIMARY KEY,first_name text,last_name text)`,
		`CREATE TABLE person_permissions (person_id uuid,user_id uuid)`,
		`CREATE TABLE person_aliases (person_id uuid,user_id uuid,alias text)`,
		`CREATE TABLE user_self_persons (user_id uuid,person_id uuid)`,
		`CREATE TABLE person_person_relationships (from_person_id uuid,to_person_id uuid,relationship public.person_relationship_type)`,
	} {
		if _, err := reader.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	user, doc := uuid.New(), uuid.New()
	if _, err := reader.Exec(ctx, `INSERT INTO documents VALUES ($1,'Review-only test','letter',NULL,NULL,'uploaded','visual',now())`, doc); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Exec(ctx, `INSERT INTO document_permissions VALUES ($1,$2)`, doc, user); err != nil {
		t.Fatal(err)
	}
	var first, second int
	if err := reader.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&first); err != nil {
		t.Fatal(err)
	}
	if err := revoker.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&second); err != nil || first == second {
		t.Fatal("test requires two database sessions", err)
	}
	reached, release := make(chan struct{}), make(chan struct{})
	stores := NewPostgresStructuredWindowStores(reader)
	stores.Revalidator = &pausingStructuredRevalidator{inner: PostgresStructuredEvidence{DB: reader}, reached: reached, release: release}
	complete := make(chan error, 1)
	go func() {
		_, err := stores.Load(ctx, user, StructuredWindowRequest{Metadata: &StructuredCandidateQuery{DocumentType: "letter"}})
		complete <- err
	}()
	select {
	case <-reached:
	case <-ctx.Done():
		close(release)
		t.Fatal("window never reached its final read")
	}
	if _, err := revoker.Exec(ctx, `DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, doc, user); err != nil {
		close(release)
		t.Fatal(err)
	}
	close(release)
	select {
	case err := <-complete:
		if !errors.Is(err, ErrStructuredEvidenceChanged) {
			t.Fatal("revoked document escaped a real concurrent recheck", err)
		}
	case <-ctx.Done():
		t.Fatal("concurrent revocation did not terminate")
	}
	// Restore the test-only document permission. A private alias must still
	// be rechecked after the first evidence read, not assumed permanent.
	if _, err := reader.Exec(ctx, `INSERT INTO document_permissions VALUES ($1,$2)`, doc, user); err != nil {
		t.Fatal(err)
	}
	author := uuid.New()
	for _, entry := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO persons VALUES ($1,'Writer','One')`, []any{author}},
		{`INSERT INTO person_permissions VALUES ($1,$2)`, []any{author, user}},
		{`INSERT INTO person_aliases VALUES ($1,$2,'Dad')`, []any{author, user}},
		{`INSERT INTO persons_documents VALUES ($1,$2,'author')`, []any{doc, author}},
	} {
		if _, err := reader.Exec(ctx, entry.sql, entry.args...); err != nil {
			t.Fatal(err)
		}
	}
	aliasReached, aliasRelease := make(chan struct{}), make(chan struct{})
	stores = NewPostgresStructuredWindowStores(reader)
	stores.Persons = &pausingSecondPersonCheck{inner: PostgresPersons{DB: reader}, reached: aliasReached, release: aliasRelease}
	go func() {
		_, err := stores.Load(ctx, user, StructuredWindowRequest{Metadata: &StructuredCandidateQuery{AuthorID: author, AuthorName: "Dad"}})
		complete <- err
	}()
	select {
	case <-aliasReached:
	case <-ctx.Done():
		close(aliasRelease)
		t.Fatal("selected alias was not rechecked")
	}
	if _, err := revoker.Exec(ctx, `DELETE FROM person_aliases WHERE user_id=$1 AND person_id=$2`, user, author); err != nil {
		close(aliasRelease)
		t.Fatal(err)
	}
	close(aliasRelease)
	select {
	case err := <-complete:
		if !errors.Is(err, ErrStructuredEvidenceChanged) {
			t.Fatal("private alias revoked during load was disclosed", err)
		}
	case <-ctx.Done():
		t.Fatal("concurrent private-alias revocation did not terminate")
	}
}

type pausingSecondPersonCheck struct {
	inner            PostgresPersons
	reached, release chan struct{}
	calls            int
}

func (s *pausingSecondPersonCheck) CanSelect(ctx context.Context, user uuid.UUID, name string, id uuid.UUID) (bool, error) {
	s.calls++
	if s.calls == 2 {
		close(s.reached)
		select {
		case <-s.release:
		case <-ctx.Done():
			return false, ctx.Err()
		}
	}
	return s.inner.CanSelect(ctx, user, name, id)
}

type pausingStructuredRevalidator struct {
	inner   PostgresStructuredEvidence
	reached chan struct{}
	release chan struct{}
	once    sync.Once
}

func (s *pausingStructuredRevalidator) RevalidateStructuredEvidence(ctx context.Context, user uuid.UUID, expected []StructuredEvidence) error {
	var first bool
	s.once.Do(func() { first = true; close(s.reached) })
	if first {
		select {
		case <-s.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return s.inner.RevalidateStructuredEvidence(ctx, user, expected)
}
