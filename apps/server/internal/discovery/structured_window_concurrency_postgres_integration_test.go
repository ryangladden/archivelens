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
// Two distinct pool connections commit revocations or a new classification
// revision between internal reads; the window must reject obsolete evidence.
func TestStructuredWindowRejectsConcurrentRevocationsAndClassificationRevision(t *testing.T) {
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
		`CREATE TABLE user_person_relationships (user_id uuid,person_id uuid,relationship public.person_relationship_type)`,
		`CREATE TABLE person_person_relationships (from_person_id uuid,to_person_id uuid,relationship public.person_relationship_type)`,
		`CREATE TABLE transcription_versions (id uuid,document_id uuid,status text,updated_at timestamptz)`,
		`CREATE TABLE normalization_versions (id uuid,document_id uuid,transcription_version_id uuid,status text,updated_at timestamptz)`,
		`CREATE TABLE segmentation_runs (id uuid,document_id uuid,normalization_version_id uuid,status text,updated_at timestamptz,expected_segment_count integer)`,
		`CREATE TABLE classification_runs (id uuid,document_id uuid,segmentation_run_id uuid,status text,updated_at timestamptz,expected_segment_count integer,emotion_taxonomy_version text,theme_taxonomy_version text)`,
		`CREATE TABLE document_segments (id uuid,segmentation_run_id uuid,content text,ordinal integer,first_span_id uuid,last_span_id uuid)`,
		`CREATE TABLE segment_classifications (classification_run_id uuid,segment_id uuid,content_sha256 text,base_emotions jsonb,secondary_emotion text,themes jsonb)`,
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
	case err := <-complete:
		close(release)
		t.Fatal("window returned before its final read", err)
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
	// A previously loaded window is not a delivery grant: revoke access on a
	// second PostgreSQL backend during the handoff's last evidence checks.
	plainRequest := StructuredWindowRequest{Metadata: &StructuredCandidateQuery{DocumentType: "letter"}}
	plainStores := NewPostgresStructuredWindowStores(reader)
	plainWindow, err := plainStores.Load(ctx, user, plainRequest)
	if err != nil || len(plainWindow.Evidence) != 1 {
		t.Fatal("delivery fixture failed to load", err)
	}
	deliveryReached, deliveryRelease := make(chan struct{}), make(chan struct{})
	plainStores.Revalidator = &pausingStructuredRevalidator{inner: PostgresStructuredEvidence{DB: reader}, reached: deliveryReached, release: deliveryRelease}
	go func() {
		_, err := plainStores.PrepareStructuredDelivery(ctx, user, plainRequest, plainWindow)
		complete <- err
	}()
	select {
	case <-deliveryReached:
	case <-ctx.Done():
		close(deliveryRelease)
		t.Fatal("delivery never entered recheck")
	}
	if _, err := revoker.Exec(ctx, `DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, doc, user); err != nil {
		close(deliveryRelease)
		t.Fatal(err)
	}
	close(deliveryRelease)
	select {
	case err := <-complete:
		if !errors.Is(err, ErrStructuredEvidenceChanged) {
			t.Fatal("revoked document survived delivery reauthorization", err)
		}
	case <-ctx.Done():
		t.Fatal("delivery did not terminate after revocation")
	}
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
	// Commit a NEW successful classification revision after the first
	// per-label read but before the final read. An earlier joy match must
	// not survive a complete current run that matches only sadness.
	trans, norm, segRun, oldRun, segment := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, entry := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO transcription_versions VALUES ($1,$2,'succeeded','2026-01-01')`, []any{trans, doc}},
		{`INSERT INTO normalization_versions VALUES ($1,$2,$3,'succeeded','2026-01-01')`, []any{norm, doc, trans}},
		{`INSERT INTO segmentation_runs VALUES ($1,$2,$3,'succeeded','2026-01-01',1)`, []any{segRun, doc, norm}},
		{`INSERT INTO classification_runs VALUES ($1,$2,$3,'succeeded','2026-01-01',1,'emotions-v2','themes-v2')`, []any{oldRun, doc, segRun}},
		{`INSERT INTO document_segments VALUES ($1,$2,'matched passage',1,$3,$4)`, []any{segment, segRun, uuid.New(), uuid.New()}},
		{`INSERT INTO segment_classifications VALUES ($1,$2,encode(sha256(convert_to('matched passage','UTF8')),'hex'),'["joy"]'::jsonb,'','[]'::jsonb)`, []any{oldRun, segment}},
	} {
		if _, err := reader.Exec(ctx, entry.sql, entry.args...); err != nil {
			t.Fatal(err)
		}
	}
	classificationReached, classificationRelease := make(chan struct{}), make(chan struct{})
	stores = NewPostgresStructuredWindowStores(reader)
	stores.Criteria = &pausingSecondClassificationCheck{inner: PostgresClassifiedEvidence{DB: reader}, reached: classificationReached, release: classificationRelease}
	go func() {
		_, err := stores.Load(ctx, user, StructuredWindowRequest{Metadata: &StructuredCandidateQuery{DocumentType: "letter"}, Taxonomy: &ClassificationCandidateQuery{Emotions: []string{"joy"}}})
		complete <- err
	}()
	select {
	case <-classificationReached:
	case <-ctx.Done():
		close(classificationRelease)
		t.Fatal("current classification was not reread")
	}
	newRun := uuid.New()
	tx, err := revoker.Begin(ctx)
	if err != nil {
		close(classificationRelease)
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if _, err = tx.Exec(ctx, `INSERT INTO classification_runs VALUES ($1,$2,$3,'succeeded','2026-11-05',1,'emotions-v2','themes-v2')`, newRun, doc, segRun); err == nil {
		_, err = tx.Exec(ctx, `INSERT INTO segment_classifications VALUES ($1,$2,encode(sha256(convert_to('matched passage','UTF8')),'hex'),'["sadness"]'::jsonb,'','[]'::jsonb)`, newRun, segment)
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		close(classificationRelease)
		t.Fatal(err)
	}
	close(classificationRelease)
	select {
	case err := <-complete:
		if !errors.Is(err, ErrStructuredEvidenceChanged) {
			t.Fatal("obsolete classification survived committed revision", err)
		}
	case <-ctx.Done():
		t.Fatal("classification revision did not terminate")
	}
	firstMention, secondMention := uuid.New(), uuid.New()
	for _, entry := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO persons VALUES ($1,'First','Mention'),($2,'Second','Mention')`, []any{firstMention, secondMention}},
		{`INSERT INTO person_permissions VALUES ($1,$3),($2,$3)`, []any{firstMention, secondMention, user}},
		{`INSERT INTO person_aliases VALUES ($1,$3,'Private First'),($2,$3,'Private Second')`, []any{firstMention, secondMention, user}},
		{`INSERT INTO persons_documents VALUES ($1,$2,'mention'),($1,$3,'mention')`, []any{doc, firstMention, secondMention}},
	} {
		if _, err := reader.Exec(ctx, entry.sql, entry.args...); err != nil {
			t.Fatal(err)
		}
	}
	pluralRequest := StructuredWindowRequest{Metadata: &StructuredCandidateQuery{MentionID: firstMention, MentionName: "Private First"},
		MentionAlternatives: []StructuredCandidateQuery{{MentionID: secondMention, MentionName: "Private Second"}}}
	selectedReached, selectedRelease := make(chan struct{}), make(chan struct{})
	stores = NewPostgresStructuredWindowStores(reader)
	for _, candidate := range []StructuredCandidateQuery{*pluralRequest.Metadata, pluralRequest.MentionAlternatives[0]} {
		found, err := stores.Metadata.FindStructuredCandidates(ctx, user, candidate)
		if err != nil || len(found.Items) != 1 {
			t.Fatalf("plural candidate fixture incomplete: %d %v", len(found.Items), err)
		}
	}
	for _, selection := range []struct {
		id   uuid.UUID
		name string
	}{{firstMention, "Private First"}, {secondMention, "Private Second"}} {
		allowed, err := stores.Persons.CanSelect(ctx, user, selection.name, selection.id)
		if err != nil || !allowed {
			t.Fatalf("plural alias fixture unavailable: %t %v", allowed, err)
		}
	}
	if _, err := stores.Load(ctx, user, pluralRequest); err != nil {
		t.Fatal("plural fixture invalid before concurrency test", err)
	}
	stores.Persons = &pausingSecondPersonCheck{inner: PostgresPersons{DB: reader}, reached: selectedReached, release: selectedRelease, pauseCall: 4}
	go func() { _, err := stores.Load(ctx, user, pluralRequest); complete <- err }()
	select {
	case <-selectedReached:
	case err := <-complete:
		close(selectedRelease)
		t.Fatal("plural window exited before final selected Person recheck", err)
	case <-ctx.Done():
		close(selectedRelease)
		t.Fatal("second selected Person not reread before window return")
	}
	if _, err := revoker.Exec(ctx, `DELETE FROM person_aliases WHERE user_id=$1 AND person_id=$2`, user, secondMention); err != nil {
		close(selectedRelease)
		t.Fatal(err)
	}
	close(selectedRelease)
	select {
	case err := <-complete:
		if !errors.Is(err, ErrStructuredEvidenceChanged) {
			t.Fatal("second selected alias revoked mid-load was disclosed", err)
		}
	case <-ctx.Done():
		t.Fatal("second selected alias revocation did not terminate")
	}
}

type pausingSecondClassificationCheck struct {
	inner            PostgresClassifiedEvidence
	reached, release chan struct{}
	calls            int
}

func (s *pausingSecondClassificationCheck) LoadClassificationCriteria(ctx context.Context, user uuid.UUID, q ClassificationEvidenceQuery) ([]ClassificationCriterionStatus, error) {
	s.calls++
	if s.calls == 2 {
		close(s.reached)
		select {
		case <-s.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return s.inner.LoadClassificationCriteria(ctx, user, q)
}

type pausingSecondPersonCheck struct {
	inner            PostgresPersons
	reached, release chan struct{}
	calls            int
	pauseCall        int // defaults to second selection for the single-alias test
}

func (s *pausingSecondPersonCheck) CanSelect(ctx context.Context, user uuid.UUID, name string, id uuid.UUID) (bool, error) {
	s.calls++
	pause := s.pauseCall
	if pause == 0 {
		pause = 2
	}
	if s.calls == pause {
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
