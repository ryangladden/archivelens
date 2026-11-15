package config

import (
	"strings"
	"testing"
)

func TestPersonSearchGateDefaultsOffAndRequiresPreview(t *testing.T) {
	// Existing config fixture supplies mandatory infrastructure values.
	t.Setenv("DATABASE_URL", "postgres://unused")
	t.Setenv("VALKEY_ADDRESS", "unused")
	t.Setenv("S3_ENDPOINT", "unused")
	t.Setenv("S3_BUCKET", "unused")
	t.Setenv("S3_ACCESS_KEY_ID", "unused")
	t.Setenv("S3_SECRET_ACCESS_KEY", "unused")
	t.Setenv("INTERNAL_SERVICE_TOKEN", "unused")
	t.Setenv("DISCOVERY_TAXONOMY_SEARCH_ENABLED", "false")
	t.Setenv("DISCOVERY_WINDOW_CLEANUP_ENABLED", "false")
	t.Setenv("DISCOVERY_PERSON_SEARCH_ENABLED", "")
	t.Setenv("DISCOVERY_INTERPRET_PREVIEW", "false")
	cfg, err := Load()
	if err != nil || cfg.DiscoveryPersonSearch {
		t.Fatal("Person search enabled by default", err)
	}
	t.Setenv("DISCOVERY_PERSON_SEARCH_ENABLED", "true")
	if _, err = Load(); err == nil || !strings.Contains(err.Error(), "requires") {
		t.Fatal("enabled without preview", err)
	}
	t.Setenv("DISCOVERY_INTERPRET_PREVIEW", "true")
	cfg, err = Load()
	if err != nil || !cfg.DiscoveryPersonSearch {
		t.Fatal("separate gate failed", err)
	}
	t.Setenv("DISCOVERY_PERSON_SEARCH_ENABLED", "invalid")
	if _, err = Load(); err == nil {
		t.Fatal("invalid gate silently disabled")
	}
}
