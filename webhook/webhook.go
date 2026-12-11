// Package webhook verifies and parses MapSocket webhook deliveries.
//
// MapSocket POSTs JSON with the headers
//
//	mapsocket-event: <event type>
//	mapsocket-signature: t=<unix seconds>,v1=<hex HMAC-SHA256(secret, "<t>.<raw body>")>
//
// Pass the raw request body (before any JSON decoding) and the mapsocket-signature header to Verify.
package webhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	mapsocket "github.com/mapsocket/mapsocket-go"
)

// Header names MapSocket sets on deliveries.
const (
	SignatureHeader = "mapsocket-signature"
	EventHeader     = "mapsocket-event"
)

// DefaultTolerance is how old a signature may be when Verify is given a tolerance of 0.
const DefaultTolerance = 5 * time.Minute

// Errors Verify returns. Check them with errors.Is.
var (
	ErrMissingSignature = errors.New("mapsocket webhook: missing or malformed signature header")
	ErrInvalidSignature = errors.New("mapsocket webhook: signature does not match")
	ErrExpired          = errors.New("mapsocket webhook: signature timestamp outside the tolerance")
	ErrMissingSecret    = errors.New("mapsocket webhook: empty webhook secret")
)

// Event is one webhook delivery: the event and the user as it is after the update that fired it.
type Event struct {
	// ID is the delivery's event id (evt_…).
	ID        string              `json:"id"`
	Type      mapsocket.EventType `json:"type"`
	CreatedAt mapsocket.Time      `json:"createdAt"`
	ProjectID string              `json:"projectId"`
	// Test is true for deliveries sent with the dashboard's "Send test" button.
	Test  bool                   `json:"test,omitempty"`
	Event mapsocket.Event        `json:"event"`
	User  *mapsocket.TrackedUser `json:"user"`
}

// now is replaced in tests.
var now = time.Now

// Verify checks a delivery's signature and returns the parsed event. tolerance bounds how far the signature's
// timestamp may be from now (either way); 0 means DefaultTolerance (5 minutes), a negative value skips the
// check. The comparison is constant-time.
func Verify(rawBody []byte, signatureHeader, secret string, tolerance time.Duration) (*Event, error) {
	if secret == "" {
		return nil, ErrMissingSecret
	}
	ts, sigs, err := parseHeader(signatureHeader)
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(strconv.FormatInt(ts, 10)))
	mac.Write([]byte("."))
	mac.Write(rawBody)
	want := mac.Sum(nil)

	ok := false
	for _, s := range sigs {
		if got, err := hex.DecodeString(s); err == nil && hmac.Equal(got, want) {
			ok = true
		}
	}
	if !ok {
		return nil, ErrInvalidSignature
	}
	if tolerance == 0 {
		tolerance = DefaultTolerance
	}
	if tolerance > 0 {
		age := now().Sub(time.Unix(ts, 0))
		if age < 0 {
			age = -age
		}
		if age > tolerance {
			return nil, ErrExpired
		}
	}
	var ev Event
	if err := json.Unmarshal(rawBody, &ev); err != nil {
		return nil, fmt.Errorf("mapsocket webhook: decoding body: %w", err)
	}
	return &ev, nil
}

// Sign returns a mapsocket-signature header value for body, as MapSocket computes it. Useful in tests.
func Sign(body []byte, secret string, t time.Time) string {
	ts := strconv.FormatInt(t.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "."))
	mac.Write(body)
	return "t=" + ts + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}

// parseHeader reads "t=<unix>,v1=<hex>[,v1=<hex>…]".
func parseHeader(h string) (int64, []string, error) {
	var (
		ts    int64
		hasTS bool
		sigs  []string
	)
	for _, part := range strings.Split(h, ",") {
		k, v, found := strings.Cut(strings.TrimSpace(part), "=")
		if !found {
			continue
		}
		switch k {
		case "t":
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil {
				return 0, nil, ErrMissingSignature
			}
			ts, hasTS = n, true
		case "v1":
			sigs = append(sigs, v)
		}
	}
	if !hasTS || len(sigs) == 0 {
		return 0, nil, ErrMissingSignature
	}
	return ts, sigs, nil
}
