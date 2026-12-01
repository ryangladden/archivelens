package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/documents"
)

func TestUploadStorageDiagnosticsDoNotRunBeforeEditorPermission(t *testing.T) {
	gin.SetMode(gin.TestMode)
	docID := uuid.New()
	store := &uploadFailureStore{reportStore: reportStore{doc: documents.Document{ID: docID, UploadState: "pending"}, allowed: false}}
	session := auth.NewService(discoveryAuthStore{user: auth.User{ID: uuid.New(), Role: "user"}}, time.Hour)
	// A nil storage would panic if either upload method attempted to inspect or sign.
	router := NewRouter(nil, session, nil, NewDocumentHandler(documents.NewService(store, nil, nil, 1<<20), nil, nil), nil, nil, &InternalJobHandler{}, "internal-secret", nil)
	for _, path := range []string{"upload", "upload-complete"} {
		request := httptest.NewRequest(http.MethodPost, "/api/v1/documents/"+docID.String()+"/"+path, nil)
		request.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != http.StatusForbidden || store.commits != 0 {
			t.Fatalf("permission bypass on %s: %d", path, response.Code)
		}
	}
}
