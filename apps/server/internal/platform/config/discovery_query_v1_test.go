package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiscoveryQueryV1PolicyLoadsFromMakeServerRunDirectoryAndContainerPath(t *testing.T) {
	root := findRepositoryRoot(t)
	t.Chdir(filepath.Join(root, "apps", "server"))
	for key, value := range map[string]string{
		"DATABASE_URL": "postgres://unused", "VALKEY_ADDRESS": "unused", "S3_ENDPOINT": "unused",
		"S3_BUCKET": "unused", "S3_ACCESS_KEY_ID": "unused", "S3_SECRET_ACCESS_KEY": "unused",
		"INTERNAL_SERVICE_TOKEN": "unused", "DISCOVERY_TAXONOMY_SEARCH_ENABLED": "false",
		"DISCOVERY_WINDOW_CLEANUP_ENABLED": "false", "DISCOVERY_QUERY_V1_ENABLED": "false",
		"DISCOVERY_INTERPRET_PREVIEW": "false", "DISCOVERY_PERSON_SEARCH_ENABLED": "false",
		"DISCOVERY_PLAN_DIAGNOSTICS": "false",
	} {
		t.Setenv(key, value)
	}

	cfg, err := Load()
	if err != nil || cfg.DiscoveryQueryV1Enabled || cfg.DiscoveryQueryV1Policy.Date.NearWindowYears != 5 || cfg.DiscoveryQueryV1Policy.Limits.PageSize != 20 {
		t.Fatal("server-run configuration did not load policy with route default-off", err)
	}

	dockerfile, err := os.ReadFile(filepath.Join(root, "apps", "server", "Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	copyDirective := "COPY config/discovery-query-v1.json " + discoveryQueryV1ContainerPolicyPath
	if !strings.Contains(string(dockerfile), copyDirective) {
		t.Fatal("API image no longer installs the policy at the container lookup path")
	}
	policy, err := loadPolicyFile(filepath.Join(root, "config", "discovery-query-v1.json"))
	if err != nil || policy.Validate() != nil {
		t.Fatal("container policy source is invalid", err)
	}

	t.Setenv("DISCOVERY_QUERY_V1_ENABLED", "invalid")
	if _, err = Load(); err == nil {
		t.Fatal("invalid query-v1 gate accepted")
	}
}

func findRepositoryRoot(t *testing.T) string {
	t.Helper()
	current, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(current, "config", "discovery-query-v1.json")); err == nil {
			if _, err := os.Stat(filepath.Join(current, "apps", "server", "go.mod")); err == nil {
				return current
			}
		}
		parent := filepath.Dir(current)
		if parent == current {
			t.Fatal("repository root not found")
			return ""
		}
		current = parent
	}
}
