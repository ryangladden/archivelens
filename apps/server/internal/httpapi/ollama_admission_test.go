package httpapi

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type admissionStub struct {
	owner uuid.UUID
	busy  bool
	err   error
}

func (a *admissionStub) Acquire(_ context.Context, owner uuid.UUID) (bool, error) {
	a.owner = owner
	return !a.busy, a.err
}
func (a *admissionStub) Renew(_ context.Context, owner uuid.UUID) (bool, error) {
	return a.owner == owner, a.err
}
func (a *admissionStub) Release(_ context.Context, owner uuid.UUID) error {
	if a.owner == owner {
		a.owner = uuid.Nil
	}
	return a.err
}

func TestOllamaAdmissionRequiresInternalAuthenticationAndValidOwner(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &admissionStub{}
	handler := &InternalJobHandler{admission: stub}
	router := gin.New()
	group := router.Group("/internal/v1", InternalAuthentication("test-secret"))
	group.POST("/ollama-admission/:action", handler.OllamaAdmission)

	request := func(token, action, body string) *httptest.ResponseRecorder {
		t.Helper()
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/internal/v1/ollama-admission/"+action, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		router.ServeHTTP(recorder, req)
		return recorder
	}
	owner := uuid.New()
	body := `{"owner":"` + owner.String() + `"}`
	if response := request("", "acquire", body); response.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized: %d", response.Code)
	}
	if response := request("test-secret", "acquire", `{}`); response.Code != http.StatusBadRequest {
		t.Fatalf("invalid owner: %d", response.Code)
	}
	if response := request("test-secret", "acquire", body); response.Code != http.StatusOK || stub.owner != owner {
		t.Fatalf("acquire: %d", response.Code)
	}
	stub.busy = true
	if response := request("test-secret", "acquire", body); response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte(`"acquired":false`)) {
		t.Fatalf("busy admission: %d %s", response.Code, response.Body.String())
	}
	stub.err = errors.New("private dependency failure")
	if response := request("test-secret", "renew", body); response.Code != http.StatusServiceUnavailable || bytes.Contains(response.Body.Bytes(), []byte("private dependency failure")) {
		t.Fatalf("unsafe error response: %d %s", response.Code, response.Body.String())
	}
}
