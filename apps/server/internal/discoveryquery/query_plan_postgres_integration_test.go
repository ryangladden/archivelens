package discoveryquery

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// This profile test creates a disposable full-schema database from the
// explicitly supplied test endpoint. It never uses the application database.
func TestPersonEvidenceBoundStopsAtLimitPlusOneInPostgresPlan(t *testing.T) {
	url := os.Getenv("ARCHIVELENS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("ARCHIVELENS_TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	adminConfig, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal("isolated profile database configuration invalid")
	}
	adminConfig.ConnConfig.Database = "postgres"
	admin, err := pgxpool.NewWithConfig(ctx, adminConfig)
	if err != nil {
		t.Fatal("isolated profile database unavailable")
	}
	defer admin.Close()
	databaseName := "query_profile_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err = admin.Exec(ctx, "CREATE DATABASE "+databaseName); err != nil {
		t.Fatal("could not create isolated profile database")
	}
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanupCancel()
		if _, cleanupErr := admin.Exec(cleanupCtx, "DROP DATABASE "+databaseName+" WITH (FORCE)"); cleanupErr != nil {
			t.Error("isolated profile database cleanup failed")
		}
	}()

	dbConfig, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal("isolated profile database configuration invalid")
	}
	dbConfig.ConnConfig.Database = databaseName
	if dbConfig.ConnConfig.RuntimeParams == nil {
		dbConfig.ConnConfig.RuntimeParams = map[string]string{}
	}
	dbConfig.ConnConfig.RuntimeParams["search_path"] = "public"
	db, err := pgxpool.NewWithConfig(ctx, dbConfig)
	if err != nil {
		t.Fatal("isolated profile database unavailable")
	}
	defer db.Close()
	var currentDatabase string
	if err = db.QueryRow(ctx, `SELECT current_database()`).Scan(&currentDatabase); err != nil || currentDatabase != databaseName {
		t.Fatal("refusing to profile outside disposable database")
	}
	if _, err = db.Exec(ctx, `CREATE EXTENSION vector`); err != nil {
		t.Fatal("vector extension unavailable in disposable database")
	}
	migrations, err := filepath.Glob("../../migrations/*.up.sql")
	if err != nil || len(migrations) != 41 {
		t.Fatal("ordered full migration set through 000041 unavailable")
	}
	sort.Strings(migrations)
	for i, migration := range migrations {
		if !strings.HasPrefix(filepath.Base(migration), fmt.Sprintf("%06d_", i+1)) {
			t.Fatal("migration sequence gap")
		}
		contents, readErr := os.ReadFile(migration)
		if readErr != nil {
			t.Fatal("migration file unavailable")
		}
		if _, err = db.Exec(ctx, string(contents)); err != nil {
			t.Fatalf("isolated migration %06d failed", i+1)
		}
	}

	user, document := uuid.New(), uuid.New()
	if _, err = db.Exec(ctx, `INSERT INTO users(id,email,first_name,last_name) VALUES ($1,'profile@example.test','Plan','Owner')`, user); err != nil {
		t.Fatal("profile fixture setup failed")
	}
	if _, err = db.Exec(ctx, `INSERT INTO documents(id,title,document_type,medium,original_filename,declared_mime_type,upload_state) VALUES ($1,'profile fixture','letter','visual','source.png','image/png','uploaded')`, document); err != nil {
		t.Fatal("profile fixture setup failed")
	}
	if _, err = db.Exec(ctx, `INSERT INTO document_permissions(document_id,user_id,permission) VALUES ($1,$2,'read')`, document, user); err != nil {
		t.Fatal("profile fixture setup failed")
	}
	for i := 0; i < 100; i++ {
		person := uuid.New()
		if _, err = db.Exec(ctx, `INSERT INTO persons(id,first_name,portrait_filename,portrait_mime_type) VALUES ($1,'PlanPerson','test.png','image/png')`, person); err != nil {
			t.Fatal("profile fixture setup failed")
		}
		if _, err = db.Exec(ctx, `INSERT INTO person_permissions(person_id,user_id,permission) VALUES ($1,$2,'read')`, person, user); err != nil {
			t.Fatal("profile fixture setup failed")
		}
		if _, err = db.Exec(ctx, `INSERT INTO persons_documents(person_id,document_id,role) VALUES ($1,$2,'author')`, person, document); err != nil {
			t.Fatal("profile fixture setup failed")
		}
	}

	const personCap = 2
	planArgs := []any{
		1001, user, false, "letter", false, nil, nil, 5, 5.0, 5.0, 20,
		[]string{"PlanPerson"}, "", []string{}, []string{}, "", 1, 0, 20.0, 15.0, personCap + 1,
		[]string{}, []string{}, []string{}, []string{}, 10001, 10001, 15.0, 5.0, 15.0, 5.0, false,
		false, 10001, 100001, 0.3, 20.0, "", "", "", "", 768, "cosine", "", "archive-embed-v1",
		[]string{}, []string{}, maxMatchingSections,
	}
	rows, err := db.Query(ctx, "EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) "+querySQL, planArgs...)
	if err != nil {
		t.Fatal("bounded Discovery SQL plan failed")
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			t.Fatalf("bounded Discovery SQL plan returned no profile: %v", err)
		}
		t.Fatal("bounded Discovery SQL plan returned no profile")
	}
	var planJSON []byte
	if err = rows.Scan(&planJSON); err != nil {
		t.Fatal("bounded Discovery SQL plan could not be read")
	}
	var profile []map[string]any
	if err = json.Unmarshal(planJSON, &profile); err != nil || len(profile) != 1 {
		t.Fatal("bounded Discovery SQL plan was malformed")
	}
	planningRoot, ok := profile[0]["Plan"].(map[string]any)
	if !ok {
		t.Fatal("bounded Discovery SQL plan omitted its root")
	}
	limitRows, limitLoops := findLimitActualRows(planningRoot)
	if limitRows != float64(personCap+1) || limitLoops != 1 {
		t.Fatalf("Person-match Limit profile did not stop at cap+1 (actual_rows=%v loops=%v)", limitRows, limitLoops)
	}
	executionMS, _ := profile[0]["Execution Time"].(float64)
	t.Logf("Person-match Limit actual_rows=%d loops=%d; query execution_ms=%.3f; full_schema=true", int(limitRows), int(limitLoops), executionMS)
	profileLowMatchTaxonomyPlan(t, ctx, db)
	verifyQueryDeadlineWithoutPartialCards(t, ctx, db, user)
}

// This opt-in synthetic profile measures the full query with a low taxonomy-match rate.
// It is a plan/regression probe, not representative production latency or search quality.
func profileLowMatchTaxonomyPlan(t *testing.T, ctx context.Context, db *pgxpool.Pool) {
	t.Helper()
	user := uuid.New()
	if _, err := db.Exec(ctx, `INSERT INTO users(id,email,first_name,last_name) VALUES ($1,$2,'Plan','Taxonomy')`, user, "taxonomy-plan-"+user.String()+"@example.test"); err != nil {
		t.Fatal("isolated low-match profile user setup failed")
	}
	insertJob := func(document uuid.UUID, kind string) (uuid.UUID, uuid.UUID) {
		job, attempt := uuid.New(), uuid.New()
		if _, err := db.Exec(ctx, `INSERT INTO jobs(id,document_id,job_type,state) VALUES ($1,$2,$3,'succeeded')`, job, document, kind); err != nil {
			t.Fatal("isolated low-match profile job setup failed")
		}
		if _, err := db.Exec(ctx, `INSERT INTO job_attempts(id,job_id,attempt_number,state,completed_at) VALUES ($1,$2,1,'succeeded',now())`, attempt, job); err != nil {
			t.Fatal("isolated low-match profile attempt setup failed")
		}
		if _, err := db.Exec(ctx, `UPDATE jobs SET current_attempt_id=$1 WHERE id=$2`, attempt, job); err != nil {
			t.Fatal("isolated low-match profile current attempt setup failed")
		}
		return job, attempt
	}
	for i := 0; i < 1000; i++ {
		document, artifact, transcription, normalization, segmentation, classification := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
		if _, err := db.Exec(ctx, `INSERT INTO documents(id,title,document_type,medium,original_filename,declared_mime_type,upload_state) VALUES ($1,'low-match profile','letter','visual','source.png','image/png','uploaded')`, document); err != nil {
			t.Fatal("isolated low-match profile document setup failed")
		}
		if _, err := db.Exec(ctx, `INSERT INTO document_permissions(document_id,user_id,permission) VALUES ($1,$2,'read')`, document, user); err != nil {
			t.Fatal("isolated low-match profile permission setup failed")
		}
		if _, err := db.Exec(ctx, `INSERT INTO artifacts(id,document_id,kind,object_key,mime_type,state,page_number) VALUES ($1,$2,'original',$3,'image/png','available',1)`, artifact, document, "taxonomy-profile/"+artifact.String()); err != nil {
			t.Fatal("isolated low-match profile artifact setup failed")
		}
		transJob, transAttempt := insertJob(document, "transcription")
		normJob, normAttempt := insertJob(document, "normalization")
		segJob, segAttempt := insertJob(document, "segmentation")
		classJob, classAttempt := insertJob(document, "classification")
		embedJob, embedAttempt := insertJob(document, "embedding")
		stamp := time.Date(2026, time.January, 1, 0, 0, i, 0, time.UTC)
		if _, err := db.Exec(ctx, `INSERT INTO transcription_versions(id,document_id,source_artifact_id,job_id,method,provider_type,model,model_version,configuration_version,status,attempt_id,expected_span_count,updated_at) VALUES ($1,$2,$3,$4,'fixture','fixture','fixture','fixture','fixture','succeeded',$5,1,$6)`, transcription, document, artifact, transJob, transAttempt, stamp); err != nil {
			t.Fatal("isolated low-match profile transcription setup failed")
		}
		if _, err := db.Exec(ctx, `INSERT INTO normalization_versions(id,document_id,transcription_version_id,job_id,attempt_id,provider_type,model,model_version,configuration_version,prompt_version,expected_span_count,status,updated_at) VALUES ($1,$2,$3,$4,$5,'fixture','fixture','fixture','fixture','fixture',1,'succeeded',$6)`, normalization, document, transcription, normJob, normAttempt, stamp); err != nil {
			t.Fatal("isolated low-match profile normalization setup failed")
		}
		if _, err := db.Exec(ctx, `INSERT INTO segmentation_runs(id,document_id,normalization_version_id,job_id,attempt_id,configuration_version,target_token_count,overlap_token_count,expected_segment_count,status,updated_at) VALUES ($1,$2,$3,$4,$5,'fixture',100,0,1,'succeeded',$6)`, segmentation, document, normalization, segJob, segAttempt, stamp); err != nil {
			t.Fatal("isolated low-match profile segmentation setup failed")
		}
		if _, err := db.Exec(ctx, `INSERT INTO classification_runs(id,document_id,segmentation_run_id,job_id,attempt_id,provider_type,model,model_version,emotion_taxonomy_version,theme_taxonomy_version,configuration_version,base_threshold,theme_threshold,expected_segment_count,status,updated_at,taxonomy_manifest) VALUES ($1,$2,$3,$4,$5,'fixture','fixture','fixture','emotions-v2','themes-v2','fixture',0.5,0.5,1,'succeeded',$6,$7::jsonb)`, classification, document, segmentation, classJob, classAttempt, stamp,
			`{"version":1,"hash":"fixture","emotions":{"joy":"fixture","sadness":"fixture"},"themes":{},"complete":{"emotions":{"joy":"fixture","sadness":"fixture"},"themes":{}}}`); err != nil {
			t.Fatal("isolated low-match profile classification setup failed")
		}
		span, segment := uuid.New(), uuid.New()
		page := uuid.New()
		if _, err := db.Exec(ctx, `INSERT INTO pages(id,document_id,page_number) VALUES ($1,$2,1)`, page, document); err != nil {
			t.Fatal("isolated low-match profile page setup failed")
		}
		if _, err := db.Exec(ctx, `INSERT INTO document_spans(id,transcription_version_id,ordinal,reading_order,span_type,original_transcription,content) VALUES ($1,$2,0,0,'visual_line','profile passage','profile passage')`, span, transcription); err != nil {
			t.Fatal("isolated low-match profile span setup failed")
		}
		if _, err := db.Exec(ctx, `INSERT INTO page_spans(page_id,span_id,ordinal_on_page) VALUES ($1,$2,0)`, page, span); err != nil {
			t.Fatal("isolated low-match profile page-span setup failed")
		}
		if _, err := db.Exec(ctx, `INSERT INTO document_segments(id,segmentation_run_id,ordinal,first_span_id,last_span_id,content,estimated_token_count) VALUES ($1,$2,0,$3,$3,'profile passage',2)`, segment, segmentation, span); err != nil {
			t.Fatal("isolated low-match profile segment setup failed")
		}
		label := `[]`
		if i == 0 {
			label = `["joy"]`
		} else {
			label = `["sadness"]`
		}
		hash := fmt.Sprintf("%x", sha256.Sum256([]byte("profile passage")))
		if _, err := db.Exec(ctx, `INSERT INTO segment_classifications(id,classification_run_id,segment_id,content_sha256,base_emotions,base_scores,secondary_emotion,secondary_bases,themes,theme_scores) VALUES ($1,$2,$3,$4,$5::jsonb,'{}'::jsonb,'','[]'::jsonb,'[]'::jsonb,'{}'::jsonb)`, uuid.New(), classification, segment, hash, label); err != nil {
			t.Fatal("isolated low-match profile evidence setup failed")
		}
		embeddingRun := uuid.New()
		if _, err := db.Exec(ctx, `INSERT INTO embedding_runs(id,document_id,segmentation_run_id,job_id,attempt_id,provider_type,model,model_version,configuration_version,embedding_space_id,dimensions,metric,expected_segment_count,status,updated_at) VALUES ($1,$2,$3,$4,$5,'ollama','bge-m3','sha256:profile','segment-content-v1','archive-embed-v1',768,'cosine',1,'succeeded',$6)`, embeddingRun, document, segmentation, embedJob, embedAttempt, stamp); err != nil {
			t.Fatal("isolated low-match embedding run setup failed")
		}
		similarity := 0.1
		if i == 0 {
			similarity = 0.9
		}
		vectorValues := make([]string, 768)
		vectorValues[0] = fmt.Sprintf("%.8f", similarity)
		vectorValues[1] = fmt.Sprintf("%.8f", math.Sqrt(1-similarity*similarity))
		for j := 2; j < len(vectorValues); j++ {
			vectorValues[j] = "0"
		}
		vectorLiteral := "[" + strings.Join(vectorValues, ",") + "]"
		if _, err := db.Exec(ctx, `INSERT INTO segment_embeddings(id,embedding_run_id,segment_id,content_sha256,dimensions,embedding,is_current) VALUES ($1,$2,$3,$4,768,$5::vector,true)`, uuid.New(), embeddingRun, segment, hash, vectorLiteral); err != nil {
			t.Fatal("isolated low-match embedding setup failed")
		}
	}
	args := []any{1001, user, false, "letter", false, nil, nil, 5, 5.0, 5.0, 20, []string{}, "", []string{}, []string{}, "", 0, 0, 20.0, 15.0, 10001,
		[]string{"joy"}, []string{}, []string{}, []string{}, 10001, 10001, 15.0, 5.0, 15.0, 5.0, true,
		false, 10001, 100001, 0.3, 20.0, "", "", "", "", 768, "cosine", "", "archive-embed-v1", []string{}, []string{}, maxMatchingSections}
	var raw []byte
	if err := db.QueryRow(ctx, `EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) `+querySQL, args...).Scan(&raw); err != nil {
		t.Fatal("low-match full-query plan failed")
	}
	var profile []struct {
		Plan struct {
			ActualRows       float64 `json:"Actual Rows"`
			SharedHitBlocks  int64   `json:"Shared Hit Blocks"`
			SharedReadBlocks int64   `json:"Shared Read Blocks"`
		} `json:"Plan"`
		ExecutionTime float64 `json:"Execution Time"`
	}
	if err := json.Unmarshal(raw, &profile); err != nil || len(profile) != 1 || profile[0].Plan.ActualRows != 1 {
		t.Fatalf("low-match profile did not produce its single checked candidate: %v", err)
	}
	t.Logf("synthetic low-match classification query: 1000 complete authorized documents, 1 matching segment, output_rows=1, execution_ms=%.3f, shared_hits=%d, shared_reads=%d; not production latency", profile[0].ExecutionTime, profile[0].Plan.SharedHitBlocks, profile[0].Plan.SharedReadBlocks)

	contextArgs := append([]any(nil), args...)
	contextArgs[32], contextArgs[33], contextArgs[34] = true, 10001, 100001
	contextArgs[35], contextArgs[36] = 0.3, 20.0
	contextArgs[37], contextArgs[38], contextArgs[39], contextArgs[40] = "ollama", "bge-m3", "sha256:profile", "segment-content-v1"
	contextArgs[41], contextArgs[42] = 768, "cosine"
	queryVector := make([]string, 768)
	queryVector[0] = "1"
	for i := 1; i < len(queryVector); i++ {
		queryVector[i] = "0"
	}
	contextArgs[43] = "[" + strings.Join(queryVector, ",") + "]"
	contextArgs[44] = "archive-embed-v1"
	if err := db.QueryRow(ctx, `EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) `+querySQL, contextArgs...).Scan(&raw); err != nil {
		t.Fatal("low-match exact-context plan failed")
	}
	profile = nil
	if err := json.Unmarshal(raw, &profile); err != nil || len(profile) != 1 || profile[0].Plan.ActualRows != 1 {
		t.Fatalf("exact context profile did not return its one checked hit: %v", err)
	}
	t.Logf("synthetic exact-context profile: 1000 authorized classified documents/segments, 1 above-cutoff hit, exact full-scope scan, output_rows=1, execution_ms=%.3f, shared_hits=%d, shared_reads=%d; not production latency", profile[0].ExecutionTime, profile[0].Plan.SharedHitBlocks, profile[0].Plan.SharedReadBlocks)
}

func verifyQueryDeadlineWithoutPartialCards(t *testing.T, ctx context.Context, db *pgxpool.Pool, user uuid.UUID) {
	t.Helper()
	policyFile, err := os.Open("../../../../config/discovery-query-v1.json")
	if err != nil {
		t.Fatal("query deadline policy unavailable")
	}
	policy, err := LoadPolicy(policyFile)
	_ = policyFile.Close()
	if err != nil {
		t.Fatal("query deadline policy invalid")
	}
	policy.Limits.SQLQueryTimeoutMS = 200
	lockTx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal("could not establish isolated timeout lock")
	}
	defer lockTx.Rollback(ctx)
	if _, err = lockTx.Exec(ctx, `LOCK TABLE documents IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal("could not establish isolated timeout lock")
	}
	request := Request{}
	request.Criteria.Feelings.Exact = "joy"
	started := time.Now()
	result, err := (Store{DB: db, Policy: policy}).Search(ctx, user, request, nil, DateRange{})
	elapsed := time.Since(started)
	if !errors.Is(err, ErrQueryTimeout) || len(result.Cards) != 0 || result.TaxonomyCohort == nil ||
		result.TaxonomyCohort.ExcludedDocumentCountAvailable || result.TaxonomyCohort.ExcludedUnclassifiedDocuments != nil || elapsed > 3*time.Second {
		t.Fatalf("SQL deadline did not fail safely without cards (err=%v cards=%d elapsed=%s)", err, len(result.Cards), elapsed)
	}
}

func findLimitActualRows(node map[string]any) (float64, float64) {
	if node["Node Type"] == "Limit" {
		rows, _ := node["Actual Rows"].(float64)
		loops, _ := node["Actual Loops"].(float64)
		return rows, loops
	}
	children, _ := node["Plans"].([]any)
	for _, child := range children {
		if childNode, ok := child.(map[string]any); ok {
			if rows, loops := findLimitActualRows(childNode); rows > 0 {
				return rows, loops
			}
		}
	}
	return 0, 0
}
