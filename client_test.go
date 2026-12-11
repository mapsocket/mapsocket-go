package mapsocket

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const testKey = "sk_live_example"

// newTest starts a server and a client pointed at it whose retry waits are recorded instead of slept.
func newTest(t *testing.T, h http.HandlerFunc, opts ...Option) (*Client, *[]time.Duration) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := NewClient(testKey, append([]Option{WithBaseURL(srv.URL)}, opts...)...)
	var mu sync.Mutex
	waits := &[]time.Duration{}
	c.sleep = func(ctx context.Context, d time.Duration) error {
		mu.Lock()
		*waits = append(*waits, d)
		mu.Unlock()
		return ctx.Err()
	}
	return c, waits
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func apiError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
}

func TestTrackSendsAuthUserAgentAndBody(t *testing.T) {
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/track" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != testKey {
			t.Errorf("Authorization = %q, want the raw key", got)
		}
		if got := r.Header.Get("User-Agent"); got != "mapsocket-go/"+Version {
			t.Errorf("User-Agent = %q", got)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q", got)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["userId"] != "courier-118" || body["latitude"] != 38.7102 || body["longitude"] != -9.1404 ||
			body["accuracy"] != 12.0 || body["stopped"] != false || body["deviceType"] != "iOS" {
			t.Errorf("body = %v", body)
		}
		for _, absent := range []string{"deviceId", "foreground", "metadata", "beacons", "recordedAt", "mocked"} {
			if _, ok := body[absent]; ok {
				t.Errorf("unset field %q was sent", absent)
			}
		}
		_, _ = io.WriteString(w, `{"user":{"userId":"courier-118","geofenceIds":["g1"],"lastSeenAt":"null"},
			"events":[{"id":"e1","type":"user.entered_geofence","userId":"courier-118",
			"geofence":{"id":"g1","tag":"store","externalId":"lisbon-chiado","description":"Chiado"},
			"location":{"type":"Point","coordinates":[-9.1404,38.7102]},"confidence":3,"createdAt":"2026-11-17T10:42:05Z"},
			{"id":"e2","type":"user.teleported","userId":"courier-118","createdAt":"2026-11-17T10:42:05.123+01:00"}],
			"geofences":[],"place":null,"country":{"type":"country","code":"PT","name":"Portugal"},"state":null}`)
	})
	res, err := c.Track(context.Background(), &TrackParams{
		UserID: "courier-118", Latitude: 38.7102, Longitude: -9.1404,
		Accuracy: Float64(12), Stopped: Bool(false), DeviceType: DeviceIOS,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.User.UserID != "courier-118" || res.User.LastSeenAt == nil || !res.User.LastSeenAt.IsZero() {
		t.Errorf("user = %+v", res.User)
	}
	if len(res.Events) != 2 {
		t.Fatalf("events = %d", len(res.Events))
	}
	e := res.Events[0]
	if e.Type != EventUserEnteredGeofence || !e.Type.Known() || e.Geofence.ExternalID != "lisbon-chiado" ||
		*e.Confidence != 3 || e.Location.Latitude() != 38.7102 || e.CreatedAt.Year() != 2026 {
		t.Errorf("event = %+v", e)
	}
	if res.Events[1].Type != "user.teleported" || res.Events[1].Type.Known() {
		t.Errorf("unknown event type not kept: %q", res.Events[1].Type)
	}
	if res.Country.Code != "PT" || res.Place != nil {
		t.Errorf("country/place = %+v %+v", res.Country, res.Place)
	}
}

func TestQueryParameters(t *testing.T) {
	var got []string
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.URL.Path+"?"+r.URL.RawQuery)
		_, _ = io.WriteString(w, `{}`)
	})
	ctx := context.Background()
	if _, err := c.SearchPlaces(ctx, &SearchPlacesParams{Latitude: 51.5072, Longitude: -0.1276, Radius: 500,
		Categories: []string{"cafe", "restaurant"}, Limit: 5}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Elevation(ctx, &ElevationParams{Units: Feet,
		Locations: []LatLng{{27.9881, 86.925}, {0.0000001, -118.2923}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Context(ctx, 38.7101, -9.1405); err != nil {
		t.Fatal(err)
	}
	after := time.Date(2026, 11, 1, 12, 0, 0, 0, time.FixedZone("X", 3600))
	if _, err := c.Events.List(ctx, &EventListParams{Types: []EventType{EventUserEnteredGeofence, EventUserExitedGeofence},
		CreatedAfter: after, Limit: 10}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Trips.List(ctx, &TripListParams{Status: []TripStatus{TripStarted}, Delayed: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Geofences.List(ctx, nil); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"/v1/search/places?categories=cafe%2Crestaurant&limit=5&near=51.5072%2C-0.1276&radius=500",
		"/v1/elevation?locations=27.9881%2C86.925%7C0.0000001%2C-118.2923&units=ft",
		"/v1/context?coordinates=38.7101%2C-9.1405",
		"/v1/events?createdAfter=2026-11-01T11%3A00%3A00Z&limit=10&types=user.entered_geofence%2Cuser.exited_geofence",
		"/v1/trips?delayed=true&status=started",
		"/v1/geofences?",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d requests: %v", len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("request %d:\n got %s\nwant %s", i, got[i], want[i])
		}
	}
}

func TestElevationRejectsBadPointCounts(t *testing.T) {
	c := NewClient(testKey, WithBaseURL("http://127.0.0.1:0"))
	if _, err := c.Elevation(context.Background(), &ElevationParams{}); err == nil {
		t.Error("no error for 0 points")
	}
	if _, err := c.Elevation(context.Background(), &ElevationParams{Locations: make([]LatLng, 101)}); err == nil {
		t.Error("no error for 101 points")
	}
}

func TestErrorMapping(t *testing.T) {
	cases := []struct {
		name       string
		handler    http.HandlerFunc
		status     int
		code, msg  string
		retryAfter time.Duration
	}{
		{"not found", func(w http.ResponseWriter, _ *http.Request) { apiError(w, 404, "not_found", "Geofence not found") },
			404, CodeNotFound, "Geofence not found", 0},
		{"secret key", func(w http.ResponseWriter, _ *http.Request) {
			apiError(w, 403, "secret_key_required", "This endpoint needs a secret key")
		}, 403, CodeSecretKeyRequired, "This endpoint needs a secret key", 0},
		{"plan limit", func(w http.ResponseWriter, _ *http.Request) { apiError(w, 402, "plan_limit", "Upgrade") },
			402, CodePlanLimit, "Upgrade", 0},
		{"quota", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Retry-After", "3600")
			apiError(w, 429, "monthly_quota_exceeded", "Monthly quota used up")
		}, 429, CodeMonthlyQuotaExceeded, "Monthly quota used up", time.Hour},
		{"non-JSON", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(500)
			_, _ = io.WriteString(w, "upstream exploded")
		}, 500, "", "upstream exploded", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			c, waits := newTest(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				tc.handler(w, r)
			})
			_, err := c.Geofences.Get(context.Background(), "store", "lisbon/chiado")
			var e *Error
			if !errors.As(err, &e) {
				t.Fatalf("err = %v (%T), want *Error", err, err)
			}
			if e.Status != tc.status || e.Code != tc.code || e.Message != tc.msg || e.RetryAfter != tc.retryAfter {
				t.Errorf("got %+v", e)
			}
			if !strings.Contains(e.Error(), tc.msg) {
				t.Errorf("Error() = %q", e.Error())
			}
			if calls.Load() != 1 || len(*waits) != 0 {
				t.Errorf("non-retryable error was retried: %d calls, waits %v", calls.Load(), *waits)
			}
		})
	}
}

func TestRetriesRateLimitHonouringRetryAfter(t *testing.T) {
	var calls atomic.Int32
	c, waits := newTest(t, func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) <= 2 {
			w.Header().Set("Retry-After", "2")
			apiError(w, 429, "rate_limited", "Too many requests for this key. Retry in 2s.")
			return
		}
		_, _ = io.WriteString(w, `{"trip":{"id":"t1","externalId":"order-1","status":"started"},"events":[]}`)
	})
	res, err := c.Trips.Update(context.Background(), "order-1", &TripUpdateParams{Status: TripStarted})
	if err != nil {
		t.Fatal(err)
	}
	if res.Trip.ID != "t1" || calls.Load() != 3 {
		t.Errorf("trip %+v after %d calls", res.Trip, calls.Load())
	}
	if len(*waits) != 2 || (*waits)[0] != 2*time.Second || (*waits)[1] != 2*time.Second {
		t.Errorf("waits = %v, want [2s 2s]", *waits)
	}
}

func TestRetriesGatewayErrorsWithBackoffThenGivesUp(t *testing.T) {
	var calls atomic.Int32
	c, waits := newTest(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		apiError(w, 503, "unavailable", "try later")
	})
	_, err := c.Users.Get(context.Background(), "u1")
	var e *Error
	if !errors.As(err, &e) || e.Status != 503 {
		t.Fatalf("err = %v", err)
	}
	if calls.Load() != 1+DefaultMaxRetries {
		t.Errorf("calls = %d, want %d", calls.Load(), 1+DefaultMaxRetries)
	}
	if len(*waits) != DefaultMaxRetries {
		t.Fatalf("waits = %v", *waits)
	}
	for i, d := range *waits {
		ceil := baseBackoff << uint(i)
		if d < ceil/10 || d > ceil {
			t.Errorf("wait %d = %v, want within [%v, %v]", i, d, ceil/10, ceil)
		}
	}
}

func TestMaxRetriesZeroDisablesRetries(t *testing.T) {
	var calls atomic.Int32
	c, _ := newTest(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(502)
	}, WithMaxRetries(0))
	if _, err := c.Users.Get(context.Background(), "u1"); err == nil {
		t.Fatal("want error")
	}
	if calls.Load() != 1 {
		t.Errorf("calls = %d", calls.Load())
	}
}

func TestNoRetryOnClientErrors(t *testing.T) {
	for _, status := range []int{400, 401, 403, 404, 409, 500} {
		var calls atomic.Int32
		c, _ := newTest(t, func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			apiError(w, status, "x", "y")
		})
		_, _ = c.Events.Get(context.Background(), "e1")
		if calls.Load() != 1 {
			t.Errorf("status %d: %d calls", status, calls.Load())
		}
	}
}

func TestRetriesNetworkErrors(t *testing.T) {
	var calls atomic.Int32
	c, waits := newTest(t, func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				_ = conn.Close() // drop the connection without a response
			}
			return
		}
		w.WriteHeader(204)
	})
	if err := c.Places.Delete(context.Background(), "p1"); err != nil {
		t.Fatalf("err = %v", err)
	}
	if calls.Load() != 2 || len(*waits) != 1 {
		t.Errorf("calls = %d waits = %v", calls.Load(), *waits)
	}
}

func TestNetworkErrorAfterRetriesIsTyped(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close() // nothing listens now
	c := NewClient(testKey, WithBaseURL(url), WithMaxRetries(1))
	c.sleep = func(context.Context, time.Duration) error { return nil }
	_, err := c.Users.Get(context.Background(), "u1")
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeNetworkError || e.Status != 0 || errors.Unwrap(e) == nil {
		t.Fatalf("err = %#v", err)
	}
}

func TestPerAttemptTimeoutIsRetried(t *testing.T) {
	var calls atomic.Int32
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
			return
		}
		_, _ = io.WriteString(w, `{"users":[]}`)
	}, WithTimeout(50*time.Millisecond))
	if _, err := c.Users.List(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Errorf("calls = %d", calls.Load())
	}
}

func TestContextCancellationStopsRequest(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	c, waits := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := c.Users.List(ctx, nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
	if time.Since(start) > time.Second || len(*waits) != 0 {
		t.Errorf("took %v, waits %v", time.Since(start), *waits)
	}
}

func TestContextCancelledDuringRetryWait(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "30")
		apiError(w, 429, "rate_limited", "slow down")
	}))
	defer srv.Close()
	c := NewClient(testKey, WithBaseURL(srv.URL)) // real sleep
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	start := time.Now()
	_, err := c.Users.List(ctx, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Errorf("waited %v despite cancellation", time.Since(start))
	}
}

func TestUpsertReportsCreatedAndEscapesPath(t *testing.T) {
	status := 201
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "PUT" || r.URL.EscapedPath() != "/v1/geofences/store/lisbon%2Fchiado" {
			t.Errorf("got %s %s", r.Method, r.URL.EscapedPath())
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["tag"] != "store" || body["externalId"] != "lisbon/chiado" || body["type"] != "circle" || body["radius"] != 150.0 {
			t.Errorf("body = %v", body)
		}
		center := body["center"].(map[string]any)["coordinates"].([]any)
		if center[0] != -9.1405 || center[1] != 38.7101 {
			t.Errorf("center = %v (want [lng, lat])", center)
		}
		writeJSON(w, status, map[string]any{"geofence": map[string]any{"id": "g1", "type": "circle", "tag": "store",
			"externalId": "lisbon/chiado", "radius": 150, "enabled": true, "createdAt": "2026-11-17T10:00:00Z"}})
	})
	p := &GeofenceParams{Type: GeofenceCircle, Center: NewPoint(38.7101, -9.1405), Radius: Float64(150)}
	g, created, err := c.Geofences.Upsert(context.Background(), "store", "lisbon/chiado", p)
	if err != nil || !created || g.ID != "g1" || *g.Radius != 150 {
		t.Fatalf("g=%+v created=%v err=%v", g, created, err)
	}
	if p.Tag != "" {
		t.Error("Upsert modified the caller's params")
	}
	status = 200
	if _, created, _ = c.Geofences.Upsert(context.Background(), "store", "lisbon/chiado", p); created {
		t.Error("created = true for a 200")
	}
}

func TestDeleteNoContent(t *testing.T) {
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "DELETE" || r.URL.Path != "/v1/trips/order-1" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		w.WriteHeader(204)
	})
	if err := c.Trips.Delete(context.Background(), "order-1"); err != nil {
		t.Fatal(err)
	}
}

func TestBodyEncodings(t *testing.T) {
	var bodies []string
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, r.URL.Path+" "+string(b))
		_, _ = io.WriteString(w, `{"blocked":2,"unblocked":1}`)
	})
	ctx := context.Background()
	_, _ = c.Trips.Update(ctx, "t1", &TripUpdateParams{Status: TripStarted, ClearScheduledArrivalAt: true})
	n, err := c.Fraud.Block(ctx, FraudBlock{UserID: "a", Duration: time.Hour}, FraudBlock{UserID: "b"})
	if err != nil || n != 2 {
		t.Fatalf("Block = %d, %v", n, err)
	}
	if n, _ := c.Fraud.Unblock(ctx, "a"); n != 1 {
		t.Errorf("Unblock = %d", n)
	}
	_, _ = c.Events.Verify(ctx, "e1", VerificationAccepted)
	want := []string{
		`/v1/trips/t1 {"status":"started","scheduledArrivalAt":null}`,
		`/v1/fraud/block {"items":[{"userId":"a","durationMs":3600000},{"userId":"b"}]}`,
		`/v1/fraud/unblock {"items":[{"userId":"a"}]}`,
		`/v1/events/e1/verification {"verification":"accepted"}`,
	}
	for i := range want {
		if i >= len(bodies) || strings.TrimSpace(bodies[i]) != want[i] {
			t.Errorf("request %d:\n got %v\nwant %s", i, bodies, want[i])
		}
	}
}

func TestBearerKeyIsSentAsGiven(t *testing.T) {
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer pk_live_example" {
			t.Errorf("Authorization = %q", got)
		}
		_, _ = io.WriteString(w, `{}`)
	})
	c.key = "Bearer pk_live_example"
	if _, err := c.Context(context.Background(), 1, 2); err != nil {
		t.Fatal(err)
	}
}

func TestParseRetryAfter(t *testing.T) {
	if d := parseRetryAfter("1.5"); d != 1500*time.Millisecond {
		t.Errorf("seconds: %v", d)
	}
	if d := parseRetryAfter(time.Now().Add(time.Minute).UTC().Format(http.TimeFormat)); d < 50*time.Second || d > time.Minute {
		t.Errorf("date: %v", d)
	}
	if d := parseRetryAfter("soon"); d != 0 {
		t.Errorf("garbage: %v", d)
	}
}

func TestPolygonHelper(t *testing.T) {
	g := NewPolygon([][2]float64{{0, 0}, {1, 0}, {1, 1}, {0, 0}})
	b, _ := json.Marshal(g)
	if string(b) != `{"type":"Polygon","coordinates":[[[0,0],[1,0],[1,1],[0,0]]]}` {
		t.Errorf("got %s", b)
	}
}
