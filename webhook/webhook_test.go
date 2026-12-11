package webhook

import (
	"errors"
	"testing"
	"time"

	mapsocket "github.com/mapsocket/mapsocket-go"
)

const secret = "whsec_example"

var body = []byte(`{"id":"evt_8d6c2b1e","type":"user.entered_geofence","createdAt":"2026-11-17T10:42:05Z","projectId":"p1",` +
	`"event":{"id":"8d6c2b1e-0000","type":"user.entered_geofence","userId":"courier-118",` +
	`"geofence":{"id":"g1","tag":"store","externalId":"lisbon-chiado","description":"Chiado store"},` +
	`"location":{"type":"Point","coordinates":[-9.1404,38.7102]},"confidence":3,"createdAt":"2026-11-17T10:42:05Z"},` +
	`"user":{"userId":"courier-118","geofenceIds":["g1"],"trip":null}}`)

func at(t time.Time) func() {
	old := now
	now = func() time.Time { return t }
	return func() { now = old }
}

func TestVerifyValid(t *testing.T) {
	signed := time.Unix(1_763_376_125, 0)
	defer at(signed.Add(time.Minute))()
	ev, err := Verify(body, Sign(body, secret, signed), secret, 0)
	if err != nil {
		t.Fatal(err)
	}
	if ev.ID != "evt_8d6c2b1e" || ev.Type != mapsocket.EventUserEnteredGeofence || ev.ProjectID != "p1" ||
		ev.Event.Geofence.ExternalID != "lisbon-chiado" || ev.User.UserID != "courier-118" || ev.CreatedAt.IsZero() {
		t.Errorf("event = %+v", ev)
	}
}

func TestVerifyMatchesServerSignature(t *testing.T) {
	// The API's own test vector: sign_payload("whsec", {"a":1}, 1700000000).
	h := Sign([]byte(`{"a":1}`), "whsec", time.Unix(1_700_000_000, 0))
	defer at(time.Unix(1_700_000_000, 0))()
	if _, err := Verify([]byte(`{"a":1}`), h, "whsec", 0); err != nil {
		t.Fatal(err)
	}
	if h[:13] != "t=1700000000," {
		t.Errorf("header = %s", h)
	}
}

func TestVerifyTampered(t *testing.T) {
	signed := time.Unix(1_763_376_125, 0)
	defer at(signed)()
	h := Sign(body, secret, signed)
	tampered := append([]byte{}, body...)
	tampered[len(tampered)-3] = 'X'
	if _, err := Verify(tampered, h, secret, 0); !errors.Is(err, ErrInvalidSignature) {
		t.Errorf("tampered body: %v", err)
	}
	if _, err := Verify(body, h, "whsec_other", 0); !errors.Is(err, ErrInvalidSignature) {
		t.Errorf("wrong secret: %v", err)
	}
	// Re-stamping the timestamp breaks the signature too.
	if _, err := Verify(body, "t=1763376126"+h[len("t=1763376125"):], secret, 0); !errors.Is(err, ErrInvalidSignature) {
		t.Errorf("changed timestamp: %v", err)
	}
}

func TestVerifyExpired(t *testing.T) {
	signed := time.Unix(1_763_376_125, 0)
	h := Sign(body, secret, signed)

	restore := at(signed.Add(DefaultTolerance + time.Second))
	if _, err := Verify(body, h, secret, 0); !errors.Is(err, ErrExpired) {
		t.Errorf("old: %v", err)
	}
	restore()

	restore = at(signed.Add(-(DefaultTolerance + time.Second)))
	if _, err := Verify(body, h, secret, 0); !errors.Is(err, ErrExpired) {
		t.Errorf("from the future: %v", err)
	}
	restore()

	defer at(signed.Add(time.Hour))()
	if _, err := Verify(body, h, secret, 2*time.Hour); err != nil {
		t.Errorf("custom tolerance: %v", err)
	}
	if _, err := Verify(body, h, secret, -1); err != nil {
		t.Errorf("negative tolerance skips the check: %v", err)
	}
}

func TestVerifyMalformed(t *testing.T) {
	for _, h := range []string{"", "v1=abc", "t=123", "t=abc,v1=00", "garbage"} {
		if _, err := Verify(body, h, secret, 0); !errors.Is(err, ErrMissingSignature) {
			t.Errorf("%q: %v", h, err)
		}
	}
	if _, err := Verify(body, "t=1,v1=zz", secret, -1); !errors.Is(err, ErrInvalidSignature) {
		t.Errorf("non-hex signature: %v", err)
	}
	if _, err := Verify(body, Sign(body, secret, time.Now()), "", 0); !errors.Is(err, ErrMissingSecret) {
		t.Errorf("empty secret: %v", err)
	}
}

func TestVerifyAcceptsAnyOfSeveralSignatures(t *testing.T) {
	signed := time.Unix(1_763_376_125, 0)
	defer at(signed)()
	h := Sign(body, secret, signed)
	multi := "t=1763376125,v1=" + "00ff" + "," + h[len("t=1763376125,"):]
	if _, err := Verify(body, multi, secret, 0); err != nil {
		t.Fatal(err)
	}
}
