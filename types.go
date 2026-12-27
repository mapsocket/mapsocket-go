package mapsocket

import (
	"bytes"
	"encoding/json"
	"time"
)

/* ---------- time ---------- */

// Time is a timestamp in an API response. It embeds time.Time, so t.Format, t.Before, t.IsZero etc. work
// directly. It decodes RFC 3339 strings and treats null, "" and unreadable values as the zero time instead of
// failing the whole response.
type Time struct{ time.Time }

// UnmarshalJSON implements json.Unmarshaler.
func (t *Time) UnmarshalJSON(b []byte) error {
	t.Time = time.Time{}
	if bytes.Equal(b, []byte("null")) {
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return nil
	}
	if v, err := time.Parse(time.RFC3339Nano, s); err == nil {
		t.Time = v
	}
	return nil
}

// MarshalJSON implements json.Marshaler; the zero time encodes as null.
func (t Time) MarshalJSON() ([]byte, error) {
	if t.IsZero() {
		return []byte("null"), nil
	}
	return json.Marshal(t.Time.UTC().Format(time.RFC3339Nano))
}

/* ---------- geometry ---------- */

// LatLng is a coordinate pair.
type LatLng struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

// Point is a GeoJSON Point. Coordinates are [longitude, latitude], as in GeoJSON.
type Point struct {
	Type        string     `json:"type"`
	Coordinates [2]float64 `json:"coordinates"`
}

// NewPoint returns a GeoJSON Point at latitude, longitude.
func NewPoint(latitude, longitude float64) *Point {
	return &Point{Type: "Point", Coordinates: [2]float64{longitude, latitude}}
}

// Latitude returns the point's latitude.
func (p Point) Latitude() float64 { return p.Coordinates[1] }

// Longitude returns the point's longitude.
func (p Point) Longitude() float64 { return p.Coordinates[0] }

// Geometry is any GeoJSON geometry (Point, Polygon, MultiPolygon). Coordinates are kept as raw JSON; use
// NewPolygon / NewMultiPolygon to build one.
type Geometry struct {
	Type        string          `json:"type"`
	Coordinates json.RawMessage `json:"coordinates"`
}

// NewPolygon returns a GeoJSON Polygon. Each ring is a closed list of [longitude, latitude] positions; the
// first ring is the outer boundary, the rest are holes.
func NewPolygon(rings ...[][2]float64) *Geometry {
	return newGeometry("Polygon", rings)
}

// NewMultiPolygon returns a GeoJSON MultiPolygon from polygons given as rings of [longitude, latitude].
func NewMultiPolygon(polygons ...[][][2]float64) *Geometry {
	return newGeometry("MultiPolygon", polygons)
}

func newGeometry(kind string, coords any) *Geometry {
	b, _ := json.Marshal(coords) // slices of float arrays always encode
	return &Geometry{Type: kind, Coordinates: b}
}

/* ---------- enums (string types that accept unknown values) ---------- */

// EventType is a geofencing event type. Unknown values from newer API versions decode as-is.
type EventType string

// Event types.
const (
	EventUserEnteredGeofence               EventType = "user.entered_geofence"
	EventUserExitedGeofence                EventType = "user.exited_geofence"
	EventUserDwelledInGeofence             EventType = "user.dwelled_in_geofence"
	EventUserEnteredPlace                  EventType = "user.entered_place"
	EventUserExitedPlace                   EventType = "user.exited_place"
	EventUserEnteredRegionCountry          EventType = "user.entered_region_country"
	EventUserExitedRegionCountry           EventType = "user.exited_region_country"
	EventUserEnteredRegionState            EventType = "user.entered_region_state"
	EventUserExitedRegionState             EventType = "user.exited_region_state"
	EventUserEnteredBeacon                 EventType = "user.entered_beacon"
	EventUserExitedBeacon                  EventType = "user.exited_beacon"
	EventUserStartedTrip                   EventType = "user.started_trip"
	EventUserUpdatedTrip                   EventType = "user.updated_trip"
	EventUserApproachingTripDestination    EventType = "user.approaching_trip_destination"
	EventUserArrivedAtTripDestination      EventType = "user.arrived_at_trip_destination"
	EventUserArrivedAtWrongTripDestination EventType = "user.arrived_at_wrong_trip_destination"
	EventUserApproachingTripStop           EventType = "user.approaching_trip_stop" // Data: Event.TripStopData
	EventUserArrivedAtTripStop             EventType = "user.arrived_at_trip_stop"  // Data: Event.TripStopData
	EventUserStoppedTrip                   EventType = "user.stopped_trip"
	EventUserFailedFraudCheck              EventType = "user.failed_fraud_check"
	EventUserBlocked                       EventType = "user.blocked"
	EventUserUnblocked                     EventType = "user.unblocked"
)

// Known reports whether t is one of the event types this SDK version knows.
func (t EventType) Known() bool {
	switch t {
	case EventUserEnteredGeofence, EventUserExitedGeofence, EventUserDwelledInGeofence, EventUserEnteredPlace,
		EventUserExitedPlace, EventUserEnteredRegionCountry, EventUserExitedRegionCountry, EventUserEnteredRegionState,
		EventUserExitedRegionState, EventUserEnteredBeacon, EventUserExitedBeacon, EventUserStartedTrip,
		EventUserUpdatedTrip, EventUserApproachingTripDestination, EventUserArrivedAtTripDestination,
		EventUserArrivedAtWrongTripDestination, EventUserApproachingTripStop, EventUserArrivedAtTripStop,
		EventUserStoppedTrip, EventUserFailedFraudCheck, EventUserBlocked, EventUserUnblocked:
		return true
	}
	return false
}

// FraudLevel is a fraud risk level. Unknown values from newer API versions decode as-is.
type FraudLevel string

// Fraud levels: low under 30, medium from 30, high from 70 by default (projects can move both lines).
const (
	FraudLevelLow    FraudLevel = "low"
	FraudLevelMedium FraudLevel = "medium"
	FraudLevelHigh   FraudLevel = "high"
)

// Known reports whether l is one of the levels this SDK version knows.
func (l FraudLevel) Known() bool {
	switch l {
	case FraudLevelLow, FraudLevelMedium, FraudLevelHigh:
		return true
	}
	return false
}

// FraudSignalCode is a fraud signal code. Unknown values from newer API versions decode as-is.
type FraudSignalCode string

// Fraud signal codes.
const (
	FraudSignalJumpedSingleDevice                  FraudSignalCode = "fraud_jumped_single_device"
	FraudSignalJumpedMultipleDevices               FraudSignalCode = "fraud_jumped_multiple_devices"
	FraudSignalMockedFromMockProvider              FraudSignalCode = "fraud_mocked_from_mock_provider"
	FraudSignalInaccurateExceededAccuracyThreshold FraudSignalCode = "fraud_inaccurate_exceeded_accuracy_threshold"
	FraudSignalCountryNotAllowed                   FraudSignalCode = "country_not_allowed"
	FraudSignalUserBlocked                         FraudSignalCode = "user_blocked"
	FraudSignalTeleportPattern                     FraudSignalCode = "fraud_teleport_pattern"
	FraudSignalSpeedMismatch                       FraudSignalCode = "fraud_speed_mismatch"
	FraudSignalTooRegular                          FraudSignalCode = "fraud_too_regular"
	FraudSignalStaticPrecision                     FraudSignalCode = "fraud_static_precision"
	FraudSignalClockSkew                           FraudSignalCode = "fraud_clock_skew"
	FraudSignalSharedDevice                        FraudSignalCode = "fraud_shared_device"
	FraudSignalCrowdedSpot                         FraudSignalCode = "fraud_crowded_spot"
	FraudSignalEmulator                            FraudSignalCode = "fraud_emulator"
	FraudSignalRooted                              FraudSignalCode = "fraud_rooted"
	FraudSignalAutomation                          FraudSignalCode = "fraud_automation"
	FraudSignalIPTor                               FraudSignalCode = "fraud_ip_tor"
	FraudSignalIPDatacenter                        FraudSignalCode = "fraud_ip_datacenter"
	FraudSignalIPVPN                               FraudSignalCode = "fraud_ip_vpn"
	FraudSignalIPProxy                             FraudSignalCode = "fraud_ip_proxy"
	FraudSignalIPCountryMismatch                   FraudSignalCode = "fraud_ip_country_mismatch"
	FraudSignalIPFar                               FraudSignalCode = "fraud_ip_far"
	FraudSignalIntegrityFailed                     FraudSignalCode = "fraud_integrity_failed"
	FraudSignalAttestationFailed                   FraudSignalCode = "fraud_attestation_failed"
	FraudSignalNoAttestation                       FraudSignalCode = "fraud_no_attestation"
	FraudSignalTimeZoneMismatch                    FraudSignalCode = "fraud_timezone_mismatch"
)

// Known reports whether c is one of the signal codes this SDK version knows.
func (c FraudSignalCode) Known() bool {
	switch c {
	case FraudSignalJumpedSingleDevice, FraudSignalJumpedMultipleDevices, FraudSignalMockedFromMockProvider,
		FraudSignalInaccurateExceededAccuracyThreshold, FraudSignalCountryNotAllowed, FraudSignalUserBlocked,
		FraudSignalTeleportPattern, FraudSignalSpeedMismatch, FraudSignalTooRegular, FraudSignalStaticPrecision,
		FraudSignalClockSkew, FraudSignalSharedDevice, FraudSignalCrowdedSpot, FraudSignalEmulator,
		FraudSignalRooted, FraudSignalAutomation, FraudSignalIPTor, FraudSignalIPDatacenter, FraudSignalIPVPN,
		FraudSignalIPProxy, FraudSignalIPCountryMismatch, FraudSignalIPFar, FraudSignalIntegrityFailed,
		FraudSignalAttestationFailed, FraudSignalNoAttestation, FraudSignalTimeZoneMismatch:
		return true
	}
	return false
}

// Verification is an event's review state.
type Verification string

// Verification states.
const (
	VerificationUnverified Verification = "unverified"
	VerificationAccepted   Verification = "accepted"
	VerificationRejected   Verification = "rejected"
)

// GeofenceType is how a geofence's shape is defined.
type GeofenceType string

// Geofence types.
const (
	GeofenceCircle    GeofenceType = "circle"
	GeofencePolygon   GeofenceType = "polygon"
	GeofenceIsochrone GeofenceType = "isochrone"
)

// TravelMode is how people travel, for isochrones and trips.
type TravelMode string

// Travel modes.
const (
	ModeFoot      TravelMode = "foot"
	ModeBike      TravelMode = "bike"
	ModeCar       TravelMode = "car"
	ModeTruck     TravelMode = "truck"
	ModeMotorbike TravelMode = "motorbike"
)

// TripStatus is a trip's state.
type TripStatus string

// Trip statuses. TripExpired is set by the server only.
const (
	TripStarted     TripStatus = "started"
	TripApproaching TripStatus = "approaching"
	TripArrived     TripStatus = "arrived"
	TripCompleted   TripStatus = "completed"
	TripCanceled    TripStatus = "canceled"
	TripExpired     TripStatus = "expired"
)

// DeviceType is the platform a location came from.
type DeviceType string

// Device types.
const (
	DeviceIOS     DeviceType = "iOS"
	DeviceAndroid DeviceType = "Android"
	DeviceWeb     DeviceType = "Web"
	DeviceOther   DeviceType = "Other"
)

// BeaconType is a beacon protocol.
type BeaconType string

// Beacon types.
const (
	BeaconIBeacon   BeaconType = "ibeacon"
	BeaconEddystone BeaconType = "eddystone"
)

/* ---------- references embedded in events and users ---------- */

// GeofenceRef is a geofence as events and users carry it.
type GeofenceRef struct {
	ID                string         `json:"id"`
	Tag               string         `json:"tag"`
	ExternalID        string         `json:"externalId"`
	Description       string         `json:"description"`
	Metadata          map[string]any `json:"metadata,omitempty"`
	ExternalProjectID *string        `json:"externalProjectId,omitempty"`
	ExternalTaskID    *string        `json:"externalTaskId,omitempty"`
}

// Chain is a brand a place belongs to.
type Chain struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// PlaceRef is a place as events and users carry it.
type PlaceRef struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Chain      *Chain   `json:"chain,omitempty"`
	Categories []string `json:"categories,omitempty"`
}

// RegionRef is a country or state.
type RegionRef struct {
	Type    string  `json:"type"` // "country" or "state"
	Code    string  `json:"code"`
	Name    string  `json:"name"`
	Flag    *string `json:"flag,omitempty"`
	Allowed *bool   `json:"allowed,omitempty"`
}

// BeaconRef is a beacon as events and users carry it.
type BeaconRef struct {
	ID          string         `json:"id"`
	Tag         string         `json:"tag"`
	ExternalID  string         `json:"externalId"`
	Description string         `json:"description"`
	Metadata    map[string]any `json:"metadata,omitempty"`
}

/* ---------- resources ---------- */

// Geofence is a geofence.
type Geofence struct {
	ID                    string                `json:"id"`
	ProjectID             string                `json:"projectId,omitempty"`
	Type                  GeofenceType          `json:"type"`
	Tag                   string                `json:"tag"`
	ExternalID            string                `json:"externalId"`
	ExternalProjectID     *string               `json:"externalProjectId,omitempty"`
	ExternalTaskID        *string               `json:"externalTaskId,omitempty"`
	Description           string                `json:"description"`
	Metadata              map[string]any        `json:"metadata,omitempty"`
	Geometry              *Geometry             `json:"geometry,omitempty"`
	Radius                *float64              `json:"radius,omitempty"`
	Center                *Point                `json:"center,omitempty"`
	Minutes               *int                  `json:"minutes,omitempty"`
	Mode                  *TravelMode           `json:"mode,omitempty"`
	DwellThresholdMinutes *int                  `json:"dwellThresholdMinutes,omitempty"`
	Enabled               bool                  `json:"enabled"`
	UserIDs               []string              `json:"userIds,omitempty"`
	IP                    []string              `json:"ip,omitempty"`
	StopDetection         *bool                 `json:"stopDetection,omitempty"`
	OperatingHours        map[string][][]string `json:"operatingHours,omitempty"`
	Timezone              string                `json:"timezone,omitempty"`
	CurrentlyOperating    bool                  `json:"currentlyOperating"`
	DisableAfter          *Time                 `json:"disableAfter,omitempty"`
	DeleteAfter           *Time                 `json:"deleteAfter,omitempty"`
	// IsochroneComputedAt is when an isochrone's polygon was last computed (Create, Upsert or Refresh); nil for
	// circles and polygons, and for isochrones saved before it was recorded.
	IsochroneComputedAt *Time `json:"isochroneComputedAt,omitempty"`
	CreatedAt           Time  `json:"createdAt"`
	UpdatedAt           Time  `json:"updatedAt"`
	// Distance is meters from the search point; set by Geofences.Search only.
	Distance *float64 `json:"distance,omitempty"`
}

// FraudSignal is a signal that fired on a fix.
type FraudSignal struct {
	Code   FraudSignalCode `json:"code"`
	Weight int             `json:"weight"`         // what it added to the score
	Data   map[string]any  `json:"data,omitempty"` // what the check saw, e.g. {"speedKmh": 4200}
}

// FraudSignalRecord is a signal kept in a user's history (Fraud.ListSignals, Fraud.GetUser).
type FraudSignalRecord struct {
	ID        string          `json:"id"` // pass as FraudSignalListParams.Before for the next (older) page
	UserID    string          `json:"userId"`
	DeviceID  *string         `json:"deviceId,omitempty"`
	Code      FraudSignalCode `json:"code"`
	Weight    int             `json:"weight"`
	Data      map[string]any  `json:"data,omitempty"`
	CreatedAt Time            `json:"createdAt"`
}

// FraudNetwork is what the network fraud signals learned about the end user's IP. The address itself is never
// stored or returned. It's nil when the signals didn't run: the project hasn't turned them on, the plan doesn't
// include them, there was no usable IP, or the address is private or reserved.
type FraudNetwork struct {
	Country *string  `json:"country"` // ISO 3166-1 alpha-2, if known
	ASN     *int     `json:"asn"`     // autonomous system number, if known
	ASNOrg  *string  `json:"asnOrg"`  // the organisation the AS belongs to, if known
	Kinds   []string `json:"kinds"`   // network kinds the IP falls in, e.g. "tor" or "datacenter"
}

// FraudPlatform is the platform a device attests on.
type FraudPlatform string

// Attestation platforms.
const (
	FraudPlatformAndroid FraudPlatform = "android" // Play Integrity
	FraudPlatformIOS     FraudPlatform = "ios"     // App Attest
)

// FraudVerdict is a device's attestation verdict. Unknown values from newer API versions decode as-is.
type FraudVerdict string

// Attestation verdicts. Only passed and failed are stored for the device; unknown (Google or Apple couldn't give
// one, or an out-of-order iOS assertion) isn't.
const (
	FraudVerdictPassed  FraudVerdict = "passed"
	FraudVerdictFailed  FraudVerdict = "failed"
	FraudVerdictUnknown FraudVerdict = "unknown"
)

// Known reports whether v is one of the verdicts this SDK version knows.
func (v FraudVerdict) Known() bool {
	switch v {
	case FraudVerdictPassed, FraudVerdictFailed, FraudVerdictUnknown:
		return true
	}
	return false
}

// FraudDevice is the device's stored attestation verdict (Play Integrity on Android, App Attest on iOS). It's nil
// when the device has none: attestation is off for the project, or the device never attested.
type FraudDevice struct {
	Platform   FraudPlatform `json:"platform"`
	Verdict    FraudVerdict  `json:"verdict"`
	AttestedAt Time          `json:"attestedAt"`
	ExpiresAt  *Time         `json:"expiresAt"` // when the verdict stops counting; nil for unknown
}

// UserFraud is a tracked user's fraud state as of their last fix.
type UserFraud struct {
	Passed            bool     `json:"passed"`
	Bypassed          bool     `json:"bypassed"`
	Blocked           bool     `json:"blocked"`
	BlockedUntil      *Time    `json:"blockedUntil,omitempty"`
	BlockDescription  *string  `json:"blockDescription,omitempty"` // the note given when the user was blocked
	Mocked            bool     `json:"mocked"`
	Jumped            bool     `json:"jumped"`
	Inaccurate        bool     `json:"inaccurate"`
	CountryNotAllowed bool     `json:"countryNotAllowed"`
	FailureReasons    []string `json:"failureReasons,omitempty"`
	// Score is the last fix's risk score: its signals' weights added up, at most 100. Nil before the user's
	// first scored fix.
	Score            *int          `json:"score,omitempty"`
	Level            FraudLevel    `json:"level,omitempty"`
	Signals          []FraudSignal `json:"signals,omitempty"` // what fired on the last fix
	Network          *FraudNetwork `json:"network,omitempty"` // what the network signals learned about the IP
	Device           *FraudDevice  `json:"device,omitempty"`  // the last fix's device and its attestation verdict
	LastMockedAt     *Time         `json:"lastMockedAt,omitempty"`
	LastJumpedAt     *Time         `json:"lastJumpedAt,omitempty"`
	LastInaccurateAt *Time         `json:"lastInaccurateAt,omitempty"`
}

// TrackedUser is a person or device you track, as of its last location.
type TrackedUser struct {
	ID          string         `json:"id,omitempty"`
	ProjectID   string         `json:"projectId,omitempty"`
	UserID      string         `json:"userId"`
	DeviceID    *string        `json:"deviceId,omitempty"`
	Description *string        `json:"description,omitempty"`
	Location    *Point         `json:"location,omitempty"`
	Accuracy    *float64       `json:"accuracy,omitempty"`
	Stopped     *bool          `json:"stopped,omitempty"`
	Foreground  *bool          `json:"foreground,omitempty"`
	DeviceType  *DeviceType    `json:"deviceType,omitempty"`
	DeviceOS    *string        `json:"deviceOS,omitempty"`
	DeviceMake  *string        `json:"deviceMake,omitempty"`
	DeviceModel *string        `json:"deviceModel,omitempty"`
	GeofenceIDs []string       `json:"geofenceIds,omitempty"`
	Geofences   []GeofenceRef  `json:"geofences,omitempty"`
	Place       *PlaceRef      `json:"place,omitempty"`
	Country     *RegionRef     `json:"country,omitempty"`
	State       *RegionRef     `json:"state,omitempty"`
	Beacons     []BeaconRef    `json:"beacons,omitempty"`
	Fraud       *UserFraud     `json:"fraud,omitempty"`
	Trip        *Trip          `json:"trip,omitempty"`
	Metadata    map[string]any `json:"metadata,omitempty"`
	LastSeenAt  *Time          `json:"lastSeenAt,omitempty"`
	// RecordedAt is when the stored location was recorded: its fix's TrackParams.RecordedAt, or when it reached the
	// API without one. Nil without a location. LastSeenAt is server time.
	RecordedAt *Time `json:"recordedAt,omitempty"`
	UpdatedAt  *Time `json:"updatedAt,omitempty"`
	CreatedAt  *Time `json:"createdAt,omitempty"`
	// Distance is meters from the search point; set by Users.Search only.
	Distance *float64 `json:"distance,omitempty"`
}

// Event is a geofencing event (a user entering a geofence, starting a trip, …).
type Event struct {
	ID                 string       `json:"id"`
	ProjectID          string       `json:"projectId,omitempty"`
	Type               EventType    `json:"type"`
	UserID             string       `json:"userId"`
	DeviceID           *string      `json:"deviceId,omitempty"`
	Geofence           *GeofenceRef `json:"geofence,omitempty"`
	Place              *PlaceRef    `json:"place,omitempty"`
	Region             *RegionRef   `json:"region,omitempty"`
	Beacon             *BeaconRef   `json:"beacon,omitempty"`
	Trip               *Trip        `json:"trip,omitempty"`
	Location           *Point       `json:"location,omitempty"`
	Accuracy           *float64     `json:"accuracy,omitempty"`
	Confidence         *int         `json:"confidence,omitempty"` // 3 fully inside, 2 inside crossing the edge, 1 outside within accuracy
	Duration           *float64     `json:"duration,omitempty"`   // minutes inside, for dwell and exit events
	CurrentlyOperating *bool        `json:"currentlyOperating,omitempty"`
	Verification       Verification `json:"verification,omitempty"`
	VerifiedAt         *Time        `json:"verifiedAt,omitempty"`
	CreatedAt          Time         `json:"createdAt"`                 // when the location was recorded
	ActualCreatedAt    *Time        `json:"actualCreatedAt,omitempty"` // when the server received it
	// Data holds extra facts for some types. user.blocked and user.unblocked: "source" (rule, api, dashboard or
	// expired), "blockedUntil", and "rule" (1-based) for rule blocks. user.approaching_trip_stop,
	// user.arrived_at_trip_stop and the user.updated_trip of a skipped stop: "stopIndex", "stopCount" and "stop"
	// (TripStopData decodes them). Nil for other types.
	Data map[string]any `json:"data,omitempty"`
}

// TripStopEventData is the Data of user.approaching_trip_stop, user.arrived_at_trip_stop and the user.updated_trip of
// a skipped stop.
type TripStopEventData struct {
	StopIndex int      `json:"stopIndex"`
	StopCount int      `json:"stopCount"`
	Stop      TripStop `json:"stop"`
}

// TripStopData decodes the stop an event is about. ok is false for events without one.
func (e *Event) TripStopData() (data *TripStopEventData, ok bool) {
	if e == nil || e.Data == nil {
		return nil, false
	}
	if _, has := e.Data["stopIndex"]; !has {
		return nil, false
	}
	if _, has := e.Data["stop"].(map[string]any); !has {
		return nil, false
	}
	b, err := json.Marshal(e.Data)
	if err != nil {
		return nil, false
	}
	var out TripStopEventData
	if json.Unmarshal(b, &out) != nil {
		return nil, false
	}
	return &out, true
}

// TripETA is a trip's estimated time of arrival.
type TripETA struct {
	Duration float64 `json:"duration"` // minutes
	Distance float64 `json:"distance"` // meters
	Source   string  `json:"source"`   // "routing" or "estimate"
}

// TripDelay is how late a trip is against its scheduled arrival.
type TripDelay struct {
	ScheduledArrivalTimeDelay float64 `json:"scheduledArrivalTimeDelay"` // minutes late (negative: early)
	Delayed                   bool    `json:"delayed"`
}

// Trip is a journey to a destination geofence, or through stops. Events carry a subset of these fields.
type Trip struct {
	ID                            string         `json:"id"`
	ProjectID                     string         `json:"projectId,omitempty"`
	ExternalID                    string         `json:"externalId"`
	UserID                        string         `json:"userId,omitempty"`
	ExternalProjectID             *string        `json:"externalProjectId,omitempty"` // nil when the trip has none
	ExternalTaskID                *string        `json:"externalTaskId,omitempty"`
	Mode                          TravelMode     `json:"mode,omitempty"`
	Status                        TripStatus     `json:"status"`
	DestinationGeofenceTag        *string        `json:"destinationGeofenceTag,omitempty"`
	DestinationGeofenceExternalID *string        `json:"destinationGeofenceExternalId,omitempty"`
	DestinationLocation           *Point         `json:"destinationLocation,omitempty"`
	ApproachingThreshold          *int           `json:"approachingThreshold,omitempty"`
	ScheduledArrivalAt            *Time          `json:"scheduledArrivalAt,omitempty"`
	Metadata                      map[string]any `json:"metadata,omitempty"`
	ETA                           *TripETA       `json:"eta,omitempty"`
	Delay                         *TripDelay     `json:"delay,omitempty"`
	StartedAt                     *Time          `json:"startedAt,omitempty"`
	ApproachingAt                 *Time          `json:"approachingAt,omitempty"`
	ArrivedAt                     *Time          `json:"arrivedAt,omitempty"`
	EndedAt                       *Time          `json:"endedAt,omitempty"`
	CreatedAt                     *Time          `json:"createdAt,omitempty"`
	UpdatedAt                     *Time          `json:"updatedAt,omitempty"`
	// Stops is set for a trip started with stops only, in order; the last stop is the destination, so Destination*,
	// Status, ETA and Delay are about it.
	Stops []TripStop `json:"stops,omitempty"`
	// CurrentStopIndex is the first stop still pending or approaching; nil once every stop is reached or skipped,
	// and for a single-destination trip (check len(Stops)).
	CurrentStopIndex *int `json:"currentStopIndex,omitempty"`
	// StopCount is in events of a trip with stops only.
	StopCount *int `json:"stopCount,omitempty"`
}

// TripStopStatus is where a stop is.
type TripStopStatus string

const (
	StopPending     TripStopStatus = "pending"
	StopApproaching TripStopStatus = "approaching"
	StopArrived     TripStopStatus = "arrived"
	StopSkipped     TripStopStatus = "skipped"
)

// TripStop is one of a trip's stops.
type TripStop struct {
	Index      int     `json:"index"`
	ExternalID *string `json:"externalId"`
	// GeofenceTag and GeofenceExternalID are a geofence stop's geofence; nil for a point stop.
	GeofenceTag        *string `json:"geofenceTag"`
	GeofenceExternalID *string `json:"geofenceExternalId"`
	// Location is a circle geofence's center, a point on another geofence, or the point given.
	Location *Point `json:"location"`
	// Radius is a point stop's radius in meters; nil for geofence stops.
	Radius *float64 `json:"radius"`
	// Metadata is left out for publishable keys.
	Metadata      map[string]any `json:"metadata,omitempty"`
	Status        TripStopStatus `json:"status"`
	ApproachingAt *Time          `json:"approachingAt"`
	ArrivedAt     *Time          `json:"arrivedAt"`
	SkippedAt     *Time          `json:"skippedAt"`
	// ETA is set on the current stop only.
	ETA *TripETA `json:"eta"`
}

// Place is a point of interest: shared (source "osm") or one of your own (source "custom").
type Place struct {
	ID         string         `json:"id"`
	ProjectID  *string        `json:"projectId,omitempty"`
	Name       string         `json:"name"`
	Chain      *Chain         `json:"chain,omitempty"`
	Categories []string       `json:"categories"`
	Geometry   *Geometry      `json:"geometry,omitempty"`
	Source     string         `json:"source,omitempty"`
	ExternalID *string        `json:"externalId,omitempty"`
	Metadata   map[string]any `json:"metadata,omitempty"`
	// Distance is meters from the search point; set by SearchPlaces only.
	Distance *float64 `json:"distance,omitempty"`
}

// Beacon is a Bluetooth beacon (iBeacon or Eddystone).
type Beacon struct {
	ID          string         `json:"id"`
	ProjectID   string         `json:"projectId,omitempty"`
	Tag         string         `json:"tag"`
	ExternalID  string         `json:"externalId"`
	Description string         `json:"description"`
	Type        BeaconType     `json:"type"`
	UUID        *string        `json:"uuid,omitempty"`
	Major       *string        `json:"major,omitempty"`
	Minor       *string        `json:"minor,omitempty"`
	UID         *string        `json:"uid,omitempty"`
	Instance    *string        `json:"instance,omitempty"`
	Location    *Point         `json:"location,omitempty"`
	Metadata    map[string]any `json:"metadata,omitempty"`
	Enabled     bool           `json:"enabled"`
	CreatedAt   Time           `json:"createdAt"`
	UpdatedAt   Time           `json:"updatedAt"`
}
