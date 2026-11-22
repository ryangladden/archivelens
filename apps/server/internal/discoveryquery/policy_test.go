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
	if err != nil || p.Date.NearWindowYears != 5 || p.Limits.PageSize != 20 || p.Weights.Date != 5 {
		t.Fatal("proposed policy did not load/retain date near-window", err, p.Date.NearWindowYears)
	}
	bad := p
	bad.Date.NearWindowYears = 0
	if bad.Validate() == nil {
		t.Fatal("invalid near status policy accepted")
	}
	bad = p
	bad.Weights.Context = 101
	if bad.Validate() == nil {
		t.Fatal("invalid weight total accepted")
	}
}
