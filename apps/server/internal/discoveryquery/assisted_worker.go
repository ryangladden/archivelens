package discoveryquery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/ryangladden/archivelens/apps/server/internal/persons"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

var ErrAssistedWorkerUnavailable = errors.New("Discovery criteria suggestion worker unavailable")

type AssistedProposalParser interface {
	Propose(context.Context, string, string) (AssistedWorkerResult, error)
}

type AssistedWorkerParser struct {
	url    string
	token  string
	client *http.Client
}

func NewAssistedWorkerParser(url, token string) *AssistedWorkerParser {
	return &AssistedWorkerParser{
		url: strings.TrimRight(url, "/"), token: token,
		client: &http.Client{Timeout: 82 * time.Second},
	}
}

func (w *AssistedWorkerParser) Propose(ctx context.Context, query, referenceDate string) (AssistedWorkerResult, error) {
	if w == nil || w.url == "" || w.token == "" || !validAssistedQuery(query) {
		return AssistedWorkerResult{}, ErrInvalidAssistedProposal
	}
	if parsed, err := time.Parse("2006-01-02", referenceDate); err != nil || parsed.Format("2006-01-02") != referenceDate {
		return AssistedWorkerResult{}, ErrInvalidAssistedProposal
	}
	body, err := json.Marshal(struct {
		Query         string   `json:"query"`
		ReferenceDate string   `json:"reference_date"`
		Relationships []string `json:"relationship_options"`
	}{query, referenceDate, persons.SupportedRelationshipTerms()})
	if err != nil || len(body) > 16<<10 {
		return AssistedWorkerResult{}, ErrInvalidAssistedProposal
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost,
		w.url+"/v1/discovery/criteria-suggestions", bytes.NewReader(body))
	if err != nil {
		return AssistedWorkerResult{}, diagnostics.WorkerHTTP("discovery_suggestions", 0, diagnostics.At(err), ErrAssistedWorkerUnavailable)
	}
	request.Header.Set("Authorization", "Bearer "+w.token)
	request.Header.Set("Content-Type", "application/json")
	response, err := w.client.Do(request)
	if err != nil {
		return AssistedWorkerResult{}, diagnostics.WorkerHTTP("discovery_suggestions", 0, diagnostics.At(err), ErrAssistedWorkerUnavailable)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return AssistedWorkerResult{}, diagnostics.WorkerHTTP("discovery_suggestions", response.StatusCode, diagnostics.At(errors.New("worker rejected criteria suggestion request")), ErrAssistedWorkerUnavailable)
	}
	const maximumResponse = (384 << 10)
	data, err := io.ReadAll(io.LimitReader(response.Body, maximumResponse+1))
	if err != nil {
		return AssistedWorkerResult{}, diagnostics.WorkerHTTP("discovery_suggestions", http.StatusOK, diagnostics.At(err), ErrInvalidAssistedProposal)
	}
	if len(data) > maximumResponse {
		return AssistedWorkerResult{}, diagnostics.WorkerHTTP("discovery_suggestions", http.StatusOK, diagnostics.At(errors.New("worker criteria response too large")), ErrInvalidAssistedProposal)
	}
	if err := duplicateJSONKeys(data); err != nil {
		return AssistedWorkerResult{}, diagnostics.WorkerHTTP("discovery_suggestions", http.StatusOK, diagnostics.At(err), ErrInvalidAssistedProposal)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var result AssistedWorkerResult
	if err := decoder.Decode(&result); err != nil {
		return AssistedWorkerResult{}, diagnostics.WorkerHTTP("discovery_suggestions", http.StatusOK, diagnostics.At(err), ErrInvalidAssistedProposal)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		if err == nil {
			err = errors.New("worker criteria response contains trailing data")
		}
		return AssistedWorkerResult{}, diagnostics.WorkerHTTP("discovery_suggestions", http.StatusOK, diagnostics.At(err), ErrInvalidAssistedProposal)
	}
	return result, nil
}
