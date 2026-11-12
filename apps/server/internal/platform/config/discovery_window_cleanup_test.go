package config

import (
	"strings"
	"testing"
	"time"
)

func TestDiscoveryWindowCleanupRequiresExplicitValidOperatorConfig(t *testing.T) {
	for name, value := range map[string]string{
		"DATABASE_URL":           "postgres://test@localhost/test",
		"VALKEY_ADDRESS":         "localhost:6379",
		"S3_ENDPOINT":            "http://localhost:9000",
		"S3_BUCKET":              "test",
		"S3_ACCESS_KEY_ID":       "test-key",
		"S3_SECRET_ACCESS_KEY":   "test-secret",
		"INTERNAL_SERVICE_TOKEN": "test-token",
	} {
		t.Setenv(name, value)
	}
	t.Setenv("DISCOVERY_WINDOW_CLEANUP_ENABLED", "")
	t.Setenv("DISCOVERY_WINDOW_CLEANUP_INTERVAL", "")
	cfg, err := Load()
	if err != nil || cfg.DiscoveryWindowCleanup || cfg.DiscoveryWindowCleanupInterval != time.Minute {
		t.Fatal("cleanup unexpectedly enabled by default", err)
	}
	t.Setenv("DISCOVERY_WINDOW_CLEANUP_ENABLED", "true")
	t.Setenv("DISCOVERY_WINDOW_CLEANUP_INTERVAL", "2m")
	cfg, err = Load()
	if err != nil || !cfg.DiscoveryWindowCleanup || cfg.DiscoveryWindowCleanupInterval != 2*time.Minute {
		t.Fatal("explicit cleanup setting ignored", err)
	}
	for _, value := range []string{"not-a-duration", "10s", "2h", "0s"} {
		t.Setenv("DISCOVERY_WINDOW_CLEANUP_INTERVAL", value)
		if _, err = Load(); err == nil || !strings.Contains(err.Error(), "DISCOVERY_WINDOW_CLEANUP_INTERVAL") {
			t.Fatal("invalid enabled cleanup interval accepted", value, err)
		}
	}
	t.Setenv("DISCOVERY_WINDOW_CLEANUP_INTERVAL", "")
	t.Setenv("DISCOVERY_WINDOW_CLEANUP_ENABLED", "not-a-boolean")
	if _, err = Load(); err == nil || !strings.Contains(err.Error(), "DISCOVERY_WINDOW_CLEANUP_ENABLED") {
		t.Fatal("invalid cleanup flag silently disabled retention", err)
	}
}
