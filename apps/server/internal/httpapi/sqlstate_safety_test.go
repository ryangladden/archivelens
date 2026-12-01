package httpapi

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

func TestOperationalSQLStateIsAllowlistedAtEveryLevel(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.DebugLevel} {
		for _, code := range []string{"08006", "private SQLSTATE and password"} {
			t.Run(level.String()+"/"+code, func(t *testing.T) {
				var output bytes.Buffer
				previous := log.Logger
				log.Logger = zerolog.New(&output).Level(level)
				t.Cleanup(func() { log.Logger = previous })
				router := gin.New()
				router.Use(RequestID(), RequestOutcome())
				router.GET("/api/v1/test", func(c *gin.Context) {
					writeInternalError(c, diagnostics.At(&pgconn.PgError{Code: code, Message: "secret database query", Position: 200001}), "Request failed")
				})
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/test?password=secret", nil))
				entry := output.String()
				if rec.Code != 500 || strings.Count(entry, `"event":"operational_failure"`) != 1 || strings.Count(entry, `"event":"request_outcome"`) != 1 || strings.Contains(entry, "private SQLSTATE") || strings.Contains(entry, "secret database") || strings.Contains(entry, "password") || strings.Contains(entry, "sql_position") {
					t.Fatalf("unsafe HTTP failure: %d %s", rec.Code, entry)
				}
				if code == "08006" && !strings.Contains(entry, `"sql_state":"08006"`) {
					t.Fatalf("known state lost: %s", entry)
				}
				if code != "08006" && !strings.Contains(entry, `"sql_state":"unknown"`) {
					t.Fatalf("unknown state not bounded: %s", entry)
				}
			})
		}
	}
}
