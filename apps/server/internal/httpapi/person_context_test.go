package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
)

func TestPersonContextRoutesRequireSessionAndCompletedPasswordReset(t *testing.T) {
	id := uuid.New().String()
	for _, route := range []struct{ method, path, body string }{
		{http.MethodPut, "/api/v1/persons/" + id + "/self", ""},
		{http.MethodDelete, "/api/v1/persons/" + id + "/self", ""},
		{http.MethodPut, "/api/v1/persons/" + id + "/relationship-to-you", `{"relationship_to_you":"wife"}`},
	} {
		for _, state := range []struct {
			signed, reset bool
			want          int
		}{{false, false, 401}, {true, true, 403}} {
			service := auth.NewService(discoveryAuthStore{user: auth.User{ID: uuid.New(), PasswordResetRequired: state.reset}}, time.Hour)
			router := NewRouter(nil, service, nil, nil, NewPersonHandler(nil), nil, nil, "internal", nil)
			req := httptest.NewRequest(route.method, route.path, strings.NewReader(route.body))
			req.Header.Set("Content-Type", "application/json")
			if state.signed {
				req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			if response.Code != state.want {
				t.Fatalf("%s %s signed=%v reset=%v got %d want %d", route.method, route.path, state.signed, state.reset, response.Code, state.want)
			}
		}
	}
}
