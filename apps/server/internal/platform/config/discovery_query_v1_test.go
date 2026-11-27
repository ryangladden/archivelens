package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ryangladden/archivelens/apps/server/internal/discoveryquery"
)

func TestDiscoveryQueryV1DisabledDoesNotLoadPolicy(t *testing.T) {
	for _, value := range []string{"", "false"} {
		t.Run("gate="+value, func(t *testing.T) {
			t.Chdir(t.TempDir())
			setQueryConfigEnvironment(t, value)
			cfg, err := Load()
			if err != nil {
				t.Fatal("disabled query-v1 must not require its policy", err)
			}
			if cfg.DiscoveryQueryV1Enabled || cfg.DiscoveryQueryV1Policy.Version != "" {
				t.Fatal("disabled query-v1 unexpectedly loaded policy", cfg.DiscoveryQueryV1Policy.Version)
			}
		})
	}
}

func TestDiscoveryQueryV1EnabledLoadsPolicyFromServerRunDirectoryAndContainerPath(t *testing.T) {
	root := findRepositoryRoot(t)
	t.Chdir(filepath.Join(root, "apps", "server"))
	setQueryConfigEnvironment(t, "true")
	cfg, err := Load()
	if err != nil || !cfg.DiscoveryQueryV1Enabled || cfg.DiscoveryQueryV1Policy.Date.NearWindowYears != 5 || cfg.DiscoveryQueryV1Policy.Limits.PageSize != 20 || cfg.DiscoveryQueryV1Policy.Limits.SQLQueryTimeoutMS != 5000 {
		t.Fatal("enabled server-run configuration did not load policy", err)
	}

	dockerfile, err := os.ReadFile(filepath.Join(root, "apps", "server", "Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	copyDirective := "COPY config/discovery-query-v1.json " + discoveryQueryV1ContainerPolicyPath
	if !strings.Contains(string(dockerfile), copyDirective) {
		t.Fatal("API image no longer installs the policy at the container lookup path")
	}
	policyPath := filepath.Join(root, "config", "discovery-query-v1.json")
	getWorkingDirectoryCalled := false
	policy, err := loadDiscoveryQueryV1PolicyUsing(policyPath, func() (string, error) {
		getWorkingDirectoryCalled = true
		return "", errors.New("working directory should not be consulted")
	})
	if err != nil || getWorkingDirectoryCalled || policy.Validate() != nil {
		t.Fatal("container policy path was not tried before working-directory lookup", err)
	}
	policy, err = loadDiscoveryQueryV1PolicyFrom(filepath.Join(t.TempDir(), "not-installed.json"), filepath.Join(root, "apps", "server"))
	if err != nil || policy.Validate() != nil {
		t.Fatal("local server-run policy path is invalid", err)
	}
	policy, err = loadDiscoveryQueryV1PolicyFrom(policyPath, t.TempDir())
	if err != nil || policy.Validate() != nil {
		t.Fatal("container policy source is invalid", err)
	}
}

func TestDiscoveryQueryV1EnabledMissingOrInvalidPolicyFailsClosed(t *testing.T) {
	for _, test := range []struct {
		name      string
		writeFile bool
		contents  string
	}{
		{name: "missing"},
		{name: "invalid", writeFile: true, contents: `{"unknown":true}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			isolatedRoot := t.TempDir()
			t.Chdir(isolatedRoot)
			setQueryConfigEnvironment(t, "true")
			if test.writeFile {
				policyDir := filepath.Join(isolatedRoot, "config")
				if err := os.Mkdir(policyDir, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(policyDir, "discovery-query-v1.json"), []byte(test.contents), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			missingContainerPath := filepath.Join(t.TempDir(), "container-policy-not-installed.json")
			loader := func() (discoveryquery.Policy, error) {
				// Search only the isolated fixture root: neither the repository nor
				// a host/container policy can make the missing-file case pass.
				return loadDiscoveryQueryV1PolicyInDirectories(missingContainerPath, []string{isolatedRoot})
			}
			if _, err := loadWithQueryV1Policy(loader); err == nil {
				t.Fatal("enabled query-v1 accepted missing or invalid policy")
			}
		})
	}
}

func TestDiscoveryAssistedCriteriaAlphaHasSeparateStrictGate(t *testing.T) {
	setQueryConfigEnvironment(t, "false")
	t.Setenv("DISCOVERY_ASSISTED_CRITERIA_ALPHA_ENABLED", "true")
	if _, err := Load(); err == nil {
		t.Fatal("assisted criteria alpha enabled without the query-v1 form")
	}

	setQueryConfigEnvironment(t, "true")
	t.Setenv("DISCOVERY_ASSISTED_CRITERIA_ALPHA_ENABLED", "invalid")
	if _, err := Load(); err == nil {
		t.Fatal("invalid assisted-criteria flag was accepted")
	}

	root := findRepositoryRoot(t)
	t.Chdir(filepath.Join(root, "apps", "server"))
	setQueryConfigEnvironment(t, "true")
	t.Setenv("DISCOVERY_ASSISTED_CRITERIA_ALPHA_ENABLED", "true")
	cfg, err := Load()
	if err != nil || !cfg.DiscoveryQueryV1Enabled || !cfg.DiscoveryAssistedCriteriaAlphaEnabled {
		t.Fatalf("separate alpha gate did not load: enabled=%v err=%v", cfg.DiscoveryAssistedCriteriaAlphaEnabled, err)
	}
}

func TestDiscoveryQueryV1FlagIsValidatedBeforePolicyLoad(t *testing.T) {
	setQueryConfigEnvironment(t, "invalid")
	called := false
	loader := func() (discoveryquery.Policy, error) {
		called = true
		return discoveryquery.Policy{}, errors.New("must not be called")
	}
	if _, err := loadWithQueryV1Policy(loader); err == nil || called {
		t.Fatal("invalid query-v1 flag did not fail before policy loading")
	}
}

func setQueryConfigEnvironment(t *testing.T, enabled string) {
	t.Helper()
	for key, value := range map[string]string{
		"DATABASE_URL": "postgres://unused", "VALKEY_ADDRESS": "unused", "S3_ENDPOINT": "unused",
		"S3_BUCKET": "unused", "S3_ACCESS_KEY_ID": "unused", "S3_SECRET_ACCESS_KEY": "unused",
		"INTERNAL_SERVICE_TOKEN": "unused", "DISCOVERY_TAXONOMY_SEARCH_ENABLED": "false",
		"DISCOVERY_WINDOW_CLEANUP_ENABLED": "false", "DISCOVERY_INTERPRET_PREVIEW": "false",
		"DISCOVERY_PERSON_SEARCH_ENABLED": "false", "DISCOVERY_PLAN_DIAGNOSTICS": "false",
		"DISCOVERY_QUERY_V1_ENABLED": enabled, "DISCOVERY_ASSISTED_CRITERIA_ALPHA_ENABLED": "false",
	} {
		t.Setenv(key, value)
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
