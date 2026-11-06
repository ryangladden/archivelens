package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/discovery"
)

type discoveryAuthStore struct {
	auth.Store
	user auth.User
}

func (s discoveryAuthStore) UserBySession(_ context.Context, hash []byte, _ time.Time) (auth.User, error) {
	valid := sha256.Sum256([]byte("test-session"))
	if !bytes.Equal(hash, valid[:]) {
		return auth.User{}, auth.ErrInvalidCredentials
	}
	return s.user, nil
}

type discoveryPeople struct {
	owner uuid.UUID
	id    uuid.UUID
}

func (p discoveryPeople) Candidates(_ context.Context, user uuid.UUID, name string) ([]uuid.UUID, error) {
	if user != p.owner {
		return nil, errors.New("wrong user at Person lookup")
	}
	if name == "Ada" {
		return []uuid.UUID{p.id}, nil
	}
	return []uuid.UUID{}, nil
}

func TestDiscoveryPreviewRequiresSessionAndValidatesWorkerBeforeIdentity(t *testing.T) {
	userID, personID := uuid.New(), uuid.New()
	calls := 0
	workerResponse := "valid"
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") != "Bearer worker-secret" || r.URL.Path != "/v1/discovery/interpret" {
			t.Error("worker request missing service credentials")
		}
		if workerResponse == "unavailable" {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("private provider details"))
			return
		}
		if workerResponse == "invalid" {
			_, _ = w.Write([]byte(`{"interpretation_version":"unknown"}`))
			return
		}
		_, _ = w.Write([]byte(`{"interpretation_version":"discovery-interpretation-v1","emotion_taxonomy_version":"emotions-v2","theme_taxonomy_version":"themes-v2","model":"test","model_version":"` + strings.Repeat("a", 64) + `","interpretation":{"author":{"name":"Ada","relationship_to_user":["family member"],"relationship_to_author":[]},"mentioned":[{"name":"Hidden","relationship_to_user":[],"relationship_to_author":["wife"]}],"semantic_query":"letters"}}`))
	}))
	defer worker.Close()
	service := discovery.Service{Parser: discovery.NewWorkerParser(worker.URL, "worker-secret"), Persons: discoveryPeople{owner: userID, id: personID}}
	session := auth.NewService(discoveryAuthStore{user: auth.User{ID: userID}}, time.Hour)
	build := func(handler *DiscoveryHandler) http.Handler {
		return NewRouter(nil, session, nil, nil, nil, nil, nil, "internal-secret", handler)
	}
	request := func(router http.Handler, body string, cookie bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/interpret", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if cookie {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	if got := request(build(nil), `{"query":"letters"}`, true); got.Code != http.StatusNotFound {
		t.Fatalf("disabled preview route: %d", got.Code)
	}
	router := build(NewDiscoveryHandler(service))
	if got := request(router, `{"query":"letters"}`, false); got.Code != http.StatusUnauthorized || !strings.Contains(got.Body.String(), "request_id") {
		t.Fatalf("unauthenticated preview: %d", got.Code)
	}
	for _, body := range []string{`{"query":""}`, `{"query":"letters","extra":1}`, `{"query":"letters"}{}`, `{"query":"` + strings.Repeat("x", 1100) + `"}`} {
		if got := request(router, body, true); got.Code != http.StatusBadRequest {
			t.Fatalf("invalid body returned %d", got.Code)
		}
	}
	if calls != 0 {
		t.Fatal("invalid/unauthenticated query reached worker")
	}
	got := request(router, `{"query":"letters"}`, true)
	if got.Code != http.StatusOK || calls != 1 {
		t.Fatalf("authorized preview: status=%d calls=%d", got.Code, calls)
	}
	var result discovery.Result
	if err := json.Unmarshal(got.Body.Bytes(), &result); err != nil || result.AuthorMatch == nil ||
		result.AuthorMatch.PersonID == nil || *result.AuthorMatch.PersonID != personID ||
		result.MentionMatches[0].Status != "unresolved" || result.MentionMatches[0].PersonID != nil ||
		result.AuthorRelationships.ToUser[0].Value != "family" {
		t.Fatal("preview guessed a hidden identity or lost relationship provenance")
	}
	for _, tc := range []struct {
		workerResponse string
		status         int
		code           string
	}{
		{"invalid", http.StatusBadGateway, "invalid_discovery_interpretation"},
		{"unavailable", http.StatusServiceUnavailable, "discovery_interpretation_unavailable"},
	} {
		workerResponse = tc.workerResponse
		got = request(router, `{"query":"private search"}`, true)
		if got.Code != tc.status || !strings.Contains(got.Body.String(), tc.code) ||
			strings.Contains(got.Body.String(), "private search") || strings.Contains(got.Body.String(), "private provider details") ||
			!strings.Contains(got.Body.String(), "request_id") {
			t.Fatalf("unsafe worker error response: %d", got.Code)
		}
	}
	resetSession := auth.NewService(discoveryAuthStore{user: auth.User{ID: userID, PasswordResetRequired: true}}, time.Hour)
	resetRouter := NewRouter(nil, resetSession, nil, nil, nil, nil, nil, "internal-secret", NewDiscoveryHandler(service))
	got = request(resetRouter, `{"query":"letters"}`, true)
	if got.Code != http.StatusForbidden || !strings.Contains(got.Body.String(), "password_reset_required") {
		t.Fatalf("password reset bypass: %d", got.Code)
	}
}

func TestDiscoveryPreviewPrivateAliasRequiresCurrentUsersPersonPermission(t *testing.T) {
	url := os.Getenv("ARCHIVELENS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("ARCHIVELENS_TEST_DATABASE_URL is required")
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1 // temporary tables stay on the same connection
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	for _, ddl := range []string{
		`CREATE TEMP TABLE persons (id uuid PRIMARY KEY, first_name text, last_name text)`,
		`CREATE TEMP TABLE person_permissions (person_id uuid, user_id uuid)`,
		`CREATE TEMP TABLE person_aliases (person_id uuid, user_id uuid, alias text)`,
	} {
		if _, err = pool.Exec(ctx, ddl); err != nil {
			t.Fatal(err)
		}
	}
	user, other, visible, hidden := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, row := range []struct {
		id, owner uuid.UUID
		name      string
	}{
		{visible, user, "Visible"}, {hidden, other, "Hidden"},
	} {
		if _, err = pool.Exec(ctx, `INSERT INTO persons VALUES ($1,$2,'Smith')`, row.id, row.name); err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, `INSERT INTO person_permissions VALUES ($1,$2)`, row.id, row.owner); err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, `INSERT INTO person_aliases VALUES ($1,$2,'private alias')`, row.id, row.owner); err != nil {
			t.Fatal(err)
		}
	}
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"interpretation_version":"discovery-interpretation-v1","emotion_taxonomy_version":"emotions-v2","theme_taxonomy_version":"themes-v2","model":"test","model_version":"` + strings.Repeat("a", 64) + `","interpretation":{"author":{"name":"private alias","relationship_to_user":[],"relationship_to_author":[]},"mentioned":[{"name":"Hidden Smith","relationship_to_user":[],"relationship_to_author":[]}]}}`))
	}))
	defer worker.Close()
	service := discovery.Service{Parser: discovery.NewWorkerParser(worker.URL, "secret"), Persons: discovery.PostgresPersons{DB: pool}}
	for _, tc := range []struct {
		user, expected uuid.UUID
		mention        string
	}{
		{user, visible, "unresolved"}, {other, hidden, "resolved"},
	} {
		session := auth.NewService(discoveryAuthStore{user: auth.User{ID: tc.user}}, time.Hour)
		router := NewRouter(pool, session, nil, nil, nil, nil, nil, "internal", NewDiscoveryHandler(service))
		r := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/interpret", strings.NewReader(`{"query":"private alias"}`))
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		var result discovery.Result
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil ||
			result.AuthorMatch == nil || result.AuthorMatch.PersonID == nil ||
			*result.AuthorMatch.PersonID != tc.expected || result.MentionMatches[0].Status != tc.mention ||
			(tc.mention == "unresolved" && strings.Contains(w.Body.String(), hidden.String())) {
			t.Fatal("session-scoped alias or Person visibility failed")
		}
	}
}
