package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/documents"
)

type exactSearchStore struct {
	documents.Store
	userID          uuid.UUID
	query           string
	fuzzy           bool
	limit           int
	offset          int
	semanticUser    uuid.UUID
	semanticProfile documents.QueryEmbedding
	semanticLimit   int
}

func (s *exactSearchStore) Search(_ context.Context, userID uuid.UUID, query string, fuzzy bool, limit, offset int) ([]documents.SearchResult, int, error) {
	s.userID, s.query, s.fuzzy, s.limit, s.offset = userID, query, fuzzy, limit, offset
	return []documents.SearchResult{}, 0, nil
}
func (s *exactSearchStore) SemanticSearch(_ context.Context, userID uuid.UUID, profile documents.QueryEmbedding, limit int) ([]documents.SearchResult, error) {
	s.semanticUser, s.semanticProfile, s.semanticLimit = userID, profile, limit
	return []documents.SearchResult{{Title: "Accessible result", MatchType: "semantic", Similarity: 0.8}}, nil
}

type fixedQueryEmbedder struct{ profile documents.QueryEmbedding }

func (e fixedQueryEmbedder) EmbedQuery(context.Context, string) (documents.QueryEmbedding, error) {
	return e.profile, nil
}

func TestExactSearchHandlerValidatesModeAndForwardsAuthenticatedQuery(t *testing.T) {
	gin.SetMode(gin.TestMode)
	userID := uuid.New()
	store := &exactSearchStore{}
	router := gin.New()
	router.Use(RequestID(), func(c *gin.Context) { c.Set(userKey, auth.User{ID: userID}); c.Next() })
	router.POST("/search", NewDocumentHandler(documents.NewService(store, nil, nil, 0), nil, nil).Search)
	request := func(body string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		incoming := httptest.NewRequest(http.MethodPost, "/search", strings.NewReader(body))
		incoming.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(recorder, incoming)
		return recorder
	}
	response := request(`{"mode":"exact","query":"  dear Ada  ","fuzzy":true,"page":2,"limit":10}`)
	if response.Code != http.StatusOK || store.userID != userID || store.query != "dear Ada" || !store.fuzzy || store.limit != 10 || store.offset != 10 {
		t.Fatalf("exact search response=%d body=%s stored query=%q user=%s limit=%d offset=%d", response.Code, response.Body.String(), store.query, store.userID, store.limit, store.offset)
	}
	if response := request(`{"mode":"context","query":"Ada"}`); response.Code != http.StatusBadRequest {
		t.Fatalf("unsupported search mode response=%d body=%s", response.Code, response.Body.String())
	}
	profile := documents.QueryEmbedding{ProviderType: "ollama", EmbeddingSpaceID: "archive-embed-v1", Model: "nomic-embed-text", ModelVersion: "sha256:model", ConfigurationVersion: "segment-content-v1", Dimensions: 768, Metric: "cosine", Embedding: make([]float64, 768)}
	profile.Embedding[0] = 1
	service := documents.NewService(store, nil, nil, 0)
	service.SetQueryEmbedder(fixedQueryEmbedder{profile: profile})
	router = gin.New()
	router.Use(RequestID(), func(c *gin.Context) { c.Set(userKey, auth.User{ID: userID}); c.Next() })
	router.POST("/search", NewDocumentHandler(service, nil, nil).Search)
	response = request(`{"mode":"semantic","query":"a letter","page":1,"limit":10}`)
	if response.Code != http.StatusOK || store.semanticUser != userID || store.semanticProfile.ModelVersion != "sha256:model" || store.semanticLimit != 10 {
		t.Fatalf("semantic search response=%d body=%s semantic user=%s limit=%d", response.Code, response.Body.String(), store.semanticUser, store.semanticLimit)
	}
}
