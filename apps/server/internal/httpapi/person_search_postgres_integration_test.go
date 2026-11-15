package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/discovery"
)

// Before fixture setup, prove that even a replacement connection cannot see
// unqualified application tables. Never run fixture INSERTs if this fails.
func assertPersonHTTPFixtureIsolation(t *testing.T, ctx context.Context, db *pgxpool.Pool) {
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

func TestReviewedPersonHTTPPostgresFirstPage(t *testing.T) {
	url := os.Getenv("ARCHIVELENS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("ARCHIVELENS_TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	if cfg.ConnConfig.RuntimeParams == nil {
		cfg.ConnConfig.RuntimeParams = map[string]string{}
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = "pg_temp"
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	assertPersonHTTPFixtureIsolation(t, ctx, db)
	for _, sql := range []string{`CREATE TEMP TABLE persons(id uuid,first_name text,last_name text)`, `CREATE TEMP TABLE person_permissions(person_id uuid,user_id uuid)`, `CREATE TEMP TABLE person_aliases(person_id uuid,user_id uuid,alias text)`, `CREATE TEMP TABLE documents(id uuid,title text,medium text,upload_state text)`, `CREATE TEMP TABLE document_permissions(document_id uuid,user_id uuid)`, `CREATE TEMP TABLE persons_documents(document_id uuid,person_id uuid,role text)`} {
		if _, err = db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	var pid, again int
	var visible, same bool
	if err = db.QueryRow(ctx, `SELECT pg_backend_pid(), to_regclass('pg_temp.documents') IS NOT NULL, to_regclass('documents')=to_regclass('pg_temp.documents')`).Scan(&pid, &visible, &same); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&again); err != nil {
		t.Fatal(err)
	}
	if !visible || !same || pid != again {
		t.Fatal("temporary tables are not visible on the HTTP fixture backend")
	}
	owner, person, doc := uuid.New(), uuid.New(), uuid.New()
	for _, item := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO persons VALUES ($1,'Ada','')`, []any{person}},
		{`INSERT INTO person_permissions VALUES ($1,$2)`, []any{person, owner}},
		{`INSERT INTO documents VALUES ($1,'From Ada','visual','uploaded')`, []any{doc}},
		{`INSERT INTO document_permissions VALUES ($1,$2)`, []any{doc, owner}},
		{`INSERT INTO persons_documents VALUES ($1,$2,'author')`, []any{doc, person}},
	} {
		if _, err = db.Exec(ctx, item.sql, item.args...); err != nil {
			t.Fatal(err)
		}
	}
	decisions := []discovery.ReviewDecision{}
	for _, name := range []string{"author", "mentioned_people", "document_type", "date_or_time", "medium", "emotion", "theme", "semantic_context"} {
		state := "not_requested"
		if name == "author" {
			state = "selected"
		}
		decisions = append(decisions, discovery.ReviewDecision{Criterion: name, Status: state})
	}
	input := discovery.AssemblyRequest{Query: "letters by Ada", ReferenceDate: "2026-11-06", Decisions: decisions, Author: &discovery.ReviewedPerson{Name: "Ada", PersonID: person.String()}, Mentioned: []discovery.ReviewedPerson{}, DocumentTypes: []string{}, Emotions: []discovery.ReviewedLabel{}, Themes: []discovery.ReviewedLabel{}, ConfirmUserReview: true}
	body, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	handler := NewDiscoveryHandler(discovery.Service{})
	handler.EnablePersonSearch(discovery.PostgresPersonFirstPage{DB: db})
	session := auth.NewService(discoveryAuthStore{user: auth.User{ID: owner}}, time.Hour)
	router := NewRouter(db, session, nil, nil, nil, nil, nil, "internal", handler)
	request := func() (int, discovery.PersonFirstPage) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/person-search", bytes.NewReader(body))
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		var page discovery.PersonFirstPage
		if rec.Code == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
				t.Fatal(err)
			}
		}
		return rec.Code, page
	}
	code, page := request()
	if code != 200 || len(page.Leads) != 1 || page.MoreInBoundedWindow || page.Leads[0].SourceURL != "/documents/"+doc.String() {
		t.Fatalf("HTTP source card: code=%d page=%+v", code, page)
	}
	for _, item := range []struct {
		statement string
		args      []any
	}{
		{`INSERT INTO documents SELECT md5('http-visible-'||n)::uuid,'Another source','visual','uploaded' FROM generate_series(1,20) n`, nil},
		{`INSERT INTO document_permissions SELECT md5('http-visible-'||n)::uuid,$1 FROM generate_series(1,20) n`, []any{owner}},
		{`INSERT INTO persons_documents SELECT md5('http-visible-'||n)::uuid,$1,'author' FROM generate_series(1,20) n`, []any{person}},
	} {
		if _, err = db.Exec(ctx, item.statement, item.args...); err != nil {
			t.Fatal(err)
		}
	}
	code, page = request()
	if code != 200 || len(page.Leads) != 20 || !page.MoreInBoundedWindow {
		t.Fatalf("HTTP bounded-more projection: %d %+v", code, page)
	}
	if _, err = db.Exec(ctx, `DELETE FROM document_permissions WHERE user_id=$1`, owner); err != nil {
		t.Fatal(err)
	}
	code, page = request()
	if code != 200 || len(page.Leads) != 0 || page.MoreInBoundedWindow {
		t.Fatalf("fresh HTTP request retained revoked documents: %d %+v", code, page)
	}
}
