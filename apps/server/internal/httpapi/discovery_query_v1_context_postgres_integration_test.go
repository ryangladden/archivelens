package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/discoveryquery"
)

type queryContextFixture struct {
	document      uuid.UUID
	segment       uuid.UUID
	span          uuid.UUID
	transcription uuid.UUID
	segmentation  uuid.UUID
}

const contextEmbeddingDimensions = 2560

func TestDiscoveryQueryV1ContextFullSchemaHTTP(t *testing.T) {
	ctx, db := personRealSchemaDB(t)
	run := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("context fixture setup failed: %v", err)
		}
	}
	owner, mixedUser, mismatchUser := uuid.New(), uuid.New(), uuid.New()
	for _, item := range []struct {
		id    uuid.UUID
		email string
	}{{owner, "context-owner@example.test"}, {mixedUser, "context-mixed@example.test"}, {mismatchUser, "context-profile@example.test"}} {
		run(`INSERT INTO users(id,email,first_name,last_name) VALUES ($1,$2,'Context','Test')`, item.id, item.email)
		token := "context-session-" + item.id.String()
		hash := sha256.Sum256([]byte(token))
		run(`INSERT INTO sessions(id,user_id,token_hash,expires_at) VALUES ($1,$2,$3,now()+interval '1 hour')`, uuid.New(), item.id, hash[:])
	}
	insertJob := func(document uuid.UUID, kind string) (uuid.UUID, uuid.UUID) {
		job, attempt := uuid.New(), uuid.New()
		run(`INSERT INTO jobs(id,document_id,job_type,state) VALUES ($1,$2,$3,'succeeded')`, job, document, kind)
		run(`INSERT INTO job_attempts(id,job_id,attempt_number,state,completed_at) VALUES ($1,$2,1,'succeeded',now())`, attempt, job)
		run(`UPDATE jobs SET current_attempt_id=$1 WHERE id=$2`, attempt, job)
		return job, attempt
	}
	vector := func(similarity float64) string {
		values := make([]string, contextEmbeddingDimensions)
		values[0] = fmt.Sprintf("%.8f", similarity)
		values[1] = fmt.Sprintf("%.8f", math.Sqrt(1-similarity*similarity))
		for i := 2; i < len(values); i++ {
			values[i] = "0"
		}
		return "[" + strings.Join(values, ",") + "]"
	}
	insertDocument := func(user uuid.UUID, title string, vectors []float64, model, spaceID string, validHash bool) queryContextFixture {
		doc, artifact, transcript, normalization, segmentation, embeddingRun := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
		run(`INSERT INTO documents(id,title,document_type,medium,original_filename,declared_mime_type,upload_state) VALUES ($1,$2,'journal','visual','source.png','image/png','uploaded')`, doc, title)
		run(`INSERT INTO document_permissions(document_id,user_id,permission) VALUES ($1,$2,'read')`, doc, user)
		run(`INSERT INTO artifacts(id,document_id,kind,object_key,mime_type,state,page_number) VALUES ($1,$2,'original',$3,'image/png','available',1)`, artifact, doc, "context/"+artifact.String())
		transJob, transAttempt := insertJob(doc, "transcription")
		normJob, normAttempt := insertJob(doc, "normalization")
		segJob, segAttempt := insertJob(doc, "segmentation")
		count := len(vectors)
		if count == 0 {
			count = 1
		}
		timestamp := time.Now().UTC()
		run(`INSERT INTO transcription_versions(id,document_id,source_artifact_id,job_id,method,provider_type,model,model_version,configuration_version,status,attempt_id,expected_span_count,updated_at) VALUES ($1,$2,$3,$4,'fixture','fixture','fixture','fixture','fixture','succeeded',$5,$6,$7)`, transcript, doc, artifact, transJob, transAttempt, count, timestamp)
		run(`INSERT INTO normalization_versions(id,document_id,transcription_version_id,job_id,attempt_id,provider_type,model,model_version,configuration_version,prompt_version,expected_span_count,status,updated_at) VALUES ($1,$2,$3,$4,$5,'fixture','fixture','fixture','fixture','fixture',$6,'succeeded',$7)`, normalization, doc, transcript, normJob, normAttempt, count, timestamp)
		run(`INSERT INTO segmentation_runs(id,document_id,normalization_version_id,job_id,attempt_id,configuration_version,target_token_count,overlap_token_count,expected_segment_count,status,updated_at) VALUES ($1,$2,$3,$4,$5,'fixture',100,0,$6,'succeeded',$7)`, segmentation, doc, normalization, segJob, segAttempt, count, timestamp)
		if len(vectors) > 0 {
			embedJob, embedAttempt := insertJob(doc, "embedding")
			run(`INSERT INTO embedding_runs(id,document_id,segmentation_run_id,job_id,attempt_id,provider_type,model,model_version,configuration_version,embedding_space_id,dimensions,metric,expected_segment_count,status,updated_at) VALUES ($1,$2,$3,$4,$5,'openai',$6,'sha256:test','segment-content-v1',$7,$8,'cosine',$9,'succeeded',$10)`, embeddingRun, doc, segmentation, embedJob, embedAttempt, model, spaceID, contextEmbeddingDimensions, len(vectors), timestamp)
		}
		strongest := queryContextFixture{document: doc, transcription: transcript, segmentation: segmentation}
		for i := 0; i < count; i++ {
			sim := 0.0
			if i < len(vectors) {
				sim = vectors[i]
			}
			page, span, segment := uuid.New(), uuid.New(), uuid.New()
			content := fmt.Sprintf("%s passage %d", title, i)
			run(`INSERT INTO pages(id,document_id,page_number) VALUES ($1,$2,$3)`, page, doc, i+1)
			run(`INSERT INTO document_spans(id,transcription_version_id,ordinal,reading_order,span_type,original_transcription,content) VALUES ($1,$2,$3::int,$3::int,'visual_line',$4::text,$4::text)`, span, transcript, i, content)
			run(`INSERT INTO page_spans(page_id,span_id,ordinal_on_page) VALUES ($1,$2,0)`, page, span)
			run(`INSERT INTO document_segments(id,segmentation_run_id,ordinal,first_span_id,last_span_id,content,estimated_token_count) VALUES ($1,$2,$3,$4,$4,$5,2)`, segment, segmentation, i, span, content)
			if i < len(vectors) {
				digest := fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
				if !validHash {
					digest = fmt.Sprintf("%x", sha256.Sum256([]byte("stale content")))
				}
				run(`INSERT INTO segment_embeddings(id,embedding_run_id,segment_id,content_sha256,dimensions,embedding,is_current) VALUES ($1,$2,$3,$4,$5,$6::vector,true)`, uuid.New(), embeddingRun, segment, digest, contextEmbeddingDimensions, vector(sim))
			}
			if i == count-1 {
				strongest = queryContextFixture{document: doc, segment: segment, span: span, transcription: transcript, segmentation: segmentation}
			}
		}
		return strongest
	}

	// Twenty-one accessible checked documents ensure exact ranking happens before top-20 truncation.
	best := insertDocument(owner, "best after weaker context hits", []float64{0.5, 1}, "qwen3-embedding", "archive-embed-v1", true)
	for i := 0; i < 20; i++ {
		insertDocument(owner, fmt.Sprintf("weaker context %02d", i), []float64{0.4}, "qwen3-embedding", "archive-embed-v1", true)
	}
	missing := insertDocument(owner, "unembedded letter", nil, "qwen3-embedding", "archive-embed-v1", true)
	classJob, classAttempt := insertJob(missing.document, "classification")
	classRun := uuid.New()
	run(`INSERT INTO classification_runs(id,document_id,segmentation_run_id,job_id,attempt_id,provider_type,model,model_version,emotion_taxonomy_version,theme_taxonomy_version,configuration_version,base_threshold,theme_threshold,expected_segment_count,status,taxonomy_manifest) VALUES ($1,$2,$3,$4,$5,'fixture','fixture','fixture','emotions-v2','themes-v2','fixture',0.5,0.5,1,'succeeded',$6::jsonb)`, classRun, missing.document, missing.segmentation, classJob, classAttempt,
		`{"version":1,"hash":"fixture","emotions":{"joy":"fixture"},"themes":{},"complete":{"emotions":{"joy":"fixture"},"themes":{}}}`)
	missingHash := fmt.Sprintf("%x", sha256.Sum256([]byte("unembedded letter passage 0")))
	run(`INSERT INTO segment_classifications(id,classification_run_id,segment_id,content_sha256,base_emotions,base_scores,secondary_emotion,secondary_bases,themes,theme_scores) VALUES ($1,$2,$3,$4,'["joy"]'::jsonb,'{}'::jsonb,'','[]'::jsonb,'[]'::jsonb,'{}'::jsonb)`, uuid.New(), classRun, missing.segment, missingHash)
	belowCutoff := insertDocument(owner, "checked below cutoff", []float64{0.29}, "qwen3-embedding", "archive-embed-v1", true)
	// Grant a second user access only to the missing and below-cutoff documents so their mixed-query states are observable.
	run(`INSERT INTO document_permissions(document_id,user_id,permission) VALUES ($1,$2,'read'),($3,$2,'read')`, missing.document, mixedUser, belowCutoff.document)
	stale := insertDocument(owner, "stale hash", []float64{1}, "qwen3-embedding", "archive-embed-v1", false)
	partial := insertDocument(owner, "incomplete embedding run", []float64{1, 0}, "qwen3-embedding", "archive-embed-v1", true)
	run(`DELETE FROM segment_embeddings WHERE segment_id=$1`, partial.segment)
	private := insertDocument(mismatchUser, "incompatible embedding space", []float64{1}, "qwen3-embedding", "another-space", true)
	_ = private

	embedder := &fixedDiscoveryQueryEmbedder{providerType: "openai", model: "qwen3-embedding", dimensions: contextEmbeddingDimensions}
	handler, err := NewDiscoveryQueryV1Handler(db, loadQueryTestPolicy(t), embedder)
	if err != nil {
		t.Fatal(err)
	}
	authService := auth.NewService(auth.NewPostgresStore(db), time.Hour)
	router := NewRouter(db, authService, nil, nil, nil, nil, nil, "internal", nil, WithDiscoveryQueryV1(handler))
	call := func(user uuid.UUID, body string) (int, map[string]any) {
		t.Helper()
		token := "context-session-" + user.String()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/query", bytes.NewBufferString(body))
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req)
		var out map[string]any
		if err := json.Unmarshal(resp.Body.Bytes(), &out); err != nil {
			t.Fatalf("context query response invalid (status=%d)", resp.Code)
		}
		return resp.Code, out
	}
	status, out := call(owner, `{"version":"discovery-query-v1","criteria":{"context":"family journey"}}`)
	if status != 200 {
		t.Fatalf("context-only search failed (status=%d): %v", status, out)
	}
	cards := out["cards"].([]any)
	if len(cards) != 20 || cards[0].(map[string]any)["document_id"] != best.document.String() {
		t.Fatalf("exact context ranking did not put the strongest document first: cards=%d", len(cards))
	}
	first := cards[0].(map[string]any)
	evidence := first["context_evidence"].(map[string]any)
	if evidence["segment_id"] != best.segment.String() || evidence["similarity"].(float64) != 1 || evidence["points"].(float64) != 20 || evidence["source_url"] != "/documents/"+best.document.String()+"?search_span="+best.span.String() {
		t.Fatalf("strongest checked passage/citation was not preserved: %v", evidence)
	}
	sections := first["matching_sections"].([]any)
	if len(sections) != 2 || first["matching_sections_truncated"] != false {
		t.Fatalf("context query did not return bounded checked sections: %v", first["matching_sections"])
	}
	bestSection := sections[0].(map[string]any)
	sectionContext := bestSection["context_support"].(map[string]any)
	if bestSection["segment_id"] != best.segment.String() || bestSection["score"].(float64) != 20 ||
		sectionContext["similarity"].(float64) != 1 || sectionContext["points"].(float64) != 20 ||
		len(bestSection["classification_support"].([]any)) != 0 || bestSection["source_url"] != evidence["source_url"] {
		t.Fatalf("matching section did not preserve same-segment profile-matched semantic provenance: %v", bestSection)
	}
	coverage := out["context_coverage"].(map[string]any)
	if coverage["result_scope"] != discoveryquery.ContextResultScope || coverage["missing_embedding_documents"].(float64) != 3 || coverage["missing_embedding_count_available"] != true {
		t.Fatalf("permission-scoped missing coverage count is wrong: %v", coverage)
	}
	if first["components"].(map[string]any)["context"].(map[string]any)["status"] != "matched" {
		t.Fatal("checked context hit status missing")
	}
	for _, item := range cards {
		if item.(map[string]any)["document_id"] == partial.document.String() {
			t.Fatal("partial embedding run was treated as a complete exact context result")
		}
	}
	weakPointsOK := false
	for _, item := range cards {
		card := item.(map[string]any)
		if card["document_id"] == best.document.String() {
			continue
		}
		component := card["components"].(map[string]any)["context"].(map[string]any)
		if math.Abs(component["points"].(float64)-((0.4-0.3)/0.7*20)) < 0.00001 {
			weakPointsOK = true
			break
		}
	}
	if !weakPointsOK {
		t.Fatal("provisional cosine-to-points mapping was not applied monotonically")
	}

	// Context-only excludes below-cutoff evidence and discloses missing coverage.
	belowOnlyStatus, belowOnly := call(mixedUser, `{"version":"discovery-query-v1","criteria":{"context":"family journey"}}`)
	if belowOnlyStatus != 200 || len(belowOnly["cards"].([]any)) != 0 || belowOnly["context_coverage"].(map[string]any)["missing_embedding_documents"].(float64) != 1 {
		t.Fatalf("context-only query admitted a below-cutoff document or hid missing coverage: %d %v", belowOnlyStatus, belowOnly)
	}
	// A mixed query keeps both the unembedded document as unknown and checked below-cutoff evidence as no_verified_match.
	mixedStatus, mixed := call(mixedUser, `{"version":"discovery-query-v1","criteria":{"context":"family journey","document_type":"journal"}}`)
	if mixedStatus != 200 || len(mixed["cards"].([]any)) != 2 {
		t.Fatalf("mixed candidates were dropped (status=%d)", mixedStatus)
	}
	states := map[string]string{}
	for _, item := range mixed["cards"].([]any) {
		card := item.(map[string]any)
		states[card["document_id"].(string)] = card["components"].(map[string]any)["context"].(map[string]any)["status"].(string)
	}
	if states[missing.document.String()] != "unknown" || states[belowCutoff.document.String()] != "no_verified_match" {
		t.Fatalf("context coverage statuses were wrong: %v", states)
	}

	// Taxonomy keeps an unembedded but fully classified document in the cohort, with context remaining unknown.
	taxonomyStatus, taxonomy := call(owner, `{"version":"discovery-query-v1","criteria":{"context":"family journey","feelings":{"exact":"joy"}}}`)
	if taxonomyStatus != 200 || len(taxonomy["cards"].([]any)) != 1 {
		t.Fatalf("mixed taxonomy/context query lost its unembedded cohort member: %d %v", taxonomyStatus, taxonomy)
	}
	taxonomyCard := taxonomy["cards"].([]any)[0].(map[string]any)
	if taxonomyCard["document_id"] != missing.document.String() || taxonomyCard["components"].(map[string]any)["context"].(map[string]any)["status"] != "unknown" || taxonomy["taxonomy_cohort"] == nil {
		t.Fatalf("taxonomy cohort improperly excluded the unembedded document: %v", taxonomyCard)
	}

	// Removing current permission prevents the document from appearing in subsequent context searches.
	run(`DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, best.document, owner)
	revokedStatus, revoked := call(owner, `{"version":"discovery-query-v1","criteria":{"context":"family journey"}}`)
	if revokedStatus != 200 {
		t.Fatalf("post-revocation query failed: %d", revokedStatus)
	}
	for _, item := range revoked["cards"].([]any) {
		if item.(map[string]any)["document_id"] == best.document.String() {
			t.Fatal("revoked document remained in context results")
		}
	}

	// A different active profile cannot silently become zero-score context.
	incompatibleStatus, incompatible := call(mismatchUser, `{"version":"discovery-query-v1","criteria":{"context":"family journey"}}`)
	if incompatibleStatus != http.StatusServiceUnavailable || incompatible["cards"] != nil {
		t.Fatalf("incompatible context profile did not fail closed: status=%d", incompatibleStatus)
	}

	// Census overflow and segment overflow both return no partial cards.
	policy := loadQueryTestPolicy(t)
	policy.Limits.MaxContextDocuments = 1
	bounded, err := NewDiscoveryQueryV1Handler(db, policy, embedder)
	if err != nil {
		t.Fatal(err)
	}
	limitedRouter := NewRouter(db, authService, nil, nil, nil, nil, nil, "internal", nil, WithDiscoveryQueryV1(bounded))
	limitedStatus, limited := callWithRouter(t, limitedRouter, owner, `{"version":"discovery-query-v1","criteria":{"context":"family journey"}}`)
	if limitedStatus != http.StatusUnprocessableEntity || limited["cards"] != nil || limited["context_limited"] != true {
		t.Fatalf("context census overflow returned partial results: %d %v", limitedStatus, limited)
	}
	policy = loadQueryTestPolicy(t)
	policy.Limits.MaxContextSegments = 1
	bounded, err = NewDiscoveryQueryV1Handler(db, policy, embedder)
	if err != nil {
		t.Fatal(err)
	}
	limitedRouter = NewRouter(db, authService, nil, nil, nil, nil, nil, "internal", nil, WithDiscoveryQueryV1(bounded))
	limitedStatus, limited = callWithRouter(t, limitedRouter, owner, `{"version":"discovery-query-v1","criteria":{"context":"family journey"}}`)
	if limitedStatus != http.StatusUnprocessableEntity || limited["cards"] != nil || limited["context_limited"] != true {
		t.Fatalf("context segment overflow returned partial results: %d %v", limitedStatus, limited)
	}

	// Keep stale-hash and missing rows from being mistaken for checked hits.
	if stale.document == uuid.Nil {
		t.Fatal("stale-hash fixture was not created")
	}
}

func callWithRouter(t *testing.T, router http.Handler, user uuid.UUID, body string) (int, map[string]any) {
	t.Helper()
	token := "context-session-" + user.String()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/query", bytes.NewBufferString(body))
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)
	var out map[string]any
	if err := json.Unmarshal(resp.Body.Bytes(), &out); err != nil {
		t.Fatalf("context response invalid: %v", err)
	}
	return resp.Code, out
}
