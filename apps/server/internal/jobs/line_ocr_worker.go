package jobs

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

type WorkerLineOCR struct {
	endpoint string
	token    string
	client   *http.Client
}

func NewWorkerLineOCR(endpoint, token string) *WorkerLineOCR {
	return &WorkerLineOCR{endpoint: strings.TrimRight(endpoint, "/"), token: token,
		client: &http.Client{Timeout: 110 * time.Second}}
}

func (w *WorkerLineOCR) TranscribeLine(ctx context.Context, sourceURL string, polygon RelativePolygon) (string, error) {
	body, err := json.Marshal(struct {
		URL     string          `json:"url"`
		Polygon RelativePolygon `json:"polygon"`
	}{URL: sourceURL, Polygon: polygon})
	if err != nil {
		return "", diagnostics.WorkerHTTP("transcribe_line", 0, diagnostics.At(err), ErrLineOCRUnavailable)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, w.endpoint+"/v1/transcribe/line", bytes.NewReader(body))
	if err != nil {
		return "", diagnostics.WorkerHTTP("transcribe_line", 0, diagnostics.At(err), ErrLineOCRUnavailable)
	}
	request.Header.Set("Authorization", "Bearer "+w.token)
	request.Header.Set("Content-Type", "application/json")
	response, err := w.client.Do(request)
	if err != nil {
		return "", diagnostics.WorkerHTTP("transcribe_line", 0, diagnostics.At(err), ErrLineOCRUnavailable)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnprocessableEntity {
		return "", diagnostics.WorkerHTTP("transcribe_line", response.StatusCode, diagnostics.At(errors.New("worker rejected line OCR selection")), ErrInvalidArtifact)
	}
	if response.StatusCode != http.StatusOK {
		return "", diagnostics.WorkerHTTP("transcribe_line", response.StatusCode, diagnostics.At(errors.New("worker line OCR unavailable")), ErrLineOCRUnavailable)
	}
	var result struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&result); err != nil {
		return "", diagnostics.WorkerHTTP("transcribe_line", http.StatusOK, diagnostics.At(err), ErrLineOCRUnavailable)
	}
	if strings.TrimSpace(result.Text) == "" {
		return "", errors.Join(ErrInvalidArtifact, errors.New("line OCR worker returned empty text"))
	}
	return result.Text, nil
}
