package discoveryquery

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

func TestDiscoverySQLDeadlineRetainsDatabaseCauseAndFirstLocation(t *testing.T) {
	cause := &pgconn.PgError{Code: "57014", Message: "secret SQL query values"}
	first := diagnostics.At(cause)
	err := queryDeadlineError(context.Background(), first)
	var pgErr *pgconn.PgError
	if !errors.Is(err, ErrQueryTimeout) || !errors.Is(err, cause) || !errors.As(err, &pgErr) || !strings.Contains(diagnostics.Location(err), "query_database_failure_test.go:") {
		t.Fatal("SQL deadline lost cause or origin")
	}
	if err = queryDeadlineError(context.Background(), diagnostics.At(&pgconn.PgError{Code: "23505"})); err != nil {
		t.Fatal("unrelated SQLSTATE reported as timeout")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err = queryDeadlineError(ctx, first); err != nil {
		t.Fatal("user cancellation misreported as deadline")
	}
}
