package persons

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

type WorkerValidator struct {
	endpoint string
	token    string
	client   *http.Client
}

func NewWorkerValidator(endpoint, token string) *WorkerValidator {
	return &WorkerValidator{
		endpoint: strings.TrimRight(endpoint, "/"),
		token:    token,
		client:   &http.Client{Timeout: 30 * time.Second},
	}
}

func (v *WorkerValidator) Validate(ctx context.Context, sourceURL string, expectedSize int) error {
	body, err := json.Marshal(map[string]any{"url": sourceURL, "expected_size": expectedSize})
	if err != nil {
		return &ValidatorCallError{Err: diagnostics.At(err)}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, v.endpoint+"/v1/validate/person-portrait", bytes.NewReader(body))
	if err != nil {
		return &ValidatorCallError{Err: diagnostics.At(err)}
	}
	request.Header.Set("Authorization", "Bearer "+v.token)
	request.Header.Set("Content-Type", "application/json")
	response, err := v.client.Do(request)
	if err != nil {
		return &ValidatorCallError{Err: diagnostics.At(err)}
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNoContent {
		return nil
	}
	if response.StatusCode == http.StatusUnprocessableEntity {
		return ErrInvalidPortrait
	}
	return &ValidatorCallError{Status: response.StatusCode, Err: diagnostics.At(fmt.Errorf("portrait validator rejected request"))}
}
