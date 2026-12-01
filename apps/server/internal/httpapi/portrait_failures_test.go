package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/persons"
	platformstorage "github.com/ryangladden/archivelens/apps/server/internal/platform/storage"
)

type diagnosticPortraitStore struct {
	portraitReportStore
	deny     bool
	complete int
}

func (s *diagnosticPortraitStore) PreparePortrait(ctx context.Context, u, p uuid.UUID, key string) error {
	if s.deny {
		return persons.ErrNotFound
	}
	return s.portraitReportStore.PreparePortrait(ctx, u, p, key)
}
func (s *diagnosticPortraitStore) PortraitObjectKey(context.Context, uuid.UUID, uuid.UUID, bool) (string, error) {
	if s.deny {
		return "", persons.ErrNotFound
	}
	return "persons/private-portrait.webp", nil
}
func (s *diagnosticPortraitStore) CompletePortrait(context.Context, uuid.UUID, uuid.UUID) error {
	s.complete++
	return nil
}

type diagnosticPortraitStorage struct {
	persons.Storage
	presignVariant, inspectVariant, internalVariant string
	fail                                            error
	invalidVariant                                  string
	inspections                                     int
}

func (s *diagnosticPortraitStorage) PresignPut(_ context.Context, key, _ string) (string, time.Time, error) {
	variant := "portrait"
	if strings.Contains(key, "thumbnail") {
		variant = "thumbnail"
	}
	if variant == s.presignVariant {
		return "", time.Time{}, s.fail
	}
	return "https://secret-presigned", time.Now().Add(time.Minute), nil
}
func (s *diagnosticPortraitStorage) PresignInternalGet(_ context.Context, key string) (string, time.Time, error) {
	variant := "portrait"
	if strings.Contains(key, "thumbnail") {
		variant = "thumbnail"
	}
	if variant == s.internalVariant {
		return "", time.Time{}, s.fail
	}
	return "https://secret-validation-url", time.Now().Add(time.Minute), nil
}
func (s *diagnosticPortraitStorage) Inspect(_ context.Context, key string, _ int64) (platformstorage.ObjectInfo, error) {
	s.inspections++
	variant := "portrait"
	if strings.Contains(key, "thumbnail") {
		variant = "thumbnail"
	}
	if variant == s.inspectVariant {
		return platformstorage.ObjectInfo{}, s.fail
	}
	prefix := []byte("RIFF1234WEBPVP8 ")
	if variant == s.invalidVariant {
		prefix = []byte("private invalid content")
	}
	return platformstorage.ObjectInfo{Size: int64(len(prefix)), ContentType: "image/webp", Prefix: prefix}, nil
}

type diagnosticPortraitValidator struct {
	err         error
	failVariant string
	calls       int
}

func (v *diagnosticPortraitValidator) Validate(_ context.Context, _ string, size int) error {
	v.calls++
	variant := "portrait"
	if size == 48 {
		variant = "thumbnail"
	}
	if variant == v.failVariant {
		return v.err
	}
	return nil
}
func s3PortraitFailure(status int, code string) error {
	return &platformstorage.OperationError{Operation: "head_object", Err: &smithyhttp.ResponseError{Response: &smithyhttp.Response{Response: &http.Response{StatusCode: status}}, Err: &smithy.GenericAPIError{Code: code, Message: "private S3 message"}}}
}

func TestPortraitPreparationAndConfirmationClassifyFailuresWithoutLeaking(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		name, stage, variant, operation, category, code string
		cause                                           error
		status, eventCount                              int
		invalid                                         bool
	}{
		{name: "presign_full", stage: "presign", variant: "portrait", operation: "presign_portrait_put", category: "storage_unavailable", code: "storage_unavailable", cause: s3PortraitFailure(403, "AccessDenied"), status: 503, eventCount: 1},
		{name: "presign_thumbnail", stage: "presign", variant: "thumbnail", operation: "presign_portrait_put", category: "storage_unavailable", code: "storage_unavailable", cause: errors.New("private signing key"), status: 503, eventCount: 1},
		{name: "missing_full", stage: "inspect", variant: "portrait", operation: "inspect_portrait", category: "missing_object", code: "invalid_portrait", cause: s3PortraitFailure(404, "NoSuchKey"), status: 422, eventCount: 1},
		{name: "missing_thumbnail", stage: "inspect", variant: "thumbnail", operation: "inspect_portrait", category: "missing_object", code: "invalid_portrait", cause: s3PortraitFailure(404, "NoSuchKey"), status: 422, eventCount: 1},
		{name: "denied_full", stage: "inspect", variant: "portrait", operation: "inspect_portrait", category: "storage_unavailable", code: "storage_unavailable", cause: s3PortraitFailure(403, "AccessDenied"), status: 503, eventCount: 1},
		{name: "denied_thumbnail", stage: "inspect", variant: "thumbnail", operation: "inspect_portrait", category: "storage_unavailable", code: "storage_unavailable", cause: s3PortraitFailure(403, "AccessDenied"), status: 503, eventCount: 1},
		{name: "contradictory_403", stage: "inspect", variant: "portrait", operation: "inspect_portrait", category: "storage_unavailable", code: "storage_unavailable", cause: s3PortraitFailure(403, "NoSuchKey"), status: 503, eventCount: 1},
		{name: "unrecognized_404", stage: "inspect", variant: "thumbnail", operation: "inspect_portrait", category: "storage_unavailable", code: "storage_unavailable", cause: s3PortraitFailure(404, "mystery private code"), status: 503, eventCount: 1},
		{name: "storage_5xx", stage: "inspect", variant: "thumbnail", operation: "inspect_portrait", category: "storage_unavailable", code: "storage_unavailable", cause: s3PortraitFailure(503, "ServiceUnavailable"), status: 503, eventCount: 1},
		{name: "timeout", stage: "inspect", variant: "portrait", operation: "inspect_portrait", category: "storage_unavailable", code: "storage_unavailable", cause: errors.Join(context.DeadlineExceeded, errors.New("private connection URL")), status: 503, eventCount: 1},
		{name: "validation_signing", stage: "internal", variant: "thumbnail", operation: "presign_portrait_validation", category: "storage_unavailable", code: "storage_unavailable", cause: s3PortraitFailure(503, "ServiceUnavailable"), status: 503, eventCount: 1},
		{name: "validator_response", stage: "validator", variant: "portrait", operation: "validate_portrait", category: "validator_unavailable", code: "portrait_validator_unavailable", cause: &persons.ValidatorCallError{Status: 503, Err: errors.New("private worker body")}, status: 503, eventCount: 1},
		{name: "validator_transport", stage: "validator", variant: "thumbnail", operation: "validate_portrait", category: "validator_unavailable", code: "portrait_validator_unavailable", cause: &persons.ValidatorCallError{Err: context.DeadlineExceeded}, status: 503, eventCount: 1},
		{name: "invalid_full", stage: "invalid", variant: "portrait", code: "invalid_portrait", status: 422, invalid: true},
		{name: "invalid_thumbnail", stage: "invalid", variant: "thumbnail", code: "invalid_portrait", status: 422, invalid: true},
		{name: "validator_422", stage: "validator", variant: "thumbnail", code: "invalid_portrait", cause: persons.ErrInvalidPortrait, status: 422, invalid: true},
	}
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.DebugLevel} {
		for _, tc := range cases {
			t.Run(level.String()+"/"+tc.name, func(t *testing.T) {
				var logs bytes.Buffer
				prior := log.Logger
				log.Logger = zerolog.New(&logs).Level(level)
				t.Cleanup(func() { log.Logger = prior })
				personID := uuid.New()
				user := auth.User{ID: uuid.New(), Role: "user"}
				store := &diagnosticPortraitStore{portraitReportStore: portraitReportStore{person: persons.Person{ID: personID, PortraitState: "pending", PortraitFilename: "private-filename.webp", PortraitMIMEType: "image/webp"}, visible: true, editable: true}}
				storage := &diagnosticPortraitStorage{fail: tc.cause}
				validator := &diagnosticPortraitValidator{}
				switch tc.stage {
				case "presign":
					storage.presignVariant = tc.variant
				case "inspect":
					storage.inspectVariant = tc.variant
				case "internal":
					storage.internalVariant = tc.variant
				case "invalid":
					storage.invalidVariant = tc.variant
				case "validator":
					validator.failVariant = tc.variant
					validator.err = tc.cause
				}
				service := persons.NewService(store, storage, validator, 0)
				session := auth.NewService(discoveryAuthStore{user: user}, time.Hour)
				router := NewRouter(nil, session, nil, nil, NewPersonHandler(service), nil, &InternalJobHandler{}, "private-service-token", nil)
				path := "/api/v1/persons/" + personID.String() + "/portrait-upload"
				if tc.stage != "presign" {
					path += "-complete"
				}
				request := func(authenticated bool) *httptest.ResponseRecorder {
					req := httptest.NewRequest(http.MethodPost, path+"?private-query=secret", nil)
					if authenticated {
						req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
					}
					rec := httptest.NewRecorder()
					router.ServeHTTP(rec, req)
					return rec
				}
				unauthorized := request(false)
				if unauthorized.Code != 401 || store.updates != 0 || storage.inspections != 0 {
					t.Fatalf("unauthorized portrait activity: %d", unauthorized.Code)
				}
				logs.Reset()
				store.deny = true
				denied := request(true)
				if denied.Code != 404 || store.updates != 0 || storage.inspections != 0 || strings.Contains(logs.String(), `"event":"operational_failure"`) {
					t.Fatalf("denied portrait activity: %d %s", denied.Code, logs.String())
				}
				store.deny = false
				if tc.stage != "presign" {
					logs.Reset()
					store.editable = false
					reader := request(true)
					if reader.Code != 403 || storage.inspections != 0 || strings.Contains(logs.String(), `"event":"operational_failure"`) {
						t.Fatalf("reader reached portrait storage: %d %s", reader.Code, logs.String())
					}
					store.editable = true
				}
				logs.Reset()
				// The same service error must keep the dependency cause without exposing it.
				var direct error
				if tc.stage == "presign" {
					_, _, _, direct = service.PreparePortrait(context.Background(), user.ID, personID)
				} else {
					direct = service.CompletePortrait(context.Background(), user.ID, personID)
				}
				if direct == nil {
					t.Fatal("failure injection did not trigger")
				}
				if !tc.invalid && !errors.Is(direct, tc.cause) {
					t.Fatalf("cause lost: %v", direct)
				}
				if tc.category == "missing_object" && !errors.Is(direct, persons.ErrInvalidPortrait) {
					t.Fatalf("recognized absence lost invalid-portrait classification: %v", direct)
				}
				if !tc.invalid {
					var failure *persons.PortraitFailure
					if !errors.As(direct, &failure) || failure.Operation != tc.operation || failure.Category != tc.category || failure.Variant != tc.variant {
						t.Fatalf("wrong failure: %v", direct)
					}
				}
				if strings.Contains(direct.Error(), "private") {
					t.Fatalf("error string leaked: %v", direct)
				}
				logs.Reset()
				rec := request(true)
				var body errorBody
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != tc.status || body.Error.Code != tc.code || body.Error.RequestID != rec.Header().Get("X-Request-ID") || store.complete != 0 {
					t.Fatalf("unsafe response or state: %d %s", rec.Code, rec.Body.String())
				}
				entry := logs.String()
				expected := 1
				if tc.invalid {
					expected = 0
				}
				if strings.Count(entry, `"event":"operational_failure"`) != expected || strings.Count(entry, `"event":"request_outcome"`) != 1 {
					t.Fatalf("wrong event count: %s", entry)
				}
				if expected == 1 {
					for _, part := range []string{personID.String(), body.Error.RequestID, `"operation":"` + tc.operation + `"`, `"variant":"` + tc.variant + `"`, `"portrait_category":"` + tc.category + `"`, `"cause_origin":"apps/server/`} {
						if !strings.Contains(entry, part) {
							t.Fatalf("missing %s: %s", part, entry)
						}
					}
				}
				for _, secret := range []string{"private S3 message", "mystery private code", "private worker body", "private signing key", "private connection URL", "private-filename", "private-query", "private-service-token", "https://secret-presigned", "https://secret-validation-url", "private invalid content"} {
					if strings.Contains(entry, secret) || strings.Contains(rec.Body.String(), secret) {
						t.Fatalf("leaked %s", secret)
					}
				}
			})
		}
	}
}
