package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

type failingLoginStore struct {
	auth.Store
	failure error
}

func (s failingLoginStore) PasswordIdentityByEmail(context.Context, string) (auth.PasswordIdentity, error) {
	return auth.PasswordIdentity{}, diagnostics.At(s.failure)
}
func (s failingLoginStore) UserBySession(context.Context, []byte, time.Time) (auth.User, error) {
	return auth.User{}, diagnostics.At(s.failure)
}

func TestAuthenticationDatabaseFailureIsNotBadCredentials(t *testing.T) {
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.DebugLevel} {
		t.Run(level.String(), func(t *testing.T) {
			var output bytes.Buffer
			prior := log.Logger
			log.Logger = zerolog.New(&output).Level(level)
			t.Cleanup(func() { log.Logger = prior })
			failure := &pgconn.PgError{Code: "08006", Message: "private email password SQL URL token"}
			store := failingLoginStore{failure: failure}
			service := auth.NewService(store, time.Hour)
			router := NewRouter(nil, service, NewAuthHandler(service, false), nil, nil, nil, nil, "secret-internal", nil)
			id := uuid.NewString()
			send := func(path, body string, cookie bool) *httptest.ResponseRecorder {
				req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("X-Request-ID", id)
				if cookie {
					req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
				}
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				return rec
			}
			rec := send("/api/v1/auth/login", `{"email":"private@example.com","password":"private-password"}`, false)
			var body errorBody
			_, _, _, loginErr := service.Login(context.Background(), "private@example.com", "private-password")
			var pgFailure *pgconn.PgError
			if !errors.Is(loginErr, failure) || !errors.As(loginErr, &pgFailure) || !strings.Contains(diagnostics.Location(loginErr), "internal/httpapi/auth_database_observability_test.go:") {
				t.Fatal("login lost the database cause or first adapter location")
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != 500 || body.Error.RequestID != id {
				t.Fatalf("login failure misclassified: %d %s", rec.Code, rec.Body.String())
			}
			entry := output.String()
			for _, part := range []string{`"operation":"login_session"`, `"sql_state":"08006"`, `"cause_origin":"apps/server/internal/httpapi/auth_database_observability_test.go:`, `"request_id":"` + id + `"`} {
				if !strings.Contains(entry, part) {
					t.Fatalf("missing %s: %s", part, entry)
				}
			}
			if strings.Count(entry, `"event":"operational_failure"`) != 1 || strings.Count(entry, `"event":"request_outcome"`) != 1 {
				t.Fatalf("event ownership: %s", entry)
			}
			for _, secret := range []string{"private@example.com", "private-password", "private email password SQL URL token", "secret-internal"} {
				if strings.Contains(entry, secret) || strings.Contains(rec.Body.String(), secret) {
					t.Fatal("database/request secret exposed")
				}
			}
			output.Reset()
			// Authentication happens before any protected handler; database failure must not look like a bad session.
			req := httptest.NewRequest(http.MethodGet, "/api/v1/users/me", nil)
			req.Header.Set("X-Request-ID", id)
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
			authRec := httptest.NewRecorder()
			router.ServeHTTP(authRec, req)
			if authRec.Code != 500 || !strings.Contains(output.String(), `"operation":"authenticate_session"`) {
				t.Fatalf("authentication outage misclassified: %d %s", authRec.Code, output.String())
			}
		})
	}
}
