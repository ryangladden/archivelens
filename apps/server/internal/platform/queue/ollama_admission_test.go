package queue

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestOllamaAdmissionAcrossGoClients(t *testing.T) {
	address := os.Getenv("ARCHIVELENS_TEST_VALKEY_ADDRESS")
	if address == "" {
		t.Skip("ARCHIVELENS_TEST_VALKEY_ADDRESS is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	key := "archivelens:test:ollama:" + uuid.NewString()
	first, second := NewOllamaAdmission(address), NewOllamaAdmission(address)
	first.key, second.key = key, key
	defer first.Close()
	defer second.Close()
	defer first.client.Del(context.Background(), key)
	owner, other := uuid.New(), uuid.New()
	if acquired, err := first.Acquire(ctx, owner); err != nil || !acquired {
		t.Fatalf("first acquire: %v %v", acquired, err)
	}
	if acquired, err := second.Acquire(ctx, other); err != nil || acquired {
		t.Fatalf("second acquired occupied lease: %v %v", acquired, err)
	}
	if renewed, err := second.Renew(ctx, other); err != nil || renewed {
		t.Fatalf("non-owner renewed: %v %v", renewed, err)
	}
	if err := second.Release(ctx, other); err != nil {
		t.Fatal(err)
	}
	if acquired, err := second.Acquire(ctx, other); err != nil || acquired {
		t.Fatalf("non-owner released lease: %v %v", acquired, err)
	}
	if renewed, err := first.Renew(ctx, owner); err != nil || !renewed {
		t.Fatalf("owner renewal: %v %v", renewed, err)
	}
	if err := first.Release(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if acquired, err := second.Acquire(ctx, other); err != nil || !acquired {
		t.Fatalf("successor acquire: %v %v", acquired, err)
	}
	if err := first.Release(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if renewed, err := second.Renew(ctx, other); err != nil || !renewed {
		t.Fatalf("old owner affected successor: %v %v", renewed, err)
	}
}
