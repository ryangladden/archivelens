package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/discoveryquery"
	"github.com/ryangladden/archivelens/apps/server/internal/jobs"
)

type queryV1ClassificationSegmentFixture struct {
	Content      string
	Emotions     []string
	Secondary    string
	Themes       []string
	Pages        []int
	RecoveredAt  int
	OmitClassRow bool
}

type queryV1ClassifiedDocumentFixture struct {
	DocumentID          uuid.UUID
	ArtifactID          uuid.UUID
	TranscriptionID     uuid.UUID
	NormalizationID     uuid.UUID
	SegmentationRunID   uuid.UUID
	ClassificationRunID uuid.UUID
	SegmentIDs          []uuid.UUID
}

func TestDiscoveryQueryV1ClassificationFullSchemaHTTP(t *testing.T) {
	previousGinMode := gin.Mode()
	gin.SetMode(gin.ReleaseMode)
	defer gin.SetMode(previousGinMode)
	originalTaxonomy := jobs.ActiveClassificationTaxonomy()
	originalJoyDefinition := originalTaxonomy.Manifest.Emotions["joy"]
	defer jobs.SetActiveClassificationTaxonomy(originalTaxonomy)
	customConfig := `version: 1
classification:
  emotions:
    include_defaults: true
    gated: true
    tags:
      joy:
        criteria:
          classification: "A newly overridden definition of the author's expressed joy."
          query: "Search for the author's expressed joy."
        secondary_tags:
          newly_introduced:
            criteria:
              classification: "A distinct newly introduced joyful tone."
              query: "Search for the author's newly introduced joyful tone."
`
	customConfigPath := filepath.Join(t.TempDir(), "classification-taxonomy.yaml")
	if err := os.WriteFile(customConfigPath, []byte(customConfig), 0o600); err != nil {
		t.Fatal("custom taxonomy fixture could not be written")
	}
	customTaxonomy, err := jobs.LoadClassificationTaxonomy(customConfigPath)
	if err != nil || customTaxonomy.Manifest.Emotions["joy"] == originalJoyDefinition || customTaxonomy.SecondaryEmotions["newly_introduced"].Key != "newly_introduced" {
		t.Fatal("custom taxonomy fixture did not override joy and add a queryable label")
	}
	jobs.SetActiveClassificationTaxonomy(customTaxonomy)
	ctx, db := personRealSchemaDB(t)
	run := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatal("isolated classification fixture setup failed")
		}
	}
	emotionKeys, themeKeys, taxonomyErr := jobs.DiscoveryTaxonomyLabelsForThemeVersion("themes-v2")
	if taxonomyErr != nil {
		t.Fatal(taxonomyErr)
	}
	manifest := jobs.TaxonomyManifest{Version: originalTaxonomy.Manifest.Version, Hash: originalTaxonomy.Hash, Emotions: map[string]string{}, Themes: map[string]string{}}
	for key := range emotionKeys {
		manifest.Emotions[key] = "legacy"
	}
	for key := range themeKeys {
		manifest.Themes[key] = "legacy"
	}
	manifest.Complete = map[string]map[string]string{"emotions": {}, "themes": {}}
	for key, definition := range manifest.Emotions {
		manifest.Complete["emotions"][key] = definition
	}
	for key, definition := range manifest.Themes {
		manifest.Complete["themes"][key] = definition
	}
	manifest.Emotions["joy"] = originalJoyDefinition
	manifest.Complete["emotions"]["joy"] = originalJoyDefinition
	manifestJSON, marshalErr := json.Marshal(manifest)
	if marshalErr != nil {
		t.Fatal(marshalErr)
	}
	owner, other, emptyOwner := uuid.New(), uuid.New(), uuid.New()
	nextDocumentNumber := 1
	run(`INSERT INTO users(id,email,first_name,last_name) VALUES ($1,'query-v1-class-owner@example.test','Test','Owner'),($2,'query-v1-class-other@example.test','Test','Other'),($3,'query-v1-class-empty@example.test','Test','Empty')`, owner, other, emptyOwner)
	token, emptyToken := "isolated-query-v1-classification-session", "isolated-query-v1-empty-session"
	for user, sessionToken := range map[uuid.UUID]string{owner: token, emptyOwner: emptyToken} {
		tokenHash := sha256.Sum256([]byte(sessionToken))
		run(`INSERT INTO sessions(id,user_id,token_hash,expires_at) VALUES ($1,$2,$3,now()+interval '1 hour')`, uuid.New(), user, tokenHash[:])
	}

	addDocument := func(user uuid.UUID, title string, segments []queryV1ClassificationSegmentFixture, withClassification bool) queryV1ClassifiedDocumentFixture {
		t.Helper()
		fixture := queryV1ClassifiedDocumentFixture{DocumentID: uuid.MustParse(fmt.Sprintf("00000000-0000-4000-8000-%012d", nextDocumentNumber)),
			ArtifactID: uuid.New(), TranscriptionID: uuid.New(), NormalizationID: uuid.New(), SegmentationRunID: uuid.New(),
			ClassificationRunID: uuid.New(), SegmentIDs: make([]uuid.UUID, 0, len(segments))}
		nextDocumentNumber++
		run(`INSERT INTO documents(id,title,document_type,medium,document_date,document_date_precision,original_filename,declared_mime_type,upload_state) VALUES ($1,$2,'letter','visual','2020-01-01','day','source.png','image/png','uploaded')`, fixture.DocumentID, title)
		run(`INSERT INTO document_permissions(document_id,user_id,permission) VALUES ($1,$2,'read')`, fixture.DocumentID, user)
		run(`INSERT INTO artifacts(id,document_id,kind,object_key,mime_type,state,page_number,source_filename,declared_mime_type) VALUES ($1,$2,'original',$3,'image/png','available',1,'source.png','image/png')`, fixture.ArtifactID, fixture.DocumentID, "query-v1-test/"+fixture.ArtifactID.String())
		insertJob := func(jobType string) (uuid.UUID, uuid.UUID) {
			job, attempt := uuid.New(), uuid.New()
			run(`INSERT INTO jobs(id,document_id,job_type,state) VALUES ($1,$2,$3,'succeeded')`, job, fixture.DocumentID, jobType)
			run(`INSERT INTO job_attempts(id,job_id,attempt_number,state,completed_at) VALUES ($1,$2,1,'succeeded',now())`, attempt, job)
			run(`UPDATE jobs SET current_attempt_id=$1 WHERE id=$2`, attempt, job)
			return job, attempt
		}
		transcriptionJob, transcriptionAttempt := insertJob("transcription")
		normalizationJob, normalizationAttempt := insertJob("normalization")
		segmentationJob, segmentationAttempt := insertJob("segmentation")
		classificationJob, classificationAttempt := insertJob("classification")
		now := time.Now().UTC()
		run(`INSERT INTO transcription_versions(id,document_id,source_artifact_id,job_id,method,provider_type,model,model_version,configuration_version,status,attempt_id,expected_span_count,updated_at) VALUES ($1,$2,$3,$4,'fixture','fixture','fixture','fixture','fixture','succeeded',$5,$6,$7)`,
			fixture.TranscriptionID, fixture.DocumentID, fixture.ArtifactID, transcriptionJob, transcriptionAttempt, maxInt(1, totalFixtureSpans(segments)), now)
		run(`INSERT INTO normalization_versions(id,document_id,transcription_version_id,job_id,attempt_id,provider_type,model,model_version,configuration_version,prompt_version,expected_span_count,status,updated_at) VALUES ($1,$2,$3,$4,$5,'fixture','fixture','fixture','fixture','fixture',$6,'succeeded',$7)`,
			fixture.NormalizationID, fixture.DocumentID, fixture.TranscriptionID, normalizationJob, normalizationAttempt, maxInt(1, totalFixtureSpans(segments)), now)
		run(`INSERT INTO segmentation_runs(id,document_id,normalization_version_id,job_id,attempt_id,configuration_version,target_token_count,overlap_token_count,expected_segment_count,status,updated_at) VALUES ($1,$2,$3,$4,$5,'fixture',100,0,$6,'succeeded',$7)`,
			fixture.SegmentationRunID, fixture.DocumentID, fixture.NormalizationID, segmentationJob, segmentationAttempt, len(segments), now)
		if withClassification {
			run(`INSERT INTO classification_runs(id,document_id,segmentation_run_id,job_id,attempt_id,provider_type,model,model_version,emotion_taxonomy_version,theme_taxonomy_version,configuration_version,base_threshold,theme_threshold,expected_segment_count,status,updated_at,taxonomy_manifest) VALUES ($1,$2,$3,$4,$5,'fixture','fixture','fixture','emotions-v2','themes-v2','fixture',0.5,0.5,$6,'succeeded',$7,$8::jsonb)`,
				fixture.ClassificationRunID, fixture.DocumentID, fixture.SegmentationRunID, classificationJob, classificationAttempt, len(segments), now, manifestJSON)
		}
		ordinal := 0
		for segmentIndex, segment := range segments {
			pages := segment.Pages
			if len(pages) == 0 {
				pages = []int{1}
			}
			spans := make([]uuid.UUID, len(pages))
			for pageIndex, pageNumber := range pages {
				spans[pageIndex] = uuid.New()
				readingOrder := float64(ordinal)
				var recovered any
				if segment.RecoveredAt > 0 && pageIndex == segment.RecoveredAt {
					recoveredID := uuid.New()
					recovered = recoveredID
					run(`INSERT INTO document_recovered_lines(id,document_id,page_number,polygon,content,reading_order,created_by) VALUES ($1,$2,$3,'{}'::jsonb,$4,$5,$6)`,
						recoveredID, fixture.DocumentID, pageNumber, fmt.Sprintf("recovered source line %d", pageIndex), readingOrder, user)
				}
				run(`INSERT INTO document_spans(id,transcription_version_id,ordinal,reading_order,span_type,original_transcription,content,recovered_line_id) VALUES ($1,$2,$3,$4,'visual_line',$5,$5,$6)`,
					spans[pageIndex], fixture.TranscriptionID, ordinal, readingOrder, fmt.Sprintf("source line %d", ordinal), recovered)
				ordinal++
				run(`INSERT INTO pages(id,document_id,page_number) VALUES (gen_random_uuid(),$1,$2) ON CONFLICT (document_id,page_number) DO NOTHING`, fixture.DocumentID, pageNumber)
				var pageID uuid.UUID
				if err := db.QueryRow(ctx, `SELECT id FROM pages WHERE document_id=$1 AND page_number=$2`, fixture.DocumentID, pageNumber).Scan(&pageID); err != nil {
					t.Fatal("isolated page fixture unavailable")
				}
				run(`INSERT INTO page_spans(page_id,span_id,ordinal_on_page) VALUES ($1,$2,$3)`, pageID, spans[pageIndex], pageIndex)
			}
			segmentID := uuid.New()
			fixture.SegmentIDs = append(fixture.SegmentIDs, segmentID)
			run(`INSERT INTO document_segments(id,segmentation_run_id,ordinal,first_span_id,last_span_id,content,estimated_token_count) VALUES ($1,$2,$3,$4,$5,$6,10)`,
				segmentID, fixture.SegmentationRunID, segmentIndex, spans[0], spans[len(spans)-1], segment.Content)
			if withClassification && !segment.OmitClassRow {
				if segment.Emotions == nil {
					segment.Emotions = []string{}
				}
				if segment.Themes == nil {
					segment.Themes = []string{}
				}
				baseJSON, _ := json.Marshal(segment.Emotions)
				themeJSON, _ := json.Marshal(segment.Themes)
				hash := sha256.Sum256([]byte(segment.Content))
				run(`INSERT INTO segment_classifications(id,classification_run_id,segment_id,content_sha256,base_emotions,base_scores,secondary_emotion,secondary_bases,themes,theme_scores) VALUES ($1,$2,$3,$4,$5::jsonb,'{}'::jsonb,$6,'[]'::jsonb,$7::jsonb,'{}'::jsonb)`,
					uuid.New(), fixture.ClassificationRunID, segmentID, fmt.Sprintf("%x", hash), string(baseJSON), segment.Secondary, string(themeJSON))
			}
		}
		return fixture
	}
	addNewlyUploaded := func(user uuid.UUID, title string) uuid.UUID {
		t.Helper()
		document := uuid.New()
		run(`INSERT INTO documents(id,title,document_type,medium,original_filename,declared_mime_type,upload_state) VALUES ($1,$2,'letter','visual','source.png','image/png','uploaded')`, document, title)
		run(`INSERT INTO document_permissions(document_id,user_id,permission) VALUES ($1,$2,'read')`, document, user)
		return document
	}
	weakDocs := make([]uuid.UUID, 0, 21)
	secondaryOnlyDoc := uuid.Nil
	for i := 0; i < 21; i++ {
		weakSegment := queryV1ClassificationSegmentFixture{Content: "adjacent-only passage", Emotions: []string{"anxious"}, Themes: []string{"war_military_service"}, Pages: []int{3}}
		if i == 0 {
			weakSegment.Emotions = nil
			weakSegment.Secondary = "anxious"
		}
		document := addDocument(owner, fmt.Sprintf("weak-%02d", i), []queryV1ClassificationSegmentFixture{weakSegment}, true).DocumentID
		weakDocs = append(weakDocs, document)
		if i == 0 {
			secondaryOnlyDoc = document
		}
	}
	best := addDocument(owner, "best mixed evidence", []queryV1ClassificationSegmentFixture{
		{Content: "emotion citation passage", Emotions: []string{"excited"}, Pages: []int{5, 2, 5}, RecoveredAt: 1},
		{Content: "theme citation passage", Themes: []string{"family_life"}, Pages: []int{7}},
		{Content: "repeated exact and adjacent evidence", Emotions: []string{"excited", "hopeful", "anxious"}, Themes: []string{"family_life", "war_military_service"}, Pages: []int{9}},
		{Content: "adjacent-only fourth section", Emotions: []string{"anxious"}, Themes: []string{"war_military_service"}, Pages: []int{10}},
	}, true)
	alternateExact := addDocument(owner, "alternate exact labels", []queryV1ClassificationSegmentFixture{{
		Content: "alternate exact citation", Emotions: []string{"hopeful"}, Themes: []string{"political_civic_life"}, Pages: []int{11},
	}}, true)
	hiddenExact := addDocument(other, "inaccessible exact labels", []queryV1ClassificationSegmentFixture{{
		Content: "hidden exact citation", Emotions: []string{"hopeful"}, Themes: []string{"political_civic_life"}, Pages: []int{13},
	}}, true)
	metadataOnly := addDocument(owner, "metadata-only complete classification", []queryV1ClassificationSegmentFixture{{Content: "no selected labels", Pages: []int{4}}}, true)
	newlyUploaded := addNewlyUploaded(owner, "newly uploaded without processing runs")
	person := uuid.New()
	authorAlternate, mentionFirst, mentionSecond := uuid.New(), uuid.New(), uuid.New()
	run(`INSERT INTO persons(id,first_name,portrait_filename,portrait_mime_type) VALUES ($1,'Ada','fixture.png','image/png'),($2,'Grace','fixture.png','image/png'),($3,'Mia','fixture.png','image/png'),($4,'Noah','fixture.png','image/png')`, person, authorAlternate, mentionFirst, mentionSecond)
	run(`INSERT INTO person_permissions(person_id,user_id,permission) VALUES ($1,$2,'read'),($3,$2,'read'),($4,$2,'read'),($5,$2,'read')`, person, owner, authorAlternate, mentionFirst, mentionSecond)
	run(`INSERT INTO persons_documents(person_id,document_id,role) VALUES ($1,$2,'author'),($3,$4,'author'),($5,$2,'mention'),($6,$4,'mention')`, person, best.DocumentID, authorAlternate, alternateExact.DocumentID, mentionFirst, mentionSecond)
	unclassifiedPersonDocument := addDocument(owner, "unclassified Person match", []queryV1ClassificationSegmentFixture{{Content: "person-only before classification", Pages: []int{6}}}, false).DocumentID
	run(`INSERT INTO persons_documents(person_id,document_id,role) VALUES ($1,$2,'author')`, person, unclassifiedPersonDocument)
	addNewlyUploaded(emptyOwner, "only unclassified document")

	handler, err := NewDiscoveryQueryV1Handler(db, loadQueryTestPolicy(t))
	if err != nil {
		t.Fatal("query handler initialization failed")
	}
	makeRouter := func(policy discoveryquery.Policy) *gin.Engine {
		t.Helper()
		h, handlerErr := NewDiscoveryQueryV1Handler(db, policy)
		if handlerErr != nil {
			t.Fatal("query handler initialization failed")
		}
		return NewRouter(db, auth.NewService(auth.NewPostgresStore(db), time.Hour), nil, nil, nil, nil, nil, "internal", nil, WithDiscoveryQueryV1(h))
	}
	router := NewRouter(db, auth.NewService(auth.NewPostgresStore(db), time.Hour), nil, nil, nil, nil, nil, "internal", nil, WithDiscoveryQueryV1(handler))
	queryAs := func(target *gin.Engine, criteria, sessionToken string) (int, discoveryquery.Result, []byte) {
		t.Helper()
		body := `{"version":"discovery-query-v1","criteria":` + criteria + `}`
		req := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/query", bytes.NewBufferString(body))
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: sessionToken})
		response := httptest.NewRecorder()
		target.ServeHTTP(response, req)
		result := discoveryquery.Result{}
		if response.Code == http.StatusOK {
			if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
				t.Fatal("classification response decoding failed")
			}
		}
		return response.Code, result, response.Body.Bytes()
	}
	query := func(target *gin.Engine, criteria string) (int, discoveryquery.Result, []byte) {
		t.Helper()
		return queryAs(target, criteria, token)
	}
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/discovery/query/options"},
		{http.MethodPost, "/api/v1/discovery/query"},
	} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(route.method, route.path, nil))
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("enabled query-v1 route was not authenticated (method=%s status=%d)", route.method, response.Code)
		}
	}
	optionsRequest := httptest.NewRequest(http.MethodGet, "/api/v1/discovery/query/options", nil)
	optionsRequest.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
	optionsResponse := httptest.NewRecorder()
	router.ServeHTTP(optionsResponse, optionsRequest)
	var queryOptions struct {
		Feelings      []string `json:"feelings"`
		Themes        []string `json:"themes"`
		Relationships []string `json:"relationships"`
		DocumentTypes []string `json:"document_types"`
		Limits        struct {
			MaxNamesPerRole          int `json:"max_names_per_role"`
			MaxTaxonomyLabelsPerKind int `json:"max_taxonomy_labels_per_kind"`
		} `json:"limits"`
	}
	if optionsResponse.Code != http.StatusOK || json.Unmarshal(optionsResponse.Body.Bytes(), &queryOptions) != nil ||
		!slices.Contains(queryOptions.Feelings, "joy") || !slices.Contains(queryOptions.Feelings, "newly_introduced") || !slices.Contains(queryOptions.Themes, "family_life") ||
		!slices.Contains(queryOptions.Relationships, "sister") || !slices.Contains(queryOptions.DocumentTypes, "letter") ||
		queryOptions.Limits.MaxNamesPerRole != 12 || queryOptions.Limits.MaxTaxonomyLabelsPerKind != 13 {
		t.Fatal("authenticated query-v1 dropdown options were incomplete")
	}
	emptyStatus, emptyCohort, _ := queryAs(router, `{"feelings":{"exact":"joy"}}`, emptyToken)
	if emptyStatus != http.StatusOK || len(emptyCohort.Cards) != 0 || emptyCohort.TaxonomyCohort == nil ||
		emptyCohort.TaxonomyCohort.ResultScope != discoveryquery.TaxonomyCohortResultScope || emptyCohort.TaxonomyCohort.ExcludedUnclassifiedDocuments == nil ||
		*emptyCohort.TaxonomyCohort.ExcludedUnclassifiedDocuments != 1 || !emptyCohort.TaxonomyCohort.ExcludedDocumentCountAvailable {
		t.Fatal("empty classified cohort was not an explicitly scoped empty success")
	}
	criteria := `{"authors":{"names":["Ada"]},"date":{"min":"2020","max":"2020"},"document_type":"letter","feelings":{"exact":"excited","adjacent":["anxious"]},"themes":{"exact":"family_life","adjacent":["war_military_service"]}}`
	status, result, _ := query(router, criteria)
	if status != http.StatusOK || result.PossiblePoints != 60 || len(result.Cards) != 20 || result.Cards[0].DocumentID != best.DocumentID || result.Cards[0].Score != 60 ||
		result.TaxonomyCohort == nil || result.TaxonomyCohort.ResultScope != discoveryquery.TaxonomyCohortResultScope || result.TaxonomyCohort.ExcludedUnclassifiedDocuments == nil ||
		*result.TaxonomyCohort.ExcludedUnclassifiedDocuments != 2 || !result.TaxonomyCohort.ExcludedDocumentCountAvailable || result.Cards[0].DocumentID == newlyUploaded {
		t.Fatalf("mixed criteria did not rank all checked candidates before top-20 (status=%d, cards=%d)", status, len(result.Cards))
	}
	bestCard := &result.Cards[0]
	if bestCard.Components["feeling"].Points != 15 || bestCard.Components["feeling"].Status != "matched" ||
		bestCard.Components["theme"].Points != 15 || bestCard.Components["theme"].Status != "matched" || bestCard.Components["author"].Points != 20 {
		t.Fatal("exact-over-adjacent precedence or mixed component scoring failed")
	}
	if len(bestCard.MatchingSections) != 3 || !bestCard.MatchingSectionsTruncated || bestCard.MatchingSections[0].SegmentID != best.SegmentIDs[2] ||
		bestCard.MatchingSections[0].Score != 30 || len(bestCard.MatchingSections[0].ClassificationSupport) != 4 ||
		bestCard.MatchingSections[0].Pages[0] != 9 || bestCard.MatchingSections[1].SegmentID != best.SegmentIDs[0] ||
		bestCard.MatchingSections[2].SegmentID != best.SegmentIDs[1] || bestCard.Score != 60 {
		t.Fatal("separate matching-section score, same-segment label attribution, or bounded truncation failed")
	}
	for _, label := range bestCard.MatchingSections[0].ClassificationSupport {
		if label.Label == "excited" && label.Tier == "exact" ||
			label.Label == "anxious" && label.Tier == "adjacent" || label.Label == "family_life" && label.Tier == "exact" ||
			label.Label == "war_military_service" && label.Tier == "adjacent" {
			continue
		}
		t.Fatalf("same-segment label support was not accurately attributed: %#v", label)
	}
	if bestCard.MatchingSections[0].SourceURL != "/documents/"+best.DocumentID.String()+"?search_span="+bestCard.MatchingSections[0].FirstSpanID.String() {
		t.Fatal("matching section did not use the current first-span viewer anchor")
	}
	var priorStart, overlapStart uuid.UUID
	if err := db.QueryRow(ctx, `SELECT first_span_id FROM document_segments WHERE id=$1`, best.SegmentIDs[1]).Scan(&priorStart); err != nil {
		t.Fatal("overlap fixture span lookup failed")
	}
	if err := db.QueryRow(ctx, `SELECT first_span_id FROM document_segments WHERE id=$1`, best.SegmentIDs[0]).Scan(&overlapStart); err != nil {
		t.Fatal("overlap fixture span lookup failed")
	}
	run(`UPDATE document_segments SET first_span_id=$1 WHERE id=$2`, overlapStart, best.SegmentIDs[1])
	run(`DELETE FROM page_spans WHERE span_id=(SELECT first_span_id FROM document_segments WHERE id=$1)`, best.SegmentIDs[3])
	overlapStatus, overlapResult, _ := query(router, criteria)
	overlapCard := findQueryV1Card(overlapResult, best.DocumentID)
	if overlapStatus != http.StatusOK || overlapCard == nil || len(overlapCard.MatchingSections) != 3 || overlapCard.MatchingSectionsTruncated ||
		overlapCard.MatchingSections[0].SegmentID != best.SegmentIDs[2] || overlapCard.MatchingSections[1].SegmentID != best.SegmentIDs[0] ||
		overlapCard.MatchingSections[2].SegmentID != best.SegmentIDs[3] || len(overlapCard.MatchingSections[2].Pages) != 0 {
		t.Fatal("overlapping windows crowded out a separate section or a page was invented for an unlinked span")
	}
	run(`UPDATE document_segments SET first_span_id=$1 WHERE id=$2`, priorStart, best.SegmentIDs[1])
	status, mixedPersonTag, _ := query(router, `{"authors":{"names":["Ada"]},"feelings":{"exact":"excited"}}`)
	if status != http.StatusOK || findQueryV1Card(mixedPersonTag, best.DocumentID) == nil || findQueryV1Card(mixedPersonTag, unclassifiedPersonDocument) != nil ||
		mixedPersonTag.TaxonomyCohort == nil || !mixedPersonTag.TaxonomyCohort.ExcludedDocumentCountAvailable {
		t.Fatal("mixed Person/tag query included an unclassified Person match")
	}
	weakCard := &result.Cards[1]
	if !containsUUID(weakDocs, weakCard.DocumentID) || weakCard.Components["feeling"].Points != 5 || weakCard.Components["theme"].Points != 5 {
		t.Fatal("adjacent-only labels did not earn the lower once-per-group score")
	}
	run(`UPDATE documents SET document_date='2019-02-03' WHERE id=$1`, secondaryOnlyDoc)
	status, secondaryResult, _ := query(router, `{"date":{"min":"2019","max":"2019"},"feelings":{"exact":"excited","adjacent":["anxious"]}}`)
	secondaryCard := findQueryV1Card(secondaryResult, secondaryOnlyDoc)
	if status != http.StatusOK || secondaryCard == nil || secondaryCard.Components["feeling"].Points != 5 {
		t.Fatal("secondary_emotion was not checked as selected direct label evidence")
	}
	status, emptyTaxonomy, _ := query(router, `{"feelings":{"exact":"joy"}}`)
	if status != http.StatusOK || len(emptyTaxonomy.Cards) != 0 || emptyTaxonomy.TaxonomyCohort == nil ||
		emptyTaxonomy.TaxonomyCohort.ExcludedUnclassifiedDocuments == nil || *emptyTaxonomy.TaxonomyCohort.ExcludedUnclassifiedDocuments != 2 {
		t.Fatal("empty taxonomy result did not retain classified-cohort scope and exclusion count")
	}
	oldJoy := addDocument(owner, "historical joy definition", []queryV1ClassificationSegmentFixture{{Content: "historical joy citation", Emotions: []string{"joy"}, Pages: []int{14}}}, true)
	var retainedJoyDefinition string
	if err := db.QueryRow(ctx, `SELECT taxonomy_manifest->'emotions'->>'joy' FROM classification_runs WHERE id=$1`, oldJoy.ClassificationRunID).Scan(&retainedJoyDefinition); err != nil || retainedJoyDefinition != originalJoyDefinition {
		t.Fatal("historical joy definition provenance was changed")
	}
	joyStatus, joyResult, _ := query(router, `{"feelings":{"exact":"joy"}}`)
	oldJoyCard := findQueryV1Card(joyResult, oldJoy.DocumentID)
	if joyStatus != http.StatusOK || oldJoyCard == nil || oldJoyCard.Components["feeling"].Status != "matched" || oldJoyCard.Components["feeling"].Points != 15 ||
		len(oldJoyCard.ClassificationEvidence) != 1 || oldJoyCard.ClassificationEvidence[0].Label != "joy" || oldJoyCard.ClassificationEvidence[0].Snippet != "historical joy citation" {
		t.Fatal("historical same-key joy evidence disappeared after its definition was overridden")
	}
	joyOrNewStatus, joyOrNewResult, _ := query(router, `{"feelings":{"exact_labels":["joy","newly_introduced"]}}`)
	joyOrNewCard := findQueryV1Card(joyOrNewResult, oldJoy.DocumentID)
	if joyOrNewStatus != http.StatusOK || joyOrNewCard == nil || joyOrNewCard.Components["feeling"].Status != "matched" || joyOrNewCard.Components["feeling"].Points != 15 ||
		len(joyOrNewCard.ClassificationEvidence) != 1 || joyOrNewCard.ClassificationEvidence[0].Label != "joy" ||
		classificationAssessmentStatus(joyOrNewCard, "feeling", "joy") != "matched" || classificationAssessmentStatus(joyOrNewCard, "feeling", "newly_introduced") != "unknown" {
		t.Fatal("OR search failed to let checked joy win over the unassessed new label")
	}
	newOnlyStatus, newOnlyResult, _ := query(router, `{"feelings":{"exact":"newly_introduced"}}`)
	newOnlyAssessment := taxonomyLabelAssessment(newOnlyResult.TaxonomyCohort, "feeling", "newly_introduced")
	if newOnlyStatus != http.StatusOK || len(newOnlyResult.Cards) != 0 || newOnlyAssessment == nil || newOnlyAssessment.MatchedDocuments != 0 ||
		newOnlyAssessment.VerifiedNonmatchDocuments != 0 || newOnlyAssessment.UnknownDocuments == 0 {
		t.Fatal("new label against an old run was reported as a verified nonmatch")
	}
	if len(bestCard.ClassificationEvidence) != 2 {
		t.Fatal("classification explanations should show one independent checked passage per awarded group")
	}
	citations := map[string]discoveryquery.ClassificationEvidence{}
	for _, evidence := range bestCard.ClassificationEvidence {
		citations[evidence.Criterion] = evidence
	}
	emotionCitation, themeCitation := citations["feeling"], citations["theme"]
	if emotionCitation.Tier != "exact" || emotionCitation.Label != "excited" || emotionCitation.Snippet != "emotion citation passage" ||
		themeCitation.Tier != "exact" || themeCitation.Label != "family_life" || themeCitation.Snippet != "theme citation passage" ||
		emotionCitation.SegmentID == themeCitation.SegmentID || len(emotionCitation.Pages) != 2 || emotionCitation.Pages[0] != 2 || emotionCitation.Pages[1] != 5 ||
		themeCitation.Pages[0] != 7 || !strings.Contains(emotionCitation.SourceURL, "search_span=") {
		t.Fatal("classification citations were merged, stale, or not ordered through recovered spans")
	}

	multiCriteria := `{"authors":{"names":["Ada","Grace"]},"mentions":{"names":["Mia","Noah"]},"feelings":{"exact_labels":["excited","hopeful"],"adjacent":["anxious"]},"themes":{"exact_labels":["family_life","political_civic_life"],"adjacent":["war_military_service"]}}`
	multiStatus, multiResult, _ := query(router, multiCriteria)
	bestMulti := findQueryV1Card(multiResult, best.DocumentID)
	alternateMulti := findQueryV1Card(multiResult, alternateExact.DocumentID)
	if multiStatus != http.StatusOK || multiResult.PossiblePoints != 65 || bestMulti == nil || alternateMulti == nil ||
		bestMulti.Components["feeling"].Points != 15 || bestMulti.Components["theme"].Points != 15 || bestMulti.Score != 65 ||
		alternateMulti.Components["feeling"].Points != 15 || alternateMulti.Components["theme"].Points != 15 || alternateMulti.Score != 65 {
		t.Fatal("multi-label OR matching or once-per-group scoring failed")
	}
	multiCitations := func(card *discoveryquery.Card) map[string]discoveryquery.ClassificationEvidence {
		citations := map[string]discoveryquery.ClassificationEvidence{}
		for _, evidence := range card.ClassificationEvidence {
			citations[evidence.Criterion] = evidence
		}
		return citations
	}
	bestMultiCitations, alternateMultiCitations := multiCitations(bestMulti), multiCitations(alternateMulti)
	if len(bestMulti.ClassificationEvidence) != 2 || bestMultiCitations["feeling"].Tier != "exact" || bestMultiCitations["feeling"].Label != "excited" ||
		bestMultiCitations["feeling"].Snippet != "emotion citation passage" || bestMultiCitations["theme"].Label != "family_life" ||
		len(alternateMulti.ClassificationEvidence) != 2 || alternateMultiCitations["feeling"].Label != "hopeful" || alternateMultiCitations["theme"].Label != "political_civic_life" {
		t.Fatal("deterministic selected-label citations or exact-over-adjacent precedence failed")
	}
	peopleCountByOption := func(card *discoveryquery.Card) map[string]int {
		counts := map[string]int{}
		for _, option := range card.PeopleEvidence {
			counts[option.Option] += len(option.People)
		}
		return counts
	}
	bestPeople, alternatePeople := peopleCountByOption(bestMulti), peopleCountByOption(alternateMulti)
	if bestPeople["authors.names"] == 0 || bestPeople["mentions.names"] == 0 ||
		alternatePeople["authors.names"] == 0 || alternatePeople["mentions.names"] == 0 {
		t.Fatal("author and mention alternatives were not independently OR-matched")
	}
	if findQueryV1Card(multiResult, hiddenExact.DocumentID) != nil {
		t.Fatal("inaccessible multi-label match entered the authorized result set")
	}
	run(`INSERT INTO document_permissions(document_id,user_id,permission) VALUES ($1,$2,'read')`, hiddenExact.DocumentID, owner)
	status, afterGrant, _ := query(router, multiCriteria)
	if status != http.StatusOK || findQueryV1Card(afterGrant, hiddenExact.DocumentID) == nil {
		t.Fatal("newly authorized multi-label match did not enter the current result set")
	}
	run(`DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, hiddenExact.DocumentID, owner)
	status, afterMultiRevoke, body := query(router, multiCriteria)
	if status != http.StatusOK || findQueryV1Card(afterMultiRevoke, hiddenExact.DocumentID) != nil || bytes.Contains(body, []byte(hiddenExact.DocumentID.String())) {
		t.Fatal("revoked multi-label evidence leaked into a fresh result")
	}
	run(`UPDATE documents SET document_date='2018-02-03' WHERE id=$1`, metadataOnly.DocumentID)
	status, metadataResult, _ := query(router, `{"date":{"min":"2018","max":"2018"},"feelings":{"exact":"joy"},"themes":{"exact":"family_life"}}`)
	metadataCard := findQueryV1Card(metadataResult, metadataOnly.DocumentID)
	if status != http.StatusOK || metadataCard == nil || metadataCard.Components["feeling"].Status != "no_verified_match" ||
		metadataCard.Components["theme"].Status != "no_verified_match" || len(metadataCard.ClassificationEvidence) != 0 ||
		classificationAssessmentStatus(metadataCard, "feeling", "joy") != "not_matched" || classificationAssessmentStatus(metadataCard, "theme", "family_life") != "not_matched" {
		t.Fatalf("metadata-only classification status was not complete (http_status=%d, card_found=%t)", status, metadataCard != nil)
	}

	// Unsupported uploaded audio is excluded from the visual classified cohort and counted, not treated as a taxonomy nonmatch.
	audioDocument := uuid.New()
	run(`INSERT INTO documents(id,title,document_type,medium,original_filename,declared_mime_type,upload_state) VALUES ($1,'audio fixture','letter','audio','source.wav','audio/wav','uploaded')`, audioDocument)
	run(`INSERT INTO document_permissions(document_id,user_id,permission) VALUES ($1,$2,'read')`, audioDocument, owner)
	status, audioResult, _ := query(router, criteria)
	if status != http.StatusOK || len(audioResult.Cards) != 20 || findQueryV1Card(audioResult, audioDocument) != nil || audioResult.TaxonomyCohort == nil ||
		audioResult.TaxonomyCohort.ExcludedUnclassifiedDocuments == nil || *audioResult.TaxonomyCohort.ExcludedUnclassifiedDocuments != 3 || !audioResult.TaxonomyCohort.ExcludedDocumentCountAvailable {
		t.Fatal("unsupported uploaded document did not remain outside the classified cohort")
	}
	run(`DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, audioDocument, owner)

	// An inaccessible incomplete document is excluded before the classification census; granting access makes the query fail closed.
	hiddenUnknown := addDocument(other, "other user's unclassified document", []queryV1ClassificationSegmentFixture{{Content: "unclassified", Pages: []int{1}}}, false)
	status, beforeHiddenGrant, _ := query(router, criteria)
	if status != http.StatusOK || beforeHiddenGrant.TaxonomyCohort == nil || beforeHiddenGrant.TaxonomyCohort.ExcludedUnclassifiedDocuments == nil ||
		*beforeHiddenGrant.TaxonomyCohort.ExcludedUnclassifiedDocuments != 2 {
		t.Fatal("another user's incomplete classification affected the cohort or excluded count")
	}
	run(`INSERT INTO document_permissions(document_id,user_id,permission) VALUES ($1,$2,'read')`, hiddenUnknown.DocumentID, owner)
	status, afterHiddenGrant, _ := query(router, criteria)
	if status != http.StatusOK || findQueryV1Card(afterHiddenGrant, hiddenUnknown.DocumentID) != nil || afterHiddenGrant.TaxonomyCohort == nil ||
		afterHiddenGrant.TaxonomyCohort.ExcludedUnclassifiedDocuments == nil || *afterHiddenGrant.TaxonomyCohort.ExcludedUnclassifiedDocuments != 3 {
		t.Fatal("newly permitted incomplete document was not safely counted outside the cohort")
	}
	run(`DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, hiddenUnknown.DocumentID, owner)
	status, afterHiddenRevoke, _ := query(router, criteria)
	if status != http.StatusOK || afterHiddenRevoke.TaxonomyCohort == nil || afterHiddenRevoke.TaxonomyCohort.ExcludedUnclassifiedDocuments == nil ||
		*afterHiddenRevoke.TaxonomyCohort.ExcludedUnclassifiedDocuments != 2 {
		t.Fatal("revoked classification permission remained in the permission-scoped cohort count")
	}

	// Missing rows, incompatible taxonomies, changed hashes, and a newer transcription exclude only the affected documents.
	incomplete := addDocument(owner, "incomplete classification", []queryV1ClassificationSegmentFixture{{Content: "missing row", Pages: []int{1}, OmitClassRow: true}}, true)
	status, incompleteResult, _ := query(router, criteria)
	if status != http.StatusOK || findQueryV1Card(incompleteResult, incomplete.DocumentID) != nil || incompleteResult.TaxonomyCohort == nil ||
		incompleteResult.TaxonomyCohort.ExcludedUnclassifiedDocuments == nil || *incompleteResult.TaxonomyCohort.ExcludedUnclassifiedDocuments != 3 {
		t.Fatal("missing segment classification was not excluded and disclosed as unknown")
	}
	run(`UPDATE classification_runs SET theme_taxonomy_version='themes-v1' WHERE id=$1`, best.ClassificationRunID)
	status, incompatibleResult, _ := query(router, criteria)
	if status != http.StatusOK || findQueryV1Card(incompatibleResult, best.DocumentID) != nil || incompatibleResult.TaxonomyCohort == nil ||
		*incompatibleResult.TaxonomyCohort.ExcludedUnclassifiedDocuments != 4 {
		t.Fatal("incompatible taxonomy document was not excluded from the cohort")
	}
	run(`UPDATE classification_runs SET theme_taxonomy_version='themes-v2' WHERE id=$1`, best.ClassificationRunID)
	badHash := sha256.Sum256([]byte("different source content"))
	run(`UPDATE segment_classifications SET content_sha256=$1 WHERE classification_run_id=$2 AND segment_id=$3`, fmt.Sprintf("%x", badHash), best.ClassificationRunID, best.SegmentIDs[0])
	status, staleHashResult, _ := query(router, criteria)
	if status != http.StatusOK || findQueryV1Card(staleHashResult, best.DocumentID) != nil || *staleHashResult.TaxonomyCohort.ExcludedUnclassifiedDocuments != 4 {
		t.Fatal("stale segment-content hash was used as current cohort evidence")
	}
	goodHash := sha256.Sum256([]byte("emotion citation passage"))
	run(`UPDATE segment_classifications SET content_sha256=$1 WHERE classification_run_id=$2 AND segment_id=$3`, fmt.Sprintf("%x", goodHash), best.ClassificationRunID, best.SegmentIDs[0])
	newerJob, newerAttempt := uuid.New(), uuid.New()
	run(`INSERT INTO jobs(id,document_id,job_type,state) VALUES ($1,$2,'transcription','succeeded')`, newerJob, best.DocumentID)
	run(`INSERT INTO job_attempts(id,job_id,attempt_number,state,completed_at) VALUES ($1,$2,1,'succeeded',now())`, newerAttempt, newerJob)
	run(`UPDATE jobs SET current_attempt_id=$1 WHERE id=$2`, newerAttempt, newerJob)
	newerTranscription := uuid.New()
	run(`INSERT INTO transcription_versions(id,document_id,source_artifact_id,job_id,method,provider_type,model,model_version,configuration_version,status,attempt_id,expected_span_count,updated_at) VALUES ($1,$2,$3,$4,'fixture','fixture','fixture','fixture','fixture','succeeded',$5,1,'2099-01-01')`,
		newerTranscription, best.DocumentID, best.ArtifactID, newerJob, newerAttempt)
	status, newerRunResult, _ := query(router, criteria)
	if status != http.StatusOK || findQueryV1Card(newerRunResult, best.DocumentID) != nil || *newerRunResult.TaxonomyCohort.ExcludedUnclassifiedDocuments != 4 {
		t.Fatal("classification from an older transcription remained in the cohort")
	}
	run(`UPDATE transcription_versions SET status='failed' WHERE id=$1`, newerTranscription)
	status, restoredResult, _ := query(router, criteria)
	if status != http.StatusOK || findQueryV1Card(restoredResult, best.DocumentID) == nil || *restoredResult.TaxonomyCohort.ExcludedUnclassifiedDocuments != 3 {
		t.Fatal("restored current successful transcription did not restore the document to the cohort")
	}

	// Both classification output limits use limit+1 and suppress every card.
	policy := loadQueryTestPolicy(t)
	policy.Limits.MaxClassificationDocuments = 1
	status, _, body = query(makeRouter(policy), criteria)
	if status != http.StatusUnprocessableEntity || !bytes.Contains(body, []byte(`"classification_limited":true`)) || bytes.Contains(body, []byte(`"cards"`)) ||
		!bytes.Contains(body, []byte(`"result_scope":"top 20 among currently classified documents"`)) ||
		!bytes.Contains(body, []byte(`"excluded_unclassified_documents":null`)) || !bytes.Contains(body, []byte(`"excluded_document_count_available":false`)) {
		t.Fatal("classification-document census overflow returned cards or an invented exclusion count")
	}
	policy = loadQueryTestPolicy(t)
	policy.Limits.MaxClassificationEvidenceRows = 1
	status, _, body = query(makeRouter(policy), criteria)
	if status != http.StatusUnprocessableEntity || !bytes.Contains(body, []byte(`"classification_limited":true`)) || bytes.Contains(body, []byte(`"cards"`)) ||
		!bytes.Contains(body, []byte(`"excluded_unclassified_documents":3`)) || !bytes.Contains(body, []byte(`"excluded_document_count_available":true`)) {
		t.Fatal("matching classification-evidence overflow returned partial results or lost the complete excluded count")
	}
	policy = loadQueryTestPolicy(t)
	policy.Limits.MaxEligibleDocuments = 1
	status, _, body = query(makeRouter(policy), criteria)
	if status != http.StatusUnprocessableEntity || !bytes.Contains(body, []byte(`"candidate_limited":true`)) || bytes.Contains(body, []byte(`"cards"`)) ||
		!bytes.Contains(body, []byte(`"excluded_unclassified_documents":3`)) || !bytes.Contains(body, []byte(`"excluded_document_count_available":true`)) {
		t.Fatal("eligible-cohort overflow returned a partial top-20 or unavailable count despite a complete census")
	}

	// A database-level statement timeout is translated to a safe no-card response.
	timeoutPolicy := loadQueryTestPolicy(t)
	timeoutPolicy.Limits.SQLQueryTimeoutMS = 200
	lockTx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal("could not establish isolated query-timeout lock")
	}
	if _, err = lockTx.Exec(ctx, `LOCK TABLE documents IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal("could not establish isolated query-timeout lock")
	}
	timeoutStatus, _, timeoutBody := query(makeRouter(timeoutPolicy), `{"feelings":{"exact":"joy"}}`)
	_ = lockTx.Rollback(ctx)
	if timeoutStatus != http.StatusGatewayTimeout || bytes.Contains(timeoutBody, []byte(`"cards"`)) ||
		!bytes.Contains(timeoutBody, []byte(`"code":"discovery_query_timeout"`)) ||
		!bytes.Contains(timeoutBody, []byte(`"excluded_unclassified_documents":null`)) ||
		!bytes.Contains(timeoutBody, []byte(`"excluded_document_count_available":false`)) {
		t.Fatal("SQL deadline did not return a safe no-card timeout response")
	}

	// A fresh document-permission revocation drops the formerly ranked card and its citations.
	run(`DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, best.DocumentID, owner)
	status, afterRevocation, body := query(router, criteria)
	if status != http.StatusOK || findQueryV1Card(afterRevocation, best.DocumentID) != nil || bytes.Contains(body, []byte(best.DocumentID.String())) {
		t.Fatal("revoked document or its classification evidence leaked into a fresh result")
	}
}

func totalFixtureSpans(segments []queryV1ClassificationSegmentFixture) int {
	total := 0
	for _, segment := range segments {
		if len(segment.Pages) == 0 {
			total++
		} else {
			total += len(segment.Pages)
		}
	}
	return total
}

func containsUUID(values []uuid.UUID, target uuid.UUID) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func classificationAssessmentStatus(card *discoveryquery.Card, criterion, label string) string {
	if card == nil {
		return ""
	}
	for _, assessment := range card.ClassificationAssessments {
		if assessment.Criterion == criterion && assessment.Label == label {
			return assessment.Status
		}
	}
	return ""
}

func taxonomyLabelAssessment(cohort *discoveryquery.TaxonomyCohort, criterion, label string) *discoveryquery.TaxonomyLabelAssessment {
	if cohort == nil {
		return nil
	}
	for i := range cohort.LabelAssessments {
		if cohort.LabelAssessments[i].Criterion == criterion && cohort.LabelAssessments[i].Label == label {
			return &cohort.LabelAssessments[i]
		}
	}
	return nil
}

func findQueryV1Card(result discoveryquery.Result, document uuid.UUID) *discoveryquery.Card {
	for i := range result.Cards {
		if result.Cards[i].DocumentID == document {
			return &result.Cards[i]
		}
	}
	return nil
}

func maxInt(first, second int) int {
	if first > second {
		return first
	}
	return second
}
