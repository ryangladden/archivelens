package discovery

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestDraftListCursorIsBoundedCanonicalAndOnlyMetadata(t *testing.T) {
	item := AssemblyDraftSummary{ID: uuid.New(), CreatedAt: time.Date(2026, time.November, 6, 12, 20, 30, 123456000, time.UTC)}
	cursor := encodeDraftCursor(item)
	parsed, id, err := decodeDraftCursor(cursor)
	if err != nil || id != item.ID || !parsed.Equal(item.CreatedAt) {
		t.Fatal("keyset cursor lost exact metadata", err)
	}
	for _, raw := range []string{"x", strings.Repeat("A", 181), "!!!", encodeDraftCursor(AssemblyDraftSummary{CreatedAt: item.CreatedAt}), ""} {
		if raw == "" {
			continue
		}
		if _, _, err := decodeDraftCursor(raw); !errors.Is(err, ErrInvalidAssemblyDraftPage) {
			t.Fatal("invalid cursor accepted")
		}
	}
	if _, n, err := ParseAssemblyDraftPageQuery(map[string][]string{}); err != nil || n != 20 {
		t.Fatal("default list not bounded", err)
	}
	for _, invalid := range []map[string][]string{
		{"limit": {"0"}}, {"limit": {"51"}}, {"limit": {"01"}}, {"limit": {"1", "2"}},
		{"cursor": {""}}, {"cursor": {"bad"}}, {"model": {"private"}},
	} {
		if _, _, err := ParseAssemblyDraftPageQuery(invalid); !errors.Is(err, ErrInvalidAssemblyDraftPage) {
			t.Fatal("untrusted page request accepted")
		}
	}
	store := &assemblyMemoryStore{}
	user := uuid.New()
	if err := store.Create(context.Background(), user, item.ID, []byte(`{"query":"private"}`)); err != nil {
		t.Fatal(err)
	}
	page, err := (Service{Drafts: store}).ListAssemblies(context.Background(), user, "", 20)
	if err != nil || len(page.Drafts) != 1 || page.Drafts[0].ID != item.ID || page.NextCursor != "" {
		t.Fatal("metadata-only user list failed", err)
	}
	other, err := (Service{Drafts: store}).ListAssemblies(context.Background(), uuid.New(), "", 20)
	if err != nil || len(other.Drafts) != 0 {
		t.Fatal("another user saw draft metadata", err)
	}
}
