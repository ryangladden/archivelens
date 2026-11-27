package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/documents"
)

type failingContextEmbedder struct {
	calls int
	wait  bool
}

func (e *failingContextEmbedder) EmbedQuery(ctx context.Context, query string) (documents.QueryEmbedding, error) {
	e.calls++
	if query != "safe test phrase" {
		return documents.QueryEmbedding{}, context.Canceled
	}
	if e.wait {
		<-ctx.Done()
		return documents.QueryEmbedding{}, ctx.Err()
	}
	return documents.QueryEmbedding{}, errors.New("private upstream response text")
}

func TestDiscoveryQueryV1ContextWorkerFailureAndDeadlineFailClosed(t *testing.T) {
	user := uuid.New()
	authService := auth.NewService(discoveryAuthStore{user: auth.User{ID: user}}, time.Hour)
	policy := loadQueryTestPolicy(t)
	for _, test := range []struct {
		name string
		wait bool
		want int
	}{
		{name: "worker failure", want: http.StatusServiceUnavailable},
		{name: "finite deadline", wait: true, want: http.StatusGatewayTimeout},
	} {
		t.Run(test.name, func(t *testing.T) {
			if test.wait {
				policy.Limits.SQLQueryTimeoutMS = 100
			}
			embedder := &failingContextEmbedder{wait: test.wait}
			handler, err := NewDiscoveryQueryV1Handler(nil, policy, embedder)
			if err != nil {
				t.Fatal(err)
			}
			router := NewRouter(nil, authService, nil, nil, nil, nil, nil, "internal", nil, WithDiscoveryQueryV1(handler))
			req := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/query", strings.NewReader(`{"version":"discovery-query-v1","criteria":{"context":"safe test phrase"}}`))
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			if response.Code != test.want || embedder.calls != 1 || strings.Contains(response.Body.String(), "private upstream") || strings.Contains(response.Body.String(), "safe test phrase") || strings.Contains(response.Body.String(), `"cards"`) {
				t.Fatalf("context failure did not fail closed safely: status=%d calls=%d body=%s", response.Code, embedder.calls, response.Body.String())
			}
		})
	}
}
