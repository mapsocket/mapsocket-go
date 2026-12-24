package mapsocket

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"testing"
	"time"
)

func TestFraudCheckSendsAFixAndDecodesTheScore(t *testing.T) {
	var bodies []map[string]any
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/fraud/check" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		bodies = append(bodies, body)
		_, _ = io.WriteString(w, `{"fraud":{"passed":false,"score":85,"level":"high",
			"signals":[{"code":"fraud_automation","weight":40,"data":{}},{"code":"fraud_new_kind","weight":45,"data":{"x":1}}],
			"failureReasons":["fraud_automation","fraud_new_kind"],"blocked":false,"bypassed":false,"mocked":false,
			"jumped":false,"inaccurate":false,"countryNotAllowed":false,"wouldSuppressEvents":true,"wouldBlock":true},
			"country":{"type":"country","code":"PT","name":"Portugal","allowed":true}}`)
	})
	recorded := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	res, err := c.Fraud.Check(context.Background(), &FraudCheckParams{
		Latitude: 38.7, Longitude: -9.1, Accuracy: Float64(5), Speed: Float64(1.5), Course: Float64(270),
		Emulator: Bool(false), Rooted: Bool(false), Webdriver: Bool(true), IP: String("203.0.113.7"), RecordedAt: &recorded,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"latitude": 38.7, "longitude": -9.1, "accuracy": 5.0, "speed": 1.5, "course": 270.0,
		"emulator": false, "rooted": false, "webdriver": true, "ip": "203.0.113.7", "recordedAt": "2026-12-20T10:00:00Z"}
	if !reflect.DeepEqual(bodies[0], want) {
		t.Errorf("body = %v, want %v (no userId when empty)", bodies[0], want)
	}
	f := res.Fraud
	if f.Passed || f.Score != 85 || f.Level != FraudLevelHigh || !f.WouldSuppressEvents || !f.WouldBlock ||
		len(f.Signals) != 2 || f.Signals[0].Code != FraudSignalAutomation || f.Signals[0].Weight != 40 {
		t.Errorf("fraud = %+v", f)
	}
	if !FraudSignalIPTor.Known() || !FraudSignalIPFar.Known() {
		t.Error("network signal codes should be known")
	}
	if f.Signals[1].Code.Known() || f.Signals[1].Data["x"] != 1.0 {
		t.Errorf("unknown signal = %+v", f.Signals[1])
	}
	if res.Country == nil || res.Country.Code != "PT" {
		t.Errorf("country = %+v", res.Country)
	}

	// With a user id (and converted from TrackParams), userId is sent.
	tp := TrackParams{UserID: "u1", Latitude: 1, Longitude: 2}
	fp := FraudCheckParams(tp)
	if _, err := c.Fraud.Check(context.Background(), &fp); err != nil {
		t.Fatal(err)
	}
	if bodies[1]["userId"] != "u1" {
		t.Errorf("body = %v", bodies[1])
	}
	if _, err := c.Fraud.Check(context.Background(), nil); err == nil {
		t.Error("nil params accepted")
	}
}

func TestFraudCheckPlanLimit(t *testing.T) {
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		apiError(w, 402, CodePlanLimit, "Fraud rules need a paid plan")
	})
	_, err := c.Fraud.Check(context.Background(), &FraudCheckParams{Latitude: 1, Longitude: 2})
	var e *Error
	if !errors.As(err, &e) || e.Status != 402 || e.Code != CodePlanLimit {
		t.Fatalf("err = %v", err)
	}
}

func TestFraudGetUserEscapesAndDecodes(t *testing.T) {
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.EscapedPath() != "/v1/fraud/users/a%2Fb%20c" {
			t.Errorf("got %s %s", r.Method, r.URL.EscapedPath())
		}
		_, _ = io.WriteString(w, `{"userId":"a/b c","fraud":{"passed":false,"blocked":true,"blockDescription":"spoofing",
			"score":100,"level":"high","signals":[{"code":"user_blocked","weight":100,"data":{}}],"failureReasons":["user_blocked"]},
			"signals":[{"id":"0b6f0c4e-6a1d-4c1e-9d0b-2f7e3c1a9b10","userId":"a/b c","deviceId":null,"code":"fraud_teleport_pattern",
			"weight":50,"data":{"returnedWithinMeters":120},"createdAt":"2026-12-20T10:00:00.000Z"}]}`)
	})
	res, err := c.Fraud.GetUser(context.Background(), "a/b c")
	if err != nil {
		t.Fatal(err)
	}
	if res.UserID != "a/b c" || !res.Fraud.Blocked || res.Fraud.Score == nil || *res.Fraud.Score != 100 ||
		res.Fraud.Level != FraudLevelHigh || res.Fraud.BlockDescription == nil || *res.Fraud.BlockDescription != "spoofing" ||
		len(res.Fraud.Signals) != 1 || res.Fraud.Signals[0].Code != FraudSignalUserBlocked {
		t.Errorf("fraud = %+v", res.Fraud)
	}
	s := res.Signals
	if len(s) != 1 || s[0].Code != FraudSignalTeleportPattern || s[0].DeviceID != nil || s[0].Weight != 50 ||
		!s[0].CreatedAt.Equal(time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("signals = %+v", s)
	}
}

func TestDotPathSegmentsAreRefused(t *testing.T) {
	calls := 0
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) { calls++ })
	for _, id := range []string{".", ".."} {
		_, err := c.Fraud.GetUser(context.Background(), id)
		var e *Error
		if !errors.As(err, &e) || e.Code != CodeInvalidRequest || e.Status != 0 {
			t.Errorf("GetUser(%q) err = %v", id, err)
		}
		if err := c.Users.Delete(context.Background(), id); err == nil {
			t.Errorf("Users.Delete(%q) was sent", id)
		}
	}
	if calls != 0 {
		t.Errorf("%d requests reached the server", calls)
	}
	// Dots inside a value are fine.
	if esc("a.b") != "a.b" || esc("...") != "..." {
		t.Error("dots inside a value were changed")
	}
}

func TestFraudListSignalsQuery(t *testing.T) {
	var got []string
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/v1/fraud/signals" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		got = append(got, r.URL.RawQuery)
		writeJSON(w, 200, map[string]any{"signals": []map[string]any{{"id": "s1", "code": "fraud_emulator", "weight": 40}}})
	})
	signals, err := c.Fraud.ListSignals(context.Background(), &FraudSignalListParams{
		UserID: "u 1", Code: FraudSignalEmulator, Since: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Before: "s9", Limit: 10,
	})
	if err != nil || len(signals) != 1 || signals[0].ID != "s1" || signals[0].Code != FraudSignalEmulator {
		t.Fatalf("signals = %+v err = %v", signals, err)
	}
	if _, err := c.Fraud.ListSignals(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	want := []string{"before=s9&code=fraud_emulator&limit=10&since=2026-12-01T00%3A00%3A00Z&userId=u+1", ""}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("queries = %q, want %q", got, want)
	}
}

func TestTrackSendsDeviceSignalsAndDecodesUserFraud(t *testing.T) {
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["speed"] != 0.0 || body["course"] != 0.0 || body["emulator"] != true || body["rooted"] != true ||
			body["webdriver"] != false {
			t.Errorf("body = %v", body)
		}
		_, _ = io.WriteString(w, `{"user":{"userId":"u1","fraud":{"passed":true,"score":30,"level":"medium",
			"signals":[{"code":"fraud_speed_mismatch","weight":30,"data":{"reportedSpeed":0,"derivedSpeed":12.5}}]}},
			"events":[{"id":"e1","type":"user.failed_fraud_check","userId":"u1","createdAt":"2026-12-20T10:00:00Z"},
			{"id":"e2","type":"user.blocked","userId":"u1","createdAt":"2026-12-20T10:00:00Z"}],"geofences":[]}`)
	})
	res, err := c.Track(context.Background(), &TrackParams{UserID: "u1", Latitude: 1, Longitude: 2,
		Speed: Float64(0), Course: Float64(0), Emulator: Bool(true), Rooted: Bool(true), Webdriver: Bool(false)})
	if err != nil {
		t.Fatal(err)
	}
	f := res.User.Fraud
	if f == nil || f.Score == nil || *f.Score != 30 || f.Level != FraudLevelMedium || !f.Level.Known() ||
		len(f.Signals) != 1 || f.Signals[0].Code != FraudSignalSpeedMismatch {
		t.Errorf("fraud = %+v", f)
	}
	if res.Events[0].Type != EventUserFailedFraudCheck || res.Events[1].Type != EventUserBlocked ||
		!res.Events[0].Type.Known() || !res.Events[1].Type.Known() {
		t.Errorf("events = %+v", res.Events)
	}
	if FraudLevel("extreme").Known() || FraudSignalCode("fraud_new").Known() {
		t.Error("unknown values reported as known")
	}
}
