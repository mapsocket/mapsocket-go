package mapsocket

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"time"
)

// TripsService is client.Trips. Create and Update also work with a publishable key; the rest need a secret key.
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
	ExternalProjectID             *string        `json:"externalProjectId,omitempty"`
	ExternalTaskID                *string        `json:"externalTaskId,omitempty"`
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
	Delayed                       bool // only trips behind their scheduled arrival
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

// Delete removes a trip: DELETE /v1/trips/{id}.
func (s *TripsService) Delete(ctx context.Context, id string) error {
	_, err := s.c.do(ctx, "DELETE", "/trips/"+esc(id), nil, nil, nil)
	return err
}
