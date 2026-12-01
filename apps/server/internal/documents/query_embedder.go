package documents

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

type WorkerQueryEmbedder struct {
	workerURL string
	token     string
	client    *http.Client
}

func NewWorkerQueryEmbedder(workerURL, token string) *WorkerQueryEmbedder {
	return &WorkerQueryEmbedder{
		workerURL: strings.TrimRight(workerURL, "/"),
		token:     token,
		client:    &http.Client{Timeout: 90 * time.Second},
	}
}

func (w *WorkerQueryEmbedder) EmbedQuery(ctx context.Context, query string) (QueryEmbedding, error) {
	body, err := json.Marshal(struct {
		Query string `json:"query"`
	}{Query: query})
	if err != nil {
		return QueryEmbedding{}, diagnostics.WorkerHTTP("embed_query", 0, diagnostics.At(err), nil)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, w.workerURL+"/v1/embeddings/query", bytes.NewReader(body))
	if err != nil {
		return QueryEmbedding{}, diagnostics.WorkerHTTP("embed_query", 0, diagnostics.At(err), nil)
	}
	request.Header.Set("Authorization", "Bearer "+w.token)
	request.Header.Set("Content-Type", "application/json")
	response, err := w.client.Do(request)
	if err != nil {
		return QueryEmbedding{}, diagnostics.WorkerHTTP("embed_query", 0, diagnostics.At(err), nil)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return QueryEmbedding{}, diagnostics.WorkerHTTP("embed_query", response.StatusCode, diagnostics.At(errors.New("worker rejected query embedding request")), nil)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, (2<<20)+1))
	if err != nil {
		return QueryEmbedding{}, diagnostics.WorkerHTTP("embed_query", http.StatusOK, diagnostics.At(err), nil)
	}
	if len(data) > 2<<20 {
		return QueryEmbedding{}, diagnostics.WorkerHTTP("embed_query", http.StatusOK, diagnostics.At(errors.New("worker query embedding response too large")), nil)
	}
	var result QueryEmbedding
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return QueryEmbedding{}, diagnostics.WorkerHTTP("embed_query", http.StatusOK, diagnostics.At(err), nil)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		if err == nil {
			err = errors.New("invalid worker query embedding response shape")
		}
		return QueryEmbedding{}, diagnostics.WorkerHTTP("embed_query", http.StatusOK, diagnostics.At(err), nil)
	}
	return result, nil
}
