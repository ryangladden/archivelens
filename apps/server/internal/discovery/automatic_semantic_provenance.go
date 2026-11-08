package discovery

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"math"
)

// AutomaticSemanticProvenance is an INTERNAL exact query-embedding identity,
// not a calibrated similarity or a public score. It contains no vector or
// provider credential; the digest only prevents an older bounded handoff
// from silently surviving a changed query embedding or model profile.
type AutomaticSemanticProvenance struct {
	ProviderType         string
	Model                string
	ModelVersion         string
	ConfigurationVersion string
	Metric               string
	Dimensions           int
	QueryVectorSHA256    string
}

func automaticSemanticProvenance(q ANNQuery) (AutomaticSemanticProvenance, error) {
	if q.validate() != nil {
		return AutomaticSemanticProvenance{}, ErrANNUnavailable
	}
	e := q.Embedding
	hash := sha256.New()
	var word [8]byte
	for _, value := range e.Embedding {
		binary.BigEndian.PutUint64(word[:], math.Float64bits(value))
		_, _ = hash.Write(word[:])
	}
	return AutomaticSemanticProvenance{ProviderType: e.ProviderType, Model: e.Model, ModelVersion: e.ModelVersion,
		ConfigurationVersion: e.ConfigurationVersion, Metric: e.Metric, Dimensions: e.Dimensions,
		QueryVectorSHA256: hex.EncodeToString(hash.Sum(nil))}, nil
}
