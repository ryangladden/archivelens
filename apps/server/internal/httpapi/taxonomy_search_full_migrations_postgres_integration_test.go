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

// Full ordered migration smoke through 000041, in a disposable schema on an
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
	if err != nil || len(migrations) != 41 {
		t.Fatal("expected ordered 000001–000041 SQL", err, len(migrations))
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
	router := NewRouter(db, auth.NewService(auth.NewPostgresStore(db), time.Hour), nil, nil, nil, nil, nil, "internal", nil, WithTaxonomySearch(NewTaxonomySearchHandler(store)))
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
		{`INSERT INTO classification_runs (id,document_id,segmentation_run_id,job_id,attempt_id,provider_type,model,model_version,emotion_taxonomy_version,theme_taxonomy_version,configuration_version,base_threshold,theme_threshold,expected_segment_count,status,taxonomy_manifest) VALUES ($1,$2,$3,$4,$5,'test','test','test','emotions-v2','themes-v2','test',0.5,0.5,1,'succeeded',$6::jsonb)`, []any{classified, doc, segRun, jobs[3], attempts[3],
			`{"version":1,"hash":"fixture","emotions":{"joy":"fixture"},"themes":{},"complete":{"emotions":{"joy":"fixture"},"themes":{}}}`}},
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
		{`INSERT INTO classification_runs (id,document_id,segmentation_run_id,job_id,attempt_id,provider_type,model,model_version,emotion_taxonomy_version,theme_taxonomy_version,configuration_version,base_threshold,theme_threshold,expected_segment_count,status,updated_at,taxonomy_manifest) VALUES ($1,$2,$3,$4,$5,'test','test','test','emotions-v2','themes-v2','test',0.5,0.5,1,'succeeded',now()-interval '1 day',$6::jsonb)`, []any{oldRun, doc, segRun, oldJob, oldAttempt,
			`{"version":1,"hash":"fixture","emotions":{"sadness":"fixture"},"themes":{},"complete":{"emotions":{"sadness":"fixture"},"themes":{}}}`}},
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
	// The machine ordinals are 0,1; the confirmed recovered line is
	// materialized later at ordinal 2 but is read before machine span 1.
	// The passage covers recovered(2) -> machine(1), not the machine span(0)
	// outside it. RecordSegmentation accepts and reconstructs this content in
	// (reading_order,ordinal) order, not in machine ordinal order.
	recovered, recoveredLine, pageInside, pageOutside := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	const orderedPassage = "Recovered line\nSecond line"
	for _, entry := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE pages SET page_number=9 WHERE id=$1`, []any{page}},
		{`INSERT INTO pages (id,document_id,page_number) VALUES ($1,$2,2),($3,$2,3)`, []any{pageOutside, doc, pageInside}},
		{`INSERT INTO document_recovered_lines (id,document_id,page_number,polygon,content,reading_order,created_by) VALUES ($1,$2,2,'{}','Recovered line',0.5,$3)`, []any{recoveredLine, doc, owner}},
		{`INSERT INTO document_spans (id,transcription_version_id,ordinal,reading_order,span_type,original_transcription,content,recovered_line_id) VALUES ($1,$2,2,0.5,'visual_line','Recovered line','Recovered line',$3)`, []any{recovered, trans, recoveredLine}},
		{`INSERT INTO page_spans (page_id,span_id,ordinal_on_page) VALUES ($1,$2,0),($3,$4,0)`, []any{pageOutside, recovered, pageInside, last}},
		{`INSERT INTO span_normalizations (normalization_version_id,span_id,normalized_content) VALUES ($1,$2,'Second line')`, []any{norm, last}},
		{`UPDATE document_segments SET first_span_id=$2,last_span_id=$3,content=$4 WHERE id=$1`, []any{segment, recovered, last, orderedPassage}},
		{`UPDATE segment_classifications SET content_sha256=encode(sha256(convert_to($2,'UTF8')),'hex') WHERE segment_id=$1`, []any{segment, orderedPassage}},
	} {
		if _, err = db.Exec(ctx, entry.sql, entry.args...); err != nil {
			t.Fatal("recovered-order fixture unavailable", err)
		}
	}
	// Verify this fixture's content against the exact source-span inclusion and
	// ordering rule used by RecordSegmentation; do not accept fabricated text.
	var reconstructed string
	if err = db.QueryRow(ctx, `SELECT string_agg(COALESCE(sn.reviewed_content,sn.normalized_content,s.content),E'\n' ORDER BY s.reading_order,s.ordinal)
		FROM document_spans s LEFT JOIN span_normalizations sn ON sn.span_id=s.id AND sn.normalization_version_id=$1
		JOIN document_spans first_span ON first_span.id=$2 JOIN document_spans last_span ON last_span.id=$3
		WHERE s.transcription_version_id=$4 AND (sn.span_id IS NOT NULL OR s.recovered_line_id IS NOT NULL)
		AND (s.reading_order,s.ordinal) BETWEEN (first_span.reading_order,first_span.ordinal) AND (last_span.reading_order,last_span.ordinal)`, norm, recovered, last, trans).Scan(&reconstructed); err != nil || reconstructed != orderedPassage {
		t.Fatal("recovered passage did not follow segmentation content rule")
	}
	searchRecovered := func() *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/taxonomy-search", strings.NewReader(`{"emotion":"joy"}`))
		request.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		return recorder
	}
	recorder = searchRecovered()
	if err = json.Unmarshal(recorder.Body.Bytes(), &result); err != nil || recorder.Code != http.StatusOK || len(result.Leads) != 1 ||
		result.Leads[0].Snippet != orderedPassage || len(result.Leads[0].Pages) != 2 || result.Leads[0].Pages[0] != 2 || result.Leads[0].Pages[1] != 3 {
		t.Fatal("valid recovered reading order or exact cited-page bounds rejected", recorder.Code)
	}
	if _, err = db.Exec(ctx, `UPDATE document_spans SET reading_order=2 WHERE id=$1`, recovered); err != nil {
		t.Fatal("reversed reading-order fixture unavailable")
	}
	recorder = searchRecovered()
	if recorder.Code != http.StatusConflict || !strings.Contains(recorder.Body.String(), `"taxonomy_restart"`) || strings.Contains(recorder.Body.String(), `"leads"`) {
		t.Fatal("genuinely reversed reading order was treated as checked evidence", recorder.Code)
	}
}
