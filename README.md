# MapSocket Go SDK

The official Go client for the [MapSocket API](https://mapsocket.com/docs/api/): location tracking, geofences,
trips, events, places, beacons, elevation and fraud checks. Standard library only, Go 1.22+.

## Install

```sh
go get github.com/mapsocket/mapsocket-go
```

## Quick start

Use a **secret key** (`sk_live_…`) on your server. Keep it out of source control and out of apps and browsers.

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"

	mapsocket "github.com/mapsocket/mapsocket-go"
)

func main() {
	client := mapsocket.NewClient(os.Getenv("MAPSOCKET_SECRET_KEY")) // e.g. sk_live_example
	ctx := context.Background()

	// A 150 m circle around a store.
	_, err := client.Geofences.Create(ctx, &mapsocket.GeofenceParams{
		Type:        mapsocket.GeofenceCircle,
		Tag:         "store",
		ExternalID:  "lisbon-chiado",
		Center:      mapsocket.NewPoint(38.7101, -9.1405), // latitude, longitude
		Radius:      mapsocket.Float64(150),
		Description: mapsocket.String("Chiado store"),
	})
	if err != nil {
		log.Fatal(err)
	}

	// A location update. The response says which geofences the user is in and what events fired.
	res, err := client.Track(ctx, &mapsocket.TrackParams{
		UserID:    "courier-118",
		Latitude:  38.7102,
		Longitude: -9.1404,
		Accuracy:  mapsocket.Float64(12),
	})
	var apiErr *mapsocket.Error
	if errors.As(err, &apiErr) {
		log.Fatalf("MapSocket said %d %s: %s", apiErr.Status, apiErr.Code, apiErr.Message)
	} else if err != nil {
		log.Fatal(err)
	}
	for _, e := range res.Events {
		if e.Geofence != nil {
			fmt.Println(e.Type, e.Geofence.ExternalID) // user.entered_geofence lisbon-chiado
		}
	}
}
```

More in [`examples/`](examples).

## What's covered

| | |
|---|---|
| `client.Track` | `POST /v1/track` |
| `client.Context` | `GET /v1/context` |
| `client.SearchPlaces` | `GET /v1/search/places` |
| `client.Elevation` | `GET /v1/elevation` (up to 100 points) |
| `client.Geofences` | `List`, `Create`, `Get`, `Upsert`, `Delete`, `Import`, `Search`, `Check`, `CheckOne`, `ListUsers` |
| `client.Trips` | `List`, `Create`, `Get`, `Update`, `Delete` |
| `client.Events` | `List`, `Get`, `Delete`, `Verify` |
| `client.Users` | `List`, `Get`, `Delete`, `Search` |
| `client.Beacons` | `List`, `Create`, `Get`, `Upsert`, `Delete` |
| `client.Places` | `List`, `Create`, `Delete` (your custom places) |
| `client.Fraud` | `Check` (`POST /v1/fraud/check`, paid plans), `GetUser` (`GET /v1/fraud/users/{userId}`), `ListSignals` (`GET /v1/fraud/signals`), `Block`, `Unblock`, `Challenge` (`POST /v1/fraud/challenge`), `Attest` (`POST /v1/fraud/attest`) |

Every method takes a `context.Context` first. Optional fields are pointers; `mapsocket.String`, `Bool`, `Int`,
`Float64` and the generic `mapsocket.Ptr` make them. Coordinates in GeoJSON (`Point.Coordinates`) are
`[longitude, latitude]`; `NewPoint` takes latitude first.

`EventType`, `FraudLevel`, `FraudSignalCode` and `FraudVerdict` are string types with constants for the known values; values the
SDK doesn't know yet decode as they are, and `Known()` tells them apart. `Fraud.Check` takes a `FraudCheckParams`,
which has the fields of `TrackParams` with `UserID` optional: convert one with `mapsocket.FraudCheckParams(p)`.

Set `IP` on `TrackParams` (and so on `FraudCheckParams`) to the end user's IP so the network signals (Tor, datacenter,
IP country) run on their address rather than your server's. Without it, those signals are skipped. They run on paid
plans once the project turns on network signals in its fraud settings. MapSocket keeps only facts derived from the
IP (returned as `Network`), never the address.

Set `TimeZone` to the device's IANA time zone (e.g. `"Europe/Lisbon"`, at most 64 characters) for the time-zone
signal (`fraud_timezone_mismatch`, arriving with an API update), which compares it with the zone at the coordinate.
A name the API doesn't know is ignored (no signal); one over 64 characters is refused with 400 `invalid_input`.

Device attestation (Play Integrity on Android, App Attest on iOS) normally runs inside the MapSocket mobile SDKs.
`Fraud.Challenge` and `Fraud.Attest` are for relaying it through your server for your own app, with either key: get
a nonce, have the app produce a token (Android, `Token`) or an attestation or assertion (iOS, `KeyID` with
`Attestation` the first time, then `Assertion`) with it, and send that back. The verdict is stored for the device and
returned as `Device` (`Platform`, `Verdict`, `AttestedAt`, `ExpiresAt`; nil when there's none), and a failed verdict
raises `fraud_integrity_failed` or `fraud_attestation_failed`. Both need a paid plan and attestation turned on and set
up in the project's fraud settings, else 402 `CodePlanLimit`, 409 `CodeAttestationOff` or
`CodeAttestationNotConfigured`. A nonce is single use and lasts 5 minutes: `Attest` answers 400 `CodeInvalidNonce`
for a used or expired one, and the fix is a new `Challenge`. For that reason `Attest` isn't retried after an error
that may have reached the API (a network error, timeout or 5xx), only after 429 `rate_limited`. Other errors: 400 `CodeInvalidAttestation`, 409 `CodeAttestationKeyUnknown` and 429 `rate_limited`
(10 challenges a minute per device).

## Options

```go
client := mapsocket.NewClient(key,
	mapsocket.WithBaseURL("https://api.mapsocket.com"), // default
	mapsocket.WithTimeout(10*time.Second),              // per attempt; default 10 s
	mapsocket.WithMaxRetries(3),                        // default 3; 0 disables retries
	mapsocket.WithHTTPClient(&http.Client{Transport: myTransport}),
)
```

## Errors and retries

Every failed call returns a `*mapsocket.Error` with `Status`, `Code` (e.g. `not_found`, `plan_limit`,
`secret_key_required`, `rate_limited`, `monthly_quota_exceeded`), `Message` and `RetryAfter`. Transport failures
have `Status` 0 and `Code` `network_error`. A cancelled or expired context comes back as the context's own error,
so `errors.Is(err, context.Canceled)` works.

The client retries on its own, up to 3 times with exponential backoff and jitter, but only on 429 `rate_limited`
(waiting for `Retry-After` when the API sends it), 502, 503, 504 and network errors. Other 4xx errors, including
429 `monthly_quota_exceeded`, are returned immediately. `Fraud.Attest` isn't safe to send twice (its nonce is single
use), so it's retried only after 429 `rate_limited`.

## Webhooks

MapSocket signs each delivery with your webhook secret. Verify it against the **raw** body before using it:

```go
import (
	"io"
	"net/http"
	"os"

	mapsocket "github.com/mapsocket/mapsocket-go"
	"github.com/mapsocket/mapsocket-go/webhook"
)

func handleMapSocket(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, "can't read body", http.StatusBadRequest)
		return
	}
	ev, err := webhook.Verify(body, r.Header.Get("mapsocket-signature"), os.Getenv("MAPSOCKET_WEBHOOK_SECRET"), 0)
	if err != nil { // webhook.ErrInvalidSignature, webhook.ErrExpired, …
		http.Error(w, "invalid signature", http.StatusUnauthorized)
		return
	}
	if ev.Type == mapsocket.EventUserEnteredGeofence {
		// ev.Event is the event, ev.User the user as it is now.
	}
	w.WriteHeader(http.StatusNoContent)
}

// http.HandleFunc("POST /webhooks/mapsocket", handleMapSocket)
```

The last argument is the tolerance for the signature's timestamp; `0` means the default of 5 minutes.

## Development

```sh
go vet ./...
go test -race ./...
```

Tests run against `httptest` servers and never call the live API.

## License

MIT. See [LICENSE](LICENSE).
