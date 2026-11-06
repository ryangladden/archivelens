package discovery

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestPhase0SearchRequestModesAndEditedVocabulary(t *testing.T) {
	query, err := ParseSearchRequest([]byte(`{"query":" letters from Ada ","interpret":true}`))
	if err != nil || query.Mode != "interpret" || query.Query != "letters from Ada" ||
		query.Limit != MaxResultPageSize || query.Interpretation != nil {
		t.Fatalf("initial request invalid: %#v %v", query, err)
	}
	edited := `{"query":"letters from Ada","interpretation":{"author":{"name":"Ada","relationship_to_user":[],"relationship_to_author":[]},"semantic_query":"letters"},"limit":10}`
	query, err = ParseSearchRequest([]byte(edited))
	if err != nil || query.Mode != "edited" || query.Limit != 10 || query.Interpretation == nil ||
		query.Interpretation.Author == nil || *query.Interpretation.Author.Name != "Ada" {
		t.Fatalf("user edit rejected: %#v %v", query, err)
	}
	query, err = ParseSearchRequest([]byte(`{"cursor":"A234567890abcdef_-"}`))
	if err != nil || query.Mode != "cursor" || query.Query != "" || query.Limit != 0 {
		t.Fatalf("cursor request invalid: %#v %v", query, err)
	}
}

func TestPhase0SearchRequestRejectsInjectedAndMixedModes(t *testing.T) {
	cases := []string{
		`{}`, `[]`, `{"query":"letters"}`, `{"query":"letters","interpret":false}`,
		`{"query":"letters","interpret":null}`,
		`{"query":"letters","interpret":true,"interpretation":{"semantic_query":"west"}}`,
		`{"query":"letters","interpretation":null}`,
		`{"query":"letters","interpret":true,"limit":0}`,
		`{"query":"letters","interpret":true,"limit":21}`,
		`{"query":"letters","interpret":true,"limit":null}`,
		`{"query":"","interpret":true}`,
		`{"query":"west\nletters","interpret":true}`,
		`{"query":"west\ud800letters","interpret":true}`,
		`{"query":"letters","interpret":true,"model_version":"secret"}`,
		`{"query":"letters","interpret":true,"query":"changed"}`,
		`{"query":"letters","interpret":true}{"query":"other"}`,
		`{"query":"letters","interpretation":{"semantic_query":"west","model":"untrusted"}}`,
		`{"query":"letters","interpretation":{"author":{"name":"Ada","person_id":"00000000-0000-0000-0000-000000000001"},"semantic_query":"west"}}`,
		`{"query":"letters","interpretation":{"semantic_query":"west","semantic_query":"other"}}`,
		`{"query":"audio interview","interpretation":{"unsupported_medium_phrases":["audio interview"]}}`,
		`{"query":"last year","interpretation":{"unresolved_time_phrases":["last year"]}}`,
		`{"query":"I wrote","interpretation":{"self_authorship_phrase":"I wrote"}}`,
		`{"query":"letters","interpretation":{"emotions":[{"requested_term":"angry","label":"not_deployed","match":"exact","reason":"test"}],"semantic_query":"west"}}`,
		`{"cursor":"A234567890abcdef_-","query":"letters"}`,
		`{"cursor":"A234567890abcdef_-","limit":20}`,
		`{"cursor":"short"}`, `{"cursor":"A234567890abcdef+"}`,
		`{"cursor":null}`, `{"Cursor":"A234567890abcdef_-"}`,
		`{"query":"letters","Interpret":true}`,
		fmt.Sprintf(`{"query":%q,"interpret":true}`, strings.Repeat("x", 201)),
		fmt.Sprintf(`{"query":"letters","interpret":true,"pad":%q}`, strings.Repeat("x", MaxSearchRequestBytes)),
	}
	for index, body := range cases {
		if _, err := ParseSearchRequest([]byte(body)); !errors.Is(err, ErrInvalidSearchRequest) {
			t.Fatalf("unsafe search request accepted in case %d", index)
		}
	}
	invalidUTF8 := []byte{'{', '"', 'q', 'u', 'e', 'r', 'y', '"', ':', '"', 0xff, '"', '}'}
	if _, err := ParseSearchRequest(invalidUTF8); !errors.Is(err, ErrInvalidSearchRequest) {
		t.Fatal("invalid Unicode query accepted")
	}
}
