package jobs

import (
	"context"
	"crypto/md5"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestEmbeddingSpaceMigrationBackfillsLegacyProviderModelIdentity(t *testing.T) {
	url := os.Getenv("ARCHIVELENS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("ARCHIVELENS_TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal("test database configuration invalid")
	}
	config.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal("test database unavailable")
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, `CREATE TEMP TABLE embedding_runs(provider_type text,model text)`); err != nil {
		t.Fatal("temporary migration fixture unavailable")
	}
	for _, profile := range []struct{ provider, model string }{{"ollama", "bge-m3"}, {"openai", "text-embedding-3-small"}} {
		if _, err := pool.Exec(ctx, `INSERT INTO embedding_runs(provider_type,model) VALUES ($1,$2)`, profile.provider, profile.model); err != nil {
			t.Fatal("temporary migration fixture insert failed")
		}
	}
	migration, err := os.ReadFile("../../migrations/000039_embedding_space_identity.up.sql")
	if err != nil {
		t.Fatal("embedding-space migration unavailable")
	}
	if _, err := pool.Exec(ctx, string(migration)); err != nil {
		t.Fatal("embedding-space migration failed on legacy fixture")
	}
	rows, err := pool.Query(ctx, `SELECT provider_type,model,embedding_space_id FROM embedding_runs ORDER BY provider_type`)
	if err != nil {
		t.Fatal("migrated profile query failed")
	}
	defer rows.Close()
	for rows.Next() {
		var provider, model, identity string
		if err := rows.Scan(&provider, &model, &identity); err != nil {
			t.Fatal("migrated profile could not be read")
		}
		digest := md5.Sum([]byte(provider + ":" + model))
		want := fmt.Sprintf("legacy-v1-%x", digest)[:len("legacy-v1-")+24]
		if identity != want {
			t.Fatalf("legacy profile identity mismatch for %s/%s", provider, model)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal("migrated profile query failed")
	}
}
