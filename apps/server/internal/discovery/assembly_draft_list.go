package discovery

import (
	"context"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

var ErrInvalidAssemblyDraftPage = errors.New("invalid Discovery draft page")

// The cursor contains only a timestamp and opaque draft ID. It is not a grant:
// every query still constrains user_id, and opening a draft checks Persons.
func encodeDraftCursor(item AssemblyDraftSummary) string {
	value := item.CreatedAt.UTC().Format(time.RFC3339Nano) + "|" + item.ID.String()
	return base64.RawURLEncoding.EncodeToString([]byte(value))
}

func decodeDraftCursor(raw string) (*time.Time, uuid.UUID, error) {
	if raw == "" {
		return nil, uuid.Nil, nil
	}
	if len(raw) > 180 {
		return nil, uuid.Nil, ErrInvalidAssemblyDraftPage
	}
	data, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil || base64.RawURLEncoding.EncodeToString(data) != raw {
		return nil, uuid.Nil, ErrInvalidAssemblyDraftPage
	}
	parts := strings.Split(string(data), "|")
	if len(parts) != 2 {
		return nil, uuid.Nil, ErrInvalidAssemblyDraftPage
	}
	day, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil || day.Year() < 3 || day.Location() != time.UTC || day.Format(time.RFC3339Nano) != parts[0] {
		return nil, uuid.Nil, ErrInvalidAssemblyDraftPage
	}
	id, err := uuid.Parse(parts[1])
	if err != nil || id == uuid.Nil || id.String() != parts[1] {
		return nil, uuid.Nil, ErrInvalidAssemblyDraftPage
	}
	return &day, id, nil
}

func ParseAssemblyDraftPageQuery(values map[string][]string) (string, int, error) {
	for key, v := range values {
		if key != "cursor" && key != "limit" || len(v) != 1 {
			return "", 0, ErrInvalidAssemblyDraftPage
		}
	}
	limit := 20
	if requested, ok := values["limit"]; ok {
		n, err := strconv.Atoi(requested[0])
		if err != nil || n < 1 || n > 50 || strconv.Itoa(n) != requested[0] {
			return "", 0, ErrInvalidAssemblyDraftPage
		}
		limit = n
	}
	cursor := ""
	if provided, ok := values["cursor"]; ok {
		cursor = provided[0]
		if cursor == "" {
			return "", 0, ErrInvalidAssemblyDraftPage
		}
	}
	if _, _, err := decodeDraftCursor(cursor); err != nil {
		return "", 0, err
	}
	return cursor, limit, nil
}

func (s Service) ListAssemblies(ctx context.Context, user uuid.UUID, cursor string, limit int) (AssemblyDraftPage, error) {
	if user == uuid.Nil || limit < 1 || limit > 50 {
		return AssemblyDraftPage{}, ErrInvalidAssemblyDraftPage
	}
	if s.Drafts == nil {
		return AssemblyDraftPage{}, ErrAssemblyDraftUnavailable
	}
	before, id, err := decodeDraftCursor(cursor)
	if err != nil {
		return AssemblyDraftPage{}, err
	}
	rows, err := s.Drafts.List(ctx, user, before, id, limit+1)
	if err != nil {
		return AssemblyDraftPage{}, err
	}
	if len(rows) > limit+1 {
		return AssemblyDraftPage{}, ErrAssemblyDraftUnavailable
	}
	more := len(rows) > limit
	if more {
		rows = rows[:limit]
	}
	page := AssemblyDraftPage{Drafts: append([]AssemblyDraftSummary{}, rows...)}
	if more {
		page.NextCursor = encodeDraftCursor(rows[len(rows)-1])
	}
	return page, nil
}
