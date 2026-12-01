package discoveryquery

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

// Only a deliberately named, isolated test database may exercise missing-schema SQL.
func TestDiscoverySQLMissingSchemaAndConnectionFailureOnDisposableDB(t *testing.T) {
	url := os.Getenv("ARCHIVELENS_OBSERVABILITY_DISPOSABLE_DB_URL")
	if url == "" {
		t.Skip("isolated observability PostgreSQL URL unavailable")
	}
	config, err := pgxpool.ParseConfig(url)
	if err != nil || config.ConnConfig.Database != "observability_probe" || config.ConnConfig.Host != "127.0.0.1" {
		t.Fatal("refusing non-disposable database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal("disposable connection unavailable")
	}
	defer db.Close()
	var name string
	if err := db.QueryRow(ctx, "SELECT current_database()").Scan(&name); err != nil || name != "observability_probe" {
		t.Fatal("refusing non-disposable database")
	}
	store := Store{DB: db, Policy: queryTestPolicy()}
	input := Request{Criteria: Criteria{DocumentType: "letter"}}
	result, err := store.Search(ctx, uuid.New(), input, nil, DateRange{})
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || (pgErr.Code != "42P01" && pgErr.Code != "42704") || len(result.Cards) != 0 || !strings.Contains(diagnostics.Location(err), "discoveryquery/query.go:") {
		t.Fatalf("SQL failure suppressed or origin lost: type=%T SQLSTATE=%v", err, pgErr)
	}
	expired, stop := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer stop()
	_, err = store.Search(expired, uuid.New(), input, nil, DateRange{})
	if !errors.Is(err, ErrQueryTimeout) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("deadline did not fail closed")
	}
	db.Close()
	_, err = store.Search(ctx, uuid.New(), input, nil, DateRange{})
	if err == nil || errors.As(err, &pgErr) || !strings.Contains(diagnostics.Location(err), "discoveryquery/query.go:") {
		t.Fatal("closed connection presented as completed query or lost origin")
	}
}
