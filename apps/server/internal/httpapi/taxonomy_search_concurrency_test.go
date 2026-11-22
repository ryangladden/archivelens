package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/discovery"
)

type snapshotTaxonomyService struct {
	revoked atomic.Bool
	snap    chan struct{}
	release chan struct{}
}

func (s *snapshotTaxonomyService) SearchExactTaxonomy(_ context.Context, _ uuid.UUID, _, _ string, _ int) (discovery.TaxonomySearchPage, error) {
	wasRevoked := s.revoked.Load()
	if s.snap != nil {
		close(s.snap)
		<-s.release
	}
	if wasRevoked {
		return discovery.TaxonomySearchPage{}, discovery.ErrStructuredEvidenceChanged
	}
	return discovery.TaxonomySearchPage{Scope: "limited_taxonomy_evidence", Leads: []discovery.TaxonomyLead{{DocumentID: uuid.New(), Title: "Snapshot lead"}}}, nil
}
func (s *snapshotTaxonomyService) ContinueExactTaxonomy(ctx context.Context, owner uuid.UUID, ticket string) (discovery.TaxonomySearchPage, error) {
	return s.SearchExactTaxonomy(ctx, owner, "", "", 1)
}
func TestTaxonomyHTTPOnlyWritesCheckedSnapshotAndDoesNotReuseIt(t *testing.T) {
	user := uuid.New()
	authService := auth.NewService(discoveryAuthStore{user: auth.User{ID: user}}, time.Hour)
	service := &snapshotTaxonomyService{snap: make(chan struct{}), release: make(chan struct{})}
	router := NewRouter(nil, authService, nil, nil, nil, nil, nil, "internal", nil, WithTaxonomySearch(NewTaxonomySearchHandler(service)))
	post := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/taxonomy-search", strings.NewReader(`{"emotion":"joy"}`))
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- post() }()
	<-service.snap              // the private service has established its read view
	service.revoked.Store(true) // committed-after-snapshot analogue; in-flight read remains consistent
	close(service.release)
	first := <-done
	if first.Code != 200 || !strings.Contains(first.Body.String(), "Snapshot lead") {
		t.Fatal("in-flight snapshot response was rewritten", first.Code, first.Body.String())
	}
	service.snap = nil
	next := post()
	if next.Code != 409 || strings.Contains(next.Body.String(), "Snapshot lead") || strings.Contains(next.Body.String(), `"leads"`) {
		t.Fatal("later checked read disclosed stale result", next.Code, next.Body.String())
	}
}
