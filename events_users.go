package mapsocket

import (
	"context"
	"errors"
	"net/url"
	"time"
)

/* ---------- events ---------- */

// EventsService is client.Events. Needs a secret key.
type EventsService struct{ c *Client }

// EventListParams filters Events.List. Zero values are not sent.
type EventListParams struct {
	Types              []EventType
	UserID             string
	GeofenceTag        string
	GeofenceExternalID string
	// ExternalProjectID and ExternalTaskID: events at a geofence, or on a trip, with your project and/or task id.
	ExternalProjectID string
	ExternalTaskID    string
	// TripID: one trip's events, by its MapSocket id (Trip.ID, a UUID; not your ExternalID).
	TripID        string
	Verification  Verification
	CreatedAfter  time.Time
	CreatedBefore time.Time
	Limit         int // default 100, max 1000
}

// List returns events, newest first: GET /v1/events.
func (s *EventsService) List(ctx context.Context, params *EventListParams) ([]Event, error) {
	q := query{}
	if p := params; p != nil {
		types := make([]string, len(p.Types))
		for i, t := range p.Types {
			types[i] = string(t)
		}
		q.list("types", types)
		q.str("userId", p.UserID)
		q.str("geofenceTag", p.GeofenceTag)
		q.str("geofenceExternalId", p.GeofenceExternalID)
		q.str("externalProjectId", p.ExternalProjectID)
		q.str("externalTaskId", p.ExternalTaskID)
		q.str("tripId", p.TripID)
		q.str("verification", string(p.Verification))
		q.time("createdAfter", p.CreatedAfter)
		q.time("createdBefore", p.CreatedBefore)
		q.int("limit", p.Limit)
	}
	var out struct {
		Events []Event `json:"events"`
	}
	if _, err := s.c.do(ctx, "GET", "/events", url.Values(q), nil, &out); err != nil {
		return nil, err
	}
	return out.Events, nil
}

type eventEnvelope struct {
	Event *Event `json:"event"`
}

// Get returns one event: GET /v1/events/{id}.
func (s *EventsService) Get(ctx context.Context, id string) (*Event, error) {
	var out eventEnvelope
	if _, err := s.c.do(ctx, "GET", "/events/"+esc(id), nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Event, nil
}

// Delete removes an event: DELETE /v1/events/{id}.
func (s *EventsService) Delete(ctx context.Context, id string) error {
	_, err := s.c.do(ctx, "DELETE", "/events/"+esc(id), nil, nil, nil)
	return err
}

// Verify marks an event accepted, rejected or unverified: POST /v1/events/{id}/verification.
func (s *EventsService) Verify(ctx context.Context, id string, verification Verification) (*Event, error) {
	if verification == "" {
		return nil, errors.New("mapsocket: Events.Verify needs a verification")
	}
	body := map[string]Verification{"verification": verification}
	var out eventEnvelope
	if _, err := s.c.do(ctx, "POST", "/events/"+esc(id)+"/verification", nil, body, &out); err != nil {
		return nil, err
	}
	return out.Event, nil
}

/* ---------- users ---------- */

// UsersService is client.Users. Needs a secret key.
type UsersService struct{ c *Client }

// UserListParams filters Users.List. Zero values are not sent.
type UserListParams struct {
	Q             string // searches user ids and descriptions
	UpdatedAfter  time.Time
	UpdatedBefore time.Time
	Limit         int // default 100, max 1000
}

// List returns tracked users, most recently updated first: GET /v1/users.
func (s *UsersService) List(ctx context.Context, params *UserListParams) ([]TrackedUser, error) {
	q := query{}
	if p := params; p != nil {
		q.str("q", p.Q)
		q.time("updatedAfter", p.UpdatedAfter)
		q.time("updatedBefore", p.UpdatedBefore)
		q.int("limit", p.Limit)
	}
	var out struct {
		Users []TrackedUser `json:"users"`
	}
	if _, err := s.c.do(ctx, "GET", "/users", url.Values(q), nil, &out); err != nil {
		return nil, err
	}
	return out.Users, nil
}

// Get returns one tracked user by your userId: GET /v1/users/{userId}.
func (s *UsersService) Get(ctx context.Context, userID string) (*TrackedUser, error) {
	var out struct {
		User *TrackedUser `json:"user"`
	}
	if _, err := s.c.do(ctx, "GET", "/users/"+esc(userID), nil, nil, &out); err != nil {
		return nil, err
	}
	return out.User, nil
}

// Delete removes a tracked user: DELETE /v1/users/{userId}.
func (s *UsersService) Delete(ctx context.Context, userID string) error {
	_, err := s.c.do(ctx, "DELETE", "/users/"+esc(userID), nil, nil, nil)
	return err
}

// UserSearchParams searches users near a point. Latitude and Longitude are required.
type UserSearchParams struct {
	Latitude     float64
	Longitude    float64
	Radius       float64   // meters (default 1000, max 50,000)
	UpdatedAfter time.Time // default: the last 7 days
	Limit        int       // default 50, max 100
}

// Search returns users near a point, nearest first, each with Distance set: GET /v1/search/users.
func (s *UsersService) Search(ctx context.Context, params *UserSearchParams) ([]TrackedUser, error) {
	if params == nil {
		return nil, errors.New("mapsocket: Users.Search needs params")
	}
	q := query{"near": {latLng(params.Latitude, params.Longitude)}}
	q.float("radius", params.Radius)
	q.time("updatedAfter", params.UpdatedAfter)
	q.int("limit", params.Limit)
	var out struct {
		Users []TrackedUser `json:"users"`
	}
	if _, err := s.c.do(ctx, "GET", "/search/users", url.Values(q), nil, &out); err != nil {
		return nil, err
	}
	return out.Users, nil
}
