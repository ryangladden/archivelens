package discoveryquery

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var ErrInvalidRequest = errors.New("invalid Discovery query request")

type Request struct {
	Version  string   `json:"version"`
	Criteria Criteria `json:"criteria"`
}
type Criteria struct {
	Authors struct {
		Names              []string `json:"names"`
		RelationshipToUser string   `json:"relationship_to_user"`
	} `json:"authors"`
	Mentions struct {
		Names                []string `json:"names"`
		RelationshipToAuthor string   `json:"relationship_to_author"`
		RelationshipsToUser  []string `json:"relationships_to_user"`
	} `json:"mentions"`
	Date struct {
		Min string `json:"min"`
		Max string `json:"max"`
	} `json:"date"`
	Feelings struct {
		Exact    string   `json:"exact"`
		Adjacent []string `json:"adjacent"`
	} `json:"feelings"`
	Themes struct {
		Exact    string   `json:"exact"`
		Adjacent []string `json:"adjacent"`
	} `json:"themes"`
	Medium       string `json:"medium"`
	DocumentType string `json:"document_type"`
	Context      string `json:"context"`
}

type Unserved struct {
	Criterion string `json:"criterion"`
}
type DateRange struct{ MinStart, MaxEnd *time.Time }

func ParseRequest(data []byte, policy Policy, emotionLabels, themeLabels, relationships map[string]bool) (Request, []Unserved, DateRange, error) {
	if len(data) == 0 || len(data) > 16<<10 || !json.Valid(data) || duplicateJSONKeys(data) != nil {
		return Request{}, nil, DateRange{}, ErrInvalidRequest
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var r Request
	if dec.Decode(&r) != nil || dec.Decode(new(any)) != io.EOF || r.Version != "discovery-query-v1" {
		return Request{}, nil, DateRange{}, ErrInvalidRequest
	}
	c := r.Criteria
	c.Context = strings.TrimSpace(c.Context)
	r.Criteria = c
	if !validNames(c.Authors.Names, policy.Limits.MaxNamesPerRole) || !validNames(c.Mentions.Names, policy.Limits.MaxNamesPerRole) ||
		!validStringList(c.Mentions.RelationshipsToUser, policy.Limits.MaxMentionRelationshipsToUser, relationships) ||
		!validOptionalChoice(c.Authors.RelationshipToUser, relationships) || !validOptionalChoice(c.Mentions.RelationshipToAuthor, relationships) ||
		!validTaxonomy(c.Feelings.Exact, c.Feelings.Adjacent, policy.Limits.MaxAdjacentLabelsPerKind, emotionLabels) ||
		!validTaxonomy(c.Themes.Exact, c.Themes.Adjacent, policy.Limits.MaxAdjacentLabelsPerKind, themeLabels) ||
		!validOptionalChoice(c.DocumentType, map[string]bool{"letter": true, "journal": true, "audio": true}) ||
		!validOptionalChoice(c.Medium, map[string]bool{"script": true, "audio": true}) || !validText(c.Context, policy.Limits.MaxContextChars) {
		return Request{}, nil, DateRange{}, ErrInvalidRequest
	}
	date, hasDate, err := parseDateRange(c.Date.Min, c.Date.Max)
	if err != nil {
		return Request{}, nil, DateRange{}, ErrInvalidRequest
	}
	selected := hasDate || len(c.Authors.Names) > 0 || c.Authors.RelationshipToUser != "" || len(c.Mentions.Names) > 0 || c.Mentions.RelationshipToAuthor != "" || len(c.Mentions.RelationshipsToUser) > 0 ||
		c.Feelings.Exact != "" || len(c.Feelings.Adjacent) > 0 || c.Themes.Exact != "" || len(c.Themes.Adjacent) > 0 || c.Medium != "" || c.DocumentType != "" || strings.TrimSpace(c.Context) != ""
	if !selected {
		return Request{}, nil, DateRange{}, ErrInvalidRequest
	}
	unserved := []Unserved{}
	// Increment 1 serves only document type and explicit date metadata.
	if len(c.Authors.Names) > 0 {
		unserved = append(unserved, Unserved{"authors.names"})
	}
	if c.Authors.RelationshipToUser != "" {
		unserved = append(unserved, Unserved{"authors.relationship_to_user"})
	}
	if len(c.Mentions.Names) > 0 {
		unserved = append(unserved, Unserved{"mentions.names"})
	}
	if c.Mentions.RelationshipToAuthor != "" {
		unserved = append(unserved, Unserved{"mentions.relationship_to_author"})
	}
	if len(c.Mentions.RelationshipsToUser) > 0 {
		unserved = append(unserved, Unserved{"mentions.relationships_to_user"})
	}
	if c.Feelings.Exact != "" || len(c.Feelings.Adjacent) > 0 {
		unserved = append(unserved, Unserved{"feelings"})
	}
	if c.Themes.Exact != "" || len(c.Themes.Adjacent) > 0 {
		unserved = append(unserved, Unserved{"themes"})
	}
	if c.Medium != "" {
		unserved = append(unserved, Unserved{"medium"})
	}
	if c.DocumentType == "audio" {
		unserved = append(unserved, Unserved{"document_type"})
	}
	if strings.TrimSpace(c.Context) != "" {
		unserved = append(unserved, Unserved{"context"})
	}
	return r, unserved, date, nil
}
func validNames(values []string, limit int) bool {
	if len(values) > limit {
		return false
	}
	seen := map[string]bool{}
	for _, v := range values {
		if !validText(v, 160) || strings.TrimSpace(v) == "" || strings.TrimSpace(v) != v || seen[strings.ToLower(v)] {
			return false
		}
		seen[strings.ToLower(v)] = true
	}
	return true
}
func validStringList(values []string, limit int, options map[string]bool) bool {
	if len(values) > limit {
		return false
	}
	seen := map[string]bool{}
	for _, v := range values {
		if !validOptionalChoice(v, options) || seen[v] {
			return false
		}
		seen[v] = true
	}
	return true
}
func validTaxonomy(exact string, adjacent []string, limit int, options map[string]bool) bool {
	if len(adjacent) > limit || exact != "" && !options[exact] {
		return false
	}
	seen := map[string]bool{}
	if exact != "" {
		seen[exact] = true
	}
	for _, v := range adjacent {
		if !options[v] || seen[v] {
			return false
		}
		seen[v] = true
	}
	return true
}
func validOptionalChoice(v string, options map[string]bool) bool { return v == "" || options[v] }
func validText(v string, max int) bool {
	if utf8.RuneCountInString(v) > max {
		return false
	}
	for _, r := range v {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
func parseDateRange(min, max string) (DateRange, bool, error) {
	lo, _ := parseBound(min, false)
	if min != "" && lo == nil {
		return DateRange{}, false, ErrInvalidRequest
	}
	_, upper := parseBound(max, true)
	if max != "" && upper == nil {
		return DateRange{}, false, ErrInvalidRequest
	}
	if lo != nil && upper != nil && lo.After(*upper) {
		return DateRange{}, false, ErrInvalidRequest
	}
	return DateRange{MinStart: lo, MaxEnd: upper}, lo != nil || upper != nil, nil
}
func parseBound(value string, upper bool) (*time.Time, *time.Time) {
	if value == "" {
		return nil, nil
	}
	layout := "2006"
	if len(value) == 10 {
		layout = "2006-01-02"
	} else if len(value) != 4 {
		return nil, nil
	}
	parsed, err := time.Parse(layout, value)
	if err != nil || parsed.Year() < 1 {
		return nil, nil
	}
	start := time.Date(parsed.Year(), time.January, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(parsed.Year(), time.December, 31, 0, 0, 0, 0, time.UTC)
	if len(value) == 10 {
		start, end = parsed, parsed
	}
	if upper {
		return &start, &end
	}
	return &start, &end
}

func duplicateJSONKeys(data []byte) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if err := checkJSONValue(d); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return ErrInvalidRequest
	}
	return nil
}
func checkJSONValue(d *json.Decoder) error {
	token, err := d.Token()
	if err != nil {
		return err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := map[string]bool{}
		for d.More() {
			k, err := d.Token()
			if err != nil {
				return err
			}
			key, ok := k.(string)
			if !ok || seen[key] {
				return ErrInvalidRequest
			}
			seen[key] = true
			if err = checkJSONValue(d); err != nil {
				return err
			}
		}
		_, err = d.Token()
		return err
	case '[':
		for d.More() {
			if err := checkJSONValue(d); err != nil {
				return err
			}
		}
		_, err = d.Token()
		return err
	default:
		return ErrInvalidRequest
	}
}
