package discovery

import (
	"bytes"
	"encoding/json"
	"io"
	"unicode/utf8"
)

// ParseInterpretRequest checks the single public preview input before any
// worker call. Go's JSON decoder alone accepts repeated keys (last one wins),
// which would make the user's query ambiguous even though the worker request
// is strictly decoded. This parser uses the shared nested-key rejection logic.
func ParseInterpretRequest(data []byte) (string, error) {
	if len(data) == 0 || len(data) > 1024 || !utf8.Valid(data) {
		return "", ErrInvalidQuery
	}
	keys, err := rejectDuplicateKeys(data)
	if err != nil || len(keys) != 1 || !keys["query"] {
		return "", ErrInvalidQuery
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var input struct {
		Query *string `json:"query"`
	}
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || input.Query == nil {
		return "", ErrInvalidQuery
	}
	return *input.Query, nil // Service validates Unicode length and trims once.
}
