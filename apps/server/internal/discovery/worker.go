package discovery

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

var ErrWorkerUnavailable = errors.New("Discovery interpretation worker unavailable")

// WorkerParser is only callable by the Go API. It never trusts a provider
// error body or logs the user's query or the worker's unvalidated response.
type WorkerParser struct {
	url    string
	token  string
	client *http.Client
}

func NewWorkerParser(url, token string) *WorkerParser {
	return &WorkerParser{url: strings.TrimRight(url, "/"), token: token,
		client: &http.Client{Timeout: 90 * time.Second}}
}

func (w *WorkerParser) Parse(ctx context.Context, query, referenceDate string) (WorkerResult, error) {
	if parsed, err := time.Parse("2006-01-02", referenceDate); err != nil || parsed.Format("2006-01-02") != referenceDate {
		return WorkerResult{}, ErrInvalidInterpretation
	}
	body, err := json.Marshal(struct {
		Query         string   `json:"query"`
		ReferenceDate string   `json:"reference_date"`
		Relationships []string `json:"relationship_options"`
	}{query, referenceDate, persons.SupportedRelationshipTerms()})
	if err != nil {
		return WorkerResult{}, diagnostics.WorkerHTTP("discovery_interpret", 0, diagnostics.At(err), ErrWorkerUnavailable)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost,
		w.url+"/v1/discovery/interpret", bytes.NewReader(body))
	if err != nil {
		return WorkerResult{}, diagnostics.WorkerHTTP("discovery_interpret", 0, diagnostics.At(err), ErrWorkerUnavailable)
	}
	request.Header.Set("Authorization", "Bearer "+w.token)
	request.Header.Set("Content-Type", "application/json")
	response, err := w.client.Do(request)
	if err != nil {
		return WorkerResult{}, diagnostics.WorkerHTTP("discovery_interpret", 0, diagnostics.At(err), ErrWorkerUnavailable)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return WorkerResult{}, diagnostics.WorkerHTTP("discovery_interpret", response.StatusCode, diagnostics.At(errors.New("worker rejected Discovery interpretation request")), ErrWorkerUnavailable)
	}
	const maximum = 64 << 10
	data, err := io.ReadAll(io.LimitReader(response.Body, maximum+1))
	if err != nil {
		return WorkerResult{}, diagnostics.WorkerHTTP("discovery_interpret", http.StatusOK, diagnostics.At(err), ErrInvalidInterpretation)
	}
	if len(data) > maximum {
		return WorkerResult{}, diagnostics.WorkerHTTP("discovery_interpret", http.StatusOK, diagnostics.At(errors.New("worker interpretation response too large")), ErrInvalidInterpretation)
	}
	if _, err := rejectDuplicateKeys(data); err != nil {
		return WorkerResult{}, diagnostics.WorkerHTTP("discovery_interpret", http.StatusOK, diagnostics.At(err), ErrInvalidInterpretation)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var result WorkerResult
	if err := decoder.Decode(&result); err != nil {
		return WorkerResult{}, diagnostics.WorkerHTTP("discovery_interpret", http.StatusOK, diagnostics.At(err), ErrInvalidInterpretation)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		if err == nil {
			err = errors.New("worker interpretation response contains trailing data")
		}
		return WorkerResult{}, diagnostics.WorkerHTTP("discovery_interpret", http.StatusOK, diagnostics.At(err), ErrInvalidInterpretation)
	}
	return result, nil
}
