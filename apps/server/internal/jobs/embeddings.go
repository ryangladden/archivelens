package jobs

import (
	"context"
	"encoding/hex"
	"math"
	"strings"

	"github.com/google/uuid"
)

func (s *Service) EmbeddingInput(ctx context.Context, jobID, attemptID uuid.UUID) (EmbeddingInput, error) {
	return s.store.EmbeddingInput(ctx, jobID, attemptID)
}

func (s *Service) RecordEmbeddings(ctx context.Context, documentID, jobID, attemptID uuid.UUID, input EmbeddingBatch) error {
	if input.JobID != jobID || input.AttemptID != attemptID || input.SegmentationRunID == uuid.Nil ||
		(input.ProviderType != "ollama" && input.ProviderType != "openai") || input.Model == "" || input.ModelVersion == "" ||
		input.ConfigurationVersion == "" || !validEmbeddingSpaceID(input.EmbeddingSpaceID) || input.Dimensions < 1 || input.Dimensions > 8192 || input.Metric != "cosine" ||
		input.TotalSegments < 1 || len(input.Segments) == 0 || len(input.Segments) > input.TotalSegments {
		return ErrInvalidArtifact
	}
	seen := make(map[uuid.UUID]bool, len(input.Segments))
	for _, result := range input.Segments {
		hash, err := hex.DecodeString(result.ContentSHA256)
		if result.SegmentID == uuid.Nil || seen[result.SegmentID] || err != nil || len(hash) != 32 ||
			result.ContentSHA256 != strings.ToLower(result.ContentSHA256) || len(result.Embedding) != input.Dimensions {
			return ErrInvalidArtifact
		}
		seen[result.SegmentID] = true
		normSquared := 0.0
		for _, value := range result.Embedding {
			if math.IsNaN(value) || math.IsInf(value, 0) || math.Abs(value) > math.MaxFloat32 {
				return ErrInvalidArtifact
			}
			normSquared += value * value
		}
		if normSquared == 0 {
			return ErrInvalidArtifact
		}
	}
	return s.store.RecordEmbeddings(ctx, documentID, jobID, attemptID, input)
}

func validEmbeddingSpaceID(value string) bool {
	if len(value) < 1 || len(value) > 128 || !((value[0] >= 'a' && value[0] <= 'z') || (value[0] >= 'A' && value[0] <= 'Z') || (value[0] >= '0' && value[0] <= '9')) {
		return false
	}
	for i := 1; i < len(value); i++ {
		b := value[i]
		if !((b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '.' || b == '_' || b == ':' || b == '-') {
			return false
		}
	}
	return true
}

func (s *Service) CompleteEmbedding(ctx context.Context, documentID, jobID, attemptID uuid.UUID) error {
	return s.store.CompleteEmbedding(ctx, documentID, jobID, attemptID)
}
