package storage

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/url"

	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

// OperationError preserves the SDK cause and its first application origin.
// Operation is set by the storage adapter, never by a remote response.
type OperationError struct {
	Operation string
	Err       error
}

func (e *OperationError) Error() string { return "object storage " + e.Operation + " failed" }
func (e *OperationError) Unwrap() error { return e.Err }

// FailureDetails contains only allowlisted dependency metadata; unknown codes
// and transport details never become log values or public response text.
type FailureDetails struct {
	Operation, Code, Transport string
	Status                     int
	Missing                    bool
}

func ObjectFailureDetails(err error) FailureDetails {
	var failure *OperationError
	if !errors.As(err, &failure) {
		return FailureDetails{}
	}
	details := FailureDetails{Operation: failure.Operation, Code: "unknown", Transport: "unknown"}
	var response *smithyhttp.ResponseError
	if errors.As(err, &response) && response.Response != nil && response.HTTPStatusCode() >= 100 && response.HTTPStatusCode() <= 599 {
		details.Status = response.HTTPStatusCode()
	}
	var api smithy.APIError
	if errors.As(err, &api) {
		switch api.ErrorCode() {
		case "NoSuchKey", "NotFound", "AccessDenied", "InvalidAccessKeyId", "SignatureDoesNotMatch", "NoSuchBucket", "InternalError", "ServiceUnavailable", "SlowDown", "RequestTimeout", "InvalidRequest":
			details.Code = api.ErrorCode()
		}
	}
	// A 403 (even when described as missing) is ambiguous and never proves absence.
	// An explicit denial also takes precedence over an HTTP 404.
	details.Missing = (details.Operation == "head_object" || details.Operation == "get_object") && (details.Status == 0 || details.Status == 404) && details.Code != "AccessDenied" && details.Code != "NoSuchBucket" && (details.Code == "NoSuchKey" || details.Code == "NotFound")
	var netErr net.Error
	var urlErr *url.Error
	var unknownAuthority x509.UnknownAuthorityError
	var invalidCertificate x509.CertificateInvalidError
	var tlsHeader tls.RecordHeaderError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		details.Transport = "timeout"
	case errors.Is(err, context.Canceled):
		details.Transport = "canceled"
	case errors.As(err, &netErr) && netErr.Timeout():
		details.Transport = "timeout"
	case errors.As(err, &unknownAuthority) || errors.As(err, &invalidCertificate) || errors.As(err, &tlsHeader):
		details.Transport = "tls"
	case errors.As(err, &urlErr):
		details.Transport = "network"
	case errors.As(err, &netErr):
		details.Transport = "network"
	}
	if details.Transport != "unknown" {
		// A contradictory timeout/transport error cannot establish absence.
		details.Missing = false
	}
	return details
}
