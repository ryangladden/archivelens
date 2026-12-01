package httpapi

import (
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPortraitTicketsConsumeIndependentConcurrentPUTObservations(t *testing.T) {
	var reports portraitReports
	user, person := uuid.New(), uuid.New()
	id := reports.prepare(user, person, time.Now().Add(time.Minute))
	var wait sync.WaitGroup
	results := make(chan int, 4)
	for _, variant := range []string{"portrait", "thumbnail", "portrait", "thumbnail"} {
		wait.Add(1)
		go func(variant string) {
			defer wait.Done()
			results <- reports.consume(user, person, id, variant, "http_rejected")
		}(variant)
	}
	wait.Wait()
	close(results)
	accepted, duplicates := 0, 0
	for status := range results {
		switch status {
		case http.StatusNoContent:
			accepted++
		case http.StatusConflict:
			duplicates++
		default:
			t.Fatalf("unexpected status: %d", status)
		}
	}
	if accepted != 2 || duplicates != 2 || reports.tickets[id].reports != 2 {
		t.Fatalf("independent variants lost/duplicated: %d accepted %d duplicates", accepted, duplicates)
	}
	if status := reports.consume(uuid.New(), person, id, "portrait", "http_rejected"); status != http.StatusNotFound {
		t.Fatalf("different user accepted: %d", status)
	}
}
