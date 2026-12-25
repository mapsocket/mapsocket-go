package mapsocket

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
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
			"jumped":false,"inaccurate":false,"countryNotAllowed":false,"wouldSuppressEvents":true,"wouldBlock":true,
			"device":{"platform":"android","verdict":"failed","attestedAt":"2026-12-25T09:00:00.000Z","expiresAt":"2026-12-26T09:00:00.000Z"}},
			"country":{"type":"country","code":"PT","name":"Portugal","allowed":true}}`)
	})
	recorded := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	res, err := c.Fraud.Check(context.Background(), &FraudCheckParams{
		Latitude: 38.7, Longitude: -9.1, Accuracy: Float64(5), Speed: Float64(1.5), Course: Float64(270),
		Emulator: Bool(false), Rooted: Bool(false), Webdriver: Bool(true), IP: String("203.0.113.7"), TimeZone: String("Europe/Lisbon"),
		RecordedAt: &recorded,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"latitude": 38.7, "longitude": -9.1, "accuracy": 5.0, "speed": 1.5, "course": 270.0,
		"emulator": false, "rooted": false, "webdriver": true, "ip": "203.0.113.7", "timeZone": "Europe/Lisbon",
		"recordedAt": "2026-12-20T10:00:00Z"}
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
	for _, code := range []FraudSignalCode{FraudSignalIntegrityFailed, FraudSignalAttestationFailed,
		FraudSignalNoAttestation, FraudSignalTimeZoneMismatch} {
		if !code.Known() {
			t.Errorf("%s should be known", code)
		}
	}
	if d := f.Device; d == nil || d.Platform != FraudPlatformAndroid || d.Verdict != FraudVerdictFailed ||
		!d.AttestedAt.Equal(time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)) || d.ExpiresAt == nil ||
		!d.ExpiresAt.Equal(time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)) {
		t.Errorf("device = %+v", f.Device)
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

func TestFraudChallengeAndAttest(t *testing.T) {
	var bodies []map[string]any
	nonce := strings.Repeat("n", 43)
	for _, key := range []string{"sk_live_example", "pk_live_example"} {
		bodies = nil
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if got := r.Header.Get("Authorization"); !strings.Contains(got, key) {
				t.Errorf("Authorization = %q, want the %s key", got, key)
			}
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			bodies = append(bodies, body)
			switch {
			case r.Method == "POST" && r.URL.Path == "/v1/fraud/challenge":
				_, _ = io.WriteString(w, `{"nonce":"`+nonce+`","expiresAt":"2026-12-25T10:05:00.000Z"}`)
			case r.Method == "POST" && r.URL.Path == "/v1/fraud/attest" && body["platform"] == "android":
				_, _ = io.WriteString(w, `{"verdict":"passed","expiresAt":"2026-12-26T10:00:00.000Z"}`)
			case r.Method == "POST" && r.URL.Path == "/v1/fraud/attest":
				_, _ = io.WriteString(w, `{"verdict":"unknown","expiresAt":null}`)
			default:
				t.Errorf("got %s %s", r.Method, r.URL.Path)
			}
		}))
		c := NewClient(key, WithBaseURL(srv.URL))
		ctx := context.Background()

		ch, err := c.Fraud.Challenge(ctx, &FraudChallengeParams{Platform: FraudPlatformAndroid, UserID: "u1", DeviceID: "d1"})
		if err != nil {
			t.Fatal(err)
		}
		if ch.Nonce != nonce || !ch.ExpiresAt.Equal(time.Date(2026, 12, 25, 10, 5, 0, 0, time.UTC)) {
			t.Errorf("challenge = %+v", ch)
		}
		res, err := c.Fraud.Attest(ctx, &FraudAttestParams{Platform: FraudPlatformAndroid, UserID: "u1", DeviceID: "d1",
			Nonce: ch.Nonce, Token: String("tok")})
		if err != nil {
			t.Fatal(err)
		}
		if res.Verdict != FraudVerdictPassed || res.ExpiresAt == nil || !res.Verdict.Known() {
			t.Errorf("attest = %+v", res)
		}
		ios, err := c.Fraud.Attest(ctx, &FraudAttestParams{Platform: FraudPlatformIOS, UserID: "u1", DeviceID: "d2",
			Nonce: nonce, KeyID: String("a2V5"), Attestation: String("YXR0")})
		if err != nil {
			t.Fatal(err)
		}
		if ios.Verdict != FraudVerdictUnknown || ios.ExpiresAt != nil {
			t.Errorf("attest ios = %+v", ios)
		}
		want := []map[string]any{
			{"platform": "android", "userId": "u1", "deviceId": "d1"},
			{"platform": "android", "userId": "u1", "deviceId": "d1", "nonce": nonce, "token": "tok"},
			{"platform": "ios", "userId": "u1", "deviceId": "d2", "nonce": nonce, "keyId": "a2V5", "attestation": "YXR0"},
		}
		if !reflect.DeepEqual(bodies, want) {
			t.Errorf("bodies = %v, want %v", bodies, want)
		}
		srv.Close()
	}

	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) { t.Error("nil params were sent") })
	if _, err := c.Fraud.Challenge(context.Background(), nil); err == nil {
		t.Error("nil challenge params accepted")
	}
	if _, err := c.Fraud.Attest(context.Background(), nil); err == nil {
		t.Error("nil attest params accepted")
	}
	if FraudVerdict("revoked").Known() {
		t.Error("an unknown verdict reported as known")
	}
}

func TestFraudAttestationErrors(t *testing.T) {
	for _, tc := range []struct {
		status int
		code   string
	}{
		{402, CodePlanLimit},
		{409, CodeAttestationOff},
		{409, CodeAttestationNotConfigured},
		{409, CodeAttestationKeyUnknown},
		{400, CodeInvalidNonce},
		{400, CodeInvalidAttestation},
	} {
		c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) { apiError(w, tc.status, tc.code, tc.code) })
		_, err := c.Fraud.Challenge(context.Background(), &FraudChallengeParams{Platform: FraudPlatformIOS, UserID: "u1", DeviceID: "d1"})
		var e *Error
		if !errors.As(err, &e) || e.Status != tc.status || e.Code != tc.code {
			t.Errorf("challenge %d %s: err = %v", tc.status, tc.code, err)
		}
		_, err = c.Fraud.Attest(context.Background(), &FraudAttestParams{Platform: FraudPlatformIOS, UserID: "u1",
			DeviceID: "d1", Nonce: "n", KeyID: String("k"), Assertion: String("a")})
		if !errors.As(err, &e) || e.Status != tc.status || e.Code != tc.code {
			t.Errorf("attest %d %s: err = %v", tc.status, tc.code, err)
		}
	}
}

func TestTrackSendsTimeZone(t *testing.T) {
	var body map[string]any
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = io.WriteString(w, `{"user":{"userId":"u1","fraud":{"passed":true,"device":{"platform":"ios","verdict":"passed",
			"attestedAt":"2026-12-25T09:00:00.000Z","expiresAt":"2026-12-26T09:00:00.000Z"}}},"events":[],"geofences":[]}`)
	})
	res, err := c.Track(context.Background(), &TrackParams{UserID: "u1", Latitude: 1, Longitude: 2, TimeZone: String("Asia/Karachi")})
	if err != nil {
		t.Fatal(err)
	}
	if body["timeZone"] != "Asia/Karachi" {
		t.Errorf("body = %v", body)
	}
	if d := res.User.Fraud.Device; d == nil || d.Platform != FraudPlatformIOS || d.Verdict != FraudVerdictPassed {
		t.Errorf("device = %+v", d)
	}
}

func TestFraudAttestRetriesOnlyRateLimited(t *testing.T) {
	params := &FraudAttestParams{Platform: FraudPlatformAndroid, UserID: "u1", DeviceID: "d1", Nonce: "n", Token: String("t")}
	for _, first := range []int{503, 502, 504} {
		var calls atomic.Int32
		c, waits := newTest(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if calls.Load() == 1 {
				apiError(w, first, "unavailable", "down")
				return
			}
			apiError(w, 400, CodeInvalidNonce, "nonce used")
		})
		_, err := c.Fraud.Attest(context.Background(), params)
		var e *Error
		if !errors.As(err, &e) || e.Status != first {
			t.Errorf("%d: err = %v, want the %d", first, err, first)
		}
		if calls.Load() != 1 || len(*waits) != 0 {
			t.Errorf("%d: %d calls, %d waits; want no retry", first, calls.Load(), len(*waits))
		}
	}

	// A connection that drops before any response isn't retried either.
	var calls atomic.Int32
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if calls.Load() == 1 {
			hj, _ := w.(http.Hijacker)
			conn, _, _ := hj.Hijack()
			_ = conn.Close()
			return
		}
		apiError(w, 400, CodeInvalidNonce, "nonce used")
	})
	_, err := c.Fraud.Attest(context.Background(), params)
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeNetworkError || calls.Load() != 1 {
		t.Errorf("network error: err = %v, %d calls", err, calls.Load())
	}

	// 429 rate_limited is retried.
	calls.Store(0)
	c, waits := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if calls.Load() == 1 {
			w.Header().Set("Retry-After", "1")
			apiError(w, 429, CodeRateLimited, "slow down")
			return
		}
		_, _ = io.WriteString(w, `{"verdict":"passed","expiresAt":null}`)
	})
	res, err := c.Fraud.Attest(context.Background(), params)
	if err != nil || res.Verdict != FraudVerdictPassed || calls.Load() != 2 || len(*waits) != 1 {
		t.Errorf("429: res = %+v, err = %v, %d calls, waits %v", res, err, calls.Load(), *waits)
	}

	// Challenge keeps the usual retries.
	calls.Store(0)
	c, _ = newTest(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if calls.Load() == 1 {
			apiError(w, 503, "unavailable", "down")
			return
		}
		_, _ = io.WriteString(w, `{"nonce":"n","expiresAt":"2026-12-25T10:05:00.000Z"}`)
	})
	if _, err := c.Fraud.Challenge(context.Background(), &FraudChallengeParams{Platform: FraudPlatformIOS, UserID: "u1",
		DeviceID: "d1"}); err != nil || calls.Load() != 2 {
		t.Errorf("challenge: err = %v, %d calls", err, calls.Load())
	}
}
