package mapsocket

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"
)

/* ---------- beacons ---------- */

// BeaconsService is client.Beacons. Needs a secret key.
type BeaconsService struct{ c *Client }

// BeaconParams creates or replaces a beacon. iBeacon: UUID, Major, Minor. Eddystone: UID (20 hex chars) and
// Instance (12 hex chars). Tag and ExternalID are required for Create; Upsert takes them from its arguments.
type BeaconParams struct {
	Type        BeaconType     `json:"type"`
	Tag         string         `json:"tag,omitempty"`
	ExternalID  string         `json:"externalId,omitempty"`
	UUID        string         `json:"uuid,omitempty"`
	Major       string         `json:"major,omitempty"`
	Minor       string         `json:"minor,omitempty"`
	UID         string         `json:"uid,omitempty"`
	Instance    string         `json:"instance,omitempty"`
	Description *string        `json:"description,omitempty"`
	Metadata    map[string]any `json:"metadata,omitempty"`
	Enabled     *bool          `json:"enabled,omitempty"`
	Location    *Point         `json:"location,omitempty"`
}

// BeaconListParams filters Beacons.List. Zero values are not sent.
type BeaconListParams struct {
	Tag        string
	ExternalID string
	Limit      int // default 100, max 1000
}

type beaconEnvelope struct {
	Beacon *Beacon `json:"beacon"`
}

// List returns beacons, newest first: GET /v1/beacons.
func (s *BeaconsService) List(ctx context.Context, params *BeaconListParams) ([]Beacon, error) {
	q := query{}
	if p := params; p != nil {
		q.str("tag", p.Tag)
		q.str("externalId", p.ExternalID)
		q.int("limit", p.Limit)
	}
	var out struct {
		Beacons []Beacon `json:"beacons"`
	}
	if _, err := s.c.do(ctx, "GET", "/beacons", url.Values(q), nil, &out); err != nil {
		return nil, err
	}
	return out.Beacons, nil
}

// Create makes a beacon, or replaces the one with the same tag and externalId: POST /v1/beacons.
func (s *BeaconsService) Create(ctx context.Context, params *BeaconParams) (*Beacon, error) {
	if params == nil {
		return nil, errors.New("mapsocket: Beacons.Create needs params")
	}
	var out beaconEnvelope
	if _, err := s.c.do(ctx, "POST", "/beacons", nil, params, &out); err != nil {
		return nil, err
	}
	return out.Beacon, nil
}

// Get returns one beacon: GET /v1/beacons/{tag}/{externalId}.
func (s *BeaconsService) Get(ctx context.Context, tag, externalID string) (*Beacon, error) {
	var out beaconEnvelope
	if _, err := s.c.do(ctx, "GET", beaconPath(tag, externalID), nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Beacon, nil
}

// Upsert creates or replaces the beacon with this tag and externalId: PUT /v1/beacons/{tag}/{externalId}.
// created is true when it was new.
func (s *BeaconsService) Upsert(ctx context.Context, tag, externalID string, params *BeaconParams) (beacon *Beacon, created bool, err error) {
	if params == nil {
		return nil, false, errors.New("mapsocket: Beacons.Upsert needs params")
	}
	body := *params
	body.Tag, body.ExternalID = tag, externalID
	var out beaconEnvelope
	status, err := s.c.do(ctx, "PUT", beaconPath(tag, externalID), nil, &body, &out)
	if err != nil {
		return nil, false, err
	}
	return out.Beacon, status == http.StatusCreated, nil
}

// Delete removes a beacon: DELETE /v1/beacons/{tag}/{externalId}.
func (s *BeaconsService) Delete(ctx context.Context, tag, externalID string) error {
	_, err := s.c.do(ctx, "DELETE", beaconPath(tag, externalID), nil, nil, nil)
	return err
}

func beaconPath(tag, externalID string) string {
	return "/beacons/" + esc(tag) + "/" + esc(externalID)
}

/* ---------- places ---------- */

// PlacesService is client.Places: your own (custom) places. Needs a secret key. To search all places near a
// point use client.SearchPlaces.
type PlacesService struct{ c *Client }

// PlaceParams creates a custom place. Name and Geometry (Point, Polygon or MultiPolygon) are required.
type PlaceParams struct {
	Name       string         `json:"name"`
	Geometry   any            `json:"geometry"` // *Point or *Geometry
	Categories []string       `json:"categories,omitempty"`
	Chain      *Chain         `json:"chain,omitempty"`
	ExternalID *string        `json:"externalId,omitempty"`
	Metadata   map[string]any `json:"metadata,omitempty"`
}

// List returns your custom places, most recently updated first: GET /v1/places. limit 0 uses the API
// default (100, max 1000).
func (s *PlacesService) List(ctx context.Context, limit int) ([]Place, error) {
	q := query{}
	q.int("limit", limit)
	var out struct {
		Places []Place `json:"places"`
	}
	if _, err := s.c.do(ctx, "GET", "/places", url.Values(q), nil, &out); err != nil {
		return nil, err
	}
	return out.Places, nil
}

// Create makes a custom place: POST /v1/places.
func (s *PlacesService) Create(ctx context.Context, params *PlaceParams) (*Place, error) {
	if params == nil || params.Geometry == nil {
		return nil, errors.New("mapsocket: Places.Create needs a name and a geometry")
	}
	var out struct {
		Place *Place `json:"place"`
	}
	if _, err := s.c.do(ctx, "POST", "/places", nil, params, &out); err != nil {
		return nil, err
	}
	return out.Place, nil
}

// Delete removes a custom place by its id or externalId: DELETE /v1/places/{id}.
func (s *PlacesService) Delete(ctx context.Context, id string) error {
	_, err := s.c.do(ctx, "DELETE", "/places/"+esc(id), nil, nil, nil)
	return err
}

/* ---------- fraud ---------- */

// FraudService is client.Fraud. Needs a secret key.
type FraudService struct{ c *Client }

// FraudBlock blocks one user. Duration 0 blocks until unblocked.
type FraudBlock struct {
	UserID      string
	Duration    time.Duration
	Description *string
}

// MarshalJSON sends Duration as durationMs.
func (b FraudBlock) MarshalJSON() ([]byte, error) {
	out := struct {
		UserID      string  `json:"userId"`
		DurationMs  int64   `json:"durationMs,omitempty"`
		Description *string `json:"description,omitempty"`
	}{UserID: b.UserID, DurationMs: b.Duration.Milliseconds(), Description: b.Description}
	return json.Marshal(out)
}

// Block blocks 1 to 500 users from triggering events and returns how many were blocked:
// POST /v1/fraud/block.
func (s *FraudService) Block(ctx context.Context, blocks ...FraudBlock) (int, error) {
	if len(blocks) == 0 {
		return 0, errors.New("mapsocket: Fraud.Block needs at least one user")
	}
	var out struct {
		Blocked int `json:"blocked"`
	}
	if _, err := s.c.do(ctx, "POST", "/fraud/block", nil, map[string]any{"items": blocks}, &out); err != nil {
		return 0, err
	}
	return out.Blocked, nil
}

// Unblock unblocks 1 to 500 users and returns how many were unblocked: POST /v1/fraud/unblock.
func (s *FraudService) Unblock(ctx context.Context, userIDs ...string) (int, error) {
	if len(userIDs) == 0 {
		return 0, errors.New("mapsocket: Fraud.Unblock needs at least one user")
	}
	items := make([]map[string]string, len(userIDs))
	for i, id := range userIDs {
		items[i] = map[string]string{"userId": id}
	}
	var out struct {
		Unblocked int `json:"unblocked"`
	}
	if _, err := s.c.do(ctx, "POST", "/fraud/unblock", nil, map[string]any{"items": items}, &out); err != nil {
		return 0, err
	}
	return out.Unblocked, nil
}
