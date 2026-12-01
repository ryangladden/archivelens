package httpapi

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/documents"
)

func TestUploadReportTicketsExpireEvictAndBoundPerAttempt(t *testing.T) {
	var registry uploadReports
	user, doc := uuid.New(), uuid.New()
	prepared := documents.PreparedUpload{Items: []documents.UploadRequest{{PageNumber: 1}, {PageNumber: 2}}, ExpiresAt: time.Now().Add(time.Minute)}
	id := registry.prepare(user, doc, prepared)
	page1, page2, page3 := 1, 2, 3
	if result := registry.consume(user, doc, id, &page1, "http_rejected"); result != http.StatusNoContent {
		t.Fatalf("first observation: %d", result)
	}
	if result := registry.consume(user, doc, id, &page1, "http_rejected"); result != http.StatusConflict {
		t.Fatalf("duplicate: %d", result)
	}
	if result := registry.consume(user, doc, id, &page2, "fetch_rejected"); result != http.StatusNoContent {
		t.Fatalf("other page: %d", result)
	}
	if result := registry.consume(user, doc, id, &page3, "http_rejected"); result != http.StatusBadRequest {
		t.Fatalf("unprepared page: %d", result)
	}
	if result := registry.consume(uuid.New(), doc, id, &page1, "http_rejected"); result != http.StatusNotFound {
		t.Fatalf("other user: %d", result)
	}
	if result := registry.consume(user, doc, id, nil, "confirmation_unknown"); result != http.StatusNoContent {
		t.Fatalf("confirmation: %d", result)
	}
	registry.mu.Lock()
	registry.tickets[id].expires = time.Now().Add(-time.Second)
	registry.mu.Unlock()
	if result := registry.consume(user, doc, id, &page3, "http_rejected"); result != http.StatusNotFound {
		t.Fatalf("expired: %d", result)
	}
	for range 2049 {
		registry.prepare(user, doc, prepared)
	}
	if len(registry.tickets) > 2048 {
		t.Fatalf("ticket count %d", len(registry.tickets))
	}
	// A fresh registry isolates the rolling global budget from the above checks.
	var limited uploadReports
	for i := 0; i < 121; i++ {
		ticket := limited.prepare(user, doc, prepared)
		status := limited.consume(user, doc, ticket, &page1, "http_rejected")
		if i < 120 && status != http.StatusNoContent || i == 120 && status != http.StatusTooManyRequests {
			t.Fatalf("global bound at %d: %d", i, status)
		}
	}
}
