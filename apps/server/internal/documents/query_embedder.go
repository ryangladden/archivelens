package documents

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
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
		return QueryEmbedding{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, w.workerURL+"/v1/embeddings/query", bytes.NewReader(body))
	if err != nil {
		return QueryEmbedding{}, err
	}
	request.Header.Set("Authorization", "Bearer "+w.token)
	request.Header.Set("Content-Type", "application/json")
	response, err := w.client.Do(request)
	if err != nil {
		return QueryEmbedding{}, fmt.Errorf("query embedding worker request failed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return QueryEmbedding{}, fmt.Errorf("query embedding worker returned HTTP %d", response.StatusCode)
	}
	var result QueryEmbedding
	if err := json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(&result); err != nil {
		return QueryEmbedding{}, fmt.Errorf("query embedding worker returned an invalid response: %w", err)
	}
	return result, nil
}
