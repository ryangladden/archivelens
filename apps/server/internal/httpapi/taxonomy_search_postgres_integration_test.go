package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/discovery"
	"github.com/ryangladden/archivelens/apps/server/internal/documents"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/config"
)

type realTaxonomyHTTPFixture struct {
	ctx                   context.Context
	db                    *pgxpool.Pool
	router                http.Handler
	schema                string
	owner, foreign        uuid.UUID
	docs, segments, pages []uuid.UUID
}

func realTaxonomyHTTPDB(t *testing.T) *realTaxonomyHTTPFixture {
	t.Helper()
	url := os.Getenv("ARCHIVELENS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("ARCHIVELENS_TEST_DATABASE_URL is required")
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	schema := "taxonomy_http_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = admin.Exec(cleanup, "DROP SCHEMA "+schema+" CASCADE")
	})
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	cfg.ConnConfig.RuntimeParams["application_name"] = schema
	cfg.MaxConns = 6
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	fixture := &realTaxonomyHTTPFixture{ctx: ctx, db: db, schema: schema, owner: uuid.New(), foreign: uuid.New()}
	for _, stmt := range []string{
		`CREATE TABLE users (id uuid PRIMARY KEY,email text NOT NULL DEFAULT '',first_name text NOT NULL DEFAULT '',last_name text NOT NULL DEFAULT '',role text NOT NULL DEFAULT 'user',password_reset_required boolean NOT NULL DEFAULT false)`,
		`CREATE TABLE sessions (token_hash bytea PRIMARY KEY,user_id uuid REFERENCES users(id),expires_at timestamptz,last_seen_at timestamptz)`,
		`CREATE TABLE documents (id uuid PRIMARY KEY,title text NOT NULL,document_type text NOT NULL,document_date date,document_date_precision text,updated_at timestamptz NOT NULL,upload_state text NOT NULL,medium text NOT NULL,location text NOT NULL DEFAULT '',original_filename text NOT NULL DEFAULT '',declared_mime_type text NOT NULL DEFAULT '',artifact_processing_state text NOT NULL DEFAULT '',transcription_processing_state text NOT NULL DEFAULT '',normalization_processing_state text NOT NULL DEFAULT '',segmentation_processing_state text NOT NULL DEFAULT '',classification_processing_state text NOT NULL DEFAULT '',embedding_processing_state text NOT NULL DEFAULT '',created_at timestamptz NOT NULL DEFAULT now())`,
		`CREATE TABLE document_permissions (document_id uuid,user_id uuid,permission text NOT NULL DEFAULT 'view')`,
		`CREATE TABLE transcription_versions (id uuid PRIMARY KEY,document_id uuid,status text,updated_at timestamptz)`,
		`CREATE TABLE normalization_versions (id uuid PRIMARY KEY,document_id uuid,transcription_version_id uuid,status text,updated_at timestamptz)`,
		`CREATE TABLE segmentation_runs (id uuid PRIMARY KEY,document_id uuid,normalization_version_id uuid,status text,updated_at timestamptz,expected_segment_count integer)`,
		`CREATE TABLE classification_runs (id uuid PRIMARY KEY,document_id uuid,segmentation_run_id uuid,status text,updated_at timestamptz,expected_segment_count integer,emotion_taxonomy_version text,theme_taxonomy_version text,configuration_version text,taxonomy_manifest jsonb)`,
		`CREATE TABLE document_segments (id uuid PRIMARY KEY,segmentation_run_id uuid,content text,first_span_id uuid,last_span_id uuid)`,
		`CREATE TABLE segment_classifications (id uuid PRIMARY KEY,classification_run_id uuid,segment_id uuid,content_sha256 text,base_emotions jsonb,secondary_emotion text,themes jsonb)`,
		`CREATE TABLE document_spans (id uuid PRIMARY KEY,transcription_version_id uuid,ordinal integer,reading_order numeric GENERATED ALWAYS AS (ordinal) STORED)`,
		`CREATE TABLE pages (id uuid PRIMARY KEY,document_id uuid,page_number integer)`,
		`CREATE TABLE page_spans (page_id uuid,span_id uuid)`,
		`CREATE TABLE persons_documents (document_id uuid,person_id uuid,role text,created_at timestamptz)`,
		`CREATE TABLE persons (id uuid,first_name text,last_name text,portrait_state text)`,
		`CREATE TABLE person_permissions (person_id uuid,user_id uuid)`,
	} {
		if _, err = db.Exec(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	for _, migration := range []string{"000034_discovery_result_windows.up.sql", "000035_discovery_classified_window_refs.up.sql", "000036_discovery_classified_excerpt_witness.up.sql", "000037_discovery_classified_rank_witness.up.sql", "000038_discovery_taxonomy_mapping_seal.up.sql"} {
		sql, readErr := os.ReadFile("../../migrations/" + migration)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if _, err = db.Exec(ctx, string(sql)); err != nil {
			t.Fatal(migration, err)
		}
	}
	for _, id := range []uuid.UUID{fixture.owner, fixture.foreign} {
		if _, err = db.Exec(ctx, `INSERT INTO users(id) VALUES ($1)`, id); err != nil {
			t.Fatal(err)
		}
	}
	for user, token := range map[uuid.UUID]string{fixture.owner: "taxonomy-owner-session", fixture.foreign: "taxonomy-foreign-session"} {
		hash := sha256.Sum256([]byte(token))
		if _, err = db.Exec(ctx, `INSERT INTO sessions(token_hash,user_id,expires_at) VALUES ($1,$2,now()+interval '1 hour')`, hash[:], user); err != nil {
			t.Fatal(err)
		}
	}
	secret := bytes.Repeat([]byte{7}, 32)
	seal := bytes.Repeat([]byte{11}, 32)
	for name, value := range map[string]string{
		"DATABASE_URL": url, "VALKEY_ADDRESS": "127.0.0.1:6379", "S3_ENDPOINT": "http://127.0.0.1:9000", "S3_BUCKET": "isolated", "S3_ACCESS_KEY_ID": "isolated", "S3_SECRET_ACCESS_KEY": "isolated", "INTERNAL_SERVICE_TOKEN": "isolated",
		"DISCOVERY_TAXONOMY_SEARCH_ENABLED": "true", "DISCOVERY_WINDOW_CLEANUP_ENABLED": "true", "DISCOVERY_FINGERPRINT_KEY_BASE64": base64.StdEncoding.EncodeToString(secret), "DISCOVERY_MAPPING_KEY_BASE64": base64.StdEncoding.EncodeToString(seal),
	} {
		t.Setenv(name, value)
	}
	configured, err := config.Load()
	if err != nil || !configured.DiscoveryTaxonomySearch || !configured.DiscoveryWindowCleanup {
		t.Fatal("real route key/cleanup configuration not accepted", err)
	}
	if err := discovery.VerifyWindowCleanupSchema(ctx, db); err != nil {
		t.Fatal("search enabled without cleanup schema", err)
	}
	store := discovery.PostgresAutomaticWindows{DB: db, FingerprintKey: configured.DiscoveryFingerprintKey, MappingKey: configured.DiscoveryMappingKey}
	session := auth.NewService(auth.NewPostgresStore(db), time.Hour)
	docService := documents.NewService(documents.NewPostgresStore(db), nil, nil, 1<<20)
	fixture.router = NewRouter(db, session, nil, NewDocumentHandler(docService, nil, nil), nil, nil, nil, "internal", nil, WithTaxonomySearch(NewTaxonomySearchHandler(store)))
	return fixture
}
func (f *realTaxonomyHTTPFixture) post(t *testing.T, body, token string) (int, discovery.TaxonomySearchPage, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/taxonomy-search", strings.NewReader(body))
	if token != "" {
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
	}
	recorder := httptest.NewRecorder()
	f.router.ServeHTTP(recorder, req)
	var page discovery.TaxonomySearchPage
	if recorder.Code == 200 {
		if err := json.Unmarshal(recorder.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
	}
	return recorder.Code, page, recorder.Body.String()
}
func (f *realTaxonomyHTTPFixture) addDoc(t *testing.T, index int, content, emotion, theme string, page int) uuid.UUID {
	t.Helper()
	ctx := f.ctx
	db := f.db
	doc := uuid.MustParse(fmt.Sprintf("00000000-0000-4000-8000-%012x", index+1))
	trans, norm, segRun, run, segment, first, last, pageID := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	stamp := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	statements := []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO documents (id,title,document_type,document_date_precision,updated_at,upload_state,medium) VALUES ($1,$2,'letter','',$3,'uploaded','visual')`, []any{doc, fmt.Sprintf("Source %d", index), stamp}},
		{`INSERT INTO document_permissions VALUES ($1,$2,'view')`, []any{doc, f.owner}},
		{`INSERT INTO transcription_versions VALUES ($1,$2,'succeeded',$3)`, []any{trans, doc, stamp}},
		{`INSERT INTO normalization_versions VALUES ($1,$2,$3,'succeeded',$4)`, []any{norm, doc, trans, stamp}},
		{`INSERT INTO segmentation_runs VALUES ($1,$2,$3,'succeeded',$4,1)`, []any{segRun, doc, norm, stamp}},
		{`INSERT INTO classification_runs (id,document_id,segmentation_run_id,status,updated_at,expected_segment_count,emotion_taxonomy_version,theme_taxonomy_version,configuration_version,taxonomy_manifest) VALUES ($1,$2,$3,'succeeded',$4,1,'emotions-v2','themes-v2','config-v1',$5::jsonb)`, []any{run, doc, segRun, stamp,
			`{"version":0,"hash":"legacy","emotions":{"joy":"legacy"},"themes":{"family_life":"legacy"},"complete":{"emotions":{"joy":"legacy"},"themes":{"family_life":"legacy"}}}`}},

		{`INSERT INTO document_spans VALUES ($1,$3,0),($2,$3,1)`, []any{first, last, trans}},
		{`INSERT INTO document_segments VALUES ($1,$2,$3,$4,$5)`, []any{segment, segRun, content, first, last}},
		{`INSERT INTO segment_classifications VALUES ($1,$2,$3,encode(sha256(convert_to($4,'UTF8')),'hex'),$5::jsonb,'',$6::jsonb)`, []any{uuid.New(), run, segment, content, `["` + emotion + `"]`, `["` + theme + `"]`}},
		{`INSERT INTO pages VALUES ($1,$2,$3)`, []any{pageID, doc, page}},
		{`INSERT INTO page_spans VALUES ($1,$2)`, []any{pageID, first}},
	}
	for _, s := range statements {
		if _, err := db.Exec(ctx, s.sql, s.args...); err != nil {
			t.Fatal(s.sql, err)
		}
	}
	f.docs = append(f.docs, doc)
	f.segments = append(f.segments, segment)
	f.pages = append(f.pages, pageID)
	return doc
}
func (f *realTaxonomyHTTPFixture) windowCount(t *testing.T) int {
	t.Helper()
	var count int
	if err := f.db.QueryRow(f.ctx, `SELECT count(*) FROM discovery_result_windows`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}
func (f *realTaxonomyHTTPFixture) viewer(t *testing.T, sourceURL, token string) int {
	t.Helper()
	path := strings.Split(sourceURL, "#")[0]
	path = strings.TrimPrefix(path, "/documents/")
	request := httptest.NewRequest(http.MethodGet, "/api/v1/documents/"+path, nil)
	request.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
	recorder := httptest.NewRecorder()
	f.router.ServeHTTP(recorder, request)
	return recorder.Code
}
