package mapsocket

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var testProfile = map[string]any{
	"units": "m", "length": 1523.4, "minElevation": 812.0, "maxElevation": 951.5, "ascent": 139.5, "descent": 0.0,
	"elevations": []map[string]any{
		{"latitude": 45.83, "longitude": 6.86, "distance": 0, "elevation": 812.0},
		{"latitude": 45.84, "longitude": 6.87, "distance": 1523.4, "elevation": nil},
	},
}

func TestElevationProfile(t *testing.T) {
	var mu sync.Mutex
	var bodies []map[string]any
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/elevation/profile" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		mu.Lock()
		bodies = append(bodies, decodeBody(t, r))
		mu.Unlock()
		writeJSON(w, 200, testProfile)
	})
	ctx := context.Background()
	p, err := c.ElevationProfile(ctx, &ElevationProfileParams{
		Line:    NewLineString(LatLng{Latitude: 45.83, Longitude: 6.86}, LatLng{Latitude: 45.84, Longitude: 6.87}),
		Samples: 50,
	})
	if err != nil || p.Length != 1523.4 || *p.Ascent != 139.5 || p.Elevations[1].Elevation != nil || *p.Elevations[0].Elevation != 812 {
		t.Fatalf("profile = %+v, %v", p, err)
	}
	if _, err := c.ElevationProfile(ctx, &ElevationProfileParams{
		Polyline: "_p~iF~ps|U_ulLnnqC", Precision: 6, Spacing: 250.5, Units: Feet,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ElevationProfile(ctx, &ElevationProfileParams{Line: &LineString{Coordinates: [][2]float64{{1, 2}, {3, 4}}}}); err != nil {
		t.Fatal(err)
	}
	want := []map[string]any{
		{"line": map[string]any{"type": "LineString", "coordinates": []any{[]any{6.86, 45.83}, []any{6.87, 45.84}}}, "samples": 50.0},
		{"polyline": "_p~iF~ps|U_ulLnnqC", "precision": 6.0, "spacing": 250.5, "units": "ft"},
		{"line": map[string]any{"type": "LineString", "coordinates": []any{[]any{1.0, 2.0}, []any{3.0, 4.0}}}},
	}
	if !reflect.DeepEqual(bodies, want) {
		t.Errorf("bodies = %v", bodies)
	}
	for _, bad := range []*ElevationProfileParams{
		nil, {}, {Line: NewLineString(), Polyline: "??"}, {Polyline: "??", Samples: 10, Spacing: 10},
	} {
		if _, err := c.ElevationProfile(ctx, bad); err == nil {
			t.Errorf("%+v should fail", bad)
		}
	}
	if len(bodies) != 3 {
		t.Errorf("%d requests", len(bodies))
	}
}

func TestElevationProfileKeepsTheUsualRetries(t *testing.T) {
	var calls atomic.Int32
	c, waits := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			apiError(w, 503, "unavailable", "down")
			return
		}
		writeJSON(w, 200, testProfile)
	})
	if _, err := c.ElevationProfile(context.Background(), &ElevationProfileParams{Polyline: "??"}); err != nil || calls.Load() != 2 || len(*waits) != 1 {
		t.Errorf("err = %v, %d calls", err, calls.Load())
	}
}

func TestRefreshIsochrone(t *testing.T) {
	var calls atomic.Int32
	c, waits := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.EscapedPath() != "/v1/geofences/store/lisbon%2Fbaixa/refresh" {
			t.Errorf("got %s %s", r.Method, r.URL.EscapedPath())
		}
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			apiError(w, 429, CodeRateLimited, "slow down")
			return
		}
		writeJSON(w, 200, map[string]any{"geofence": map[string]any{
			"id": "g1", "type": "isochrone", "tag": "store", "externalId": "lisbon/baixa",
			"isochroneComputedAt": "2026-12-25T10:00:00.000Z",
		}})
	})
	g, err := c.Geofences.Refresh(context.Background(), "store", "lisbon/baixa")
	if err != nil || g.IsochroneComputedAt == nil || !g.IsochroneComputedAt.Equal(time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("Refresh = %+v, %v", g, err)
	}
	if calls.Load() != 2 || len(*waits) != 1 {
		t.Errorf("%d calls, waits %v", calls.Load(), *waits)
	}

	for _, tc := range []struct {
		status int
		code   string
	}{{409, CodeNotIsochrone}, {409, CodeGeofenceChanged}, {501, CodeRoutingNotConfigured}, {502, CodeRoutingUnavailable}, {503, "unavailable"}} {
		var calls atomic.Int32
		c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			apiError(w, tc.status, tc.code, "no")
		})
		var e *Error
		if _, err := c.Geofences.Refresh(context.Background(), "store", "a"); !errors.As(err, &e) || e.Status != tc.status || e.Code != tc.code || calls.Load() != 1 {
			t.Errorf("err = %v, want %d %s", err, tc.status, tc.code)
		}
	}

	// A dropped connection isn't retried either: the recompute may have happened.
	calls.Store(0)
	c, _ = newTest(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		conn, _, _ := w.(http.Hijacker).Hijack()
		_ = conn.Close()
	})
	var e *Error
	if _, err := c.Geofences.Refresh(context.Background(), "store", "a"); !errors.As(err, &e) || e.Code != CodeNetworkError || calls.Load() != 1 {
		t.Errorf("network: err = %v, %d calls", err, calls.Load())
	}
}

func TestRefreshesWaitLongerThanTheClientTimeout(t *testing.T) {
	// A server slower than the client's timeout: refreshes still get their answer.
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(150 * time.Millisecond)
		if r.URL.Path == "/v1/geofences/refresh-isochrones" {
			writeJSON(w, 200, map[string]any{"refreshed": []any{}, "failed": []any{}, "next": nil, "stopped": nil})
			return
		}
		writeJSON(w, 200, map[string]any{"geofence": map[string]any{"id": "g1"}})
	}, WithTimeout(50*time.Millisecond), WithMaxRetries(0))
	ctx := context.Background()
	if _, err := c.Geofences.Refresh(ctx, "store", "a"); err != nil {
		t.Errorf("Refresh: %v", err)
	}
	if _, err := c.Geofences.RefreshIsochrones(ctx, nil); err != nil {
		t.Errorf("RefreshIsochrones: %v", err)
	}
	var e *Error
	if _, err := c.Geofences.RefreshIsochrones(ctx, &RefreshIsochronesParams{Timeout: 20 * time.Millisecond}); !errors.As(err, &e) || e.Code != CodeNetworkError {
		t.Errorf("RefreshIsochrones with a short Timeout: err = %v", err)
	}
	if refreshTimeout != 30*time.Second || refreshIsochronesTimeout != 60*time.Second {
		t.Errorf("floors = %v, %v", refreshTimeout, refreshIsochronesTimeout)
	}
}

func TestRefreshIsochrones(t *testing.T) {
	var mu sync.Mutex
	var bodies []map[string]any
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/geofences/refresh-isochrones" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		mu.Lock()
		bodies = append(bodies, decodeBody(t, r))
		n := len(bodies)
		mu.Unlock()
		if n == 1 {
			writeJSON(w, 200, map[string]any{
				"refreshed": []any{map[string]any{"id": "g1", "tag": "store", "externalId": "a", "isochroneComputedAt": "2026-12-25T10:00:00Z"}},
				"failed": []any{map[string]any{"id": "g2", "tag": "store", "externalId": "b",
					"error": map[string]any{"code": CodeRoutingUnavailable, "message": "The routing engine couldn't compute it."}}},
				"next": "g2", "stopped": "time_limit",
			})
			return
		}
		writeJSON(w, 200, map[string]any{"refreshed": []any{}, "failed": []any{}, "next": nil, "stopped": nil})
	})
	ctx := context.Background()
	res, err := c.Geofences.RefreshIsochrones(ctx, nil)
	if err != nil || res.Next != "g2" || res.Stopped != RefreshStoppedTimeLimit || res.Refreshed[0].ExternalID != "a" || res.Failed[0].Error.Code != CodeRoutingUnavailable {
		t.Fatalf("page 1 = %+v, %v", res, err)
	}
	res, err = c.Geofences.RefreshIsochrones(ctx, &RefreshIsochronesParams{
		Tag: "store", After: "g2", ComputedBefore: time.Date(2026, 12, 1, 0, 0, 0, 0, time.FixedZone("x", 3600)), Limit: 10,
	})
	if err != nil || res.Next != "" || res.Stopped != "" {
		t.Fatalf("page 2 = %+v, %v", res, err)
	}
	want := []map[string]any{{}, {"tag": "store", "after": "g2", "computedBefore": "2026-11-30T23:00:00Z", "limit": 10.0}}
	if !reflect.DeepEqual(bodies, want) {
		t.Errorf("bodies = %v", bodies)
	}
}

func TestRefreshIsochronesRetriesOnlyAfterRateLimited(t *testing.T) {
	ctx := context.Background()
	for _, status := range []int{502, 503, 504} {
		var calls atomic.Int32
		c, waits := newTest(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			apiError(w, status, "unavailable", "down")
		})
		if _, err := c.Geofences.RefreshIsochrones(ctx, nil); err == nil || calls.Load() != 1 || len(*waits) != 0 {
			t.Errorf("%d: err = %v, %d calls", status, err, calls.Load())
		}
	}
	var calls atomic.Int32
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		conn, _, _ := w.(http.Hijacker).Hijack()
		_ = conn.Close()
	})
	var e *Error
	if _, err := c.Geofences.RefreshIsochrones(ctx, nil); !errors.As(err, &e) || e.Code != CodeNetworkError || calls.Load() != 1 {
		t.Errorf("network: err = %v, %d calls", err, calls.Load())
	}
	calls.Store(0)
	c, _ = newTest(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		apiError(w, 409, CodeRefreshRunning, "Already running.")
	})
	if _, err := c.Geofences.RefreshIsochrones(ctx, nil); !errors.As(err, &e) || e.Code != CodeRefreshRunning || calls.Load() != 1 {
		t.Errorf("409: err = %v", err)
	}
	calls.Store(0)
	c, waits := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			apiError(w, 429, CodeRateLimited, "slow down")
			return
		}
		writeJSON(w, 200, map[string]any{"refreshed": []any{}, "failed": []any{}, "next": nil, "stopped": nil})
	})
	if _, err := c.Geofences.RefreshIsochrones(ctx, nil); err != nil || calls.Load() != 2 || len(*waits) != 1 {
		t.Errorf("429: err = %v, %d calls", err, calls.Load())
	}
	// Past the hourly allowance the wait is too long to sleep through: it's returned with RetryAfter.
	calls.Store(0)
	c, waits = newTest(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "1800")
		apiError(w, 429, CodeRateLimited, "Recompute budget used up.")
	})
	if _, err := c.Geofences.RefreshIsochrones(ctx, nil); !errors.As(err, &e) || e.Code != CodeRateLimited || e.RetryAfter != 1800*time.Second {
		t.Errorf("long 429: err = %#v", err)
	}
	if _, err := c.Geofences.Refresh(ctx, "store", "a"); !errors.As(err, &e) || e.RetryAfter != 1800*time.Second {
		t.Errorf("long 429 on Refresh: err = %#v", err)
	}
	if calls.Load() != 2 || len(*waits) != 0 {
		t.Errorf("long 429: %d calls, waits %v", calls.Load(), *waits)
	}
}

var testStop = map[string]any{
	"index": 0, "externalId": "drop-1", "geofenceTag": nil, "geofenceExternalId": nil,
	"location": map[string]any{"type": "Point", "coordinates": []float64{-9.14, 38.71}}, "radius": 50,
	"metadata": map[string]any{"parcel": "P-1"}, "status": "skipped", "approachingAt": nil, "arrivedAt": nil,
	"skippedAt": "2026-12-25T10:05:00.000Z", "eta": nil,
}

func TestTripWithStops(t *testing.T) {
	var body map[string]any
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		body = decodeBody(t, r)
		writeJSON(w, 201, map[string]any{"trip": map[string]any{
			"id": "t1", "externalId": "route-7", "status": "started", "stops": []any{testStop}, "currentStopIndex": 1,
		}, "events": []any{}})
	})
	res, err := c.Trips.Create(context.Background(), &TripCreateParams{
		ExternalID: "route-7",
		UserID:     "courier-118",
		Stops: []TripStopInput{
			{ExternalID: "drop-1", Location: NewPoint(38.71, -9.14), Radius: floatp(50), Metadata: map[string]any{"parcel": "P-1"}},
			{GeofenceTag: "store", GeofenceExternalID: "baixa"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	trip := res.Trip
	if len(trip.Stops) != 1 || trip.CurrentStopIndex == nil || *trip.CurrentStopIndex != 1 {
		t.Fatalf("trip = %+v", trip)
	}
	if s := trip.Stops[0]; s.Status != StopSkipped || *s.ExternalID != "drop-1" || s.GeofenceTag != nil || *s.Radius != 50 || s.SkippedAt == nil || s.Location.Coordinates[1] != 38.71 {
		t.Errorf("stop = %+v", s)
	}
	stops, _ := json.Marshal(body["stops"])
	want := `[{"externalId":"drop-1","location":{"coordinates":[-9.14,38.71],"type":"Point"},"metadata":{"parcel":"P-1"},"radius":50},` +
		`{"geofenceExternalId":"baixa","geofenceTag":"store"}]`
	if string(stops) != want {
		t.Errorf("stops = %s", stops)
	}
}

func TestSkipStop(t *testing.T) {
	var calls atomic.Int32
	c, waits := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.EscapedPath() != "/v1/trips/route%2F7/stops/0/skip" {
			t.Errorf("got %s %s", r.Method, r.URL.EscapedPath())
		}
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			apiError(w, 429, CodeRateLimited, "slow down")
			return
		}
		writeJSON(w, 200, map[string]any{
			"trip":   map[string]any{"id": "t1", "stops": []any{testStop}, "currentStopIndex": 1},
			"events": []any{map[string]any{"id": "e1", "type": "user.updated_trip", "data": map[string]any{"stopIndex": 0, "stopCount": 3, "stop": testStop}}},
		})
	})
	ctx := context.Background()
	res, err := c.Trips.SkipStop(ctx, "route/7", 0)
	if err != nil || calls.Load() != 2 || len(*waits) != 1 {
		t.Fatalf("SkipStop = %+v, %v (%d calls)", res, err, calls.Load())
	}
	data, ok := res.Events[0].TripStopData()
	if !ok || data.StopIndex != 0 || data.StopCount != 3 || data.Stop.Status != StopSkipped {
		t.Errorf("data = %+v, %v", data, ok)
	}
	if _, err := c.Trips.SkipStop(ctx, "route/7", -1); err == nil {
		t.Error("a negative index should fail")
	}

	for _, tc := range []struct {
		status int
		code   string
	}{{503, "unavailable"}, {409, CodeTripChanged}} {
		var calls atomic.Int32
		c, waits := newTest(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			apiError(w, tc.status, tc.code, "no")
		})
		var e *Error
		if _, err := c.Trips.SkipStop(ctx, "r", 1); !errors.As(err, &e) || e.Code != tc.code || calls.Load() != 1 || len(*waits) != 0 {
			t.Errorf("%d: err = %v, %d calls", tc.status, err, calls.Load())
		}
	}
}

func TestStopEventTypesAndData(t *testing.T) {
	for _, et := range []EventType{EventUserApproachingTripStop, EventUserArrivedAtTripStop} {
		if !et.Known() {
			t.Errorf("%s isn't known", et)
		}
	}
	if EventUserApproachingTripStop != "user.approaching_trip_stop" || EventUserArrivedAtTripStop != "user.arrived_at_trip_stop" {
		t.Error("wrong event type strings")
	}
	var ev Event
	raw := `{"type":"user.arrived_at_trip_stop","trip":{"id":"t1","currentStopIndex":1,"stopCount":3},` +
		`"data":{"stopIndex":0,"stopCount":3,"stop":{"index":0,"status":"arrived","arrivedAt":"2026-12-25T10:05:00Z"}}}`
	if err := json.Unmarshal([]byte(raw), &ev); err != nil {
		t.Fatal(err)
	}
	if *ev.Trip.StopCount != 3 || *ev.Trip.CurrentStopIndex != 1 {
		t.Errorf("trip = %+v", ev.Trip)
	}
	data, ok := ev.TripStopData()
	if !ok || data.Stop.Status != StopArrived || data.Stop.ArrivedAt == nil {
		t.Errorf("data = %+v, %v", data, ok)
	}
	for _, other := range []Event{
		{Type: EventUserBlocked, Data: map[string]any{"source": "api"}},
		{Type: EventUserEnteredGeofence},
		{Type: EventUserUpdatedTrip, Data: map[string]any{"stopIndex": 0, "stop": "x"}},
	} {
		if _, ok := other.TripStopData(); ok {
			t.Errorf("%s: ok", other.Type)
		}
	}
	var nilEvent *Event
	if _, ok := nilEvent.TripStopData(); ok {
		t.Error("nil event: ok")
	}
}
