package mapsocket

import (
	"fmt"
	"time"
)

// Error codes the API returns in { "error": { "code" } }, plus CodeNetworkError for transport failures.
// The list is not exhaustive: compare Error.Code with these, and expect others.
const (
	CodeInvalidRequest       = "invalid_request"
	CodeInvalidInput         = "invalid_input"
	CodeBadRequest           = "bad_request"
	CodeInvalidKey           = "invalid_key"
	CodePlanLimit            = "plan_limit"
	CodeSecretKeyRequired    = "secret_key_required"
	CodeOriginNotAllowed     = "origin_not_allowed"
	CodeNotFound             = "not_found"
	CodeRateLimited          = "rate_limited"
	CodeMonthlyQuotaExceeded = "monthly_quota_exceeded"
	// CodeNetworkError marks a request that got no HTTP response (connection failure, timeout of one
	// attempt). Status is 0 and Unwrap returns the underlying error.
	CodeNetworkError = "network_error"
)

// Error is the one error type the SDK returns for failed API calls. Use errors.As to get it:
//
//	var apiErr *mapsocket.Error
//	if errors.As(err, &apiErr) && apiErr.Status == 404 { … }
//
// A cancelled or expired context is returned as the context's own error, not as *Error.
type Error struct {
	// Status is the HTTP status, or 0 for a network error.
	Status int
	// Code is the API's machine-readable code, e.g. "rate_limited". It may be empty for a non-JSON response.
	Code string
	// Message is the API's human-readable message.
	Message string
	// RetryAfter is the server's Retry-After, or 0 when it sent none.
	RetryAfter time.Duration

	err error
}

func (e *Error) Error() string {
	if e.Status == 0 {
		return fmt.Sprintf("mapsocket: %s: %s", e.Code, e.Message)
	}
	if e.Code == "" {
		return fmt.Sprintf("mapsocket: %d: %s", e.Status, e.Message)
	}
	return fmt.Sprintf("mapsocket: %d %s: %s", e.Status, e.Code, e.Message)
}

// Unwrap returns the underlying transport error of a network error.
func (e *Error) Unwrap() error { return e.err }
