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
	data, err := io.ReadAll(io.LimitReader(response.Body, (2<<20)+1))
	if err != nil || len(data) > 2<<20 {
		return QueryEmbedding{}, fmt.Errorf("query embedding worker returned an invalid response")
	}
	var result QueryEmbedding
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&result) != nil || decoder.Decode(new(any)) != io.EOF {
		return QueryEmbedding{}, fmt.Errorf("query embedding worker returned an invalid response")
	}
	return result, nil
}
