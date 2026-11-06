package discovery

import (
	"errors"
	"strings"
	"testing"
)

func TestInterpretRequestRejectsAmbiguousOrInjectedJSON(t *testing.T) {
	if query, err := ParseInterpretRequest([]byte(`{"query":" letters by Ada "}`)); err != nil || query != " letters by Ada " {
		t.Fatal("valid interpretation request was rejected")
	}
	for _, body := range [][]byte{
		[]byte(`{}`), []byte(`[]`), []byte(`null`), []byte(`{"query":null}`),
		[]byte(`{"query":"letters","query":"different"}`),
		[]byte(`{"query":"letters","Query":"different"}`),
		[]byte(`{"query":"letters","date":"2026-11-06"}`),
		[]byte(`{"query":"letters"}{"query":"different"}`),
		[]byte(`{"query":{"nested":"letters"}}`),
		[]byte(`{"query":"letters","pad":"` + strings.Repeat("x", 1024) + `"}`),
		{'{', '"', 'q', 'u', 'e', 'r', 'y', '"', ':', '"', 0xff, '"', '}'},
	} {
		if _, err := ParseInterpretRequest(body); !errors.Is(err, ErrInvalidQuery) {
			t.Fatal("ambiguous or invalid query reached the worker")
		}
	}
}
