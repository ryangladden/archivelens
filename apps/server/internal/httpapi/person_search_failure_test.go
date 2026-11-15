package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/discovery"
)

func TestPersonSearchConflictsLogSafeReasonsAndClassifyBounds(t *testing.T) {
	cases := []struct {
		name, code, reason string
		cause              error
	}{
		{"classification", "person_evidence_changed", "classification_incomplete", errors.Join(discovery.ErrStructuredEvidenceChanged, discovery.ErrPersonClassificationEvidence)},
		{"passage", "person_evidence_changed", "passage_incomplete", errors.Join(discovery.ErrStructuredEvidenceChanged, discovery.ErrAutomaticCriteriaUnserved, discovery.ErrPersonPassageEvidence)},
		{"work_bound", "person_search_limit", "work_bound", errors.Join(discovery.ErrStructuredEvidenceChanged, discovery.ErrPersonSearchLimit)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			previous := log.Logger
			log.Logger = zerolog.New(&logs)
			t.Cleanup(func() { log.Logger = previous })
			router := gin.New()
			router.Use(RequestID())
			router.GET("/test", func(c *gin.Context) {
				writePersonSearchFailure(c, errors.Join(tc.cause, errors.New("private document text and secret URL")))
			})
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/test", nil))
			if response.Code != http.StatusConflict {
				t.Fatalf("status %d", response.Code)
			}
			var body errorBody
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Error.Code != tc.code || body.Error.RequestID == "" || body.Error.RequestID != response.Header().Get("X-Request-ID") {
				t.Fatalf("unexpected safe response: %+v", body.Error)
			}
			var event map[string]any
			if err := json.Unmarshal(logs.Bytes(), &event); err != nil {
				t.Fatal(err)
			}
			if event["request_id"] != body.Error.RequestID || event["code"] != tc.code || event["reason"] != tc.reason || event["code_location"] != "httpapi/person_search.go" {
				t.Fatalf("missing safe conflict diagnostic: %v", event)
			}
			if strings.Contains(logs.String(), "private document") || strings.Contains(logs.String(), "secret URL") || strings.Contains(response.Body.String(), "private document") {
				t.Fatal("private cause leaked")
			}
		})
	}
}
