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
	// CodeInvalidResponse: the API answered something the SDK can't use, e.g. Datasets.EachFeature got the
	// same page twice.
	CodeInvalidResponse = "invalid_response"
	// Hosted datasets.
	CodeDatasetInUse = "dataset_in_use" // 409: renaming a dataset a tileset uses
	// Device attestation (Fraud.Challenge, Fraud.Attest).
	CodeAttestationOff           = "attestation_off"            // 409: attestation is off in the project's fraud settings
	CodeAttestationNotConfigured = "attestation_not_configured" // 409: the platform's app isn't set up
	CodeInvalidNonce             = "invalid_nonce"              // 400: unknown, used, expired or someone else's; used up either way
	CodeInvalidAttestation       = "invalid_attestation"        // 400: refused before any verdict; nothing stored
	CodeAttestationKeyUnknown    = "attestation_key_unknown"    // 409: an assertion for a key this device didn't attest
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
