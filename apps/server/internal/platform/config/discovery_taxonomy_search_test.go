package config

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

func TestTaxonomySearchRequiresSeparateValidKeysWhenEnabled(t *testing.T) {
	for k, v := range map[string]string{"DATABASE_URL": "postgres://test@localhost/test", "VALKEY_ADDRESS": "localhost:6379", "S3_ENDPOINT": "http://localhost:9000", "S3_BUCKET": "test", "S3_ACCESS_KEY_ID": "test", "S3_SECRET_ACCESS_KEY": "test", "INTERNAL_SERVICE_TOKEN": "test"} {
		t.Setenv(k, v)
	}
	t.Setenv("DISCOVERY_TAXONOMY_SEARCH_ENABLED", "")
	t.Setenv("DISCOVERY_WINDOW_CLEANUP_ENABLED", "")
	if c, err := Load(); err != nil || c.DiscoveryTaxonomySearch || c.DiscoveryWindowCleanup {
		t.Fatal("search or cleanup enabled without opt-in", err)
	}
	t.Setenv("DISCOVERY_TAXONOMY_SEARCH_ENABLED", "true")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "DISCOVERY_WINDOW_CLEANUP_ENABLED") {
		t.Fatal("search accepted without cleanup, even with missing keys", err)
	}
	t.Setenv("DISCOVERY_WINDOW_CLEANUP_ENABLED", "true")
	if _, err := Load(); err == nil {
		t.Fatal("accepted missing keys")
	}
	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))
	t.Setenv("DISCOVERY_FINGERPRINT_KEY_BASE64", key)
	t.Setenv("DISCOVERY_MAPPING_KEY_BASE64", key)
	if _, err := Load(); err == nil {
		t.Fatal("accepted reused keys")
	}
	t.Setenv("DISCOVERY_MAPPING_KEY_BASE64", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{2}, 31)))
	if _, err := Load(); err == nil {
		t.Fatal("accepted short mapping key")
	}
	t.Setenv("DISCOVERY_MAPPING_KEY_BASE64", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{2}, 32)))
	t.Setenv("DISCOVERY_WINDOW_CLEANUP_ENABLED", "false")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "DISCOVERY_WINDOW_CLEANUP_ENABLED") {
		t.Fatal("valid keys bypassed required cleanup", err)
	}
	t.Setenv("DISCOVERY_WINDOW_CLEANUP_ENABLED", "true")
	if c, err := Load(); err != nil || !c.DiscoveryTaxonomySearch || !c.DiscoveryWindowCleanup {
		t.Fatal("refused distinct keys and enabled cleanup", err)
	}
	t.Setenv("DISCOVERY_TAXONOMY_SEARCH_ENABLED", "broken")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "DISCOVERY_TAXONOMY_SEARCH_ENABLED") {
		t.Fatal("invalid flag silently disabled", err)
	}
}
