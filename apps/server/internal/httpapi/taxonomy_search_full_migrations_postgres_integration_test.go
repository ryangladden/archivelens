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

// Full ordered 000001–000038 migration smoke, in a disposable schema on an
// isolated database. The exhaustive route/revocation fixtures separately use
// the real 000034–000038 SQL atop focused earlier-table fixtures.
func TestTaxonomySearchRealHTTPPostgresFullMigrations(t *testing.T) {
	url := os.Getenv("ARCHIVELENS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("isolated ARCHIVELENS_TEST_DATABASE_URL is required")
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
	schema := "taxonomy_full_migrations_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = admin.Exec(cleanup, "DROP SCHEMA "+schema+" CASCADE")
	})
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	cfg.MaxConns = 4
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	migrations, err := filepath.Glob("../../migrations/*.up.sql")
	if err != nil || len(migrations) != 38 {
		t.Fatal("expected ordered 000001–000038 SQL", err, len(migrations))
	}
	sort.Strings(migrations)
	for index, path := range migrations {
		if !strings.HasPrefix(filepath.Base(path), fmt.Sprintf("%06d_", index+1)) {
			t.Fatal("migration gap", path)
		}
		sql, readErr := os.ReadFile(path)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if _, err = db.Exec(ctx, string(sql)); err != nil {
			t.Fatalf("ordered migration %s: %v", filepath.Base(path), err)
		}
	}
	owner := uuid.New()
	token := "full-migration-taxonomy-session"
	hash := sha256.Sum256([]byte(token))
	if _, err = db.Exec(ctx, `INSERT INTO users (id,email,first_name,last_name) VALUES ($1,'isolated@example.test','Taxonomy','Owner')`, owner); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO sessions (id,user_id,token_hash,expires_at) VALUES ($1,$2,$3,now()+interval '1 hour')`, uuid.New(), owner, hash[:]); err != nil {
		t.Fatal(err)
	}
	store := discovery.PostgresAutomaticWindows{DB: db, FingerprintKey: bytes.Repeat([]byte{7}, 32), MappingKey: bytes.Repeat([]byte{11}, 32)}
	router := NewRouter(db, auth.NewService(auth.NewPostgresStore(db), time.Hour), nil, nil, nil, nil, nil, "internal", nil, NewTaxonomySearchHandler(store))
	request := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/taxonomy-search", strings.NewReader(`{"emotion":"joy"}`))
	request.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	var result discovery.TaxonomySearchPage
	if err = json.Unmarshal(recorder.Body.Bytes(), &result); err != nil || recorder.Code != 200 || len(result.Leads) != 0 || result.NextCursor != nil || result.Scope != "limited_taxonomy_evidence" {
		t.Fatal("full ordered schema did not serve authenticated checked empty result", recorder.Code, recorder.Body.String(), err)
	}
	// Populate exactly one currently permitted, successful visual pipeline using
	// the real FK, enum, job/attempt, span, citation and classification schema.
	doc, artifact, trans, norm, segRun, classified, segment, first, last, page := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	const passage = "A checked original passage about a joyful homecoming."
	for _, entry := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO documents (id,title,document_type,medium,original_filename,declared_mime_type,upload_state) VALUES ($1,'Homecoming letter','letter','visual','homecoming.pdf','application/pdf','uploaded')`, []any{doc}},
		{`INSERT INTO document_permissions (document_id,user_id,permission) VALUES ($1,$2,'read')`, []any{doc, owner}},
		{`INSERT INTO artifacts (id,document_id,kind,object_key,state,page_number) VALUES ($1,$2,'original',$3,'available',1)`, []any{artifact, doc, "isolated/" + doc.String() + "/homecoming.pdf"}},
	} {
		if _, err = db.Exec(ctx, entry.sql, entry.args...); err != nil {
			t.Fatal("real document fixture", err)
		}
	}
	jobs := make([]uuid.UUID, 4)
	attempts := make([]uuid.UUID, 4)
	for index, kind := range []string{"transcription", "normalization", "segmentation", "classification"} {
		jobs[index], attempts[index] = uuid.New(), uuid.New()
		if _, err = db.Exec(ctx, `INSERT INTO jobs (id,document_id,job_type,state) VALUES ($1,$2,$3,'succeeded')`, jobs[index], doc, kind); err != nil {
			t.Fatal("real job", err)
		}
		if _, err = db.Exec(ctx, `INSERT INTO job_attempts (id,job_id,attempt_number,state) VALUES ($1,$2,1,'succeeded')`, attempts[index], jobs[index]); err != nil {
			t.Fatal("real attempt", err)
		}
	}
	for _, entry := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO transcription_versions (id,document_id,source_artifact_id,job_id,attempt_id,method,provider_type,model,model_version,configuration_version,status,expected_span_count) VALUES ($1,$2,$3,$4,$5,'pdfium','pdfium','pdfium','test','test','succeeded',2)`, []any{trans, doc, artifact, jobs[0], attempts[0]}},
		{`INSERT INTO pages (id,document_id,page_number) VALUES ($1,$2,2)`, []any{page, doc}},
		{`INSERT INTO document_spans (id,transcription_version_id,ordinal,reading_order,span_type,original_transcription,content) VALUES ($1,$3,0,0,'text_block','First line','First line'),($2,$3,1,1,'text_block','Second line','Second line')`, []any{first, last, trans}},
		{`INSERT INTO page_spans (page_id,span_id,ordinal_on_page) VALUES ($1,$2,0)`, []any{page, first}},
		{`INSERT INTO normalization_versions (id,document_id,transcription_version_id,job_id,attempt_id,provider_type,model,model_version,configuration_version,prompt_version,expected_span_count,status) VALUES ($1,$2,$3,$4,$5,'test','test','test','test','test',2,'succeeded')`, []any{norm, doc, trans, jobs[1], attempts[1]}},
		{`INSERT INTO segmentation_runs (id,document_id,normalization_version_id,job_id,attempt_id,configuration_version,target_token_count,overlap_token_count,expected_segment_count,status) VALUES ($1,$2,$3,$4,$5,'test',375,100,1,'succeeded')`, []any{segRun, doc, norm, jobs[2], attempts[2]}},
		{`INSERT INTO document_segments (id,segmentation_run_id,ordinal,first_span_id,last_span_id,content,estimated_token_count) VALUES ($1,$2,0,$3,$4,$5,12)`, []any{segment, segRun, first, last, passage}},
		{`INSERT INTO classification_runs (id,document_id,segmentation_run_id,job_id,attempt_id,provider_type,model,model_version,emotion_taxonomy_version,theme_taxonomy_version,configuration_version,base_threshold,theme_threshold,expected_segment_count,status) VALUES ($1,$2,$3,$4,$5,'test','test','test','emotions-v2','themes-v2','test',0.5,0.5,1,'succeeded')`, []any{classified, doc, segRun, jobs[3], attempts[3]}},
		{`INSERT INTO segment_classifications (id,classification_run_id,segment_id,content_sha256,base_emotions,base_scores,secondary_emotion,secondary_bases,themes,theme_scores) VALUES ($1,$2,$3,encode(sha256(convert_to($4,'UTF8')),'hex'),'["joy"]','{}','','[]','[]','{}')`, []any{uuid.New(), classified, segment, passage}},
	} {
		if _, err = db.Exec(ctx, entry.sql, entry.args...); err != nil {
			t.Fatal("real classified visual fixture", err)
		}
	}
	// Historical succeeded classifications remain on the same segmentation
	// run. Only the newer, current run supports joy; the older run must neither
	// duplicate the display row nor lend its different label to the winner.
	oldJob, oldAttempt, oldRun := uuid.New(), uuid.New(), uuid.New()
	for _, entry := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO jobs (id,document_id,job_type,state) VALUES ($1,$2,'classification','succeeded')`, []any{oldJob, doc}},
		{`INSERT INTO job_attempts (id,job_id,attempt_number,state) VALUES ($1,$2,1,'succeeded')`, []any{oldAttempt, oldJob}},
		{`INSERT INTO classification_runs (id,document_id,segmentation_run_id,job_id,attempt_id,provider_type,model,model_version,emotion_taxonomy_version,theme_taxonomy_version,configuration_version,base_threshold,theme_threshold,expected_segment_count,status,updated_at) VALUES ($1,$2,$3,$4,$5,'test','test','test','emotions-v2','themes-v2','test',0.5,0.5,1,'succeeded',now()-interval '1 day')`, []any{oldRun, doc, segRun, oldJob, oldAttempt}},
		{`INSERT INTO segment_classifications (id,classification_run_id,segment_id,content_sha256,base_emotions,base_scores,secondary_emotion,secondary_bases,themes,theme_scores) VALUES ($1,$2,$3,encode(sha256(convert_to($4,'UTF8')),'hex'),'["sadness"]','{}','','[]','[]','{}')`, []any{uuid.New(), oldRun, segment, passage}},
	} {
		if _, err = db.Exec(ctx, entry.sql, entry.args...); err != nil {
			t.Fatal("historical run fixture", err)
		}
	}
	request = httptest.NewRequest(http.MethodPost, "/api/v1/discovery/taxonomy-search", strings.NewReader(`{"emotion":"joy"}`))
	request.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if err = json.Unmarshal(recorder.Body.Bytes(), &result); err != nil || recorder.Code != 200 || len(result.Leads) != 1 || result.NextCursor != nil {
		t.Fatal("populated full schema did not return checked HTTP lead", recorder.Code, recorder.Body.String(), err)
	}
	lead := result.Leads[0]
	if lead.DocumentID != doc || lead.Title != "Homecoming letter" || lead.Snippet != passage || len(lead.Support) != 1 ||
		lead.Support[0].Kind != "emotion" || lead.Support[0].Label != "joy" || lead.Support[0].Tier != "exact" || len(lead.Pages) != 1 || lead.Pages[0] != 2 ||
		lead.SourceURL != "/documents/"+doc.String()+"#page=2" {
		t.Fatal("full-schema lead invented support, snippet, page or source link", lead)
	}
}
