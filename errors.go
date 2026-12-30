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
	CodeConflict        = "conflict"          // 409: the name is taken (Tilesets.Create)
	CodePayloadTooLarge = "payload_too_large" // 413, or refused by the SDK: an image over 200 MB (Georef.Upload)
	// Hosted datasets and tilesets.
	CodeDatasetInUse = "dataset_in_use" // 409: renaming or deleting a dataset a tileset uses
	// CodeHostedDatasetsUnavailable: 403 from every Datasets and Tilesets call while the account has no hosted
	// datasets.
	CodeHostedDatasetsUnavailable = "hosted_datasets_unavailable"
	CodeInvalidDataset            = "invalid_dataset"    // 400: a dataset's geometry type, columns or tiles
	CodeInvalidFeature            = "invalid_feature"    // 400: a feature or patch of a write; nothing was written
	CodeWriteConflict             = "write_conflict"     // 409: another call was writing the same features; retry it
	CodeInvalidFilter             = "invalid_filter"     // 400: a FeatureFilter's column, op or value
	CodeInvalidProperties         = "invalid_properties" // 400: Properties names a column the dataset doesn't have
	CodeFilterTooBroad            = "filter_too_broad"   // 400: a filtered read or count ran past 8 s
	// CodeReadsBusy: 503, too many filtered reads at once (one per project); retried after Retry-After.
	CodeReadsBusy      = "reads_busy"
	CodeInvalidTileset = "invalid_tileset" // 400
	CodeDashboardOnly  = "dashboard_only"  // 400: a tile source over your own database, managed in the dashboard
	// CodeWorkerUnavailable: 503 from Tilesets.Update, the change was saved but the tileset's worker couldn't take it
	// yet; Tilesets.Deploy applies it. Never retried. Also the Code of TilesetCreateResult.DeployError.
	CodeWorkerUnavailable = "worker_unavailable"
	// Pre-built tiles.
	CodeNotBuilt      = "not_built"       // 400 from Tilesets.Build: pre-built tiles are off for the tileset
	CodeNotRunning    = "not_running"     // 409 from Tilesets.Build: the tileset is paused or failed; Deploy it
	CodeBuildBackoff  = "build_backoff"   // 429 from Tilesets.Build: its last two builds failed; never retried
	CodeTileBuildsOff = "tile_builds_off" // 400: this server doesn't build tilesets
	// Georeferencer.
	CodeNotPublished = "not_published" // 404 from Georef.Download: publish the map first
	CodeBusy         = "busy"          // 503 from Georef.Upload: another upload to the project is still arriving
	// Isochrone refreshes.
	CodeNotIsochrone         = "not_isochrone"          // 409: only isochrones can be recomputed
	CodeGeofenceChanged      = "geofence_changed"       // 409: replaced or deleted while it was being computed
	CodeRefreshRunning       = "refresh_running"        // 409: another bulk refresh for the project is running
	CodeRoutingUnavailable   = "routing_unavailable"    // 502: the routing engine failed; the stored polygon stays
	CodeRoutingNotConfigured = "routing_not_configured" // 501
	// Trips with stops.
	CodeTripChanged = "trip_changed" // 409: the trip was restarted or deleted meanwhile; load it and retry
	// CodeTaskTaken: 409, another active trip (or another geofence) already has the ExternalProjectID +
	// ExternalTaskID pair.
	CodeTaskTaken = "task_taken"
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
