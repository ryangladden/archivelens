package httpapi

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/persons"
)

func TestPortraitConfirmationStillCommitsOnlyAfterBothChecks(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var output bytes.Buffer
	prior := log.Logger
	log.Logger = zerolog.New(&output).Level(zerolog.DebugLevel)
	t.Cleanup(func() { log.Logger = prior })
	id := uuid.New()
	user := auth.User{ID: uuid.New(), Role: "user"}
	store := &diagnosticPortraitStore{portraitReportStore: portraitReportStore{person: persons.Person{ID: id, PortraitFilename: "portrait.webp", PortraitMIMEType: "image/webp", PortraitState: "pending"}, visible: true, editable: true}}
	storage := &diagnosticPortraitStorage{}
	validator := &diagnosticPortraitValidator{}
	service := persons.NewService(store, storage, validator, 0)
	router := NewRouter(nil, auth.NewService(discoveryAuthStore{user: user}, time.Hour), nil, nil, NewPersonHandler(service), nil, &InternalJobHandler{}, "private-token", nil)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/persons/"+id.String()+"/portrait-upload-complete", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != 204 || store.complete != 1 || storage.inspections != 2 || validator.calls != 2 || strings.Contains(output.String(), `"event":"operational_failure"`) {
		t.Fatalf("portrait success changed: %d %s", rec.Code, output.String())
	}
}
