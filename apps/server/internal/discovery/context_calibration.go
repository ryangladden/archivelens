package discovery

import (
	"errors"
	"math"
)

var ErrContextCalibrationUnavailable = errors.New("Discovery context calibration unavailable")

// Profiles are exact provenance tuples. Calibration policies are deployment-
// approved data, NEVER supplied by a model or public search request.
type EmbeddingProfile struct {
	ProviderType         string
	Model                string
	ModelVersion         string
	ConfigurationVersion string
	Dimensions           int
	Metric               string
}

type ContextCalibration struct {
	Version       string
	Profile       EmbeddingProfile
	MinSimilarity float64
	MaxSimilarity float64
}

func validEmbeddingProfile(profile EmbeddingProfile) bool {
	return profile.ProviderType != "" && profile.Model != "" && profile.ModelVersion != "" &&
		profile.ConfigurationVersion != "" && profile.Metric == "cosine" &&
		(profile.Dimensions == 768 || profile.Dimensions == 1024 || profile.Dimensions == 1536)
}

// CalibrateContext refuses to score ANN distance without an exact profile-
// specific, reviewed policy. No real deployment policy has been calibrated or
// configured yet. The returned strength is relative, never a probability.
func CalibrateContext(query, stored EmbeddingProfile, distance float64, policy *ContextCalibration) (ScoreEvidence, error) {
	if policy == nil {
		return ScoreEvidence{}, ErrContextCalibrationUnavailable
	}
	if !validEmbeddingProfile(query) || query != stored || query != policy.Profile ||
		policy.Version == "" || math.IsNaN(distance) || math.IsInf(distance, 0) ||
		distance < 0 || distance > 2 || math.IsNaN(policy.MinSimilarity) ||
		math.IsNaN(policy.MaxSimilarity) || math.IsInf(policy.MinSimilarity, 0) ||
		math.IsInf(policy.MaxSimilarity, 0) || policy.MinSimilarity < -1 ||
		policy.MaxSimilarity > 1 || policy.MinSimilarity >= policy.MaxSimilarity {
		return ScoreEvidence{}, ErrInvalidScoreInput
	}
	strength := (1 - distance - policy.MinSimilarity) / (policy.MaxSimilarity - policy.MinSimilarity)
	if strength <= 0 {
		return ScoreEvidence{ScoreRequirement: ScoreRequirement{Criterion: ScoreContext}, Status: "unverified"}, nil
	}
	if strength >= 0.99 {
		strength = 0.99
	}
	return ScoreEvidence{ScoreRequirement: ScoreRequirement{Criterion: ScoreContext}, Status: "near", Strength: strength}, nil
}
