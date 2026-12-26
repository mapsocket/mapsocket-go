package mapsocket

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"time"
)

// TripsService is client.Trips. Create and Update also work with a publishable key (except for trips with stops or
// with ExternalProjectID and ExternalTaskID); the rest need a secret key.
type TripsService struct{ c *Client }

// TripCreateParams starts a trip. ExternalID and UserID are required; the destination tag and externalId go
// together.
type TripCreateParams struct {
	ExternalID                    string         `json:"externalId"`
	UserID                        string         `json:"userId"`
	Mode                          TravelMode     `json:"mode,omitempty"` // default car
	DestinationGeofenceTag        *string        `json:"destinationGeofenceTag,omitempty"`
	DestinationGeofenceExternalID *string        `json:"destinationGeofenceExternalId,omitempty"`
	ApproachingThreshold          *int           `json:"approachingThreshold,omitempty"` // ETA minutes, 1–120
	ScheduledArrivalAt            *time.Time     `json:"scheduledArrivalAt,omitempty"`
	Metadata                      map[string]any `json:"metadata,omitempty"`
	// ExternalProjectID and ExternalTaskID (secret key only; a publishable key gets 403 secret_key_required) are your
	// own project and task ids, 1–128 characters each: set both or neither. A project + task pair can have one active
	// trip: starting another user's trip for it while one is still active is a 409 task_taken (completed, canceled
	// and expired trips don't count). Trip events carry them.
	ExternalProjectID *string `json:"externalProjectId,omitempty"`
	ExternalTaskID    *string `json:"externalTaskId,omitempty"`
	// Stops (secret key; a publishable key gets 403 secret_key_required): 1–25 stops in order, instead of the
	// destination tag and externalId. The last stop is the destination.
	Stops []TripStopInput `json:"stops,omitempty"`
}

// TripStopInput is a stop of a new trip: a geofence (GeofenceTag and GeofenceExternalID) or a point (Location, with
// Radius in meters, 1–10,000, default 100). ExternalID (yours) and Metadata (up to 32 keys) are optional.
type TripStopInput struct {
	ExternalID         string         `json:"externalId,omitempty"`
	GeofenceTag        string         `json:"geofenceTag,omitempty"`
	GeofenceExternalID string         `json:"geofenceExternalId,omitempty"`
	Location           *Point         `json:"location,omitempty"`
	Radius             *float64       `json:"radius,omitempty"`
	Metadata           map[string]any `json:"metadata,omitempty"`
}

// TripUpdateParams changes a trip. Status is required.
type TripUpdateParams struct {
	Status                        TripStatus     `json:"status"`
	Mode                          TravelMode     `json:"mode,omitempty"`
	DestinationGeofenceTag        *string        `json:"destinationGeofenceTag,omitempty"`
	DestinationGeofenceExternalID *string        `json:"destinationGeofenceExternalId,omitempty"`
	ApproachingThreshold          *int           `json:"approachingThreshold,omitempty"`
	ScheduledArrivalAt            *time.Time     `json:"scheduledArrivalAt,omitempty"`
	Metadata                      map[string]any `json:"metadata,omitempty"`
	// ClearScheduledArrivalAt sends scheduledArrivalAt: null, removing the scheduled arrival.
	ClearScheduledArrivalAt bool `json:"-"`
}

// MarshalJSON sends scheduledArrivalAt: null when ClearScheduledArrivalAt is set.
func (p TripUpdateParams) MarshalJSON() ([]byte, error) {
	type plain TripUpdateParams
	if !p.ClearScheduledArrivalAt {
		return json.Marshal(plain(p))
	}
	return json.Marshal(struct {
		plain
		ScheduledArrivalAt *time.Time `json:"scheduledArrivalAt"`
	}{plain: plain(p)})
}

// TripResult is a trip and the events the change fired.
type TripResult struct {
	Trip   *Trip   `json:"trip"`
	Events []Event `json:"events"`
}

// TripListParams filters Trips.List. Zero values are not sent.
type TripListParams struct {
	Status                        []TripStatus
	UserID                        string
	ExternalID                    string
	DestinationGeofenceTag        string
	DestinationGeofenceExternalID string
	ExternalProjectID             string // only trips with your project id
	ExternalTaskID                string // only trips with your task id
	Delayed                       bool   // only trips behind their scheduled arrival
	CreatedAfter                  time.Time
	CreatedBefore                 time.Time
	Limit                         int // default 500, max 1000
}

// List returns trips: GET /v1/trips.
func (s *TripsService) List(ctx context.Context, params *TripListParams) ([]Trip, error) {
	q := query{}
	if p := params; p != nil {
		statuses := make([]string, len(p.Status))
		for i, st := range p.Status {
			statuses[i] = string(st)
		}
		q.list("status", statuses)
		q.str("userId", p.UserID)
		q.str("externalId", p.ExternalID)
		q.str("destinationGeofenceTag", p.DestinationGeofenceTag)
		q.str("destinationGeofenceExternalId", p.DestinationGeofenceExternalID)
		q.str("externalProjectId", p.ExternalProjectID)
		q.str("externalTaskId", p.ExternalTaskID)
		if p.Delayed {
			q.str("delayed", "true")
		}
		q.time("createdAfter", p.CreatedAfter)
		q.time("createdBefore", p.CreatedBefore)
		q.int("limit", p.Limit)
	}
	var out struct {
		Trips []Trip `json:"trips"`
	}
	if _, err := s.c.do(ctx, "GET", "/trips", url.Values(q), nil, &out); err != nil {
		return nil, err
	}
	return out.Trips, nil
}

// Create starts a trip: POST /v1/trips.
func (s *TripsService) Create(ctx context.Context, params *TripCreateParams) (*TripResult, error) {
	if params == nil {
		return nil, errors.New("mapsocket: Trips.Create needs params")
	}
	var out TripResult
	if _, err := s.c.do(ctx, "POST", "/trips", nil, params, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Get returns a trip by its id or externalId: GET /v1/trips/{id}.
func (s *TripsService) Get(ctx context.Context, id string) (*Trip, error) {
	var out struct {
		Trip *Trip `json:"trip"`
	}
	if _, err := s.c.do(ctx, "GET", "/trips/"+esc(id), nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Trip, nil
}

// Update changes a trip (its status, destination, …): PATCH /v1/trips/{id}.
func (s *TripsService) Update(ctx context.Context, id string, params *TripUpdateParams) (*TripResult, error) {
	if params == nil {
		return nil, errors.New("mapsocket: Trips.Update needs params")
	}
	var out TripResult
	if _, err := s.c.do(ctx, "PATCH", "/trips/"+esc(id), nil, params, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SkipStop marks a pending or approaching stop skipped (index from 0): POST /v1/trips/{id}/stops/{index}/skip.
// Skipping the current stop makes the next one current. The result has a user.updated_trip event with the stop in
// Data. 400 for the last stop (complete or cancel the trip instead), a stop already reached or skipped, an ended trip
// or a trip without stops; 404 for no such stop; 409 CodeTripChanged if the trip was restarted meanwhile. Secret
// key. It's retried only after 429 rate_limited.
func (s *TripsService) SkipStop(ctx context.Context, id string, index int) (*TripResult, error) {
	if index < 0 {
		return nil, errors.New("mapsocket: Trips.SkipStop needs an index of 0 or more")
	}
	var out TripResult
	if _, err := s.c.doUnsafe(ctx, "POST", "/trips/"+esc(id)+"/stops/"+strconv.Itoa(index)+"/skip", nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Delete removes a trip: DELETE /v1/trips/{id}.
func (s *TripsService) Delete(ctx context.Context, id string) error {
	_, err := s.c.do(ctx, "DELETE", "/trips/"+esc(id), nil, nil, nil)
	return err
}
