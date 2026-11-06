package discovery

import (
	"errors"
	"reflect"
	"testing"
)

func TestPageCoverageUnionsShownNonconsecutivePagesOnly(t *testing.T) {
	got, err := SummarizeMatchingPages([][]int{{5, 2, 5}, {20, 3, 5}, {23, 24, 23}})
	want := []PageRange{{2, 3}, {5, 5}, {20, 20}, {23, 24}}
	if err != nil || got.Truncated || !reflect.DeepEqual(got.Ranges, want) {
		t.Fatalf("page gaps were invented: got %#v, err %v", got, err)
	}
	got, err = SummarizeMatchingPages(nil)
	if err != nil || got.Truncated || len(got.Ranges) != 0 || got.Ranges == nil {
		t.Fatalf("metadata-only hit received a page: %#v %v", got, err)
	}
	if _, err := SummarizeMatchingPages([][]int{{0}}); !errors.Is(err, ErrInvalidScoreInput) {
		t.Fatal("invalid page was accepted")
	}
}

func TestPageCoverageExplicitlyMarksBoundedDisplay(t *testing.T) {
	pages := make([]int, MaxMatchingPages+1)
	for i := range pages {
		pages[i] = i + 1
	}
	got, err := SummarizeMatchingPages([][]int{pages})
	if err != nil || !got.Truncated || len(got.Ranges) != 1 ||
		got.Ranges[0] != (PageRange{First: 1, Last: MaxMatchingPages}) {
		t.Fatalf("bounded page coverage hid truncation: %#v %v", got, err)
	}
}
