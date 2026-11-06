package discovery

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode/utf8"
)

const MaxSearchRequestBytes = 16 << 10

var ErrInvalidSearchRequest = errors.New("invalid Discovery search request")

type SearchRequest struct {
	Mode           string // interpret, edited, cursor
	Query          string
	Interpretation *Interpretation
	Limit          int
	Cursor         string // shape only: the future service must authenticate/authorize it
}

// ParseSearchRequest is a pure Phase 0 parser, not an HTTP route. It refuses
// model provenance, Person IDs, unknown fields and duplicate JSON keys even
// inside nested interpretation objects. No lookup or inference occurs here.
func ParseSearchRequest(data []byte) (SearchRequest, error) {
	if len(data) == 0 || len(data) > MaxSearchRequestBytes || !utf8.Valid(data) {
		return SearchRequest{}, ErrInvalidSearchRequest
	}
	keys, err := rejectDuplicateKeys(data)
	if err != nil {
		return SearchRequest{}, ErrInvalidSearchRequest
	}
	var input struct {
		Query          string          `json:"query"`
		Interpret      *bool           `json:"interpret"`
		Interpretation *Interpretation `json:"interpretation"`
		Limit          *int            `json:"limit"`
		Cursor         *string         `json:"cursor"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		return SearchRequest{}, ErrInvalidSearchRequest
	}
	if _, present := keys["cursor"]; present {
		if input.Cursor == nil || len(keys) != 1 || !validOpaqueCursor(*input.Cursor) {
			return SearchRequest{}, ErrInvalidSearchRequest
		}
		return SearchRequest{Mode: "cursor", Cursor: *input.Cursor}, nil
	}
	if _, present := keys["query"]; !present {
		return SearchRequest{}, ErrInvalidSearchRequest
	}
	query := strings.TrimSpace(input.Query)
	if !validText(query, 200) || query == "" {
		return SearchRequest{}, ErrInvalidSearchRequest
	}
	limit := MaxResultPageSize
	if _, present := keys["limit"]; present {
		if input.Limit == nil || *input.Limit < 1 || *input.Limit > MaxResultPageSize {
			return SearchRequest{}, ErrInvalidSearchRequest
		}
		limit = *input.Limit
	}
	_, interpretPresent := keys["interpret"]
	_, editedPresent := keys["interpretation"]
	if interpretPresent == editedPresent {
		return SearchRequest{}, ErrInvalidSearchRequest
	}
	if interpretPresent {
		if input.Interpret == nil || !*input.Interpret {
			return SearchRequest{}, ErrInvalidSearchRequest
		}
		return SearchRequest{Mode: "interpret", Query: query, Limit: limit}, nil
	}
	if input.Interpretation == nil {
		return SearchRequest{}, ErrInvalidSearchRequest
	}
	if !hasSearchCriterion(*input.Interpretation) {
		return SearchRequest{}, ErrInvalidSearchRequest // warnings alone are not search criteria
	}
	if err := ValidateEditedInterpretation(*input.Interpretation); err != nil {
		if errors.Is(err, ErrInvalidInterpretation) {
			return SearchRequest{}, ErrInvalidSearchRequest
		}
		return SearchRequest{}, err // taxonomy/infrastructure failure is not user input
	}
	return SearchRequest{Mode: "edited", Query: query, Interpretation: input.Interpretation, Limit: limit}, nil
}

func validOpaqueCursor(value string) bool {
	if len(value) < 16 || len(value) > 512 {
		return false
	}
	for _, c := range value {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' ||
			c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func rejectDuplicateKeys(data []byte) (map[string]bool, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	first, err := decoder.Token()
	if err != nil || first != json.Delim('{') {
		return nil, ErrInvalidSearchRequest
	}
	seen, err := walkObject(decoder, 0)
	if err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, ErrInvalidSearchRequest
	}
	return seen, nil
}

func walkObject(decoder *json.Decoder, depth int) (map[string]bool, error) {
	if depth > 16 {
		return nil, ErrInvalidSearchRequest
	}
	seen := map[string]bool{}
	for decoder.More() {
		token, err := decoder.Token()
		key, ok := token.(string)
		if err != nil || !ok || key != strings.ToLower(key) ||
			strings.ContainsRune(key, utf8.RuneError) || seen[key] {
			return nil, ErrInvalidSearchRequest
		}
		seen[key] = true
		if err := walkValue(decoder, depth+1); err != nil {
			return nil, err
		}
	}
	if end, err := decoder.Token(); err != nil || end != json.Delim('}') {
		return nil, ErrInvalidSearchRequest
	}
	return seen, nil
}

func walkValue(decoder *json.Decoder, depth int) error {
	if depth > 16 {
		return ErrInvalidSearchRequest
	}
	token, err := decoder.Token()
	if err != nil {
		return ErrInvalidSearchRequest
	}
	if text, ok := token.(string); ok && strings.ContainsRune(text, utf8.RuneError) {
		return ErrInvalidSearchRequest // includes malformed escaped surrogate pairs
	}
	switch token {
	case json.Delim('{'):
		_, err = walkObject(decoder, depth)
	case json.Delim('['):
		for decoder.More() {
			if err := walkValue(decoder, depth+1); err != nil {
				return err
			}
		}
		if end, e := decoder.Token(); e != nil || end != json.Delim(']') {
			return ErrInvalidSearchRequest
		}
	}
	return err
}
