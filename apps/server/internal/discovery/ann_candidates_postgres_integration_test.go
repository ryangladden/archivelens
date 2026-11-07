package discovery

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestANNSourceScopesProfileRevisionHashAndHardDatesBeforeLimit(t *testing.T) {
	ctx, db := candidateTestDB(t)
	for _, sql := range []string{
		`CREATE TEMP TABLE transcription_versions (id uuid PRIMARY KEY,document_id uuid,status text,updated_at timestamptz)`,
		`CREATE TEMP TABLE normalization_versions (id uuid PRIMARY KEY,document_id uuid,transcription_version_id uuid,status text,updated_at timestamptz)`,
		`CREATE TEMP TABLE segmentation_runs (id uuid PRIMARY KEY,document_id uuid,normalization_version_id uuid,status text,updated_at timestamptz)`,
		`CREATE TEMP TABLE embedding_runs (id uuid PRIMARY KEY,document_id uuid,segmentation_run_id uuid,status text,provider_type text,model text,model_version text,configuration_version text,dimensions int,metric text)`,
		`CREATE TEMP TABLE document_segments (id uuid PRIMARY KEY,segmentation_run_id uuid,first_span_id uuid,last_span_id uuid,content text)`,
		`CREATE TEMP TABLE segment_embeddings (id uuid PRIMARY KEY,segment_id uuid,embedding_run_id uuid,content_sha256 text,dimensions int,is_current bool,embedding vector(768))`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	user, other, visible, hidden, oldDoc, audio := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, row := range []struct {
		id     uuid.UUID
		medium string
	}{
		{visible, "visual"}, {hidden, "visual"}, {oldDoc, "visual"}, {audio, "audio"},
	} {
		if _, err := db.Exec(ctx, `INSERT INTO documents (id,document_type,upload_state,medium,document_date,document_date_precision)
            VALUES ($1,'letter','uploaded',$2,'2026-01-01','day')`, row.id, row.medium); err != nil {
			t.Fatal(err)
		}
	}
	for _, entry := range [][2]uuid.UUID{{visible, user}, {oldDoc, user}, {audio, user}, {hidden, other}} {
		if _, err := db.Exec(ctx, `INSERT INTO document_permissions VALUES ($1,$2)`, entry[0], entry[1]); err != nil {
			t.Fatal(err)
		}
	}
	unit := "[1" + strings.Repeat(",0", 767) + "]"
	lower := "[0.8,0.6" + strings.Repeat(",0", 766) + "]"
	add := func(doc uuid.UUID, text, version, vector string, latest bool, current bool, correctHash bool) uuid.UUID {
		t.Helper()
		tr, norm, seg, run, segment := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
		when := "2025-01-01"
		if latest {
			when = "2026-01-01"
		}
		for _, entry := range []struct {
			query string
			args  []any
		}{
			{`INSERT INTO transcription_versions VALUES ($1,$2,'succeeded',$3::timestamptz)`, []any{tr, doc, when}},
			{`INSERT INTO normalization_versions VALUES ($1,$2,$3,'succeeded',$4::timestamptz)`, []any{norm, doc, tr, when}},
			{`INSERT INTO segmentation_runs VALUES ($1,$2,$3,'succeeded',$4::timestamptz)`, []any{seg, doc, norm, when}},
			{`INSERT INTO embedding_runs VALUES ($1,$2,$3,'succeeded','ollama','nomic-embed-text',$4,'segment-content-v1',768,'cosine')`, []any{run, doc, seg, version}},
			{`INSERT INTO document_segments VALUES ($1,$2,$3,$4,$5)`, []any{segment, seg, uuid.New(), uuid.New(), text}},
		} {
			if _, err := db.Exec(ctx, entry.query, entry.args...); err != nil {
				t.Fatal(err)
			}
		}
		hashText := text
		if !correctHash {
			hashText = "stale edited source"
		}
		if _, err := db.Exec(ctx, `INSERT INTO segment_embeddings VALUES ($1,$2,$3,encode(sha256(convert_to($4,'UTF8')),'hex'),768,$5,$6::vector)`, uuid.New(), segment, run, hashText, current, vector); err != nil {
			t.Fatal(err)
		}
		return segment
	}
	add(visible, "old superseded passage", "digest", unit, false, true, true)
	selected := add(visible, "current authorized passage", "digest", lower, true, true, true)
	hiddenSegment := add(hidden, "hidden closest passage", "digest", unit, true, true, true)
	add(audio, "unsupported audio passage", "digest", unit, true, true, true)
	add(oldDoc, "stale text hash", "digest", unit, true, true, false)
	q := ANNQuery{Embedding: testANNEmbedding(768)}
	store := PostgresANNCandidates{DB: db}
	got, err := store.FindANN(ctx, user, q)
	if err != nil || got.Limited || len(got.Segments) != 1 || got.Segments[0].DocumentID != visible || got.Segments[0].SegmentID != selected || got.Segments[0].Cosine < 0.79 || got.Segments[0].Cosine > 0.81 {
		t.Fatalf("hidden/high-similarity, stale revision/hash, or audio displaced accessible current passage: %+v %v", got, err)
	}
	fused, err := ShapeDiscoveryCandidateFusion(DiscoveryFusionInput{ANNRequested: true, ANN: &got})
	if err != nil {
		t.Fatal(err)
	}
	stores := DiscoveryFusionStores{Evidence: &fusedEvidenceStub{}, Revalidator: windowRecheckStub{}, ANN: store}
	if _, err := stores.RecheckFusedCandidates(ctx, user, fused, &q); err != nil {
		t.Fatal("current ANN segment rejected at handoff", err)
	}
	if _, err := db.Exec(ctx, `UPDATE segment_embeddings SET is_current=false WHERE segment_id=$1`, selected); err != nil {
		t.Fatal(err)
	}
	if _, err := stores.RecheckFusedCandidates(ctx, user, fused, &q); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("inactive embedding was not revoked between ANN and fused reads", err)
	}
	if _, err := db.Exec(ctx, `UPDATE segment_embeddings SET is_current=true WHERE segment_id=$1`, selected); err != nil {
		t.Fatal(err)
	}
	// More than the entire ANN cap of closer private segments cannot displace
	// a lower-similarity permitted segment before authorization.
	var hiddenRun, hiddenSegmentation uuid.UUID
	if err := db.QueryRow(ctx, `SELECT e.embedding_run_id,s.segmentation_run_id FROM segment_embeddings e
        JOIN document_segments s ON s.id=e.segment_id WHERE e.segment_id=$1`, hiddenSegment).Scan(&hiddenRun, &hiddenSegmentation); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxANNCandidateSegments; i++ {
		id := uuid.New()
		if _, err := db.Exec(ctx, `INSERT INTO document_segments VALUES ($1,$2,$3,$4,'private repeat')`, id, hiddenSegmentation, uuid.New(), uuid.New()); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO segment_embeddings VALUES ($1,$2,$3,encode(sha256(convert_to('private repeat','UTF8')),'hex'),768,true,$4::vector)`, uuid.New(), id, hiddenRun, unit); err != nil {
			t.Fatal(err)
		}
	}
	got, err = store.FindANN(ctx, user, q)
	if err != nil || got.Limited || len(got.Segments) != 1 || got.Segments[0].SegmentID != selected {
		t.Fatalf("global private top-k displaced the permitted ANN candidate: %+v %v", got, err)
	}
	// A different profile is unavailable, never silently substituted.
	q.Embedding.ModelVersion = "another-digest"
	got, err = store.FindANN(ctx, user, q)
	if err != nil || len(got.Segments) != 0 {
		t.Fatalf("wrong profile fell back to a stored vector: %+v %v", got, err)
	}
	q.Embedding.ModelVersion = "digest"
	before := "2020"
	q.Date = &DateIntent{Before: &before, Hard: true}
	got, err = store.FindANN(ctx, user, q)
	if err != nil || len(got.Segments) != 0 {
		t.Fatalf("hard date filtered after ANN limit: %+v %v", got, err)
	}
	q.Date.Hard = false
	got, err = store.FindANN(ctx, user, q)
	if err != nil || len(got.Segments) != 1 {
		t.Fatalf("soft date excluded candidate before ranking: %+v %v", got, err)
	}
	var visibleRun, visibleSegmentation uuid.UUID
	if err := db.QueryRow(ctx, `SELECT e.embedding_run_id,s.segmentation_run_id FROM segment_embeddings e
        JOIN document_segments s ON s.id=e.segment_id WHERE e.segment_id=$1`, selected).Scan(&visibleRun, &visibleSegmentation); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxANNCandidateSegments; i++ {
		id := uuid.New()
		if _, err := db.Exec(ctx, `INSERT INTO document_segments VALUES ($1,$2,$3,$4,'authorized repeat')`, id, visibleSegmentation, uuid.New(), uuid.New()); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO segment_embeddings VALUES ($1,$2,$3,encode(sha256(convert_to('authorized repeat','UTF8')),'hex'),768,true,$4::vector)`, uuid.New(), id, visibleRun, lower); err != nil {
			t.Fatal(err)
		}
	}
	got, err = store.FindANN(ctx, user, q)
	if err != nil || !got.Limited || len(got.Segments) != MaxANNCandidateSegments {
		t.Fatalf("257th permitted segment did not mark bounded ANN coverage: %+v %v", got, err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, visible, user); err != nil {
		t.Fatal(err)
	}
	got, err = store.FindANN(ctx, user, q)
	if err != nil || len(got.Segments) != 0 {
		t.Fatalf("revoked document survived next ANN read: %+v %v", got, err)
	}
}
