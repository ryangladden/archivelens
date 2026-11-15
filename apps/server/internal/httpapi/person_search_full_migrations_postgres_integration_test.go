package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/discovery"
)

// This test owns a disposable DATABASE, not the development application schema.
// No stand-in tables: all ordered migrations and their real enums/FKs/checks.
func personRealSchemaDB(t *testing.T) (context.Context, *pgxpool.Pool) {
	t.Helper()
	url := os.Getenv("ARCHIVELENS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("ARCHIVELENS_TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	adminCfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	// Connect to maintenance DB, never migrate or read application tables.
	adminCfg.ConnConfig.Database = "postgres"
	admin, err := pgxpool.NewWithConfig(ctx, adminCfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	name := "person_pilot_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err = admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal("isolated test database unavailable", err)
	}
	t.Cleanup(func() {
		cleanup, c := context.WithTimeout(context.Background(), 15*time.Second)
		defer c()
		if _, e := admin.Exec(cleanup, "DROP DATABASE "+name+" WITH (FORCE)"); e != nil {
			t.Error("disposable test database cleanup failed", e)
		}
	})
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.Database = name
	if cfg.ConnConfig.RuntimeParams == nil {
		cfg.ConnConfig.RuntimeParams = map[string]string{}
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = "public"
	// This new database has no application relations; vector is needed by 000025.
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	var actualDB string
	if err = db.QueryRow(ctx, `SELECT current_database()`).Scan(&actualDB); err != nil || actualDB != name {
		t.Fatal("refusing migrations outside the disposable database", err)
	}
	if _, err = db.Exec(ctx, `CREATE EXTENSION vector`); err != nil {
		t.Fatal("disposable vector extension unavailable", err)
	}
	migrations, err := filepath.Glob("../../migrations/*.up.sql")
	if err != nil || len(migrations) != 38 {
		t.Fatal("expected exactly 38 ordered migrations", err, len(migrations))
	}
	sort.Strings(migrations)
	for i, path := range migrations {
		if !strings.HasPrefix(filepath.Base(path), fmt.Sprintf("%06d_", i+1)) {
			t.Fatal("migration sequence gap")
		}
		sql, readErr := os.ReadFile(path)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if _, err = db.Exec(ctx, string(sql)); err != nil {
			t.Fatalf("isolated migration %s: %v", filepath.Base(path), err)
		}
	}
	return ctx, db
}

func TestPersonSearchRealHTTPPostgresFullMigrations(t *testing.T) {
	ctx, db := personRealSchemaDB(t)
	var err error
	var labels string
	if err = db.QueryRow(ctx, `SELECT string_agg(enumlabel,',' ORDER BY enumsortorder) FROM pg_enum JOIN pg_type ON pg_type.oid=enumtypid WHERE typname='person_document_role'`).Scan(&labels); err != nil || labels != "author,mention" {
		t.Fatal("real association enum mismatch", err)
	}
	// Exercise the real enum CHECK and composite association key. A bad value
	// must fail before any HTTP request can treat it as a role.
	if _, err = db.Exec(ctx, `SELECT 'invalid_role'::person_document_role`); err == nil {
		t.Fatal("real enum accepted unsupported role")
	}
	owner, other, person, foreignPerson := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	run := func(sql string, args ...any) {
		t.Helper()
		if _, e := db.Exec(ctx, sql, args...); e != nil {
			t.Fatal("real-schema fixture rejected", e)
		}
	}
	run(`INSERT INTO users(id,email,first_name,last_name) VALUES ($1,'owner@example.test','Test','Owner'),($2,'other@example.test','Test','Other')`, owner, other)
	token := "isolated-person-pilot-session"
	hash := sha256.Sum256([]byte(token))
	run(`INSERT INTO sessions(id,user_id,token_hash,expires_at) VALUES ($1,$2,$3,now()+interval '1 hour')`, uuid.New(), owner, hash[:])
	run(`INSERT INTO persons(id,first_name,portrait_filename,portrait_mime_type) VALUES ($1,'Ada','test.png','image/png'),($2,'Hidden','test.png','image/png')`, person, foreignPerson)
	run(`INSERT INTO person_permissions(person_id,user_id,permission) VALUES ($1,$3,'read'),($2,$4,'read')`, person, foreignPerson, owner, other)
	alias := uuid.New()
	run(`INSERT INTO person_aliases(id,user_id,person_id,alias) VALUES ($1,$2,$3,'private Ada')`, alias, owner, person)
	authorDoc, mentionDoc, hiddenDoc := uuid.New(), uuid.New(), uuid.New()
	for _, item := range []struct {
		id, access uuid.UUID
		role       string
	}{{authorDoc, owner, "author"}, {mentionDoc, owner, "mention"}, {hiddenDoc, other, "author"}} {
		run(`INSERT INTO documents(id,title,document_type,medium,original_filename,declared_mime_type,upload_state) VALUES ($1,'A source','letter','visual','source.png','image/png','uploaded')`, item.id)
		run(`INSERT INTO document_permissions(document_id,user_id,permission) VALUES ($1,$2,'read')`, item.id, item.access)
		run(`INSERT INTO persons_documents(person_id,document_id,role) VALUES ($1,$2,$3)`, person, item.id, item.role)
	}
	if _, err = db.Exec(ctx, `INSERT INTO persons_documents(person_id,document_id,role) VALUES ($1,$2,'author')`, person, authorDoc); err == nil {
		t.Fatal("real composite association constraint missing")
	}
	handler := NewDiscoveryHandler(discovery.Service{})
	handler.EnablePersonSearch(discovery.PostgresPersonFirstPage{DB: db})
	router := NewRouter(db, auth.NewService(auth.NewPostgresStore(db), time.Hour), nil, nil, nil, nil, nil, "internal", handler)
	request := func(role, name string, selectedID ...uuid.UUID) (int, discovery.PersonFirstPage) {
		t.Helper()
		decisions := make([]discovery.ReviewDecision, 0, 8)
		for _, criterion := range []string{"author", "mentioned_people", "document_type", "date_or_time", "medium", "emotion", "theme", "semantic_context"} {
			state := "not_requested"
			if criterion == role || role == "mention" && criterion == "mentioned_people" {
				state = "selected"
			}
			decisions = append(decisions, discovery.ReviewDecision{Criterion: criterion, Status: state})
		}
		input := discovery.AssemblyRequest{Query: "by Ada", ReferenceDate: "2026-11-06", Decisions: decisions, Mentioned: []discovery.ReviewedPerson{}, DocumentTypes: []string{}, Emotions: []discovery.ReviewedLabel{}, Themes: []discovery.ReviewedLabel{}, ConfirmUserReview: true}
		id := person
		if len(selectedID) > 0 {
			id = selectedID[0]
		}
		selected := discovery.ReviewedPerson{Name: name, PersonID: id.String()}
		if role == "author" {
			input.Author = &selected
		} else {
			input.Mentioned = []discovery.ReviewedPerson{selected}
		}
		body, e := json.Marshal(input)
		if e != nil {
			t.Fatal(e)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/person-search", bytes.NewReader(body))
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		var page discovery.PersonFirstPage
		if rec.Code == http.StatusOK {
			if e = json.Unmarshal(rec.Body.Bytes(), &page); e != nil {
				t.Fatal(e)
			}
		}
		return rec.Code, page
	}
	for _, item := range []struct {
		role, name string
		id         uuid.UUID
	}{{"author", "Ada", authorDoc}, {"mention", "private Ada", mentionDoc}} {
		code, page := request(item.role, item.name)
		if code != 200 || len(page.Leads) != 1 || page.Leads[0].DocumentID != item.id || page.Leads[0].SourceURL != "/documents/"+item.id.String() || page.MoreInBoundedWindow {
			t.Fatalf("real-schema checked %s card: status=%d %+v", item.role, code, page)
		}
	}
	if code, _ := request("author", "Hidden", foreignPerson); code != http.StatusConflict {
		t.Fatal("foreign Person access accepted", code)
	}
	run(`DELETE FROM document_permissions WHERE document_id=$1`, mentionDoc)
	if code, page := request("mention", "private Ada"); code != 200 || len(page.Leads) != 0 {
		t.Fatalf("fresh document revocation: %d %+v", code, page)
	}
	run(`DELETE FROM person_aliases WHERE id=$1`, alias)
	if code, _ := request("author", "private Ada"); code != http.StatusConflict {
		t.Fatal("revoked private alias accepted", code)
	}
	run(`DELETE FROM person_permissions WHERE person_id=$1 AND user_id=$2`, person, owner)
	if code, _ := request("author", "Ada"); code != http.StatusConflict {
		t.Fatal("revoked Person accepted", code)
	}
}
