package discoveryquery

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAssistedWorkerParserSendsOnlyBoundedQueryDateAndPublicVocabulary(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		calls++
		if request.Method != http.MethodPost || request.URL.Path != "/v1/discovery/criteria-suggestions" || request.Header.Get("Authorization") != "Bearer worker-token" {
			t.Errorf("unexpected worker request: %s %s auth-present=%v", request.Method, request.URL.Path, request.Header.Get("Authorization") != "")
		}
		var body map[string]json.RawMessage
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if len(body) != 3 || body["query"] == nil || body["reference_date"] == nil || body["relationship_options"] == nil {
			t.Errorf("unexpected worker request fields: %#v", body)
		}
		for _, forbidden := range []string{"person_id", "document_id", "alias", "document_text", "vector", "embedding", "authorization"} {
			if _, exists := body[forbidden]; exists {
				t.Errorf("private field %q was sent", forbidden)
			}
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"interpretation_version":"discovery-interpretation-v8","assisted_criteria":{},"decision_complete":true,"inspection":[]}`))
	}))
	defer server.Close()
	parser := NewAssistedWorkerParser(server.URL, "worker-token")
	if _, err := parser.Propose(context.Background(), "Letters by Ada", "2026-02-03"); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("worker called %d times", calls)
	}
}

func TestAssistedWorkerParserRejectsInvalidResponseAndDoesNotCallForInvalidInput(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		calls++
		_, _ = writer.Write([]byte(`{"interpretation_version":"v","unknown":"private"}`))
	}))
	defer server.Close()
	parser := NewAssistedWorkerParser(server.URL, "worker-token")
	if _, err := parser.Propose(context.Background(), "\ninvalid", "2026-02-03"); err == nil {
		t.Fatal("control-character query was accepted")
	}
	if calls != 0 {
		t.Fatal("invalid query called worker")
	}
	if _, err := parser.Propose(context.Background(), "query", "2026-02-03"); err == nil || !errors.Is(err, ErrInvalidAssistedProposal) {
		t.Fatalf("worker's unknown output fields were accepted: %v", err)
	}
	if calls != 1 {
		t.Fatalf("worker called %d times", calls)
	}
}

func TestAssistedWorkerParserRejectsOversizedUTF8AndBadDate(t *testing.T) {
	parser := NewAssistedWorkerParser("http://unused", "token")
	long := strings.Repeat("🧭", MaxAssistedQueryCodePoints+1)
	if _, err := parser.Propose(context.Background(), long, "2026-02-03"); err == nil {
		t.Fatal("over-limit Unicode query accepted")
	}
	if _, err := parser.Propose(context.Background(), "letters", "yesterday"); err == nil {
		t.Fatal("invalid reference date accepted")
	}
}
