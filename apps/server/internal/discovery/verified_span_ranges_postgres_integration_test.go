package discovery

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestCurrentSpanRangesUsePermittedCurrentTranscriptionOrder(t *testing.T) {
	ctx, db := candidateTestDB(t)
	for _, sql := range []string{
		`CREATE TEMP TABLE transcription_versions (id uuid PRIMARY KEY,document_id uuid,status text,updated_at timestamptz)`,
		`CREATE TEMP TABLE normalization_versions (id uuid PRIMARY KEY,document_id uuid,transcription_version_id uuid,status text,updated_at timestamptz)`,
		`CREATE TEMP TABLE segmentation_runs (id uuid PRIMARY KEY,document_id uuid,normalization_version_id uuid,status text,updated_at timestamptz)`,
		`CREATE TEMP TABLE document_spans (id uuid PRIMARY KEY,transcription_version_id uuid,ordinal int)`,
		`CREATE TEMP TABLE document_segments (id uuid PRIMARY KEY,segmentation_run_id uuid,first_span_id uuid,last_span_id uuid)`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	user, other, visible, hidden := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, entry := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO documents (id,document_type,upload_state,medium) VALUES ($1,'letter','uploaded','visual'),($2,'letter','uploaded','visual')`, []any{visible, hidden}},
		{`INSERT INTO document_permissions VALUES ($1,$3),($2,$4)`, []any{visible, hidden, user, other}},
	} {
		if _, err := db.Exec(ctx, entry.sql, entry.args...); err != nil {
			t.Fatal(err)
		}
	}
	makeRef := func(doc uuid.UUID, when string, firstOrdinal, lastOrdinal int) SpanRangeReference {
		t.Helper()
		tr, norm, run, first, last, seg := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
		for _, entry := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO transcription_versions VALUES ($1,$2,'succeeded',$3::timestamptz)`, []any{tr, doc, when}},
			{`INSERT INTO normalization_versions VALUES ($1,$2,$3,'succeeded',$4::timestamptz)`, []any{norm, doc, tr, when}},
			{`INSERT INTO segmentation_runs VALUES ($1,$2,$3,'succeeded',$4::timestamptz)`, []any{run, doc, norm, when}},
			{`INSERT INTO document_spans VALUES ($1,$3,$4),($2,$3,$5)`, []any{first, last, tr, firstOrdinal, lastOrdinal}},
			{`INSERT INTO document_segments VALUES ($1,$2,$3,$4)`, []any{seg, run, first, last}},
		} {
			if _, err := db.Exec(ctx, entry.sql, entry.args...); err != nil {
				t.Fatal(err)
			}
		}
		return SpanRangeReference{DocumentID: doc, SegmentID: seg, SegmentationRunID: run, FirstSpanID: first, LastSpanID: last}
	}
	old := makeRef(visible, "2025-01-01", 10, 20)
	hiddenRef := makeRef(hidden, "2026-01-01", 1, 2)
	store := PostgresCurrentSpanRanges{DB: db}
	got, err := store.LoadCurrentSegmentSpanRanges(ctx, user, []SpanRangeReference{old})
	if err != nil || len(got) != 1 || got[0].FirstOrdinal != 10 || got[0].LastOrdinal != 20 || got[0].DocumentID != visible {
		t.Fatalf("current ordered span anchors missed: %+v %v", got, err)
	}
	if _, err = store.LoadCurrentSegmentSpanRanges(ctx, user, []SpanRangeReference{old, hiddenRef}); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("hidden document escaped all-or-nothing range load", err)
	}
	current := makeRef(visible, "2026-01-01", 30, 40)
	if _, err = store.LoadCurrentSegmentSpanRanges(ctx, user, []SpanRangeReference{old}); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("older segmentation remained navigable", err)
	}
	got, err = store.LoadCurrentSegmentSpanRanges(ctx, user, []SpanRangeReference{current})
	if err != nil || len(got) != 1 || got[0].FirstOrdinal != 30 || got[0].LastOrdinal != 40 {
		t.Fatalf("new current span geometry missing: %+v %v", got, err)
	}
	current.LastSpanID = old.LastSpanID
	if _, err = store.LoadCurrentSegmentSpanRanges(ctx, user, []SpanRangeReference{current}); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("span from old transcription accepted as a current boundary", err)
	}
	current.LastSpanID = got[0].LastSpanID
	current.DocumentID = hidden
	if _, err = store.LoadCurrentSegmentSpanRanges(ctx, user, []SpanRangeReference{current}); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("wrong-document segment reference accepted", err)
	}
	current.DocumentID = visible
	ann := fakeANNCandidate(visible)
	ann.SegmentID, ann.SegmentationRunID = current.SegmentID, current.SegmentationRunID
	ann.FirstSpanID, ann.LastSpanID = current.FirstSpanID, current.LastSpanID
	fused := FusedCandidateEvidence{Documents: []StructuredEvidence{{DocumentID: visible}}, Candidates: DiscoveryCandidateFusion{
		Documents: []DiscoveryCandidateDocument{{DocumentID: visible, ANN: true, ANNReferences: []ANNCandidate{ann}}}}}
	best, err := LoadAndSelectFusedBestPassages(ctx, user, StructuredWindowRequest{}, StructuredWindow{}, fused, store)
	if err != nil || len(best) != 1 || best[0].SegmentID != current.SegmentID || best[0].TopicTier != "semantic_candidate" {
		t.Fatal("current PostgreSQL span was not selected in the internal vertical handoff", err, best)
	}
	if _, err := db.Exec(ctx, `DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, visible, user); err != nil {
		t.Fatal(err)
	}
	if _, err = store.LoadCurrentSegmentSpanRanges(ctx, user, []SpanRangeReference{current}); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("revoked document yielded range or a false nonmatch", err)
	}
	if _, err = LoadAndSelectFusedBestPassages(ctx, user, StructuredWindowRequest{}, StructuredWindow{}, fused, store); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("best-passage handoff yielded a revoked document", err)
	}
}
