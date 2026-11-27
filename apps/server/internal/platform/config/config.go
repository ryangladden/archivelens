package config

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/ryangladden/archivelens/apps/server/internal/discoveryquery"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

type Config struct {
	Address                               string
	DatabaseURL                           string
	RedisAddress                          string
	S3Endpoint                            string
	S3PublicEndpoint                      string
	S3Region                              string
	S3Bucket                              string
	S3AccessKeyID                         string
	S3SecretAccessKey                     string
	S3UsePathStyle                        bool
	CookieSecure                          bool
	SessionLifetime                       time.Duration
	PresignLifetime                       time.Duration
	MaximumUploadBytes                    int64
	InternalServiceToken                  string
	WorkerURL                             string
	WorkerServiceToken                    string
	DiscoveryTaxonomySearch               bool
	DiscoveryPersonSearch                 bool
	DiscoveryFingerprintKey               []byte
	DiscoveryMappingKey                   []byte
	DiscoveryPreview                      bool
	DiscoveryDiagnostics                  bool
	DiscoveryQueryV1Enabled               bool
	DiscoveryAssistedCriteriaAlphaEnabled bool
	DiscoveryQueryV1Policy                discoveryquery.Policy
	DiscoveryWindowCleanup                bool
	DiscoveryWindowCleanupInterval        time.Duration
	JobReconcileInterval                  time.Duration
}

func Load() (Config, error) {
	return loadWithQueryV1Policy(loadDiscoveryQueryV1Policy)
}

func loadWithQueryV1Policy(loadPolicy func() (discoveryquery.Policy, error)) (Config, error) {
	queryV1Enabled := false
	if raw := os.Getenv("DISCOVERY_QUERY_V1_ENABLED"); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return Config{}, diagnostics.At(errors.New("DISCOVERY_QUERY_V1_ENABLED must be a boolean"))
		}
		queryV1Enabled = parsed
	}
	assistedAlphaEnabled := false
	if raw := os.Getenv("DISCOVERY_ASSISTED_CRITERIA_ALPHA_ENABLED"); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return Config{}, diagnostics.At(errors.New("DISCOVERY_ASSISTED_CRITERIA_ALPHA_ENABLED must be a boolean"))
		}
		assistedAlphaEnabled = parsed
	}
	if assistedAlphaEnabled && !queryV1Enabled {
		return Config{}, diagnostics.At(errors.New("assisted criteria alpha requires Discovery query v1"))
	}

	cfg := Config{
		Address:                               env("ARCHIVELENS_ADDRESS", ":8080"),
		DatabaseURL:                           os.Getenv("DATABASE_URL"),
		RedisAddress:                          os.Getenv("VALKEY_ADDRESS"),
		S3Endpoint:                            os.Getenv("S3_ENDPOINT"),
		S3PublicEndpoint:                      os.Getenv("S3_PUBLIC_ENDPOINT"),
		S3Region:                              env("S3_REGION", "us-east-1"),
		S3Bucket:                              os.Getenv("S3_BUCKET"),
		S3AccessKeyID:                         os.Getenv("S3_ACCESS_KEY_ID"),
		S3SecretAccessKey:                     os.Getenv("S3_SECRET_ACCESS_KEY"),
		S3UsePathStyle:                        envBool("S3_USE_PATH_STYLE", true),
		CookieSecure:                          envBool("COOKIE_SECURE", true),
		SessionLifetime:                       envDuration("SESSION_LIFETIME", 30*24*time.Hour),
		PresignLifetime:                       envDuration("PRESIGN_LIFETIME", 15*time.Minute),
		MaximumUploadBytes:                    envInt64("MAXIMUM_UPLOAD_BYTES", 250<<20),
		InternalServiceToken:                  os.Getenv("INTERNAL_SERVICE_TOKEN"),
		WorkerURL:                             env("WORKER_URL", "http://localhost:8000"),
		WorkerServiceToken:                    os.Getenv("WORKER_SERVICE_TOKEN"),
		DiscoveryTaxonomySearch:               envBool("DISCOVERY_TAXONOMY_SEARCH_ENABLED", false),
		DiscoveryPersonSearch:                 envBool("DISCOVERY_PERSON_SEARCH_ENABLED", false),
		DiscoveryPreview:                      envBool("DISCOVERY_INTERPRET_PREVIEW", false),
		DiscoveryDiagnostics:                  envBool("DISCOVERY_PLAN_DIAGNOSTICS", false),
		DiscoveryQueryV1Enabled:               queryV1Enabled,
		DiscoveryAssistedCriteriaAlphaEnabled: assistedAlphaEnabled,
		DiscoveryWindowCleanup:                envBool("DISCOVERY_WINDOW_CLEANUP_ENABLED", false),
		DiscoveryWindowCleanupInterval:        envDuration("DISCOVERY_WINDOW_CLEANUP_INTERVAL", time.Minute),
		JobReconcileInterval:                  envDuration("JOB_RECONCILE_INTERVAL", 30*time.Second),
	}

	if cfg.DiscoveryQueryV1Enabled {
		policy, err := loadPolicy()
		if err != nil {
			return Config{}, diagnostics.At(err)
		}
		cfg.DiscoveryQueryV1Policy = policy
	}
	if cfg.DatabaseURL == "" || cfg.RedisAddress == "" || cfg.S3Endpoint == "" || cfg.S3Bucket == "" {
		return Config{}, diagnostics.At(errors.New("DATABASE_URL, VALKEY_ADDRESS, S3_ENDPOINT, and S3_BUCKET are required"))
	}
	if cfg.S3AccessKeyID == "" || cfg.S3SecretAccessKey == "" {
		return Config{}, diagnostics.At(errors.New("S3_ACCESS_KEY_ID and S3_SECRET_ACCESS_KEY are required"))
	}
	if cfg.S3PublicEndpoint == "" {
		cfg.S3PublicEndpoint = cfg.S3Endpoint
	}
	if cfg.InternalServiceToken == "" {
		return Config{}, diagnostics.At(errors.New("INTERNAL_SERVICE_TOKEN is required"))
	}
	if cfg.WorkerServiceToken == "" {
		cfg.WorkerServiceToken = cfg.InternalServiceToken
	}
	if cfg.JobReconcileInterval <= 0 {
		return Config{}, diagnostics.At(errors.New("JOB_RECONCILE_INTERVAL must be positive"))
	}
	if raw := os.Getenv("DISCOVERY_PERSON_SEARCH_ENABLED"); raw != "" {
		if _, err := strconv.ParseBool(raw); err != nil {
			return Config{}, diagnostics.At(errors.New("DISCOVERY_PERSON_SEARCH_ENABLED must be a boolean"))
		}
	}
	if cfg.DiscoveryPersonSearch && !cfg.DiscoveryPreview {
		return Config{}, diagnostics.At(errors.New("DISCOVERY_PERSON_SEARCH_ENABLED requires DISCOVERY_INTERPRET_PREVIEW=true"))
	}
	if raw := os.Getenv("DISCOVERY_TAXONOMY_SEARCH_ENABLED"); raw != "" {
		if _, err := strconv.ParseBool(raw); err != nil {
			return Config{}, diagnostics.At(errors.New("DISCOVERY_TAXONOMY_SEARCH_ENABLED must be a boolean"))
		}
	}
	if raw := os.Getenv("DISCOVERY_WINDOW_CLEANUP_ENABLED"); raw != "" {
		if _, err := strconv.ParseBool(raw); err != nil {
			return Config{}, diagnostics.At(errors.New("DISCOVERY_WINDOW_CLEANUP_ENABLED must be a boolean"))
		}
	}
	if cfg.DiscoveryTaxonomySearch && !cfg.DiscoveryWindowCleanup {
		return Config{}, diagnostics.At(errors.New("DISCOVERY_TAXONOMY_SEARCH_ENABLED requires DISCOVERY_WINDOW_CLEANUP_ENABLED=true"))
	}
	if cfg.DiscoveryTaxonomySearch {
		var err error
		cfg.DiscoveryFingerprintKey, err = base64.StdEncoding.Strict().DecodeString(os.Getenv("DISCOVERY_FINGERPRINT_KEY_BASE64"))
		if err != nil || len(cfg.DiscoveryFingerprintKey) < 32 {
			return Config{}, diagnostics.At(errors.New("DISCOVERY_FINGERPRINT_KEY_BASE64 must encode at least 32 bytes"))
		}
		cfg.DiscoveryMappingKey, err = base64.StdEncoding.Strict().DecodeString(os.Getenv("DISCOVERY_MAPPING_KEY_BASE64"))
		if err != nil || len(cfg.DiscoveryMappingKey) != 32 || bytes.Equal(cfg.DiscoveryMappingKey, cfg.DiscoveryFingerprintKey) {
			return Config{}, diagnostics.At(errors.New("DISCOVERY_MAPPING_KEY_BASE64 must encode a distinct 32-byte key"))
		}
	}
	if cfg.DiscoveryWindowCleanup {
		if raw := os.Getenv("DISCOVERY_WINDOW_CLEANUP_INTERVAL"); raw != "" {
			if _, err := time.ParseDuration(raw); err != nil {
				return Config{}, diagnostics.At(errors.New("DISCOVERY_WINDOW_CLEANUP_INTERVAL must be a duration"))
			}
		}
	}
	if cfg.DiscoveryWindowCleanup && (cfg.DiscoveryWindowCleanupInterval < time.Minute || cfg.DiscoveryWindowCleanupInterval > time.Hour) {
		return Config{}, diagnostics.At(errors.New("DISCOVERY_WINDOW_CLEANUP_INTERVAL must be between 1 minute and 1 hour when enabled"))
	}
	return cfg, nil
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func envBool(name string, fallback bool) bool {
	value := os.Getenv(name)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func envDuration(name string, fallback time.Duration) time.Duration {
	value := os.Getenv(name)
	if value == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func envInt64(name string, fallback int64) int64 {
	value := os.Getenv(name)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return fallback
	}
	return parsed
}

const discoveryQueryV1ContainerPolicyPath = "/etc/archivelens/discovery-query-v1.json"

func loadDiscoveryQueryV1Policy() (discoveryquery.Policy, error) {
	return loadDiscoveryQueryV1PolicyUsing(discoveryQueryV1ContainerPolicyPath, os.Getwd)
}

func loadDiscoveryQueryV1PolicyUsing(containerPath string, getWorkingDirectory func() (string, error)) (discoveryquery.Policy, error) {
	if policy, err := loadPolicyFile(containerPath); err == nil {
		return policy, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return discoveryquery.Policy{}, errors.New("Discovery query v1 container policy is invalid")
	}
	workingDirectory, err := getWorkingDirectory()
	if err != nil {
		return discoveryquery.Policy{}, errors.New("Discovery query v1 policy unavailable")
	}
	return loadDiscoveryQueryV1PolicyInDirectories("", policySearchDirectories(workingDirectory))
}

func loadDiscoveryQueryV1PolicyFrom(containerPath, workingDirectory string) (discoveryquery.Policy, error) {
	return loadDiscoveryQueryV1PolicyInDirectories(containerPath, policySearchDirectories(workingDirectory))
}

func policySearchDirectories(workingDirectory string) []string {
	var directories []string
	for directory := workingDirectory; ; directory = filepath.Dir(directory) {
		directories = append(directories, directory)
		parent := filepath.Dir(directory)
		if parent == directory {
			return directories
		}
	}
}

func loadDiscoveryQueryV1PolicyInDirectories(containerPath string, directories []string) (discoveryquery.Policy, error) {
	if policy, err := loadPolicyFile(containerPath); err == nil {
		return policy, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return discoveryquery.Policy{}, errors.New("Discovery query v1 container policy is invalid")
	}
	// Local `make server-run` starts in apps/server. Walk upward for the
	// repository-owned config asset instead of assuming a fixed directory depth.
	for _, directory := range directories {
		path := filepath.Join(directory, "config", "discovery-query-v1.json")
		if policy, loadErr := loadPolicyFile(path); loadErr == nil {
			return policy, nil
		} else if !errors.Is(loadErr, os.ErrNotExist) {
			return discoveryquery.Policy{}, errors.New("Discovery query v1 repository policy is invalid")
		}
	}
	return discoveryquery.Policy{}, errors.New("Discovery query v1 policy unavailable")
}

func loadPolicyFile(path string) (discoveryquery.Policy, error) {
	file, err := os.Open(path)
	if err != nil {
		return discoveryquery.Policy{}, err
	}
	defer file.Close()
	return discoveryquery.LoadPolicy(file)
}

func (c Config) String() string {
	return fmt.Sprintf("address=%s bucket=%s region=%s", c.Address, c.S3Bucket, c.S3Region)
}
