package discovery

import (
	"errors"
	"math"
	"testing"
)

func TestContextCalibrationFailsClosedWithoutExactProfilePolicy(t *testing.T) {
	profile := EmbeddingProfile{ProviderType: "ollama", Model: "synthetic-model", ModelVersion: "synthetic-version",
		ConfigurationVersion: "synthetic-config", Dimensions: 1024, Metric: "cosine"}
	policy := &ContextCalibration{Version: "synthetic-only", Profile: profile, MinSimilarity: 0.2, MaxSimilarity: 0.8}
	if _, err := CalibrateContext(profile, profile, 0.3, nil); !errors.Is(err, ErrContextCalibrationUnavailable) {
		t.Fatal("raw cosine was scored without an approved policy")
	}
	for _, bad := range []struct {
		query, stored EmbeddingProfile
		distance      float64
		policy        ContextCalibration
	}{
		{query: profile, stored: EmbeddingProfile{Model: "other"}, distance: 0.3, policy: *policy},
		{query: profile, stored: profile, distance: math.NaN(), policy: *policy},
		{query: profile, stored: profile, distance: -0.1, policy: *policy},
		{query: profile, stored: profile, distance: 2.1, policy: *policy},
		{query: profile, stored: profile, distance: 0.3, policy: ContextCalibration{Version: "synthetic-only", Profile: profile, MinSimilarity: 0.8, MaxSimilarity: 0.2}},
	} {
		if _, err := CalibrateContext(bad.query, bad.stored, bad.distance, &bad.policy); !errors.Is(err, ErrInvalidScoreInput) {
			t.Fatal("unmatched/invalid embedding provenance was scored")
		}
	}
}

func TestContextCalibrationIsBoundedRelativeCreditNotProbability(t *testing.T) {
	profile := EmbeddingProfile{ProviderType: "ollama", Model: "synthetic-model", ModelVersion: "synthetic-version",
		ConfigurationVersion: "synthetic-config", Dimensions: 1024, Metric: "cosine"}
	policy := &ContextCalibration{Version: "synthetic-only", Profile: profile, MinSimilarity: 0.2, MaxSimilarity: 0.8}
	low, err := CalibrateContext(profile, profile, 0.9, policy)
	if err != nil || low.Status != "unverified" || low.Strength != 0 {
		t.Fatal("weak evidence was called a match", err)
	}
	middle, err := CalibrateContext(profile, profile, 0.5, policy)
	if err != nil || middle.Status != "near" || math.Abs(middle.Strength-0.5) > 1e-9 {
		t.Fatal("synthetic calibration was not monotonic", err)
	}
	high, err := CalibrateContext(profile, profile, 0, policy)
	if err != nil || high.Status != "near" || high.Strength != 0.99 {
		t.Fatal("semantic evidence was presented as exact/probability", err)
	}
}
