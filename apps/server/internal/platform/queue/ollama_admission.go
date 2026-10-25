package queue

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const ollamaLeaseKey = "archivelens:ollama:admission:v1"
const ollamaLeaseLifetime = 60 * time.Second

var renewOllamaLease = redis.NewScript(`if redis.call('GET', KEYS[1]) == ARGV[1] then
  return redis.call('PEXPIRE', KEYS[1], ARGV[2])
end
return 0`)
var releaseOllamaLease = redis.NewScript(`if redis.call('GET', KEYS[1]) == ARGV[1] then
  return redis.call('DEL', KEYS[1])
end
return 0`)

// OllamaAdmission is the Go-owned distributed lease for all workers using one
// Ollama resource. An expired owner can never renew or release a successor's lease.
type OllamaAdmission struct {
	client *redis.Client
	key    string
}

func NewOllamaAdmission(address string) *OllamaAdmission {
	return &OllamaAdmission{client: redis.NewClient(&redis.Options{Addr: address}), key: ollamaLeaseKey}
}

func (a *OllamaAdmission) Close() error { return a.client.Close() }

func (a *OllamaAdmission) Acquire(ctx context.Context, owner uuid.UUID) (bool, error) {
	return a.client.SetNX(ctx, a.key, owner.String(), ollamaLeaseLifetime).Result()
}

func (a *OllamaAdmission) Renew(ctx context.Context, owner uuid.UUID) (bool, error) {
	result, err := renewOllamaLease.Run(ctx, a.client, []string{a.key}, owner.String(), ollamaLeaseLifetime.Milliseconds()).Int64()
	return result == 1, err
}

func (a *OllamaAdmission) Release(ctx context.Context, owner uuid.UUID) error {
	return releaseOllamaLease.Run(ctx, a.client, []string{a.key}, owner.String()).Err()
}
