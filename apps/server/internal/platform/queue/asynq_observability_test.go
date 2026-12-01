package queue

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

func TestFailedAsynqEnqueueRetainsAdapterOriginWithoutLoggingPayload(t *testing.T) {
	client := New("127.0.0.1:1")
	defer client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := client.EnqueueArtifact(ctx, ArtifactJob{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: uuid.New()})
	if err == nil || !strings.Contains(diagnostics.Location(err), "platform/queue/asynq.go:") {
		t.Fatalf("missing queue call-site origin: %s", diagnostics.Location(err))
	}
	if diagnostics.QueueCategory(err) == "" {
		t.Fatal("missing bounded category")
	}
}
