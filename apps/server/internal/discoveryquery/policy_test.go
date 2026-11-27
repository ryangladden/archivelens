package discoveryquery

import (
	"os"
	"testing"
)

func TestProposedPolicyLoadsAndUsesNearWindow(t *testing.T) {
	f, err := os.Open("../../../../config/discovery-query-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	p, err := LoadPolicy(f)
	if err != nil || p.ScoreVersion != "discovery-score-v1-increment-4" || p.Date.NearWindowYears != 5 || p.Limits.PageSize != 20 || p.Limits.MaxPersonEvidenceRows != 10000 || p.Limits.MaxClassificationDocuments != 10000 || p.Limits.MaxClassificationEvidenceRows != 10000 || p.Limits.MaxContextDocuments != 500 || p.Limits.MaxContextSegments != 5000 || p.Limits.SQLQueryTimeoutMS != 5000 || p.Weights.Date != 5 {
		t.Fatal("proposed policy did not load/retain date near-window and evidence bound", err, p.Date.NearWindowYears)
	}
	bad := p
	bad.Limits.MaxPersonEvidenceRows = 0
	if bad.Validate() == nil {
		t.Fatal("zero Person evidence limit accepted")
	}
	bad = p
	bad.Limits.MaxPersonEvidenceRows = 100001
	if bad.Validate() == nil {
		t.Fatal("excessive Person evidence limit accepted")
	}
	bad = p
	bad.Limits.MaxClassificationDocuments = 0
	if bad.Validate() == nil {
		t.Fatal("zero classification census limit accepted")
	}
	bad = p
	bad.Limits.MaxClassificationEvidenceRows = 100001
	if bad.Validate() == nil {
		t.Fatal("excessive classification evidence limit accepted")
	}
	bad = p
	bad.Limits.SQLQueryTimeoutMS = 60001
	if bad.Validate() == nil {
		t.Fatal("unbounded SQL query deadline accepted")
	}
	bad = p
	bad.Date.NearWindowYears = 0
	if bad.Validate() == nil {
		t.Fatal("invalid near status policy accepted")
	}
	bad = p
	bad.Limits.MaxContextSegments = 0
	if bad.Validate() == nil {
		t.Fatal("zero context segment cap accepted")
	}
	bad = p
	bad.Context.ProvisionalMinCosineSimilarity = 1
	if bad.Validate() == nil {
		t.Fatal("degenerate context cutoff accepted")
	}
	bad = p
	bad.Weights.Context = 101
	if bad.Validate() == nil {
		t.Fatal("invalid weight total accepted")
	}
}
