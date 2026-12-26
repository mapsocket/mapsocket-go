package mapsocket

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"
)

// GeofencesService is client.Geofences. List, Create, Get, Upsert, Delete, Import and ListUsers need a secret
// key; Search, Check and CheckOne also work with a publishable key.
type GeofencesService struct{ c *Client }

// GeofenceParams creates or replaces a geofence. Type picks the shape:
//   - GeofenceCircle: Center (or Address) and Radius
//   - GeofencePolygon: Geometry (Polygon or MultiPolygon)
//   - GeofenceIsochrone: Center (or Address), Minutes and optionally Mode
//
// Tag and ExternalID are required for Create; Upsert takes them from its arguments.
type GeofenceParams struct {
	Type       GeofenceType `json:"type"`
	Tag        string       `json:"tag,omitempty"`
	ExternalID string       `json:"externalId,omitempty"`

	Center   *Point     `json:"center,omitempty"`
	Address  *string    `json:"address,omitempty"`
	Radius   *float64   `json:"radius,omitempty"` // meters, 10–100,000
	Geometry *Geometry  `json:"geometry,omitempty"`
	Minutes  *int       `json:"minutes,omitempty"` // isochrone travel time, 1–60
	Mode     TravelMode `json:"mode,omitempty"`

	Description           *string                `json:"description,omitempty"`
	Metadata              map[string]any         `json:"metadata,omitempty"` // up to 16 keys; string, number or bool values
	Enabled               *bool                  `json:"enabled,omitempty"`
	DwellThresholdMinutes *int                   `json:"dwellThresholdMinutes,omitempty"`
	UserIDs               []string               `json:"userIds,omitempty"`
	IP                    []string               `json:"ip,omitempty"`
	StopDetection         *bool                  `json:"stopDetection,omitempty"`
	OperatingHours        map[string][][2]string `json:"operatingHours,omitempty"` // {"mon": {{"09:00","17:00"}}}
	Timezone              *string                `json:"timezone,omitempty"`
	DisableAfter          *time.Time             `json:"disableAfter,omitempty"`
	DeleteAfter           *time.Time             `json:"deleteAfter,omitempty"`
	// ExternalProjectID and ExternalTaskID are your own project and task ids, 1–128 characters each: set both or
	// neither (nil sends neither, so Upsert clears them). Each pair can have one geofence: a pair another geofence
	// has is a 409 task_taken. Events and users carry them in their GeofenceRef.
	ExternalProjectID *string `json:"externalProjectId,omitempty"`
	ExternalTaskID    *string `json:"externalTaskId,omitempty"`
}

// GeofenceListParams filters Geofences.List. Zero values are not sent.
type GeofenceListParams struct {
	Tag        string
	ExternalID string
	// ExternalProjectID and ExternalTaskID: only geofences with your project and/or task id. Both together find the
	// one geofence for a task.
	ExternalProjectID string
	ExternalTaskID    string
	Q                 string            // searches descriptions and ids
	Metadata          map[string]string // metadata[key]=value filters
	CreatedAfter      time.Time
	CreatedBefore     time.Time
	UpdatedAfter      time.Time
	UpdatedBefore     time.Time
	Limit             int // default 100, max 1000
}

// List returns geofences: GET /v1/geofences.
func (s *GeofencesService) List(ctx context.Context, params *GeofenceListParams) ([]Geofence, error) {
	q := query{}
	if p := params; p != nil {
		q.str("tag", p.Tag)
		q.str("externalId", p.ExternalID)
		q.str("externalProjectId", p.ExternalProjectID)
		q.str("externalTaskId", p.ExternalTaskID)
		q.str("q", p.Q)
		for k, v := range p.Metadata {
			q.str("metadata["+k+"]", v)
		}
		q.time("createdAfter", p.CreatedAfter)
		q.time("createdBefore", p.CreatedBefore)
		q.time("updatedAfter", p.UpdatedAfter)
		q.time("updatedBefore", p.UpdatedBefore)
		q.int("limit", p.Limit)
	}
	var out struct {
		Geofences []Geofence `json:"geofences"`
	}
	if _, err := s.c.do(ctx, "GET", "/geofences", url.Values(q), nil, &out); err != nil {
		return nil, err
	}
	return out.Geofences, nil
}

type geofenceEnvelope struct {
	Geofence *Geofence `json:"geofence"`
}

// Create makes a geofence: POST /v1/geofences.
func (s *GeofencesService) Create(ctx context.Context, params *GeofenceParams) (*Geofence, error) {
	if params == nil {
		return nil, errors.New("mapsocket: Geofences.Create needs params")
	}
	var out geofenceEnvelope
	if _, err := s.c.do(ctx, "POST", "/geofences", nil, params, &out); err != nil {
		return nil, err
	}
	return out.Geofence, nil
}

// Get returns one geofence: GET /v1/geofences/{tag}/{externalId}.
func (s *GeofencesService) Get(ctx context.Context, tag, externalID string) (*Geofence, error) {
	var out geofenceEnvelope
	if _, err := s.c.do(ctx, "GET", geofencePath(tag, externalID), nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Geofence, nil
}

// Upsert creates or replaces the geofence with this tag and externalId: PUT /v1/geofences/{tag}/{externalId}.
// Fields left out take their defaults (it replaces, it does not merge). created is true when it was new.
func (s *GeofencesService) Upsert(ctx context.Context, tag, externalID string, params *GeofenceParams) (geofence *Geofence, created bool, err error) {
	if params == nil {
		return nil, false, errors.New("mapsocket: Geofences.Upsert needs params")
	}
	body := *params
	body.Tag, body.ExternalID = tag, externalID
	var out geofenceEnvelope
	status, err := s.c.do(ctx, "PUT", geofencePath(tag, externalID), nil, &body, &out)
	if err != nil {
		return nil, false, err
	}
	return out.Geofence, status == http.StatusCreated, nil
}

// Delete removes a geofence: DELETE /v1/geofences/{tag}/{externalId}.
func (s *GeofencesService) Delete(ctx context.Context, tag, externalID string) error {
	_, err := s.c.do(ctx, "DELETE", geofencePath(tag, externalID), nil, nil, nil)
	return err
}

// Feature is a GeoJSON Feature for Import.
type Feature struct {
	Type       string         `json:"type"` // "Feature"
	Geometry   any            `json:"geometry"`
	Properties map[string]any `json:"properties,omitempty"`
}

// FeatureCollection is a GeoJSON FeatureCollection for Import.
type FeatureCollection struct {
	Type     string    `json:"type"` // "FeatureCollection"
	Features []Feature `json:"features"`
}

// GeofenceImportParams imports up to 10,000 GeoJSON features as polygon geofences. FeatureCollection may be
// a FeatureCollection, a *FeatureCollection, or json.RawMessage holding one.
type GeofenceImportParams struct {
	FeatureCollection   any     `json:"featureCollection"`
	Tag                 *string `json:"tag,omitempty"`                 // tag for every feature
	TagProperty         *string `json:"tagProperty,omitempty"`         // or: the property holding each feature's tag
	ExternalIDProperty  *string `json:"externalIdProperty,omitempty"`  // default "id"
	DescriptionProperty *string `json:"descriptionProperty,omitempty"` // default "name"
}

// ImportResult counts what an import did.
type ImportResult struct {
	Imported int `json:"imported"`
	Created  int `json:"created"`
	Updated  int `json:"updated"`
}

// Import creates or updates geofences from GeoJSON: POST /v1/geofences/import.
func (s *GeofencesService) Import(ctx context.Context, params *GeofenceImportParams) (*ImportResult, error) {
	if params == nil || params.FeatureCollection == nil {
		return nil, errors.New("mapsocket: Geofences.Import needs a FeatureCollection")
	}
	var out ImportResult
	if _, err := s.c.do(ctx, "POST", "/geofences/import", nil, params, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GeofenceSearchParams searches geofences near a point. Latitude and Longitude are required.
type GeofenceSearchParams struct {
	Latitude  float64
	Longitude float64
	Radius    float64 // meters (default 1000)
	Tags      []string
	Limit     int // default 50
}

// Search returns geofences near a point, nearest first, each with Distance set: GET /v1/search/geofences.
func (s *GeofencesService) Search(ctx context.Context, params *GeofenceSearchParams) ([]Geofence, error) {
	if params == nil {
		return nil, errors.New("mapsocket: Geofences.Search needs params")
	}
	q := query{"near": {latLng(params.Latitude, params.Longitude)}}
	q.float("radius", params.Radius)
	q.list("tags", params.Tags)
	q.int("limit", params.Limit)
	var out struct {
		Geofences []Geofence `json:"geofences"`
	}
	if _, err := s.c.do(ctx, "GET", "/search/geofences", url.Values(q), nil, &out); err != nil {
		return nil, err
	}
	return out.Geofences, nil
}

// CheckPoint is one point to check. ID is echoed back.
type CheckPoint struct {
	ID        string  `json:"id,omitempty"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

// GeofenceCheckParams checks up to 1,000 points against your geofences.
type GeofenceCheckParams struct {
	Points []CheckPoint `json:"points"`
	Tag    string       `json:"tag,omitempty"` // only geofences with this tag
}

// PointCheckResult says which geofences a point is in.
type PointCheckResult struct {
	ID        *string       `json:"id,omitempty"`
	Latitude  float64       `json:"latitude"`
	Longitude float64       `json:"longitude"`
	Inside    bool          `json:"inside"`
	Geofences []GeofenceRef `json:"geofences"`
}

// Check tests points against your geofences without tracking anyone: POST /v1/geofences/check.
func (s *GeofencesService) Check(ctx context.Context, params *GeofenceCheckParams) ([]PointCheckResult, error) {
	if params == nil || len(params.Points) == 0 {
		return nil, errors.New("mapsocket: Geofences.Check needs at least one point")
	}
	var out struct {
		Results []PointCheckResult `json:"results"`
	}
	if _, err := s.c.do(ctx, "POST", "/geofences/check", nil, params, &out); err != nil {
		return nil, err
	}
	return out.Results, nil
}

// GeofenceCheckResult says whether a point is inside one geofence. Geofence has what the batch check's GeofenceRef
// has: ID, Tag, ExternalID, Description, and ExternalProjectID / ExternalTaskID only when the geofence has them.
type GeofenceCheckResult struct {
	Inside   bool      `json:"inside"`
	Distance float64   `json:"distance"` // meters to the edge
	Geofence *Geofence `json:"geofence"`
}

// CheckOne tests whether a point is inside one geofence: GET /v1/geofences/{tag}/{externalId}/check.
func (s *GeofencesService) CheckOne(ctx context.Context, tag, externalID string, latitude, longitude float64) (*GeofenceCheckResult, error) {
	q := url.Values{"coordinates": {latLng(latitude, longitude)}}
	var out GeofenceCheckResult
	if _, err := s.c.do(ctx, "GET", geofencePath(tag, externalID)+"/check", q, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListUsers returns the users inside a geofence now: GET /v1/geofences/{tag}/{externalId}/users.
// limit 0 uses the API default (100, max 1000).
func (s *GeofencesService) ListUsers(ctx context.Context, tag, externalID string, limit int) ([]TrackedUser, error) {
	q := query{}
	q.int("limit", limit)
	var out struct {
		Users []TrackedUser `json:"users"`
	}
	if _, err := s.c.do(ctx, "GET", geofencePath(tag, externalID)+"/users", url.Values(q), nil, &out); err != nil {
		return nil, err
	}
	return out.Users, nil
}

func geofencePath(tag, externalID string) string {
	return "/geofences/" + esc(tag) + "/" + esc(externalID)
}

// Refresh recomputes an isochrone from its stored center, minutes and mode: POST
// /v1/geofences/{tag}/{externalId}/refresh. Only Geometry, IsochroneComputedAt and UpdatedAt change; no events are
// sent (each user's next Track is compared with the new area). One API call, and one of the project's 1,000
// recomputes an hour.
//
// Errors: 409 CodeNotIsochrone for circles and polygons, 409 CodeGeofenceChanged if it was replaced meanwhile, 502
// CodeRoutingUnavailable (the old polygon stays), 501 CodeRoutingNotConfigured, 429 rate_limited with RetryAfter past
// the hourly allowance.
//
// It's retried only after 429 rate_limited: each attempt that reaches the routing engine is charged, and one that
// timed out may still have recomputed it. Each attempt waits at least 30 seconds (or the client's timeout, if it's
// longer), since the routing engine may take up to 15.
func (s *GeofencesService) Refresh(ctx context.Context, tag, externalID string) (*Geofence, error) {
	var out struct {
		Geofence *Geofence `json:"geofence"`
	}
	_, err := s.c.run(ctx, &request{
		method:  "POST",
		path:    geofencePath(tag, externalID) + "/refresh",
		timeout: s.c.atLeast(0, refreshTimeout),
		unsafe:  true,
	}, &out)
	if err != nil {
		return nil, err
	}
	return out.Geofence, nil
}

const (
	// refreshTimeout is the least each Refresh attempt waits.
	refreshTimeout = 30 * time.Second
	// refreshIsochronesTimeout is the least each RefreshIsochrones attempt waits: the API works for up to 20 seconds,
	// then finishes the isochrone it's on (up to 15 more).
	refreshIsochronesTimeout = 60 * time.Second
)

// RefreshIsochronesParams picks the isochrones RefreshIsochrones recomputes. Zero values are not sent; nil params
// take every isochrone, a page at a time.
type RefreshIsochronesParams struct {
	Tag string
	// After is the previous page's Next.
	After string
	// ComputedBefore takes only polygons computed before it (or never recorded).
	ComputedBefore time.Time
	// Limit is 1–25, default 25.
	Limit int
	// Timeout bounds the attempt. Default the client's timeout or 60 seconds, whichever is longer.
	Timeout time.Duration
}

// RefreshStopReason is why RefreshIsochrones stopped early.
type RefreshStopReason string

const (
	// RefreshStoppedRateLimited: the key's rate limit or the project's 1,000 recomputes an hour ran out.
	RefreshStoppedRateLimited RefreshStopReason = "rate_limited"
	// RefreshStoppedRoutingUnavailable: 3 failures in a row.
	RefreshStoppedRoutingUnavailable RefreshStopReason = "routing_unavailable"
	// RefreshStoppedTimeLimit: the call ran for 20 seconds.
	RefreshStoppedTimeLimit RefreshStopReason = "time_limit"
)

// RefreshedIsochrone is an isochrone RefreshIsochrones recomputed.
type RefreshedIsochrone struct {
	ID                  string `json:"id"`
	Tag                 string `json:"tag"`
	ExternalID          string `json:"externalId"`
	IsochroneComputedAt Time   `json:"isochroneComputedAt"`
}

// FailedIsochrone is an isochrone RefreshIsochrones couldn't recompute. It keeps its old polygon.
type FailedIsochrone struct {
	ID         string      `json:"id"`
	Tag        string      `json:"tag"`
	ExternalID string      `json:"externalId"`
	Error      ErrorDetail `json:"error"`
}

// RefreshIsochronesResult is one page of a bulk refresh.
type RefreshIsochronesResult struct {
	Refreshed []RefreshedIsochrone `json:"refreshed"`
	Failed    []FailedIsochrone    `json:"failed"`
	// Next goes in RefreshIsochronesParams.After for the next page; "" when there's nothing after this one.
	Next string `json:"next"`
	// Stopped says why the call stopped early; "" if it didn't.
	Stopped RefreshStopReason `json:"stopped"`
}

// RefreshIsochrones recomputes up to Limit isochrones, one after another, in id order after After:
// POST /v1/geofences/refresh-isochrones. Each is an API call and one of the project's hourly 1,000. 409
// CodeRefreshRunning while another bulk call for the project runs.
//
// It's retried only after 429 rate_limited, never after a network error or 5xx: the first attempt may have
// recomputed, and been charged for, isochrones.
func (s *GeofencesService) RefreshIsochrones(ctx context.Context, params *RefreshIsochronesParams) (*RefreshIsochronesResult, error) {
	body := map[string]any{}
	var timeout time.Duration
	if p := params; p != nil {
		timeout = p.Timeout
		if p.Tag != "" {
			body["tag"] = p.Tag
		}
		if p.After != "" {
			body["after"] = p.After
		}
		if !p.ComputedBefore.IsZero() {
			body["computedBefore"] = formatTime(p.ComputedBefore)
		}
		if p.Limit > 0 {
			body["limit"] = p.Limit
		}
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	var out RefreshIsochronesResult
	_, err = s.c.run(ctx, &request{
		method:      "POST",
		path:        "/geofences/refresh-isochrones",
		payload:     payload,
		contentType: "application/json",
		timeout:     s.c.atLeast(timeout, refreshIsochronesTimeout),
		unsafe:      true,
	}, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}
