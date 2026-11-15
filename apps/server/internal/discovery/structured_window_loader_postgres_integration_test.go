package discovery

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type changingPagePassageStore struct {
	inner  PostgresStructuredPassageText
	change func() error
	calls  int
}

func (s *changingPagePassageStore) LoadStructuredPassageTexts(ctx context.Context, user uuid.UUID, segments []ClassifiedSegment) ([]StructuredPassageText, error) {
	texts, err := s.inner.LoadStructuredPassageTexts(ctx, user, segments)
	if err != nil {
		return nil, err
	}
	s.calls++
	if s.calls == 1 {
		if err := s.change(); err != nil {
			return nil, err
		}
	}
	return texts, nil
}

func TestStructuredWindowEndToEndScopesMetadataTaxonomyAliasesAndRevisions(t *testing.T) {
	url := os.Getenv("ARCHIVELENS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("ARCHIVELENS_TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, sql := range []string{
		`CREATE TEMP TABLE documents (id uuid PRIMARY KEY,title text,document_type text,document_date date,upload_state text,medium text,updated_at timestamptz,document_date_precision text)`,
		`CREATE TEMP TABLE document_permissions (document_id uuid,user_id uuid)`,
		`CREATE TEMP TABLE persons (id uuid PRIMARY KEY,first_name text,last_name text)`,
		`CREATE TEMP TABLE person_permissions (person_id uuid,user_id uuid)`,
		`CREATE TEMP TABLE person_aliases (user_id uuid,person_id uuid,alias text)`,
		`CREATE TEMP TABLE persons_documents (document_id uuid,person_id uuid,role person_document_role)`,
		`CREATE TEMP TABLE user_self_persons (user_id uuid,person_id uuid)`,
		`CREATE TEMP TABLE user_person_relationships (user_id uuid,person_id uuid,relationship person_relationship_type, PRIMARY KEY (user_id,person_id))`,
		`CREATE TEMP TABLE person_person_relationships (from_person_id uuid,to_person_id uuid,relationship person_relationship_type)`,
		`CREATE TEMP TABLE transcription_versions (id uuid PRIMARY KEY,document_id uuid,status text,updated_at timestamptz)`,
		`CREATE TEMP TABLE normalization_versions (id uuid PRIMARY KEY,document_id uuid,transcription_version_id uuid,status text,updated_at timestamptz)`,
		`CREATE TEMP TABLE segmentation_runs (id uuid PRIMARY KEY,document_id uuid,normalization_version_id uuid,status text,updated_at timestamptz,expected_segment_count integer)`,
		`CREATE TEMP TABLE classification_runs (id uuid PRIMARY KEY,document_id uuid,segmentation_run_id uuid,status text,updated_at timestamptz,expected_segment_count integer,emotion_taxonomy_version text,theme_taxonomy_version text)`,
		`CREATE TEMP TABLE document_segments (id uuid PRIMARY KEY,segmentation_run_id uuid,content text,ordinal integer DEFAULT 0,first_span_id uuid DEFAULT gen_random_uuid(),last_span_id uuid DEFAULT gen_random_uuid())`,
		`CREATE TEMP TABLE document_spans (id uuid PRIMARY KEY,transcription_version_id uuid,ordinal integer,reading_order numeric GENERATED ALWAYS AS (ordinal) STORED)`,
		`CREATE TEMP TABLE pages (id uuid PRIMARY KEY,document_id uuid,page_number integer)`,
		`CREATE TEMP TABLE page_spans (page_id uuid,span_id uuid UNIQUE,ordinal_on_page integer)`,
		`CREATE TEMP TABLE segment_classifications (classification_run_id uuid,segment_id uuid,content_sha256 text,base_emotions jsonb,secondary_emotion text,themes jsonb)`,
		`CREATE TEMP TABLE embedding_runs (id uuid PRIMARY KEY,document_id uuid,segmentation_run_id uuid,status text,provider_type text,model text,model_version text,configuration_version text,dimensions int,metric text)`,
		`CREATE TEMP TABLE segment_embeddings (id uuid PRIMARY KEY,segment_id uuid,embedding_run_id uuid,content_sha256 text,dimensions int,is_current bool,embedding vector(768))`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	user, other, author, metaDoc, classDoc, hidden, stale, annDoc := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, entry := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO documents VALUES ($1,'Letter','letter','1965-01-02','uploaded','visual','2026-01-01'),($2,'Tagged','journal','1965-01-03','uploaded','visual','2026-01-02'),($3,'Private','journal','1965-01-04','uploaded','visual','2026-03-01'),($4,'Stale','journal','1965-01-05','uploaded','visual','2026-02-01')`, []any{metaDoc, classDoc, hidden, stale}},
		{`INSERT INTO document_permissions VALUES ($1,$5),($2,$5),($3,$6),($4,$5)`, []any{metaDoc, classDoc, hidden, stale, user, other}},
		{`INSERT INTO persons VALUES ($1,'Writer','Name')`, []any{author}},
		{`INSERT INTO person_permissions VALUES ($1,$2)`, []any{author, user}},
		{`INSERT INTO person_aliases VALUES ($1,$2,'Dad')`, []any{user, author}},
		{`INSERT INTO persons_documents VALUES ($1,$2,'author')`, []any{metaDoc, author}},
	} {
		if _, err := db.Exec(ctx, entry.sql, entry.args...); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(ctx, `UPDATE documents SET document_date_precision='day' WHERE document_date IS NOT NULL`); err != nil {
		t.Fatal(err)
	}
	for _, doc := range []uuid.UUID{classDoc, hidden, stale} {
		trans, norm, segRun, classRun, segment := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
		first, middle, last := uuid.New(), uuid.New(), uuid.New()
		for _, entry := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO transcription_versions VALUES ($1,$2,'succeeded','2026-01-01')`, []any{trans, doc}},
			{`INSERT INTO normalization_versions VALUES ($1,$2,$3,'succeeded','2026-01-01')`, []any{norm, doc, trans}},
			{`INSERT INTO segmentation_runs VALUES ($1,$2,$3,'succeeded','2026-01-01',1)`, []any{segRun, doc, norm}},
			{`INSERT INTO classification_runs VALUES ($1,$2,$3,'succeeded','2026-01-01',1,'emotions-v2','themes-v2')`, []any{classRun, doc, segRun}},
			{`INSERT INTO document_spans VALUES ($1,$4,0),($2,$4,1),($3,$4,2)`, []any{first, middle, last, trans}},
			{`INSERT INTO document_segments (id,segmentation_run_id,content,first_span_id,last_span_id) VALUES ($1,$2,'verified passage',$3,$4)`, []any{segment, segRun, first, last}},
			{`INSERT INTO segment_classifications VALUES ($1,$2,encode(sha256(convert_to('verified passage','UTF8')),'hex'),'["joy"]'::jsonb,'','[]'::jsonb)`, []any{classRun, segment}},
		} {
			if _, err := db.Exec(ctx, entry.sql, entry.args...); err != nil {
				t.Fatal(err)
			}
		}
		if doc == classDoc {
			for i, span := range []uuid.UUID{first, middle, last} {
				page := uuid.New()
				if _, err := db.Exec(ctx, `INSERT INTO pages VALUES ($1,$2,$3)`, page, doc, []int{2, 5, 20}[i]); err != nil {
					t.Fatal(err)
				}
				if _, err := db.Exec(ctx, `INSERT INTO page_spans VALUES ($1,$2,0)`, page, span); err != nil {
					t.Fatal(err)
				}
			}
		}
		if doc == stale {
			if _, err := db.Exec(ctx, `UPDATE segment_classifications SET content_sha256='stale' WHERE segment_id=$1`, segment); err != nil {
				t.Fatal(err)
			}
		}
	}
	// An accessible ANN-only document lacks any classification run. A real
	// automatic query must still reach it without claiming a checked emotion.
	trans, norm, segRun, embeddingRun, segment, first, last := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, entry := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO documents VALUES ($1,'Semantic','journal','1975-01-06','uploaded','visual','2026-01-03','day')`, []any{annDoc}},
		{`INSERT INTO document_permissions VALUES ($1,$2)`, []any{annDoc, user}},
		{`INSERT INTO transcription_versions VALUES ($1,$2,'succeeded','2026-01-01')`, []any{trans, annDoc}},
		{`INSERT INTO normalization_versions VALUES ($1,$2,$3,'succeeded','2026-01-01')`, []any{norm, annDoc, trans}},
		{`INSERT INTO segmentation_runs VALUES ($1,$2,$3,'succeeded','2026-01-01',1)`, []any{segRun, annDoc, norm}},
		{`INSERT INTO document_spans VALUES ($1,$3,0),($2,$3,1)`, []any{first, last, trans}},
		{`INSERT INTO document_segments (id,segmentation_run_id,content,first_span_id,last_span_id) VALUES ($1,$2,'semantic passage',$3,$4)`, []any{segment, segRun, first, last}},
		{`INSERT INTO embedding_runs VALUES ($1,$2,$3,'succeeded','ollama','nomic-embed-text','digest','segment-content-v1',768,'cosine')`, []any{embeddingRun, annDoc, segRun}},
		{`INSERT INTO segment_embeddings VALUES ($1,$2,$3,encode(sha256(convert_to('semantic passage','UTF8')),'hex'),768,true,$4::vector)`, []any{uuid.New(), segment, embeddingRun, "[1" + strings.Repeat(",0", 767) + "]"}},
	} {
		if _, err := db.Exec(ctx, entry.sql, entry.args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, page := range []struct {
		number int
		span   uuid.UUID
	}{{7, first}, {9, last}} {
		id := uuid.New()
		if _, err := db.Exec(ctx, `INSERT INTO pages VALUES ($1,$2,$3)`, id, annDoc, page.number); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO page_spans VALUES ($1,$2,0)`, id, page.span); err != nil {
			t.Fatal(err)
		}
	}
	before := "1970"
	review := assembledFixture(author)
	review.Query = "letters by Dad before 1970"
	review.Author.Name = "Dad"
	review.DocumentTypes = []string{}
	for i := range review.Decisions {
		if review.Decisions[i].Criterion == "document_type" {
			review.Decisions[i].Status = "not_requested"
		}
	}
	review.Date = &ReviewedDate{Before: before, Hard: boolPointer(true)}
	review.Emotions = []ReviewedLabel{{RequestedTerm: "joy", Label: "joy", Match: "exact"}}
	selectedReview(&review, "date_or_time")
	selectedReview(&review, "emotion")
	query, err := BindReviewedStructuredIntent(ctx, user, PostgresPersons{DB: db}, review)
	if err != nil || query.Metadata == nil || query.Metadata.AuthorID != author || query.Metadata.Date == nil || query.Taxonomy == nil || query.Taxonomy.Date != query.Metadata.Date {
		t.Fatalf("reviewed alias/date/taxonomy did not bind: %+v %v", query, err)
	}
	store := NewPostgresStructuredWindowStores(db)
	result, err := store.Load(ctx, user, query)
	if err != nil || len(result.Evidence) != 3 || len(result.Classification) != 3 || len(result.Criteria) != 3 || len(result.MetadataCriteria) != 6 || len(result.Passages) != 1 || result.Passages[0].DocumentID != classDoc || result.MetadataUnavailable || result.ClassificationUnavailable {
		t.Fatalf("two authorized independent sources failed: %+v %v", result, err)
	}
	texts, err := (PostgresStructuredPassageText{DB: db}).LoadStructuredPassageTexts(ctx, user, result.Passages[0].Segments)
	if err != nil || len(texts) != 1 || texts[0].DocumentID != classDoc || texts[0].Snippet != "verified passage" ||
		!reflect.DeepEqual(texts[0].Pages, []int{2, 5, 20}) || texts[0].PagesLimited {
		t.Fatalf("authorized current segment citation was not exact: %+v %v", texts, err)
	}
	// Recheck current classification, span content and page links inside the
	// SAME caller-supplied transaction as a future result-page authorization
	// read. Roll back each mutation so the existing window fixture stays intact.
	passageRefs := result.Passages[0].Segments
	passageTx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	if fresh, err := RecheckStructuredPassageTextsTx(ctx, passageTx, user, passageRefs, texts); err != nil || !reflect.DeepEqual(fresh, texts) {
		passageTx.Rollback(ctx)
		t.Fatal("current passage failed same-snapshot recheck", fresh, err)
	}
	if err := passageTx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	for _, mutation := range []struct {
		label, sql string
		args       []any
	}{
		{"permission", `DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, []any{classDoc, user}},
		{"linked page", `UPDATE pages SET page_number=6 WHERE document_id=$1 AND page_number=5`, []any{classDoc}},
		{"segment content", `UPDATE document_segments SET content='changed passage' WHERE id=$1`, []any{passageRefs[0].SegmentID}},
		{"classification revision", `INSERT INTO classification_runs VALUES ($1,$2,$3,'succeeded','2027-01-01',1,'emotions-v2','themes-v2')`, []any{uuid.New(), classDoc, passageRefs[0].SegmentationRunID}},
	} {
		writeTx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = writeTx.Exec(ctx, mutation.sql, mutation.args...); err != nil {
			writeTx.Rollback(ctx)
			t.Fatal(mutation.label, err)
		}
		if leaked, err := RecheckStructuredPassageTextsTx(ctx, writeTx, user, passageRefs, texts); !errors.Is(err, ErrStructuredEvidenceChanged) || len(leaked) != 0 {
			writeTx.Rollback(ctx)
			t.Fatal("changed passage evidence escaped same transaction", mutation.label, leaked, err)
		}
		if err = writeTx.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if coverage, err := SummarizeMatchingPages([][]int{texts[0].Pages}); err != nil || !reflect.DeepEqual(coverage.Ranges, []PageRange{{First: 2, Last: 2}, {First: 5, Last: 5}, {First: 20, Last: 20}}) {
		t.Fatal("nonconsecutive pages were fabricated into a range", coverage, err)
	}
	fused := FusedCandidateEvidence{Documents: append([]StructuredEvidence(nil), result.Evidence...), Candidates: DiscoveryCandidateFusion{Documents: make([]DiscoveryCandidateDocument, 0, len(result.Evidence))}}
	for _, doc := range result.Evidence {
		fused.Candidates.Documents = append(fused.Candidates.Documents, DiscoveryCandidateDocument{DocumentID: doc.DocumentID, Structured: true})
	}
	refs, err := ReferencesForFusedPassages(fused, result)
	if err != nil {
		t.Fatal(err)
	}
	currentRanges, err := (PostgresCurrentSpanRanges{DB: db}).LoadCurrentSegmentSpanRanges(ctx, user, refs)
	if err != nil {
		t.Fatal("classified excerpt had no current span geometry", err)
	}
	groups, err := GroupCurrentPassageRanges(refs, currentRanges)
	if err != nil {
		t.Fatal(err)
	}
	bestExcerpts, err := store.PrepareFusedBestExcerpts(ctx, user, query, result, fused, groups, nil)
	if err != nil || len(bestExcerpts) != 3 {
		t.Fatal("classified best excerpt handoff failed", err)
	}
	for _, doc := range bestExcerpts {
		if doc.Candidate.DocumentID == classDoc && (doc.Excerpt == nil || doc.Excerpt.Snippet != "verified passage" ||
			!reflect.DeepEqual(doc.Excerpt.Pages, []int{2, 5, 20}) || doc.ExcerptStatus != "checked_classification") {
			t.Fatal("best classified excerpt lost truthful linked pages", doc)
		}
		if doc.Candidate.DocumentID != classDoc && doc.Excerpt != nil {
			t.Fatal("document-level criterion invented a passage", doc)
		}
	}
	prepared, err := store.PrepareStructuredDelivery(ctx, user, query, result)
	if err != nil || len(prepared.Documents) != 3 {
		t.Fatal("structured excerpt delivery failed", err)
	}
	for _, doc := range prepared.Documents {
		if doc.DocumentID == classDoc && (len(doc.Passages) != 1 || doc.Passages[0].Snippet != "verified passage" ||
			!reflect.DeepEqual(doc.PageCoverage.Ranges, []PageRange{{First: 2, Last: 2}, {First: 5, Last: 5}, {First: 20, Last: 20}})) {
			t.Fatal("page-linked normalized excerpt lost", doc)
		}
		if doc.DocumentID != classDoc && len(doc.Passages) != 0 {
			t.Fatal("unknown classification supplied a snippet", doc)
		}
	}
	automatic := AutomaticTopicStores{Structured: store, ANN: PostgresANNCandidates{DB: db}, ANNText: PostgresANNPassageText{DB: db},
		Embedder: &queryEmbeddingStub{embedding: testANNEmbedding(768)}, SpanRanges: PostgresCurrentSpanRanges{DB: db}}
	plan := AutomaticCriteriaPlan{Query: "joy about moving", Emotions: []AutomaticTaxonomyCriterion{{RequestedTerm: "joy", Label: "joy", Match: "exact"}},
		SemanticQuery: "moving", Unserved: []string{"semantic_lane_unavailable"}}
	live, err := automatic.Load(ctx, user, plan)
	if err != nil || live.StructuredStatus != "ok" || live.SemanticStatus != "ok" || len(live.Items) != 2 ||
		live.Items[0].Candidate.DocumentID != classDoc || live.Items[0].Excerpt == nil ||
		!reflect.DeepEqual(live.Items[0].Excerpt.Pages, []int{2, 5, 20}) ||
		live.Items[1].Candidate.DocumentID != annDoc || live.Items[1].Candidate.ClassificationStatus != "not_checked" ||
		live.Items[1].Excerpt == nil || live.Items[1].Excerpt.Snippet != "semantic passage" ||
		!reflect.DeepEqual(live.Items[1].Excerpt.Pages, []int{7, 9}) {
		t.Fatalf("real automatic taxonomy+ANN path dropped permitted evidence or invented classification: %+v %v", live, err)
	}
	typedPlan := plan
	typedPlan.Query = "joy in a letter about moving"
	typedPlan.DocumentTypes = []string{"letter"}
	typed, err := automatic.Load(ctx, user, typedPlan)
	if err != nil || typed.MetadataStatus != "ok" || typed.TaxonomyStatus != "ok" || len(typed.Items) != 3 ||
		typed.Items[0].Candidate.DocumentID != classDoc || typed.Items[0].Candidate.TypeStatus != "not_matched" ||
		typed.Items[1].Candidate.DocumentID != annDoc || typed.Items[1].Candidate.TypeStatus != "not_matched" ||
		typed.Items[2].Candidate.DocumentID != metaDoc || typed.Items[2].Candidate.TypeStatus != "verified" ||
		typed.Items[2].Excerpt != nil {
		t.Fatal("mixed type/topic query borrowed a document-level match or hid adjacent alternatives", typed, err)
	}
	typedPlan.Emotions = nil
	typedPlan.SemanticQuery = ""
	typedPlan.Unserved = nil
	typeOnly, err := automatic.Load(ctx, user, typedPlan)
	if err != nil || len(typeOnly.Items) != 1 || typeOnly.Items[0].Candidate.DocumentID != metaDoc ||
		typeOnly.Items[0].Excerpt != nil || typeOnly.Items[0].ExcerptStatus != "metadata_only" {
		t.Fatal("metadata-only real SQL produced a passage or included unrelated type", typeOnly, err)
	}
	soft := plan
	soft.Query = "joy before 1970 about moving"
	soft.Date = &DateIntent{Before: str("1970")}
	softResult, err := automatic.Load(ctx, user, soft)
	if err != nil || len(softResult.Items) != 2 || len(softResult.DateChecks) != 2 || softResult.DateFallbackStatus != "unavailable" ||
		softResult.DateChecks[0].DocumentID != classDoc || softResult.DateChecks[0].Status != "verified" ||
		softResult.DateChecks[1].DocumentID != annDoc || softResult.DateChecks[1].Status != "near" ||
		len(softResult.EffectiveCriteria) != 3 || softResult.EffectiveCriteria[1].Kind != "date" ||
		softResult.EffectiveCriteria[1].SourceStatus != "checked_fused_window" || !softResult.EffectiveCriteria[1].Approximate {
		t.Fatal("soft date filtered ANN, invented a match, or authorized fallback", softResult, err)
	}
	softTyped := typedPlan
	softTyped.Query = "letter before 1965-01-02"
	softTyped.Date = &DateIntent{Before: str("1965-01-02")}
	softTypedResult, err := automatic.Load(ctx, user, softTyped)
	if err != nil || len(softTypedResult.Items) != 4 || len(softTypedResult.DateChecks) != 4 ||
		softTypedResult.DateFallbackStatus != "unavailable" {
		t.Fatal("soft day bound became a hard exclusion in real metadata SQL", softTypedResult, err)
	}
	foundTypedNear := false
	for i, item := range softTypedResult.Items {
		if softTypedResult.DateChecks[i].DocumentID != item.Candidate.DocumentID || softTypedResult.DateChecks[i].Status != "near" ||
			item.Candidate.DocumentID == hidden {
			t.Fatal("soft date status crossed documents or permission boundary", softTypedResult)
		}
		if item.Candidate.DocumentID == metaDoc {
			foundTypedNear = item.Candidate.TypeStatus == "verified"
		}
	}
	if !foundTypedNear {
		t.Fatal("soft date hid the requested letter", softTypedResult)
	}
	strict := AutomaticCriteriaPlan{Query: "only before 1965-01-03", Date: &DateIntent{Before: str("1965-01-03"), Hard: true}}
	strictOnly, err := automatic.Load(ctx, user, strict)
	if err != nil || len(strictOnly.Items) != 1 || strictOnly.Items[0].Candidate.DocumentID != metaDoc ||
		len(strictOnly.DateChecks) != 1 || strictOnly.DateChecks[0].Status != "verified" ||
		strictOnly.DateFallbackStatus != "not_applicable" || strictOnly.Items[0].Excerpt != nil || strictOnly.Items[0].Candidate.DocumentUpdatedAt.IsZero() ||
		len(strictOnly.DocumentCriteria) != 1 || len(strictOnly.DocumentCriteria[0].Checks) != 1 || strictOnly.DocumentCriteria[0].Checks[0].Status != "verified" {
		t.Fatal("explicit hard date-only SQL included an excluded document or invented a passage", strictOnly, err)
	}
	strict.Query = "only before 1970 joy about moving"
	strict.Date.Before = str("1970")
	strict.Emotions = plan.Emotions
	strict.SemanticQuery = plan.SemanticQuery
	strict.Unserved = plan.Unserved
	strictBoth, err := automatic.Load(ctx, user, strict)
	if err != nil || len(strictBoth.Items) != 1 || strictBoth.Items[0].Candidate.DocumentID != classDoc ||
		strictBoth.Items[0].Candidate.TopicTier != "exact" || strictBoth.DateChecks[0].Status != "verified" ||
		strictBoth.DateFallbackStatus != "not_applicable" || len(strictBoth.DocumentCriteria) != 1 ||
		len(strictBoth.DocumentCriteria[0].Checks) != 3 || strictBoth.DocumentCriteria[0].Checks[0].Status != "verified" ||
		strictBoth.DocumentCriteria[0].Checks[1].Status != "verified" || strictBoth.DocumentCriteria[0].Checks[2].Status != "not_checked" {
		t.Fatal("strict date was not applied before both independent candidate limits", strictBoth, err)
	}
	// A stored year overlapping an exclusive bound is not hard-date eligible.
	if _, err := db.Exec(ctx, `UPDATE documents SET document_date='1965-01-01',document_date_precision='year' WHERE id=$1`, classDoc); err != nil {
		t.Fatal(err)
	}
	strict.Date.Before = str("1965-06-01")
	strict.Query = "only before 1965-06-01 joy about moving"
	straddling, err := automatic.Load(ctx, user, strict)
	if err != nil || len(straddling.Items) != 0 || straddling.DateFallbackStatus != "not_applicable" {
		t.Fatal("straddling year passed hard date SQL or caused fallback", straddling, err)
	}
	if _, err := db.Exec(ctx, `UPDATE documents SET document_date='1965-01-03',document_date_precision='day' WHERE id=$1`, classDoc); err != nil {
		t.Fatal(err)
	}
	// An automatic single-role alias is a current permission-scoped OR scope,
	// not a model-chosen identity or a stale draft search authorization.
	automatic.People = PostgresAutomaticPeople{DB: db}
	currentName, err := automatic.People.ByName(ctx, user, "Dad")
	if err != nil || currentName.Limited || len(currentName.People) != 1 || currentName.People[0].ID != author {
		t.Fatal("private alias scope was not current", currentName, err)
	}
	personPlan := plan
	personPlan.Query = "letter by Dad about joy moving"
	personPlan.People = []AutomaticPersonCriterion{{Role: "author", Name: "Dad", NameStatus: "quoted", NamePeople: currentName.People, People: currentName.People}}
	personResults, err := automatic.Load(ctx, user, personPlan)
	if err != nil || personResults.StructuredStatus != "ok" || len(personResults.Items) != 3 {
		t.Fatal("real automatic alias/topic/ANN query lost a requested role", personResults, err)
	}
	seenAuthor := false
	for _, item := range personResults.Items {
		if item.Candidate.DocumentID == metaDoc {
			seenAuthor = item.Candidate.AuthorStatus == "verified" && item.Excerpt == nil
		}
		if item.Candidate.DocumentID == hidden {
			t.Fatal("private document reached the automatic window")
		}
	}
	if !seenAuthor {
		t.Fatal("private alias author was not explained", personResults)
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_aliases WHERE user_id=$1 AND person_id=$2 AND alias='Dad'`, user, author); err != nil {
		t.Fatal(err)
	}
	if found, err := automatic.Load(ctx, user, personPlan); !errors.Is(err, ErrStructuredEvidenceChanged) || len(found.Items) != 0 {
		t.Fatal("revoked alias searched a stale planned scope", found, err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO person_aliases VALUES ($1,$2,'Dad')`, user, author); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO user_person_relationships VALUES ($1,$2,'sister')`, user, author); err != nil {
		t.Fatal(err)
	}
	currentRelation, err := automatic.People.ByUserRelationship(ctx, user, "sister")
	if err != nil || currentRelation.Limited || len(currentRelation.People) != 1 || currentRelation.People[0].ID != author {
		t.Fatal("relationship scope missing", currentRelation, err)
	}
	relationPlan := plan
	relationPlan.Query = "letters from my sister about moving"
	relationPlan.People = []AutomaticPersonCriterion{{Role: "author", NameStatus: "absent", People: currentRelation.People,
		Relations: []AutomaticRelationCriterion{{Direction: "to_user", Value: "sister", Status: "exact", People: currentRelation.People}}}}
	relational, err := automatic.Load(ctx, user, relationPlan)
	if err != nil || len(relational.Items) < 2 {
		t.Fatal("relationship query omitted author or topical candidates", relational, err)
	}
	foundRelation := false
	for _, item := range relational.Items {
		if item.Candidate.DocumentID == metaDoc {
			foundRelation = item.Candidate.AuthorStatus == "verified"
		}
	}
	if !foundRelation {
		t.Fatal("direct relationship was not document-specific", relational)
	}
	if _, err := db.Exec(ctx, `DELETE FROM user_person_relationships WHERE user_id=$1 AND person_id=$2`, user, author); err != nil {
		t.Fatal(err)
	}
	if found, err := automatic.Load(ctx, user, relationPlan); !errors.Is(err, ErrStructuredEvidenceChanged) || len(found.Items) != 0 {
		t.Fatal("revoked relationship searched old scope", found, err)
	}
	// A page link in the wrong document is not a citation, and no page 1 is
	// invented for an otherwise valid normalized segment.
	if _, err := db.Exec(ctx, `UPDATE pages SET document_id=$1 WHERE document_id=$2`, hidden, classDoc); err != nil {
		t.Fatal(err)
	}
	unlinked, err := store.PrepareStructuredDelivery(ctx, user, query, result)
	if err != nil {
		t.Fatal("a valid passage with no linked pages must remain navigable by segment", err)
	}
	for _, doc := range unlinked.Documents {
		if doc.DocumentID == classDoc && (len(doc.Passages) != 1 || len(doc.Passages[0].Pages) != 0 || len(doc.PageCoverage.Ranges) != 0) {
			t.Fatal("foreign page links became a citation", doc)
		}
	}
	if _, err := db.Exec(ctx, `UPDATE pages SET document_id=$1 WHERE document_id=$2`, classDoc, hidden); err != nil {
		t.Fatal(err)
	}
	// Changing an actually linked page between text reads must suppress the
	// whole prepared result, even if the document timestamp did not change.
	interleaved := store
	interleaved.PassageText = &changingPagePassageStore{inner: PostgresStructuredPassageText{DB: db}, change: func() error {
		_, err := db.Exec(ctx, `UPDATE pages SET page_number=7 WHERE document_id=$1 AND page_number=2`, classDoc)
		return err
	}}
	if changed, err := interleaved.PrepareStructuredDelivery(ctx, user, query, result); !errors.Is(err, ErrStructuredEvidenceChanged) || len(changed.Documents) != 0 {
		t.Fatal("page-link change escaped repeated excerpt read", changed, err)
	}
	if _, err := db.Exec(ctx, `UPDATE pages SET page_number=2 WHERE document_id=$1 AND page_number=7`, classDoc); err != nil {
		t.Fatal(err)
	}
	// Match the real one-page-per-span constraint: 501 distinct linked spans,
	// rather than attaching 501 invented pages to one transcription span.
	lastSpan := result.Passages[0].Segments[0].LastSpanID
	if _, err := db.Exec(ctx, `INSERT INTO document_spans SELECT gen_random_uuid(),transcription_version_id,n FROM document_spans CROSS JOIN generate_series(3,503) n WHERE id=$1`, lastSpan); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE document_spans SET ordinal=504 WHERE id=$1`, lastSpan); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO pages (id,document_id,page_number) SELECT gen_random_uuid(),$1,generate_series(1000,1500)`, classDoc); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO page_spans SELECT p.id,span.id,0 FROM pages p JOIN document_spans span ON span.ordinal=p.page_number-997 WHERE p.document_id=$1 AND p.page_number BETWEEN 1000 AND 1500`, classDoc); err != nil {
		t.Fatal(err)
	}
	capped, err := store.PrepareStructuredDelivery(ctx, user, query, result)
	if err != nil {
		t.Fatal("actual 501st linked page failed bounded delivery", err)
	}
	for _, doc := range capped.Documents {
		if doc.DocumentID == classDoc && (len(doc.Passages) != 1 || !doc.Passages[0].PagesLimited || len(doc.Passages[0].Pages) != MaxMatchingPages || !doc.PageCoverage.Truncated) {
			t.Fatal("page over-cap was hidden or invented", doc.PageCoverage, err)
		}
	}
	if _, err := db.Exec(ctx, `DELETE FROM page_spans WHERE page_id IN (SELECT id FROM pages WHERE document_id=$1 AND page_number BETWEEN 1000 AND 1500)`, classDoc); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM pages WHERE document_id=$1 AND page_number BETWEEN 1000 AND 1500`, classDoc); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM document_spans WHERE ordinal BETWEEN 3 AND 503`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE document_spans SET ordinal=2 WHERE id=$1`, lastSpan); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, classDoc, user); err != nil {
		t.Fatal(err)
	}
	if leaked, err := (PostgresStructuredPassageText{DB: db}).LoadStructuredPassageTexts(ctx, user, result.Passages[0].Segments); !errors.Is(err, ErrStructuredEvidenceChanged) || len(leaked) != 0 {
		t.Fatal("revoked document produced normalized snippet", leaked, err)
	}
	if leaked, err := store.PrepareStructuredDelivery(ctx, user, query, result); !errors.Is(err, ErrStructuredEvidenceChanged) || len(leaked.Documents) != 0 {
		t.Fatal("revoked document survived delivery recheck", leaked, err)
	}
	if leaked, err := store.PrepareFusedBestExcerpts(ctx, user, query, result, fused, groups, nil); !errors.Is(err, ErrStructuredEvidenceChanged) || len(leaked) != 0 {
		t.Fatal("revoked classified snippet escaped fused best-passage handoff", leaked, err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO document_permissions VALUES ($1,$2)`, classDoc, user); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE document_segments SET content='new unverified text' WHERE id=$1`, texts[0].SegmentID); err != nil {
		t.Fatal(err)
	}
	if leaked, err := (PostgresStructuredPassageText{DB: db}).LoadStructuredPassageTexts(ctx, user, result.Passages[0].Segments); !errors.Is(err, ErrStructuredEvidenceChanged) || len(leaked) != 0 {
		t.Fatal("stale classification returned edited segment text", leaked, err)
	}
	if leaked, err := store.PrepareStructuredDelivery(ctx, user, query, result); !errors.Is(err, ErrStructuredEvidenceChanged) || len(leaked.Documents) != 0 {
		t.Fatal("stale classification survived delivery", leaked, err)
	}
	if _, err := db.Exec(ctx, `UPDATE document_segments SET content='verified passage' WHERE id=$1`, texts[0].SegmentID); err != nil {
		t.Fatal(err)
	}
	foundAuthor := false
	for _, item := range result.Evidence {
		if item.DocumentID == metaDoc {
			foundAuthor = true
		}
	}
	if !foundAuthor {
		t.Fatal("selected author absent")
	}
	verifiedAuthor, unknownAuthors, verifiedDates := 0, 0, 0
	for _, item := range result.MetadataCriteria {
		switch item.Criterion {
		case ScoreAuthor:
			if item.DocumentID == metaDoc && item.Status == "verified" {
				verifiedAuthor++
			}
			if item.DocumentID != metaDoc && item.Status == "unknown" {
				unknownAuthors++
			}
		case ScoreDate:
			if item.Status == "verified" {
				verifiedDates++
			}
		}
	}
	if verifiedAuthor != 1 || unknownAuthors != 2 || verifiedDates != 3 {
		t.Fatal("metadata criteria not tied to confirmed roles/dates", result.MetadataCriteria)
	}
	matches, unknown := 0, 0
	for _, item := range result.Classification {
		if item.DocumentID == classDoc && item.Status == "matched" {
			matches++
		}
		if (item.DocumentID == metaDoc || item.DocumentID == stale) && item.Status == "unknown" {
			unknown++
		}
	}
	criteriaMatched, criteriaUnknown := 0, 0
	for _, item := range result.Criteria {
		if item.Criterion != ScoreEmotion || item.Label != "joy" {
			t.Fatal("unrequested criterion escaped", item)
		}
		if item.DocumentID == classDoc && item.Status == "matched" {
			criteriaMatched++
		}
		if (item.DocumentID == metaDoc || item.DocumentID == stale) && item.Status == "unknown" {
			criteriaUnknown++
		}
	}
	if criteriaMatched != 1 || criteriaUnknown != 2 {
		t.Fatal("per-label coverage misreported", result.Criteria)
	}
	if matches != 1 || unknown != 2 {
		t.Fatal("unknown metadata classification misrepresented as nonmatch", result.Classification)
	}
	explained, err := ExplainStructuredWindow(query, result)
	if err != nil || len(explained.Documents) != 3 || explained.MetadataUnavailable || explained.ClassificationUnavailable {
		t.Fatalf("reviewed PostgreSQL window did not explain safely: %+v %v", explained, err)
	}
	for _, doc := range explained.Documents {
		if len(doc.Criteria) != 3 {
			t.Fatal("requested criterion missing", doc)
		}
		byCriterion := map[ScoreCriterion]StructuredCriterionExplanation{}
		for _, criterion := range doc.Criteria {
			byCriterion[criterion.Criterion] = criterion
		}
		if byCriterion[ScoreDate].Status != "verified" {
			t.Fatal("stored date lost its verified boundary", doc)
		}
		if doc.DocumentID == metaDoc && (byCriterion[ScoreAuthor].Status != "verified" || byCriterion[ScoreEmotion].Status != "unknown") ||
			doc.DocumentID == classDoc && (byCriterion[ScoreAuthor].Status != "unknown" || byCriterion[ScoreEmotion].Status != "verified") ||
			doc.DocumentID == stale && byCriterion[ScoreEmotion].Status != "unknown" {
			t.Fatal("missing/stale data became a proven match or nonmatch", doc)
		}
	}
	reviewBoth := review
	reviewBoth.Query = "letters or journals by Dad before 1970"
	reviewBoth.DocumentTypes = []string{"letter", "journal"}
	reviewBoth.Decisions = append([]ReviewDecision(nil), review.Decisions...)
	selectedReview(&reviewBoth, "document_type")
	boundBoth, err := BindReviewedStructuredIntent(ctx, user, PostgresPersons{DB: db}, reviewBoth)
	if err != nil || boundBoth.Metadata == nil || len(boundBoth.Metadata.DocumentTypes) != 2 {
		t.Fatalf("two reviewed document types failed binding: %+v %v", boundBoth, err)
	}
	windowBoth, err := store.Load(ctx, user, boundBoth)
	if err != nil || len(windowBoth.Evidence) != 3 {
		t.Fatalf("authorized two-type candidate window failed: %+v %v", windowBoth, err)
	}
	explainedBoth, err := ExplainStructuredWindow(boundBoth, windowBoth)
	if err != nil || len(explainedBoth.Documents) != 3 {
		t.Fatalf("two-type window explanation failed: %+v %v", explainedBoth, err)
	}
	for _, doc := range explainedBoth.Documents {
		typeCount := 0
		for _, criterion := range doc.Criteria {
			if criterion.Criterion == ScoreType {
				typeCount++
				if criterion.Status != "verified" {
					t.Fatal("one of the reviewed document types was dropped", doc)
				}
			}
		}
		if len(doc.Criteria) != 4 || typeCount != 1 {
			t.Fatal("reviewed types did not remain one explainable criterion", doc)
		}
	}
	reviewAdjacent := reviewBoth
	reviewAdjacent.Emotions = []ReviewedLabel{{RequestedTerm: "happy", Label: "joy", Match: "adjacent"}, {RequestedTerm: "joy", Label: "joy", Match: "exact"}}
	adjacentQuery, err := BindReviewedStructuredIntent(ctx, user, PostgresPersons{DB: db}, reviewAdjacent)
	if err != nil || adjacentQuery.Taxonomy == nil || len(adjacentQuery.Taxonomy.Mappings) != 2 {
		t.Fatalf("reviewed adjacent intent was lost: %+v %v", adjacentQuery, err)
	}
	adjacentWindow, err := store.Load(ctx, user, adjacentQuery)
	if err != nil || len(adjacentWindow.Criteria) != 3 {
		t.Fatalf("adjacent label did not use current per-label coverage: %+v %v", adjacentWindow, err)
	}
	adjacentExplanation, err := ExplainStructuredWindow(adjacentQuery, adjacentWindow)
	if err != nil || len(adjacentExplanation.Documents) != 3 {
		t.Fatalf("adjacent explanation failed: %+v %v", adjacentExplanation, err)
	}
	for _, doc := range adjacentExplanation.Documents {
		if len(doc.Criteria) != 5 {
			t.Fatal("two reviewed phrases did not remain distinct", doc)
		}
		if doc.DocumentID == classDoc && (doc.Criteria[3].RequestedTerm != "happy" || doc.Criteria[3].Status != "near" ||
			doc.Criteria[4].RequestedTerm != "joy" || doc.Criteria[4].Status != "verified") {
			t.Fatal("adjacent mapping promoted to exact document evidence", doc)
		}
		if doc.DocumentID != classDoc && (doc.Criteria[3].Status != "unknown" || doc.Criteria[4].Status != "unknown") {
			t.Fatal("stale or absent classification proved a mapped term", doc)
		}
	}
	// Only the failed source is unavailable. The surviving source must still
	// recheck the selected private alias, hard date, current classification,
	// and per-document permissions before its internal explanations exist.
	failure := errors.New("synthetic candidate source failure")
	metadataDown := NewPostgresStructuredWindowStores(db)
	metadataDown.Metadata = windowMetadataStub{err: failure}
	fromTaxonomy, err := metadataDown.Load(ctx, user, query)
	metadataCause, _ := fromTaxonomy.SourceCauses()
	if err != nil || !fromTaxonomy.MetadataUnavailable || fromTaxonomy.ClassificationUnavailable || !errors.Is(metadataCause, failure) || len(fromTaxonomy.Evidence) != 1 || fromTaxonomy.Evidence[0].DocumentID != classDoc {
		t.Fatalf("taxonomy fallback lost permission-scoped/current evidence: %+v %v", fromTaxonomy, err)
	}
	fallback, err := ExplainStructuredWindow(query, fromTaxonomy)
	if err != nil || len(fallback.Documents) != 1 || len(fallback.Documents[0].Criteria) != 3 ||
		fallback.Documents[0].Criteria[0].Criterion != ScoreAuthor || fallback.Documents[0].Criteria[0].Status != "unavailable" ||
		fallback.Documents[0].Criteria[1].Criterion != ScoreDate || fallback.Documents[0].Criteria[1].Status != "verified" ||
		fallback.Documents[0].Criteria[2].Criterion != ScoreEmotion || fallback.Documents[0].Criteria[2].Status != "verified" {
		t.Fatalf("metadata failure invented author evidence or lost date/classification: %+v %v", fallback, err)
	}
	preparedFallback, err := metadataDown.PrepareStructuredDelivery(ctx, user, query, fromTaxonomy)
	if err != nil || !preparedFallback.MetadataUnavailable || len(preparedFallback.Documents) != 1 || len(preparedFallback.Documents[0].Passages) != 1 ||
		preparedFallback.Documents[0].Criteria[0].Status != "unavailable" {
		t.Fatal("metadata-source outage lost safe taxonomy excerpt or claimed Person evidence", preparedFallback, err)
	}
	taxonomyDown := NewPostgresStructuredWindowStores(db)
	taxonomyDown.Taxonomy = windowTaxonomyStub{err: failure}
	fromMetadata, err := taxonomyDown.Load(ctx, user, query)
	_, taxonomyCause := fromMetadata.SourceCauses()
	if err != nil || fromMetadata.MetadataUnavailable || !fromMetadata.ClassificationUnavailable || !errors.Is(taxonomyCause, failure) || len(fromMetadata.Evidence) != 3 || len(fromMetadata.Passages) != 0 {
		t.Fatalf("metadata fallback leaked classification or lost authorized candidates: %+v %v", fromMetadata, err)
	}
	fallback, err = ExplainStructuredWindow(query, fromMetadata)
	if err != nil || len(fallback.Documents) != 3 {
		t.Fatalf("classification failure not explained: %+v %v", fallback, err)
	}
	for _, doc := range fallback.Documents {
		if len(doc.Criteria) != 3 || doc.Criteria[2].Criterion != ScoreEmotion || doc.Criteria[2].Status != "unavailable" || doc.Criteria[2].ReasonCode != "classification_source_unavailable" {
			t.Fatal("classification source failure became a nonmatch", doc)
		}
	}
	metadataOnly, err := taxonomyDown.PrepareStructuredDelivery(ctx, user, query, fromMetadata)
	if err != nil || !metadataOnly.ClassificationUnavailable || len(metadataOnly.Documents) != 3 {
		t.Fatal("taxonomy outage not retained in delivery", metadataOnly, err)
	}
	for _, doc := range metadataOnly.Documents {
		if len(doc.Passages) != 0 || doc.Criteria[2].Status != "unavailable" {
			t.Fatal("failed classification produced snippet or false nonmatch", doc)
		}
	}
	metadataDown.Taxonomy = windowTaxonomyStub{err: failure}
	if empty, err := metadataDown.Load(ctx, user, query); !errors.Is(err, ErrStructuredEvidenceUnavailable) || !errors.Is(err, failure) || len(empty.Evidence) != 0 {
		t.Fatal("both failed sources returned private evidence", empty, err)
	}
	metadataDown.Taxonomy = PostgresClassifiedEvidence{DB: db}
	bea, cy := uuid.New(), uuid.New()
	for _, entry := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO persons VALUES ($1,'Bea',''),($2,'Cy','')`, []any{bea, cy}},
		{`INSERT INTO person_permissions VALUES ($1,$3),($2,$3)`, []any{bea, cy, user}},
		{`INSERT INTO person_aliases VALUES ($1,$3,'Private Bea'),($1,$2,'Private Cy')`, []any{user, cy, bea}},
		{`INSERT INTO persons_documents VALUES ($1,$3,'mention'),($2,$4,'mention')`, []any{metaDoc, classDoc, bea, cy}},
	} {
		if _, err := db.Exec(ctx, entry.sql, entry.args...); err != nil {
			t.Fatal(err)
		}
	}
	multiReview := review
	multiReview.Decisions = append([]ReviewDecision(nil), review.Decisions...)
	multiReview.Mentioned = []ReviewedPerson{{Name: "Private Bea", PersonID: bea.String()}, {Name: "Private Cy", PersonID: cy.String()}}
	selectedReview(&multiReview, "mentioned_people")
	multiQuery, err := BindReviewedStructuredIntent(ctx, user, PostgresPersons{DB: db}, multiReview)
	if err != nil || multiQuery.Metadata == nil || len(multiQuery.MentionAlternatives) != 1 {
		t.Fatalf("multiple selected private mentions were not rechecked: %+v %v", multiQuery, err)
	}
	multiWindow, err := store.Load(ctx, user, multiQuery)
	if err != nil || len(multiWindow.Evidence) != 3 || len(multiWindow.MetadataCriteria) != 12 {
		t.Fatalf("independent permitted mentioned criteria missing: %+v %v", multiWindow, err)
	}
	multiExplained, err := ExplainStructuredWindow(multiQuery, multiWindow)
	if err != nil || len(multiExplained.Documents) != 3 {
		t.Fatal("multiple mention explanations failed", err)
	}
	for _, doc := range multiExplained.Documents {
		if len(doc.Criteria) != 5 {
			t.Fatal("a selected mention criterion was dropped", doc)
		}
		status := map[int]string{}
		for _, criterion := range doc.Criteria {
			if criterion.Criterion == ScoreMention {
				status[criterion.SelectionIndex] = criterion.Status
			}
		}
		if len(status) != 2 || doc.DocumentID == metaDoc && (status[0] != "verified" || status[1] != "unknown") ||
			doc.DocumentID == classDoc && (status[0] != "unknown" || status[1] != "verified") ||
			doc.DocumentID == stale && (status[0] != "unknown" || status[1] != "unknown") {
			t.Fatal("one private Person's association was credited to another", doc)
		}
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_aliases WHERE user_id=$1 AND person_id=$2`, user, cy); err != nil {
		t.Fatal(err)
	}
	if unavailable, err := store.Load(ctx, user, multiQuery); !errors.Is(err, ErrStructuredEvidenceChanged) || len(unavailable.Evidence) > 0 {
		t.Fatal("second private alias survived final recheck", unavailable, err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO person_aliases VALUES ($1,$2,'Private Cy')`, user, cy); err != nil {
		t.Fatal(err)
	}
	otherAuthor := uuid.New()
	for _, entry := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO persons VALUES ($1,'Other','Writer')`, []any{otherAuthor}},
		{`INSERT INTO person_permissions VALUES ($1,$2)`, []any{otherAuthor, user}},
		{`INSERT INTO person_aliases VALUES ($1,$2,'Private Other')`, []any{user, otherAuthor}},
		{`INSERT INTO persons_documents VALUES ($1,$2,'author')`, []any{classDoc, otherAuthor}},
		{`INSERT INTO person_person_relationships VALUES ($1,$2,'sister')`, []any{otherAuthor, cy}},
	} {
		if _, err := db.Exec(ctx, entry.sql, entry.args...); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO person_aliases VALUES ($1,$2,'Family'),($1,$3,'Family')`, user, bea, cy); err != nil {
		t.Fatal(err)
	}
	currentAuthors, err := automatic.People.ByName(ctx, user, "Writer")
	if err != nil || currentAuthors.Limited || len(currentAuthors.People) != 2 {
		t.Fatal("current author alternatives missing", currentAuthors, err)
	}
	// A relationship to the actual author is document-dependent; neither a
	// private Person candidate nor an unconfirmed author edge is preselected.
	dependent := AutomaticCriteriaPlan{Query: "letters mentioning the author's sister", People: []AutomaticPersonCriterion{{
		Role: "mentioned", NameStatus: "absent", DocumentDependent: true,
		Relations: []AutomaticRelationCriterion{{Raw: "author's sister", Direction: "to_author", Value: "sister", Status: "exact"}},
	}}}
	dependentResult, err := automatic.Load(ctx, user, dependent)
	if err != nil || dependentResult.MetadataStatus != "ok" || len(dependentResult.Items) != 1 ||
		dependentResult.Items[0].Candidate.DocumentID != classDoc || dependentResult.Items[0].Candidate.MentionStatus != "verified" ||
		dependentResult.Items[0].Candidate.AuthorStatus != "not_requested" || !reflect.DeepEqual(dependentResult.MentionPositions, []int{0}) ||
		dependentResult.Items[0].Excerpt != nil {
		t.Fatal("author-relative query did not use the actual permitted document edge", dependentResult, err)
	}
	dependent.People = append([]AutomaticPersonCriterion{{Role: "author", Name: "Writer", NameStatus: "quoted",
		NamePeople: currentAuthors.People, People: currentAuthors.People}}, dependent.People...)
	dependent.Query = "letters by Writer mentioning the author's sister"
	withAuthor, err := automatic.Load(ctx, user, dependent)
	if err != nil || len(withAuthor.Items) != 2 {
		t.Fatal("additional permitted author alternative lost document-specific mention edge", withAuthor, err)
	}
	bothVerified, otherAuthorOption := false, false
	for _, item := range withAuthor.Items {
		if item.Candidate.DocumentID == classDoc {
			bothVerified = item.Candidate.AuthorStatus == "verified" && item.Candidate.MentionStatus == "verified"
		}
		if item.Candidate.DocumentID == metaDoc {
			otherAuthorOption = item.Candidate.AuthorStatus == "verified" && item.Candidate.MentionStatus == "unknown"
		}
	}
	if !bothVerified || !otherAuthorOption {
		t.Fatal("author or directed mention was borrowed between documents", withAuthor)
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_person_relationships WHERE from_person_id=$1 AND to_person_id=$2 AND relationship='sister'`, otherAuthor, cy); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO person_person_relationships VALUES ($1,$2,'sister')`, cy, otherAuthor); err != nil {
		t.Fatal(err)
	}
	reversed, err := automatic.Load(ctx, user, dependent)
	if err != nil || len(reversed.Items) != 2 {
		t.Fatal("reverse edge changed independent author alternatives", reversed, err)
	}
	for _, item := range reversed.Items {
		if item.Candidate.MentionStatus == "verified" {
			t.Fatal("reverse edge verified a mention", item)
		}
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_person_relationships WHERE from_person_id=$1 AND to_person_id=$2 AND relationship='sister'`, cy, otherAuthor); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO person_person_relationships VALUES ($1,$2,'sister')`, otherAuthor, cy); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_permissions WHERE user_id=$1 AND person_id=$2`, user, cy); err != nil {
		t.Fatal(err)
	}
	revokedRelative, err := automatic.Load(ctx, user, dependent)
	if err != nil || len(revokedRelative.Items) != 2 {
		t.Fatal("revoked mention changed independent author alternatives", revokedRelative, err)
	}
	for _, item := range revokedRelative.Items {
		if item.Candidate.MentionStatus == "verified" {
			t.Fatal("revoked mentioned Person verified a directed edge", item)
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO person_permissions VALUES ($1,$2)`, cy, user); err != nil {
		t.Fatal(err)
	}
	currentMentions, err := automatic.People.ByName(ctx, user, "Family")
	if err != nil || currentMentions.Limited || len(currentMentions.People) != 2 {
		t.Fatal("current mentioned alternatives missing", currentMentions, err)
	}
	namedRelative := AutomaticCriteriaPlan{Query: "letters mentioning Family, the author's sister", People: []AutomaticPersonCriterion{{
		Role: "mentioned", Name: "Family", NameStatus: "quoted", NamePeople: currentMentions.People, People: currentMentions.People,
		DocumentDependent: true, Relations: []AutomaticRelationCriterion{{Raw: "author's sister", Direction: "to_author", Value: "sister", Status: "exact"}},
	}}}
	namedResult, err := automatic.Load(ctx, user, namedRelative)
	if err != nil || len(namedResult.Items) != 1 || namedResult.Items[0].Candidate.DocumentID != classDoc ||
		namedResult.Items[0].Candidate.MentionStatus != "verified" || !reflect.DeepEqual(namedResult.MentionPositions, []int{0, 0}) {
		t.Fatal("named private-alias alternatives lost the document-specific author edge", namedResult, err)
	}
	mixedDependent := AutomaticCriteriaPlan{Query: "letters mentioning the author's sister and mentioning Family", People: []AutomaticPersonCriterion{
		{Role: "mentioned", NameStatus: "absent", DocumentDependent: true,
			Relations: []AutomaticRelationCriterion{{Raw: "author's sister", Direction: "to_author", Value: "sister", Status: "exact"}}},
		{Role: "mentioned", Position: 1, Name: "Family", NameStatus: "quoted", NamePeople: currentMentions.People, People: currentMentions.People},
	}}
	mixedResult, err := automatic.Load(ctx, user, mixedDependent)
	if err != nil || len(mixedResult.Items) != 2 || !reflect.DeepEqual(mixedResult.MentionPositions, []int{0, 1, 1}) {
		t.Fatal("independent mentioned clause replaced directed author edge", mixedResult, err)
	}
	mixedChecks := map[uuid.UUID][]string{}
	for _, item := range mixedResult.Items {
		checks := item.Candidate.MentionCriteria
		if len(checks) != 3 {
			t.Fatal("mixed clause lost positional evidence", item)
		}
		mixedChecks[item.Candidate.DocumentID] = []string{checks[0].Status, checks[1].Status, checks[2].Status}
	}
	if len(mixedChecks[classDoc]) != 3 || len(mixedChecks[metaDoc]) != 3 ||
		mixedChecks[classDoc][0] != "verified" || mixedChecks[metaDoc][0] != "unknown" ||
		(mixedChecks[classDoc][1] == "verified") == (mixedChecks[classDoc][2] == "verified") ||
		(mixedChecks[metaDoc][1] == "verified") == (mixedChecks[metaDoc][2] == "verified") {
		t.Fatal("a named Person or directed edge was borrowed between documents", mixedChecks)
	}
	// A second unnamed relationship stays a separate clause, even when it is
	// verified by another permitted mention under the same associated author.
	if _, err := db.Exec(ctx, `INSERT INTO persons_documents VALUES ($1,$2,'mention')`, classDoc, bea); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO person_person_relationships VALUES ($1,$2,'brother')`, otherAuthor, bea); err != nil {
		t.Fatal(err)
	}
	twoDependent := twoAuthorRelativeClauses()
	twoDependentResult, err := automatic.Load(ctx, user, twoDependent)
	if err != nil || len(twoDependentResult.Items) != 1 || twoDependentResult.Items[0].Candidate.DocumentID != classDoc ||
		!reflect.DeepEqual(twoDependentResult.MentionPositions, []int{0, 1}) ||
		len(twoDependentResult.Items[0].Candidate.MentionCriteria) != 2 ||
		twoDependentResult.Items[0].Candidate.MentionCriteria[0].Status != "verified" ||
		twoDependentResult.Items[0].Candidate.MentionCriteria[1].Status != "verified" {
		t.Fatal("two directed clauses borrowed or lost a permitted edge", twoDependentResult, err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_person_relationships WHERE from_person_id=$1 AND to_person_id=$2 AND relationship='brother'`, otherAuthor, bea); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO person_person_relationships VALUES ($1,$2,'brother')`, bea, otherAuthor); err != nil {
		t.Fatal(err)
	}
	reversedBrother, err := automatic.Load(ctx, user, twoDependent)
	if err != nil || len(reversedBrother.Items) != 1 || reversedBrother.Items[0].Candidate.MentionCriteria[0].Status != "verified" ||
		reversedBrother.Items[0].Candidate.MentionCriteria[1].Status == "verified" {
		t.Fatal("reverse second edge verified its clause", reversedBrother, err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_person_relationships WHERE from_person_id=$1 AND to_person_id=$2 AND relationship='brother'`, bea, otherAuthor); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM persons_documents WHERE document_id=$1 AND person_id=$2 AND role='mention'`, classDoc, bea); err != nil {
		t.Fatal(err)
	}
	singleAuthor, err := automatic.People.ByName(ctx, user, "Other")
	if err != nil || singleAuthor.Limited || len(singleAuthor.People) != 1 || singleAuthor.People[0].ID != otherAuthor {
		t.Fatal("single permitted author scope was not complete", singleAuthor, err)
	}
	selectedAuthorRelative := namedRelative
	selectedAuthorRelative.Query = "letters by Other mentioning Family, the author's sister"
	selectedAuthorRelative.People = append([]AutomaticPersonCriterion{{Role: "author", Name: "Other", NameStatus: "quoted",
		NamePeople: singleAuthor.People, People: singleAuthor.People}}, namedRelative.People...)
	selectedResult, err := automatic.Load(ctx, user, selectedAuthorRelative)
	if err != nil || len(selectedResult.Items) != 1 || selectedResult.Items[0].Candidate.DocumentID != classDoc ||
		selectedResult.Items[0].Candidate.AuthorStatus != "verified" || selectedResult.Items[0].Candidate.MentionStatus != "verified" ||
		!reflect.DeepEqual(selectedResult.MentionPositions, []int{0, 0}) {
		t.Fatal("selected author's edge was dropped from a named alternative", selectedResult, err)
	}
	pluralAuthorRelative := selectedAuthorRelative
	pluralAuthorRelative.Query = "letters by Writer mentioning Family, the author's sister"
	pluralAuthorRelative.People = append([]AutomaticPersonCriterion(nil), selectedAuthorRelative.People...)
	pluralAuthorRelative.People[0] = AutomaticPersonCriterion{Role: "author", Name: "Writer", NameStatus: "quoted",
		NamePeople: currentAuthors.People, People: currentAuthors.People}
	pluralResult, err := automatic.Load(ctx, user, pluralAuthorRelative)
	if err != nil || len(pluralResult.Items) != 2 || !reflect.DeepEqual(pluralResult.MentionPositions, []int{0, 0}) {
		t.Fatal("bounded plural author × named mention SQL search lost a selected role", pluralResult, err)
	}
	verifiedPlural, unknownPlural := false, false
	for _, item := range pluralResult.Items {
		if item.Candidate.DocumentID == classDoc {
			verifiedPlural = item.Candidate.AuthorStatus == "verified" && item.Candidate.MentionStatus == "verified"
		}
		if item.Candidate.DocumentID == metaDoc {
			unknownPlural = item.Candidate.AuthorStatus == "verified" && item.Candidate.MentionStatus == "unknown"
		}
	}
	if !verifiedPlural || !unknownPlural {
		t.Fatal("plural pair borrowed an unrelated author or mention edge", pluralResult)
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_aliases WHERE user_id=$1 AND person_id=$2 AND alias='Family'`, user, cy); err != nil {
		t.Fatal(err)
	}
	if stale, err := automatic.Load(ctx, user, namedRelative); !errors.Is(err, ErrStructuredEvidenceChanged) || len(stale.Items) != 0 {
		t.Fatal("revoked private alias reached the named author-relative source", stale, err)
	}
	if stale, err := automatic.Load(ctx, user, mixedDependent); !errors.Is(err, ErrStructuredEvidenceChanged) || len(stale.Items) != 0 {
		t.Fatal("revoked second mixed-clause alias disclosed a directed hit", stale, err)
	}
	if stale, err := automatic.Load(ctx, user, selectedAuthorRelative); !errors.Is(err, ErrStructuredEvidenceChanged) || len(stale.Items) != 0 {
		t.Fatal("revoked mentioned alias reached selected-author source", stale, err)
	}
	if stale, err := automatic.Load(ctx, user, pluralAuthorRelative); !errors.Is(err, ErrStructuredEvidenceChanged) || len(stale.Items) != 0 {
		t.Fatal("revoked plural-pair mention alias was silently dropped", stale, err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO person_aliases VALUES ($1,$2,'Family')`, user, cy); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_person_relationships WHERE from_person_id=$1 AND to_person_id=$2 AND relationship='sister'`, otherAuthor, cy); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO person_person_relationships VALUES ($1,$2,'sister')`, cy, otherAuthor); err != nil {
		t.Fatal(err)
	}
	if reversed, err := automatic.Load(ctx, user, namedRelative); err != nil || len(reversed.Items) != 0 {
		t.Fatal("named mention used reversed author edge", reversed, err)
	}
	if reversed, err := automatic.Load(ctx, user, mixedDependent); err != nil || len(reversed.Items) != 2 {
		t.Fatal("reverse edge changed independent name matches", reversed, err)
	} else {
		for _, item := range reversed.Items {
			if item.Candidate.MentionCriteria[0].Status == "verified" {
				t.Fatal("reverse edge verified dependent clause", item)
			}
		}
	}
	if reversed, err := automatic.Load(ctx, user, selectedAuthorRelative); err != nil || len(reversed.Items) != 1 ||
		reversed.Items[0].Candidate.AuthorStatus != "verified" || reversed.Items[0].Candidate.MentionStatus == "verified" {
		t.Fatal("reverse edge was used for a selected-author named mention", reversed, err)
	}
	if reversed, err := automatic.Load(ctx, user, pluralAuthorRelative); err != nil || len(reversed.Items) != 2 {
		t.Fatal("reversed plural pair changed independent author alternatives", reversed, err)
	} else {
		for _, item := range reversed.Items {
			if item.Candidate.MentionStatus == "verified" {
				t.Fatal("reverse plural pair verified a mention", item)
			}
		}
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_person_relationships WHERE from_person_id=$1 AND to_person_id=$2 AND relationship='sister'`, cy, otherAuthor); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO person_person_relationships VALUES ($1,$2,'sister')`, otherAuthor, cy); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_permissions WHERE user_id=$1 AND person_id=$2`, user, otherAuthor); err != nil {
		t.Fatal(err)
	}
	if revoked, err := automatic.Load(ctx, user, pluralAuthorRelative); !errors.Is(err, ErrStructuredEvidenceChanged) || len(revoked.Items) != 0 {
		t.Fatal("revoked nonprimary author leaked a plural pair", revoked, err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO person_permissions VALUES ($1,$2)`, otherAuthor, user); err != nil {
		t.Fatal(err)
	}
	twoRoles := plan
	twoRoles.Query = "letters by Writer mentioning Family about moving"
	twoRoles.People = []AutomaticPersonCriterion{
		{Role: "author", Name: "Writer", NameStatus: "quoted", NamePeople: currentAuthors.People, People: currentAuthors.People},
		{Role: "mentioned", Name: "Family", NameStatus: "quoted", NamePeople: currentMentions.People, People: currentMentions.People},
	}
	twoRoleResults, err := automatic.Load(ctx, user, twoRoles)
	if err != nil || len(twoRoleResults.Items) < 2 {
		t.Fatal("two-role SQL search failed", twoRoleResults, err)
	}
	foundBoth := map[uuid.UUID]bool{}
	for _, item := range twoRoleResults.Items {
		if item.Candidate.DocumentID == metaDoc || item.Candidate.DocumentID == classDoc {
			foundBoth[item.Candidate.DocumentID] = item.Candidate.AuthorStatus == "verified" && item.Candidate.MentionStatus == "verified"
		}
		if item.Candidate.DocumentID == hidden {
			t.Fatal("private document reached two-role window")
		}
	}
	if !foundBoth[metaDoc] || !foundBoth[classDoc] {
		t.Fatal("a permitted author or mention alternative was dropped", twoRoleResults)
	}
	beaScope, err := automatic.People.ByName(ctx, user, "Private Bea")
	if err != nil || len(beaScope.People) != 1 || beaScope.People[0].ID != bea {
		t.Fatal("first distinct mention scope missing", beaScope, err)
	}
	cyScope, err := automatic.People.ByName(ctx, user, "Private Cy")
	if err != nil || len(cyScope.People) != 1 || cyScope.People[0].ID != cy {
		t.Fatal("second distinct mention scope missing", cyScope, err)
	}
	severalMentions := plan
	severalMentions.Query = "letters by Writer mentioning Private Bea and mentioning Private Cy about moving"
	severalMentions.People = []AutomaticPersonCriterion{
		{Role: "author", Name: "Writer", NameStatus: "quoted", NamePeople: currentAuthors.People, People: currentAuthors.People},
		{Role: "mentioned", Name: "Private Bea", NameStatus: "quoted", NamePeople: beaScope.People, People: beaScope.People},
		{Role: "mentioned", Position: 1, Name: "Private Cy", NameStatus: "quoted", NamePeople: cyScope.People, People: cyScope.People},
	}
	positioned, err := automatic.Load(ctx, user, severalMentions)
	if err != nil || len(positioned.Items) < 2 || !reflect.DeepEqual(positioned.MentionPositions, []int{0, 1}) {
		t.Fatal("multiple mentioned clauses not served in SQL", positioned, err)
	}
	positions := map[uuid.UUID][]StructuredCriterionExplanation{}
	for _, item := range positioned.Items {
		positions[item.Candidate.DocumentID] = item.Candidate.MentionCriteria
	}
	for doc, expected := range map[uuid.UUID][2]string{metaDoc: {"verified", "unknown"}, classDoc: {"unknown", "verified"}} {
		checks := positions[doc]
		if len(checks) != 2 || checks[0].SelectionIndex != 0 || checks[1].SelectionIndex != 1 ||
			checks[0].Status != expected[0] || checks[1].Status != expected[1] {
			t.Fatal("current independent Person positions crossed document boundaries", doc, checks)
		}
	}
	overlapMentions := severalMentions
	overlapMentions.Query = "letters by Writer mentioning Private Bea and mentioning Family about moving"
	overlapMentions.People = append([]AutomaticPersonCriterion(nil), severalMentions.People...)
	overlapMentions.People[2] = AutomaticPersonCriterion{Role: "mentioned", Position: 1, Name: "Family", NameStatus: "quoted",
		NamePeople: currentMentions.People, People: currentMentions.People}
	overlapped, err := automatic.Load(ctx, user, overlapMentions)
	if err != nil || !reflect.DeepEqual(overlapped.MentionPositions, []int{0, 1, 1}) {
		t.Fatal("overlapping private aliases lost distinct mentioned clauses", overlapped, err)
	}
	seenOverlap := map[uuid.UUID]bool{}
	for _, item := range overlapped.Items {
		if item.Candidate.DocumentID != metaDoc && item.Candidate.DocumentID != classDoc {
			continue
		}
		checks := item.Candidate.MentionCriteria
		want := []string{"unknown", "unknown", "unknown"}
		associated := cy
		if item.Candidate.DocumentID == metaDoc {
			want[0] = "verified"
			associated = bea
		}
		for i, person := range currentMentions.People {
			if person.ID == associated {
				want[i+1] = "verified"
			}
		}
		if len(checks) != 3 || item.Candidate.MentionMatches != 1 {
			t.Fatal("same Person counted twice or alias source lost", item)
		}
		for i, status := range want {
			if checks[i].SelectionIndex != i || checks[i].Status != status {
				t.Fatal("overlapping Person clause borrowed another document's evidence", item)
			}
		}
		seenOverlap[item.Candidate.DocumentID] = true
	}
	if !seenOverlap[metaDoc] || !seenOverlap[classDoc] {
		t.Fatal("permitted alias alternatives dropped a document", overlapped)
	}
	priorDelivery, err := automatic.Load(ctx, user, severalMentions)
	if err != nil || len(priorDelivery.Items) == 0 {
		t.Fatal("could not build prior permitted internal delivery", priorDelivery, err)
	}
	currentDelivery, err := PrepareAutomaticDelivery(ctx, user, severalMentions, priorDelivery, automatic)
	if err != nil || len(currentDelivery.window.Items) != len(priorDelivery.Items) {
		t.Fatal("unchanged permitted aliases failed the internal delivery boundary", currentDelivery, err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_aliases WHERE user_id=$1 AND person_id=$2 AND alias='Private Cy'`, user, cy); err != nil {
		t.Fatal(err)
	}
	if blocked, err := PrepareAutomaticDelivery(ctx, user, severalMentions, priorDelivery, automatic); !errors.Is(err, ErrStructuredEvidenceChanged) ||
		len(blocked.window.Items) != 0 || len(blocked.window.DocumentCriteria) != 0 {
		t.Fatal("revoked later private alias survived the delivery boundary", blocked, err)
	}
	if stale, err := automatic.Load(ctx, user, severalMentions); !errors.Is(err, ErrStructuredEvidenceChanged) || len(stale.Items) != 0 || len(stale.DocumentCriteria) != 0 {
		t.Fatal("revoked later mentioned clause exposed earlier matches", stale, err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO person_aliases VALUES ($1,$2,'Private Cy')`, user, cy); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_aliases WHERE user_id=$1 AND person_id=$2 AND alias='Family'`, user, cy); err != nil {
		t.Fatal(err)
	}
	if staleScope, err := automatic.Load(ctx, user, twoRoles); !errors.Is(err, ErrStructuredEvidenceChanged) || len(staleScope.Items) != 0 || len(staleScope.DocumentCriteria) != 0 {
		t.Fatal("revoked second-role alias yielded partial results", staleScope, err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO person_aliases VALUES ($1,$2,'Family')`, user, cy); err != nil {
		t.Fatal(err)
	}
	multiAuthorReview := review
	multiAuthorReview.Decisions = append([]ReviewDecision(nil), review.Decisions...)
	multiAuthorReview.AuthorAlternatives = []ReviewedPerson{{Name: "Private Other", PersonID: otherAuthor.String()}}
	multiAuthorReview.Mentioned = []ReviewedPerson{{Name: "Private Cy", PersonID: cy.String(), RelationshipToAuthor: []string{"author's sister"}}}
	selectedReview(&multiAuthorReview, "mentioned_people")
	multiAuthorQuery, err := BindReviewedStructuredIntent(ctx, user, PostgresPersons{DB: db}, multiAuthorReview)
	if err != nil || len(multiAuthorQuery.AuthorAlternatives) != 1 {
		t.Fatalf("second reviewed author failed permission binding: %+v %v", multiAuthorQuery, err)
	}
	multiAuthorWindow, err := store.Load(ctx, user, multiAuthorQuery)
	if err != nil || len(multiAuthorWindow.Evidence) != 3 {
		t.Fatalf("second author did not enter bounded source: %+v %v", multiAuthorWindow, err)
	}
	multiAuthorExplanation, err := ExplainStructuredWindow(multiAuthorQuery, multiAuthorWindow)
	if err != nil || len(multiAuthorExplanation.Documents) != 3 {
		t.Fatal("multiple authors not explained", err)
	}
	for _, doc := range multiAuthorExplanation.Documents {
		authors := map[int]string{}
		mention := ""
		for _, criterion := range doc.Criteria {
			if criterion.Criterion == ScoreAuthor {
				authors[criterion.SelectionIndex] = criterion.Status
			}
			if criterion.Criterion == ScoreMention {
				mention = criterion.Status
			}
		}
		if len(authors) != 2 || doc.DocumentID == classDoc && (authors[0] != "unknown" || authors[1] != "verified" || mention != "verified") ||
			doc.DocumentID == metaDoc && (authors[0] != "verified" || authors[1] != "unknown" || mention != "unknown") {
			t.Fatal("other author's identity or edge incorrectly satisfied a role", doc)
		}
	}
	rolePriority, err := PrioritizeStructuredRoleEvidence(multiAuthorQuery, multiAuthorWindow, multiAuthorExplanation)
	if err != nil || len(rolePriority) != 3 || rolePriority[0].DocumentID != classDoc || rolePriority[0].TopicTier != "substantive" ||
		rolePriority[0].AuthorMatches != 1 || rolePriority[0].MentionMatches != 1 || rolePriority[1].TopicTier == "substantive" {
		t.Fatalf("topical author+mention hit did not lead unranked structured window: %+v %v", rolePriority, err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_aliases WHERE user_id=$1 AND person_id=$2`, user, otherAuthor); err != nil {
		t.Fatal(err)
	}
	if rejected, err := store.Load(ctx, user, multiAuthorQuery); !errors.Is(err, ErrStructuredEvidenceChanged) || len(rejected.Evidence) > 0 {
		t.Fatal("revoked additional author survived final check", rejected, err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO person_aliases VALUES ($1,$2,'Private Other')`, user, otherAuthor); err != nil {
		t.Fatal(err)
	}
	unservedReview := review
	unservedReview.Query = "letters by Dad last year around the farmhouse"
	unservedReview.Date = &ReviewedDate{Phrase: "last year"}
	unservedReview.SemanticQuery = "around the farmhouse"
	unservedReview.Decisions = append([]ReviewDecision(nil), review.Decisions...)
	selectedReview(&unservedReview, "semantic_context")
	unservedQuery, err := BindReviewedStructuredIntent(ctx, user, PostgresPersons{DB: db}, unservedReview)
	if err != nil || unservedQuery.UnservedRelative == nil || unservedQuery.UnservedSemantic == "" || unservedQuery.Metadata == nil || unservedQuery.Metadata.Date != nil || unservedQuery.Taxonomy == nil || unservedQuery.Taxonomy.Date != nil {
		t.Fatalf("unconfirmed date or context silently applied or dropped: %+v %v", unservedQuery, err)
	}
	unservedWindow, err := store.Load(ctx, user, unservedQuery)
	if err != nil || len(unservedWindow.Evidence) != 2 {
		t.Fatalf("unserved date improperly excluded authorized old documents: %+v %v", unservedWindow, err)
	}
	unservedExplanation, err := ExplainStructuredWindow(unservedQuery, unservedWindow)
	if err != nil || len(unservedExplanation.Documents) != 2 {
		t.Fatal("unserved criteria did not explain", err)
	}
	for _, doc := range unservedExplanation.Documents {
		date, context := 0, 0
		for _, criterion := range doc.Criteria {
			if criterion.Criterion == ScoreDate {
				date++
				if criterion.Status != "unavailable" {
					t.Fatal("unaccepted date became a filter", doc)
				}
			}
			if criterion.Criterion == ScoreContext {
				context++
				if criterion.Status != "unavailable" {
					t.Fatal("unretrieved semantic wording became a match", doc)
				}
			}
		}
		if date != 1 || context != 1 {
			t.Fatal("unserved criterion silently dropped", doc)
		}
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_aliases WHERE user_id=$1`, user); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Load(ctx, user, query); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("revoked alias survived final check", err)
	}
	if staleDelivery, err := store.PrepareStructuredDelivery(ctx, user, query, result); !errors.Is(err, ErrStructuredEvidenceChanged) || len(staleDelivery.Documents) != 0 {
		t.Fatal("revoked selected alias leaked from prepared delivery", staleDelivery, err)
	}
	if downgraded, err := metadataDown.Load(ctx, user, query); !errors.Is(err, ErrStructuredEvidenceChanged) || len(downgraded.Evidence) > 0 {
		t.Fatal("other source disclosed a revoked private selection after metadata failure", downgraded, err)
	}
	if downgraded, err := taxonomyDown.Load(ctx, user, query); !errors.Is(err, ErrStructuredEvidenceChanged) || len(downgraded.Evidence) > 0 {
		t.Fatal("other source disclosed a revoked private selection after taxonomy failure", downgraded, err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO person_aliases VALUES ($1,$2,'Dad')`, user, author); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE segment_classifications SET content_sha256='stale' WHERE classification_run_id IN (SELECT r.id FROM classification_runs r WHERE r.document_id=$1)`, classDoc); err != nil {
		t.Fatal(err)
	}
	if staleDelivery, err := store.PrepareStructuredDelivery(ctx, user, query, result); !errors.Is(err, ErrStructuredEvidenceChanged) || len(staleDelivery.Documents) != 0 {
		t.Fatal("classification changed before prepared delivery", staleDelivery, err)
	}
	result, err = store.Load(ctx, user, query)
	if err != nil || len(result.Evidence) != 3 || len(result.Classification) != 3 || len(result.Criteria) != 3 || len(result.Passages) != 0 {
		t.Fatalf("hard date alternative disappeared with taxonomy change: %+v %v", result, err)
	}
	for _, item := range result.Classification {
		if item.Status != "unknown" {
			t.Fatalf("stale taxonomy treated as verified: %+v", result.Classification)
		}
	}
	for _, item := range result.Criteria {
		if item.Status != "unknown" {
			t.Fatalf("stale per-label evidence treated as verified: %+v", result.Criteria)
		}
	}
	taxonomyOnly, err := store.Load(ctx, user, StructuredWindowRequest{Taxonomy: query.Taxonomy})
	if err != nil || len(taxonomyOnly.Evidence) != 0 {
		t.Fatalf("stale taxonomy-only document returned: %+v %v", taxonomyOnly, err)
	}
}
