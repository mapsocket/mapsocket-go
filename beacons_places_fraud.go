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

// FraudService is client.Fraud: score fixes, read users' fraud state and signals, block and unblock users.
// Needs a secret key, except Challenge and Attest (device attestation relay), which take either key.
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

// FraudCheckParams is a fix for Fraud.Check: the same fields as TrackParams, and UserID is optional (without it
// only the fix itself is scored). Convert a TrackParams with FraudCheckParams(trackParams).
type FraudCheckParams TrackParams

// MarshalJSON leaves userId out when UserID is empty.
func (p FraudCheckParams) MarshalJSON() ([]byte, error) {
	b, err := json.Marshal(TrackParams(p))
	if err != nil || p.UserID != "" {
		return b, err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	delete(m, "userId")
	return json.Marshal(m)
}

// FraudCheck is how a fix would score. Nothing is stored and the user doesn't change.
type FraudCheck struct {
	Passed            bool          `json:"passed"`
	Score             int           `json:"score"`
	Level             FraudLevel    `json:"level"`
	Signals           []FraudSignal `json:"signals"`
	FailureReasons    []string      `json:"failureReasons"`
	Blocked           bool          `json:"blocked"`
	Bypassed          bool          `json:"bypassed"`
	Mocked            bool          `json:"mocked"`
	Jumped            bool          `json:"jumped"`
	Inaccurate        bool          `json:"inaccurate"`
	CountryNotAllowed bool          `json:"countryNotAllowed"`
	// WouldSuppressEvents: a fraud rule would make this fix location-only (no geofence, place, region or
	// beacon events).
	WouldSuppressEvents bool `json:"wouldSuppressEvents"`
	// WouldBlock: a fraud rule would block the user with this fix.
	WouldBlock bool `json:"wouldBlock"`
	// Network is what the network signals learned about the IP, or nil.
	Network *FraudNetwork `json:"network,omitempty"`
	// Device is the device's attestation verdict, or nil.
	Device *FraudDevice `json:"device,omitempty"`
}

// FraudCheckResult is Fraud.Check's answer: the score and the country at the fix (nil if none).
type FraudCheckResult struct {
	Fraud   FraudCheck `json:"fraud"`
	Country *RegionRef `json:"country"`
}

// Check scores a fix the way Track would, without storing it or changing the user: POST /v1/fraud/check.
// With a UserID, the user's recent fixes and block state count. Paid plans; counts as an API call.
func (s *FraudService) Check(ctx context.Context, params *FraudCheckParams) (*FraudCheckResult, error) {
	if params == nil {
		return nil, errors.New("mapsocket: Fraud.Check needs params")
	}
	var out FraudCheckResult
	if _, err := s.c.do(ctx, "POST", "/fraud/check", nil, params, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// FraudUserResult is a user's current fraud state and their latest signals (up to 50, newest first).
type FraudUserResult struct {
	UserID  string              `json:"userId"`
	Fraud   UserFraud           `json:"fraud"`
	Signals []FraudSignalRecord `json:"signals"`
}

// GetUser returns a user's fraud state and latest signals: GET /v1/fraud/users/{userId}.
func (s *FraudService) GetUser(ctx context.Context, userID string) (*FraudUserResult, error) {
	var out FraudUserResult
	if _, err := s.c.do(ctx, "GET", "/fraud/users/"+esc(userID), nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// FraudSignalListParams filters Fraud.ListSignals. Zero values are not sent.
type FraudSignalListParams struct {
	UserID string
	Code   FraudSignalCode
	Since  time.Time // only signals from then on
	Before string    // a signal ID from the previous page: only older signals
	Limit  int       // 1 to 100, default 50
}

// ListSignals returns the fraud signals that fired, newest first: GET /v1/fraud/signals.
func (s *FraudService) ListSignals(ctx context.Context, params *FraudSignalListParams) ([]FraudSignalRecord, error) {
	q := query{}
	if p := params; p != nil {
		q.str("userId", p.UserID)
		q.str("code", string(p.Code))
		q.time("since", p.Since)
		q.str("before", p.Before)
		q.int("limit", p.Limit)
	}
	var out struct {
		Signals []FraudSignalRecord `json:"signals"`
	}
	if _, err := s.c.do(ctx, "GET", "/fraud/signals", url.Values(q), nil, &out); err != nil {
		return nil, err
	}
	return out.Signals, nil
}

// FraudChallengeParams names the device for Fraud.Challenge. All fields are required.
type FraudChallengeParams struct {
	Platform FraudPlatform `json:"platform"`
	UserID   string        `json:"userId"`
	DeviceID string        `json:"deviceId"`
}

// FraudChallenge is a single-use nonce for one attestation, bound to the project, user, device and platform.
type FraudChallenge struct {
	// Nonce is 43 URL-safe base64 characters. Android: the Play Integrity request's nonce. iOS: the client data.
	Nonce     string `json:"nonce"`
	ExpiresAt Time   `json:"expiresAt"` // five minutes after it was issued
}

// Challenge returns a single-use nonce, valid 5 minutes, for one attestation by this user's device:
// POST /v1/fraud/challenge. Paid plans; either key; not an API call. At most 10 a minute per device
// (429 rate_limited).
//
// Attestation normally runs inside the MapSocket mobile SDKs; Challenge and Attest are for relaying it through
// your server for your own app.
func (s *FraudService) Challenge(ctx context.Context, params *FraudChallengeParams) (*FraudChallenge, error) {
	if params == nil {
		return nil, errors.New("mapsocket: Fraud.Challenge needs params")
	}
	var out FraudChallenge
	if _, err := s.c.do(ctx, "POST", "/fraud/challenge", nil, params, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// FraudAttestParams is what the device produced with a Fraud.Challenge nonce. Platform, UserID, DeviceID and
// Nonce are required, then:
//   - Android: Token, from IntegrityManager.requestIntegrityToken (classic request).
//   - iOS, a key's first time: KeyID (from DCAppAttestService.generateKey) and Attestation (attestKey's object),
//     both base64.
//   - iOS, later: KeyID and Assertion (generateAssertion's object, base64).
//
// On iOS the clientDataHash is SHA-256 of the nonce's UTF-8 bytes.
type FraudAttestParams struct {
	Platform    FraudPlatform `json:"platform"`
	UserID      string        `json:"userId"`
	DeviceID    string        `json:"deviceId"`
	Nonce       string        `json:"nonce"`
	Token       *string       `json:"token,omitempty"`
	KeyID       *string       `json:"keyId,omitempty"`
	Attestation *string       `json:"attestation,omitempty"`
	Assertion   *string       `json:"assertion,omitempty"`
}

// FraudAttestResult is the verdict for the device.
type FraudAttestResult struct {
	Verdict   FraudVerdict `json:"verdict"`
	ExpiresAt *Time        `json:"expiresAt"` // when the verdict stops counting; nil for unknown
}

// Attest checks what the device produced with a Challenge nonce and stores its verdict, which the integrity
// signals then use: POST /v1/fraud/attest. Paid plans; either key; not an API call.
//
// Errors (as *Error): CodeAttestationOff, CodeAttestationNotConfigured or CodeAttestationKeyUnknown (409);
// CodeInvalidNonce (400; the nonce is used up either way, so get a new one) or CodeInvalidAttestation (400).
//
// Attest is retried only after 429 rate_limited, never after a network error or 5xx that may have reached the
// API: the nonce is single use, so the retry would only get CodeInvalidNonce in place of the verdict.
func (s *FraudService) Attest(ctx context.Context, params *FraudAttestParams) (*FraudAttestResult, error) {
	if params == nil {
		return nil, errors.New("mapsocket: Fraud.Attest needs params")
	}
	var out FraudAttestResult
	if _, err := s.c.doUnsafe(ctx, "POST", "/fraud/attest", nil, params, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
