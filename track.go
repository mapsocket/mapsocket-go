package mapsocket

import (
	"context"
	"errors"
	"net/url"
	"time"
)

// BeaconSighting is a beacon a device saw, sent with a location. Use UUID/Major/Minor for iBeacon and
// UID/Instance for Eddystone.
type BeaconSighting struct {
	Type     BeaconType `json:"type"`
	UUID     string     `json:"uuid,omitempty"`
	Major    string     `json:"major,omitempty"`
	Minor    string     `json:"minor,omitempty"`
	UID      string     `json:"uid,omitempty"`
	Instance string     `json:"instance,omitempty"`
}

// TrackParams is one location update. UserID, Latitude and Longitude are required. Speed, Course, Emulator,
// Rooted and Webdriver are what the device reports; they only add to the user's fraud score. IP is the end user's
// IP address for the network signals (Tor, datacenter, IP country): send it from your server, where the connecting
// IP is your own. MapSocket keeps only facts derived from it, never the address. TimeZone is the device's IANA
// time zone (e.g. "Europe/Lisbon", at most 64 characters) for the time-zone signal. A name the API doesn't know
// is ignored (no signal); one over 64 characters is refused (400 invalid_input).
type TrackParams struct {
	UserID      string           `json:"userId"`
	Latitude    float64          `json:"latitude"`
	Longitude   float64          `json:"longitude"`
	Accuracy    *float64         `json:"accuracy,omitempty"` // meters
	DeviceID    *string          `json:"deviceId,omitempty"`
	Stopped     *bool            `json:"stopped,omitempty"`
	Foreground  *bool            `json:"foreground,omitempty"`
	Description *string          `json:"description,omitempty"`
	Metadata    map[string]any   `json:"metadata,omitempty"` // up to 32 keys
	DeviceType  DeviceType       `json:"deviceType,omitempty"`
	DeviceOS    *string          `json:"deviceOS,omitempty"`
	DeviceMake  *string          `json:"deviceMake,omitempty"`
	DeviceModel *string          `json:"deviceModel,omitempty"`
	Mocked      *bool            `json:"mocked,omitempty"`
	Speed       *float64         `json:"speed,omitempty"`     // m/s, as the device reports it
	Course      *float64         `json:"course,omitempty"`    // degrees from true north, as the device reports it
	Emulator    *bool            `json:"emulator,omitempty"`  // the app runs on an emulator or simulator
	Rooted      *bool            `json:"rooted,omitempty"`    // the device is rooted or jailbroken (best effort)
	Webdriver   *bool            `json:"webdriver,omitempty"` // the browser is driven by automation
	IP          *string          `json:"ip,omitempty"`        // the end user's IPv4 or IPv6 address
	TimeZone    *string          `json:"timeZone,omitempty"`  // the device's IANA time zone
	Beacons     []BeaconSighting `json:"beacons,omitempty"`   // up to 50
	RecordedAt  *time.Time       `json:"recordedAt,omitempty"`
	UpdatedAt   *time.Time       `json:"updatedAt,omitempty"`
}

// TrackResult is the user after the update, the events it fired, and where it is.
type TrackResult struct {
	User      *TrackedUser `json:"user"`
	Events    []Event      `json:"events"`
	Geofences []Geofence   `json:"geofences"`
	Place     *PlaceRef    `json:"place"`
	Country   *RegionRef   `json:"country"`
	State     *RegionRef   `json:"state"`
}

// Track sends a location: POST /v1/track. Works with publishable and secret keys.
func (c *Client) Track(ctx context.Context, params *TrackParams) (*TrackResult, error) {
	if params == nil {
		return nil, errors.New("mapsocket: Track needs params")
	}
	var out TrackResult
	if _, err := c.do(ctx, "POST", "/track", nil, params, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ContextResult is what is at a point.
type ContextResult struct {
	Geofences []Geofence `json:"geofences"`
	Place     *PlaceRef  `json:"place"`
	Country   *RegionRef `json:"country"`
	State     *RegionRef `json:"state"`
}

// Context returns the geofences, place, country and state at a point: GET /v1/context.
func (c *Client) Context(ctx context.Context, latitude, longitude float64) (*ContextResult, error) {
	var out ContextResult
	q := url.Values{"coordinates": {latLng(latitude, longitude)}}
	if _, err := c.do(ctx, "GET", "/context", q, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SearchPlacesParams searches places near a point. Latitude and Longitude are required; zero values of the
// rest are left to the API defaults.
type SearchPlacesParams struct {
	Latitude   float64
	Longitude  float64
	Radius     float64  // meters (default 1000, max 10,000)
	Chains     []string // chain slugs, e.g. "starbucks"
	Categories []string // e.g. "cafe", "restaurant"
	Limit      int      // default 10, max 100
}

// SearchPlaces returns places near a point, nearest first: GET /v1/search/places.
func (c *Client) SearchPlaces(ctx context.Context, params *SearchPlacesParams) ([]Place, error) {
	if params == nil {
		return nil, errors.New("mapsocket: SearchPlaces needs params")
	}
	q := query{"near": {latLng(params.Latitude, params.Longitude)}}
	q.float("radius", params.Radius)
	q.list("chains", params.Chains)
	q.list("categories", params.Categories)
	q.int("limit", params.Limit)
	var out struct {
		Places []Place `json:"places"`
	}
	if _, err := c.do(ctx, "GET", "/search/places", url.Values(q), nil, &out); err != nil {
		return nil, err
	}
	return out.Places, nil
}

// ElevationUnits is "m" or "ft".
type ElevationUnits string

// Elevation units.
const (
	Meters ElevationUnits = "m"
	Feet   ElevationUnits = "ft"
)

// ElevationParams asks for the elevation of 1 to 100 points.
type ElevationParams struct {
	Locations []LatLng
	Units     ElevationUnits // default meters
}

// ElevationPoint is one point's elevation. Elevation is nil where there is no data.
type ElevationPoint struct {
	Latitude  float64  `json:"latitude"`
	Longitude float64  `json:"longitude"`
	Elevation *float64 `json:"elevation"`
}

// ElevationResult holds elevations in the order asked.
type ElevationResult struct {
	Units      ElevationUnits   `json:"units"`
	Elevations []ElevationPoint `json:"elevations"`
}

// MaxElevationPoints is the most points one Elevation call takes.
const MaxElevationPoints = 100

// Elevation returns the elevation of up to 100 points: GET /v1/elevation.
func (c *Client) Elevation(ctx context.Context, params *ElevationParams) (*ElevationResult, error) {
	if params == nil || len(params.Locations) == 0 || len(params.Locations) > MaxElevationPoints {
		return nil, errors.New("mapsocket: Elevation takes 1 to 100 locations")
	}
	locs := ""
	for i, p := range params.Locations {
		if i > 0 {
			locs += "|"
		}
		locs += latLng(p.Latitude, p.Longitude)
	}
	q := query{"locations": {locs}}
	q.str("units", string(params.Units))
	var out ElevationResult
	if _, err := c.do(ctx, "GET", "/elevation", url.Values(q), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// LineString is a GeoJSON LineString. Coordinates are [longitude, latitude], as in GeoJSON.
type LineString struct {
	Type        string       `json:"type"`
	Coordinates [][2]float64 `json:"coordinates"`
}

// NewLineString returns a GeoJSON LineString through points.
func NewLineString(points ...LatLng) *LineString {
	coords := make([][2]float64, len(points))
	for i, p := range points {
		coords[i] = [2]float64{p.Longitude, p.Latitude}
	}
	return &LineString{Type: "LineString", Coordinates: coords}
}

// ElevationProfileParams is a line to sample: Line or Polyline, not both.
type ElevationProfileParams struct {
	// Line has 2–1,000 positions.
	Line *LineString
	// Polyline is a Google encoded polyline (2–1,000 points, at most 20,000 characters).
	Polyline string
	// Precision is the polyline's decimal places: 5 (the default when 0) or 6.
	Precision int
	// Samples is 2–100, default 100. Not with Spacing.
	Samples int
	// Spacing takes a sample every this many meters, plus one at the end (at most 100 samples). Not with Samples.
	Spacing float64
	// Units is for the elevations, min, max, ascent and descent; distances are always meters. Default meters.
	Units ElevationUnits
}

// ElevationProfilePoint is one sample. Elevation is nil where there is no data.
type ElevationProfilePoint struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	// Distance is meters from the start, along the line.
	Distance  float64  `json:"distance"`
	Elevation *float64 `json:"elevation"`
}

// ElevationProfile is the samples along a line and their totals. The totals are nil when no sample has data.
type ElevationProfile struct {
	Units ElevationUnits `json:"units"`
	// Length is the line's great-circle length in meters.
	Length       float64  `json:"length"`
	MinElevation *float64 `json:"minElevation"`
	MaxElevation *float64 `json:"maxElevation"`
	// Ascent and Descent count changes of 2 m or more between samples.
	Ascent     *float64                `json:"ascent"`
	Descent    *float64                `json:"descent"`
	Elevations []ElevationProfilePoint `json:"elevations"`
}

// ElevationProfile samples elevations evenly along a line: POST /v1/elevation/profile. One API call per request.
func (c *Client) ElevationProfile(ctx context.Context, params *ElevationProfileParams) (*ElevationProfile, error) {
	if params == nil || (params.Line == nil) == (params.Polyline == "") {
		return nil, errors.New("mapsocket: ElevationProfile takes either Line or Polyline")
	}
	if params.Samples != 0 && params.Spacing != 0 {
		return nil, errors.New("mapsocket: ElevationProfile takes Samples or Spacing, not both")
	}
	body := map[string]any{}
	if params.Line != nil {
		line := *params.Line
		if line.Type == "" {
			line.Type = "LineString"
		}
		body["line"] = line
	} else {
		body["polyline"] = params.Polyline
	}
	if params.Precision != 0 {
		body["precision"] = params.Precision
	}
	if params.Samples != 0 {
		body["samples"] = params.Samples
	}
	if params.Spacing != 0 {
		body["spacing"] = params.Spacing
	}
	if params.Units != "" {
		body["units"] = params.Units
	}
	var out ElevationProfile
	if _, err := c.do(ctx, "POST", "/elevation/profile", nil, body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
