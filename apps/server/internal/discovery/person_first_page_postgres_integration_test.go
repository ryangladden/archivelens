package discovery

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Single-connection, temp-only isolation: no application table is reachable by
// the search path, even if an unexpected SQL name is introduced later.
func personPageDB(t *testing.T) (context.Context, *pgxpool.Pool) {
	t.Helper()
	url := os.Getenv("ARCHIVELENS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("ARCHIVELENS_TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	// Every replacement backend inherits the same temp-only lookup policy.
	if cfg.ConnConfig.RuntimeParams == nil {
		cfg.ConnConfig.RuntimeParams = map[string]string{}
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = "pg_temp"
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	assertPersonFixtureIsolation(t, ctx, db)
	for _, statement := range []string{
		`CREATE TEMP TABLE persons(id uuid PRIMARY KEY,first_name text,last_name text)`,
		`CREATE TEMP TABLE person_permissions(person_id uuid,user_id uuid)`,
		`CREATE TEMP TABLE person_aliases(person_id uuid,user_id uuid,alias text)`,
		`CREATE TEMP TABLE documents(id uuid PRIMARY KEY,title text,medium text,upload_state text)`,
		`CREATE TEMP TABLE document_permissions(document_id uuid,user_id uuid)`,
		`CREATE TEMP TABLE persons_documents(document_id uuid,person_id uuid,role text)`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	assertPersonTempVisibility(t, ctx, db)
	return ctx, db
}

func assertPersonTempVisibility(t *testing.T, ctx context.Context, db *pgxpool.Pool) {
	t.Helper()
	var pid, again int
	var visible, same bool
	if err := db.QueryRow(ctx, `SELECT pg_backend_pid(), to_regclass('pg_temp.documents') IS NOT NULL, to_regclass('documents')=to_regclass('pg_temp.documents')`).Scan(&pid, &visible, &same); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&again); err != nil {
		t.Fatal(err)
	}
	if !visible || !same || pid != again {
		t.Fatal("temporary tables are not visible on the fixture backend")
	}
}

// Run before creating ANY temp table: a replaced connection must not resolve
// an unqualified fixture name to public, even on the application database.
func assertPersonFixtureIsolation(t *testing.T, ctx context.Context, db *pgxpool.Pool) {
	t.Helper()
	probe := func() int {
		t.Helper()
		var pid int
		var path string
		var visible *string
		if err := db.QueryRow(ctx, `SELECT pg_backend_pid(), current_setting('search_path'), to_regclass('documents')::text`).Scan(&pid, &path, &visible); err != nil {
			t.Fatal(err)
		}
		if path != "pg_temp" || visible != nil {
			t.Fatal("fixture connection could resolve an application table")
		}
		return pid
	}
	old := probe()
	conn, err := db.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Hijack().Close(ctx); err != nil {
		t.Fatal(err)
	}
	if probe() == old {
		t.Fatal("fixture backend was not replaced")
	}
}

func personRequest(id uuid.UUID, role string) AssemblyRequest {
	q := assembledFixture(id)
	q.DocumentTypes = []string{}
	for i := range q.Decisions {
		if q.Decisions[i].Criterion == "document_type" {
			q.Decisions[i].Status = "not_requested"
		}
		if q.Decisions[i].Criterion == "author" {
			q.Decisions[i].Status = "not_requested"
		}
		if q.Decisions[i].Criterion == "mentioned_people" {
			q.Decisions[i].Status = "not_requested"
		}
	}
	for i := range q.Decisions {
		if q.Decisions[i].Criterion == role || role == "mention" && q.Decisions[i].Criterion == "mentioned_people" {
			q.Decisions[i].Status = "selected"
		}
	}
	if role == "mention" {
		q.Mentioned = []ReviewedPerson{*q.Author}
		q.Author = nil
	}
	return q
}
func TestPersonFirstPageSnapshotScopeAndFailures(t *testing.T) {
	ctx, db := personPageDB(t)
	owner, foreign, person := uuid.New(), uuid.New(), uuid.New()
	store := PostgresPersonFirstPage{DB: db}
	run := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	run(`INSERT INTO persons VALUES ($1,'Ada','')`, person)
	run(`INSERT INTO person_permissions VALUES ($1,$2)`, person, owner)
	allowed, hidden, wrongRole := uuid.New(), uuid.New(), uuid.New()
	for _, item := range []struct {
		id, access uuid.UUID
		role       string
	}{{allowed, owner, "author"}, {hidden, foreign, "author"}, {wrongRole, owner, "mention"}} {
		run(`INSERT INTO documents VALUES ($1,'A title','visual','uploaded')`, item.id)
		run(`INSERT INTO document_permissions VALUES ($1,$2)`, item.id, item.access)
		run(`INSERT INTO persons_documents VALUES ($1,$2,$3)`, item.id, person, item.role)
	}
	q := personRequest(person, "author")
	mixed := q
	mixed.Decisions = append([]ReviewDecision(nil), q.Decisions...)
	mixed.DocumentTypes = []string{"letter"}
	for i := range mixed.Decisions {
		if mixed.Decisions[i].Criterion == "document_type" {
			mixed.Decisions[i].Status = "selected"
		}
	}
	if _, err := store.Search(ctx, owner, mixed); !errors.Is(err, ErrPersonSearchUnsupported) {
		t.Fatal("mixed document type was silently dropped", err)
	}
	if err := ValidateAssembly(q); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Search(ctx, foreign, q); !errors.Is(err, ErrPersonSearchScopeChanged) {
		t.Fatal("foreign Person scope accepted", err)
	}
	page, err := store.Search(ctx, owner, q)
	if err != nil || len(page.Leads) != 1 || page.Leads[0].DocumentID != allowed || page.Leads[0].SourceURL != "/documents/"+allowed.String() || page.Leads[0].Role != "author" {
		t.Fatalf("checked author card: %+v %v", page, err)
	}
	q.Mentioned = []ReviewedPerson{*q.Author}
	q.Author = nil
	for i := range q.Decisions {
		if q.Decisions[i].Criterion == "author" {
			q.Decisions[i].Status = "not_requested"
		}
		if q.Decisions[i].Criterion == "mentioned_people" {
			q.Decisions[i].Status = "selected"
		}
	}
	page, err = store.Search(ctx, owner, q)
	if err != nil || len(page.Leads) != 1 || page.Leads[0].DocumentID != wrongRole {
		t.Fatalf("checked mention card: %+v %v", page, err)
	}
	q.Author = &ReviewedPerson{Name: "Ada", PersonID: person.String()}
	if _, err = store.Search(ctx, owner, q); !errors.Is(err, ErrPersonSearchUnsupported) {
		t.Fatal("mixed roles accepted", err)
	}
	q.Author = nil
	q.Mentioned[0].Name = "private"
	if _, err = store.Search(ctx, owner, q); !errors.Is(err, ErrPersonSearchScopeChanged) {
		t.Fatal("unconfirmed alias accepted", err)
	}
	run(`INSERT INTO person_aliases VALUES ($1,$2,'private')`, person, owner)
	if _, err = store.Search(ctx, owner, q); err != nil {
		t.Fatal(err)
	}
	run(`DELETE FROM person_aliases WHERE user_id=$1`, owner)
	if _, err = store.Search(ctx, owner, q); !errors.Is(err, ErrPersonSearchScopeChanged) {
		t.Fatal("stale private alias accepted", err)
	}
	q.Mentioned[0].Name = "Ada"
	run(`UPDATE persons_documents SET role='author' WHERE document_id=$1`, wrongRole)
	page, err = store.Search(ctx, owner, q)
	if err != nil || len(page.Leads) != 0 {
		t.Fatal("stale role evidence visible on fresh request", err, page)
	}
	run(`UPDATE persons_documents SET role='mention' WHERE document_id=$1`, wrongRole)
	run(`DELETE FROM document_permissions WHERE document_id=$1`, wrongRole)
	page, err = store.Search(ctx, owner, q)
	if err != nil || len(page.Leads) != 0 {
		t.Fatal("revoked document visible on fresh request", err, page)
	}
	run(`DELETE FROM person_permissions WHERE person_id=$1`, person)
	if _, err = store.Search(ctx, owner, q); !errors.Is(err, ErrPersonSearchScopeChanged) {
		t.Fatal("revoked Person visible", err)
	}
	run(`INSERT INTO person_permissions VALUES ($1,$2)`, person, owner)
	run(`DROP TABLE person_aliases`)
	if _, err = store.Search(ctx, owner, q); err == nil {
		t.Fatal("dependency failure returned empty success")
	}
}
func TestPersonFirstPageWorkBound(t *testing.T) {
	ctx, db := personPageDB(t)
	owner, foreign, person := uuid.New(), uuid.New(), uuid.New()
	store := PostgresPersonFirstPage{DB: db}
	run := func(statement string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, statement, args...); err != nil {
			t.Fatal(err)
		}
	}
	run(`INSERT INTO persons VALUES ($1,'Ada','')`, person)
	run(`INSERT INTO person_permissions VALUES ($1,$2)`, person, owner)
	// 129 foreign-permission rows sort before all permitted rows; a pre-permission
	// limit would return false empty/truncated results instead of these 20 cards.
	run(`INSERT INTO documents SELECT ('00000000-0000-0000-0000-' || lpad(to_hex(n),12,'0'))::uuid,'Hidden','visual','uploaded' FROM generate_series(1,129) n`)
	run(`INSERT INTO document_permissions SELECT id,$1 FROM documents`, foreign)
	run(`INSERT INTO persons_documents SELECT id,$1,'author' FROM documents`, person)
	add := func(from, to int) {
		t.Helper()
		run(`INSERT INTO documents SELECT md5('visible-'||n)::uuid,'Visible','visual','uploaded' FROM generate_series($1::int,$2::int) n`, from, to)
		run(`INSERT INTO document_permissions SELECT md5('visible-'||n)::uuid,$3 FROM generate_series($1::int,$2::int) n`, from, to, owner)
		run(`INSERT INTO persons_documents SELECT md5('visible-'||n)::uuid,$3,'author' FROM generate_series($1::int,$2::int) n`, from, to, person)
	}
	add(1, 20)
	q := personRequest(person, "author")
	page, err := store.Search(ctx, owner, q)
	if err != nil || len(page.Leads) != 20 || page.MoreInBoundedWindow {
		t.Fatalf("20 permitted matches: %+v %v", page, err)
	}
	for _, lead := range page.Leads {
		if lead.Title != "Visible" {
			t.Fatal("unauthorized match consumed the bound")
		}
	}
	add(21, 21)
	page, err = store.Search(ctx, owner, q)
	if err != nil || len(page.Leads) != 20 || !page.MoreInBoundedWindow {
		t.Fatalf("21 permitted matches: %+v %v", page, err)
	}
	add(22, 128)
	page, err = store.Search(ctx, owner, q)
	if err != nil || len(page.Leads) != 20 || !page.MoreInBoundedWindow {
		t.Fatalf("128 permitted matches: %+v %v", page, err)
	}
	add(129, 129)
	if page, err = store.Search(ctx, owner, q); !errors.Is(err, ErrPersonSearchLimit) || len(page.Leads) != 0 || page.MoreInBoundedWindow {
		t.Fatalf("129th match returned partial page: %+v %v", page, err)
	}
}
