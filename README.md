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
| `client.ElevationProfile` | `POST /v1/elevation/profile` (samples along a line or encoded polyline) |
| `client.Geofences` | `List`, `Create`, `Get`, `Upsert`, `Delete`, `Import`, `Search`, `Check`, `CheckOne`, `ListUsers`, `Refresh` and `RefreshIsochrones` (isochrones) |
| `client.Trips` | `List`, `Create` (with `Stops` for a trip with stops), `Get`, `Update`, `Delete`, `SkipStop` |
| `client.Events` | `List`, `Get`, `Delete`, `Verify` |
| `client.Users` | `List`, `Get`, `Delete`, `Search` |
| `client.Beacons` | `List`, `Create`, `Get`, `Upsert`, `Delete` |
| `client.Places` | `List`, `Create`, `Delete` (your custom places) |
| `client.Fraud` | `Check` (`POST /v1/fraud/check`, paid plans), `GetUser` (`GET /v1/fraud/users/{userId}`), `ListSignals` (`GET /v1/fraud/signals`), `Block`, `Unblock`, `Challenge` (`POST /v1/fraud/challenge`), `Attest` (`POST /v1/fraud/attest`) |
| `client.Datasets` | `List`, `Create`, `Get`, `Update`, `Delete`, `AddColumn`, `DropColumn`, `ListFeatures`, `EachFeature`, `GetFeature`, `PutFeature`, `PatchFeature`, `DeleteFeature`, `WriteFeatures`, `Import`, `GetImport`, `ListImports`, `WaitForImport`, `Export` (`/v1/datasets…`, hosted datasets) |
| `client.Tilesets` | `List`, `Create`, `Get`, `Update`, `Delete`, `Deploy`, `Build`, `ListBuilds`, `CancelBuild` (`/v1/tilesets…`, tilesets over hosted datasets) |
| `client.Georef` | `List`, `Upload`, `Get`, `Update`, `Publish`, `WaitForPublish`, `Delete`, `Image`, `Download` (`/v1/georef/maps…`, georeferenced image maps) |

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
signal (`fraud_timezone_mismatch`), which compares it with the zone at the coordinate.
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

### Hosted datasets

`client.Datasets` holds your own features (GeoJSON with your own id), stored by MapSocket and served as live tiles,
by the dataset itself (`Tiles`) or by [tilesets](#tilesets); tiles follow every write. Every dataset call needs a
secret key (a publishable key gets 403 `secret_key_required`; an account without hosted datasets, 403
`hosted_datasets_unavailable`). Datasets are named in paths, like geofence tags.

```go
_, err := client.Datasets.Create(ctx, &mapsocket.DatasetCreateParams{
	Name: "stores", GeometryType: mapsocket.DatasetPoint,
	Columns: []mapsocket.DatasetColumn{{Name: "status", Type: mapsocket.ColumnText}},
})
_, err = client.Datasets.WriteFeatures(ctx, "stores", &mapsocket.WriteFeaturesParams{
	Upsert: []mapsocket.FeatureInput{{ID: "store-17", Geometry: mapsocket.NewPoint(48.8566, 2.3522),
		Properties: map[string]any{"status": "open"}}},
})
err = client.Datasets.EachFeature(ctx, "stores", &mapsocket.DatasetFeatureListParams{BBox: &[4]float64{2, 48, 3, 49}},
	func(f *mapsocket.DatasetFeature) error { fmt.Println(f.ID); return nil })
_, err = client.Datasets.PatchFeature(ctx, "stores", "store-17", &mapsocket.FeaturePatch{
	Properties: map[string]any{"status": "closed"}, // named properties are set (nil clears one), the rest kept
})

f, _ := os.Open("shops.csv")
defer f.Close()
job, err := client.Datasets.Import(ctx, "stores", f, &mapsocket.DatasetImportParams{Filename: "shops.csv", IDProperty: "name"})
wctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
defer cancel()
job, err = client.Datasets.WaitForImport(wctx, "stores", job.ID, 0) // polls every 2 s until done or failed
```

`Import` reads the `io.Reader` into memory and sends it as the request body; `Filename`'s extension tells the API
what it is (`.geojson`, `.json`, `.csv`, `.gpkg`, `.zip`, `.kml`, `.kmz`, `.fgb`, `.gml`, `.gpx`). `Import` and
`Export` wait at least 2 minutes per attempt (or the client's timeout, if it's longer; `Timeout` changes it).
`WaitForImport` returns a failed import rather than an error, so check `Status` (and `Message`); bound it with the
context. `WriteFeatures` takes up to 1000 upserts and deletes together, in one transaction. `FeatureID` is a string;
an integer id is the same as its decimal string, and JSON numbers decode into it. Ids and names of `.` or `..` are
refused with `invalid_request` before anything is sent (URLs resolve them, escaped or not, so the request would reach
another endpoint); `DeleteFeature` deletes such an id in a batch instead. Everything else in a path is escaped.

`ListFeatures`, `EachFeature` and `Export` take `BBox`, `Filters` and `Properties`; `ListFeatures` also counts:

```go
page, err := client.Datasets.ListFeatures(ctx, "stores", &mapsocket.DatasetFeatureListParams{
	Filters: []mapsocket.FeatureFilter{
		{Column: "status", Op: mapsocket.FilterIn, Values: []any{"open", "soon"}},
		{Column: "opened", Op: mapsocket.FilterGte, Value: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
	},
	Properties: []string{"status"}, // only these columns; an empty slice for none
	Count:      true,               // or CountOnly, for the count and no features
})
fmt.Println(*page.Count, page.CountCapped) // capped at 100,000
```

A `FeatureFilter` is `column:op:value` on one of the dataset's columns, with ops `FilterEq`, `FilterNe` (no value
matches too), `FilterLt`, `FilterLte`, `FilterGt`, `FilterGte`, `FilterIn` (`Values`, at most 100), `FilterPrefix` and
`FilterContains` (text, case-insensitive), `FilterIsNull` and `FilterNotNull`; at most 10 per call, all applied. Values
take the column's type: strings, numbers, bools and `time.Time`. A bad filter is 400 `invalid_filter`, an unknown
property 400 `invalid_properties`, a filtered read past 8 s 400 `filter_too_broad`, and too many at once 503
`reads_busy` (retried). `WriteFeatures` takes `Patch` items too (each with its `ID`), alongside `Upsert` and `Delete`.

Set `Tiles` on `DatasetCreateParams`, or `Tiles: mapsocket.Bool(true)` on `DatasetUpdateParams`, and the dataset
serves its own tiles: one layer named after it, with every column and `external_id`, to any key of the project
(publishable keys in browsers too). `Dataset.TileJSONURL`, `TileURL` and `EventsURL` are nil while it's off. A
tileset is the way to serve only some columns. `TilesStatus` is `TilesOff`, `TilesLive` or `TilesQuarantined` (paused
after crashes of the tile server, until `TilesQuarantinedUntil`, with `TilesStatusReason`).

### Tilesets

A tileset serves hosted datasets as vector tiles, one layer per dataset. Every call needs a secret key, and tilesets
are named in paths. Tile sources over your own database (Enterprise) stay in the dashboard: by name they answer 400
`dashboard_only`, and `List` leaves them out.

```go
res, err := client.Tilesets.Create(ctx, &mapsocket.TilesetCreateParams{
	Name: "stores-live",
	Layers: []mapsocket.HostedLayerInput{{Dataset: "stores", Properties: []string{"status"},
		DerivedPoints: []mapsocket.DerivedPoints{mapsocket.DerivedPointOnSurface}}},
})
if err == nil && res.DeployError != nil { // made, but its worker couldn't start: try again
	_, err = client.Tilesets.Deploy(ctx, "stores-live")
}
fmt.Println(res.Tileset.TileJSONURL, res.Tileset.LayerNames) // give a map the TileJSON URL with ?key=pk_live_…

_, err = client.Tilesets.Update(ctx, "stores-live", &mapsocket.TilesetUpdateParams{
	Layers: []mapsocket.HostedLayerInput{{Dataset: "stores"}, {Dataset: "roads"}},
})
var e *mapsocket.Error
if errors.As(err, &e) && e.Code == mapsocket.CodeWorkerUnavailable {
	_, err = client.Tilesets.Deploy(ctx, "stores-live") // the edit was saved; this applies it
}
```

A nil `Properties` takes every column; an empty non-nil slice, none. New layers reach a running tileset by restarting
its worker; if that can't happen yet the change is saved and `Update` returns 503 `worker_unavailable`, which isn't
retried. A taken name is 409 `conflict`; over the plan's tilesets or layers, 402 `plan_limit`. `Tileset.TilesStatus`
is `TilesLive` or `TilesQuarantined` (as for datasets), and empty while the tileset isn't live.

Pre-built tiles (Starter and up, within the plan's builds): `Update` with `Tiles: mapsocket.TilesBuilt` has MapSocket
build the whole tileset into a file and serve that, still following every write; it's served on demand until the
first build is in. The tileset then has `TilesMode`, `Build` (its open or last build), `BuiltAt` and `BuiltBytes`.
`Build` builds it again now (or returns the open build), `ListBuilds` gives the last 20, `CancelBuild` stops an open
one, and `Tiles: mapsocket.TilesOnDemand` turns them off. Errors: 402 `plan_limit` (the plan's built tilesets, builds
a month or space), 400 `CodeNotBuilt` (pre-built tiles off), 409 `CodeNotRunning` (paused or failed: `Deploy` it),
429 `CodeBuildBackoff` after two failed builds in a row (`RetryAfter`; not retried).

```go
_, err = client.Tilesets.Update(ctx, "stores-live", &mapsocket.TilesetUpdateParams{Tiles: mapsocket.TilesBuilt})
build, err := client.Tilesets.Build(ctx, "stores-live") // build.Status == mapsocket.BuildQueued
builds, err := client.Tilesets.ListBuilds(ctx, "stores-live") // builds[0].Status == mapsocket.BuildDone once served
```

### Georeferenced maps

Upload a scanned map, site plan or aerial photo, match points on it to coordinates, and publish it as raster tiles
and a Cloud-Optimized GeoTIFF. Secret key only.

```go
f, _ := os.Open("harbour-1890.tif")
defer f.Close()
m, err := client.Georef.Upload(ctx, f, &mapsocket.GeorefUploadParams{Filename: "harbour-1890.tif", Name: "Harbour 1890"})
m, err = client.Georef.Update(ctx, m.ID, &mapsocket.GeorefUpdateParams{
	GCPs: []mapsocket.GeorefGCP{
		{ID: "a", Pixel: [2]float64{412, 388}, LngLat: [2]float64{-9.1427, 38.7069}},
		{ID: "b", Pixel: [2]float64{7511, 402}, LngLat: [2]float64{-9.1285, 38.7072}},
		{ID: "c", Pixel: [2]float64{3920, 5610}, LngLat: [2]float64{-9.1360, 38.6981}},
	},
	Transform: mapsocket.TransformPolynomial1,
})
_, err = client.Georef.Publish(ctx, m.ID)
wctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
defer cancel()
m, err = client.Georef.WaitForPublish(wctx, m.ID, 0) // polls every 2 s until ready or failed

body, err := client.Georef.Download(ctx, m.ID) // the warped GeoTIFF
if err == nil {
	defer body.Close()
	out, _ := os.Create("harbour-1890-3857.tif")
	defer out.Close()
	_, err = io.Copy(out, body)
}
```

`Upload` reads the image into memory (at most 200 MB, `MaxGeorefUploadBytes`; a larger one returns
`payload_too_large` before anything is sent) and sends it as multipart/form-data, so that a 429 `rate_limited` can be
retried with the same body. That's the only error an upload is retried after, since each upload makes a new map; it
waits at least 15 minutes per attempt (one that times out may still have made a map: check `List`). `Image` (the preview, to place points on; divide its pixels by `PreviewScale`)
and `Download` return an `io.ReadCloser` to read and close. They're retried only before the body starts; the client's
timeout bounds the wait for the response, not the transfer, so bound a large download with the context. `Download` is
404 `not_published` until the map has been published.

### Elevation profiles

```go
p, err := client.ElevationProfile(ctx, &mapsocket.ElevationProfileParams{
	Line:    mapsocket.NewLineString(mapsocket.LatLng{Latitude: 45.8326, Longitude: 6.8652}, mapsocket.LatLng{Latitude: 45.9237, Longitude: 6.8694}),
	Samples: 50,
})
fmt.Println(p.Length, *p.Ascent, *p.Descent) // nil totals when no sample has data
```

`Line` (2–1,000 positions) or `Polyline` (a Google encoded polyline, `Precision` 5 or 6), not both; `Samples`
(2–100, default 100) or `Spacing` in meters, not both. One API call per request.

### Isochrone refreshes

`Geofences.Refresh(ctx, tag, externalID)` recomputes one isochrone from its stored center, minutes and mode
(`IsochroneComputedAt` says when it last was). `RefreshIsochrones` does up to 25 per call; pass `Next` back as `After`
until it's empty:

```go
params := &mapsocket.RefreshIsochronesParams{Tag: "store", ComputedBefore: time.Now().AddDate(0, -1, 0)}
for {
	page, err := client.Geofences.RefreshIsochrones(ctx, params)
	if err != nil {
		return err
	}
	for _, f := range page.Failed {
		log.Println(f.ExternalID, f.Error.Code) // keeps its old polygon
	}
	if page.Next == "" || (page.Stopped != "" && page.Stopped != mapsocket.RefreshStoppedTimeLimit) {
		break // done, or out of allowance / routing down: try later
	}
	params.After = page.Next
}
```

Each recompute is an API call and one of the project's 1,000 an hour (then 429 `rate_limited` with `RetryAfter`).
Errors: 409 `CodeNotIsochrone`, `CodeGeofenceChanged` or `CodeRefreshRunning` (one bulk call per project at a time),
502 `CodeRoutingUnavailable` (the polygon stays). Both are retried only after 429 `rate_limited`, never after a
network error or 5xx, since the first attempt may have recomputed (and been charged for) isochrones. Each attempt of
`Refresh` waits at least 30 seconds and of `RefreshIsochrones` at least 60 (the API works for up to 20 seconds, then
finishes the isochrone it's on); `RefreshIsochronesParams.Timeout` changes it.

### Trips with stops

```go
res, err := client.Trips.Create(ctx, &mapsocket.TripCreateParams{ // secret key
	ExternalID: "route-7",
	UserID:     "courier-118",
	Stops: []mapsocket.TripStopInput{
		{ExternalID: "drop-1", Location: mapsocket.NewPoint(38.7101, -9.1405)},
		{GeofenceTag: "store", GeofenceExternalID: "baixa"},
	},
})
fmt.Println(*res.Trip.CurrentStopIndex, res.Trip.Stops[0].Status)
_, err = client.Trips.SkipStop(ctx, "route-7", 0) // the next stop becomes current
```

Up to 25 stops, each a geofence or a point (`Radius` in meters, default 100); the last one is the destination. As the
user reaches each one, MapSocket sends `EventUserApproachingTripStop` and `EventUserArrivedAtTripStop`;
`event.TripStopData()` decodes their `Data` (`StopIndex`, `StopCount`, `Stop`). `SkipStop` is retried only after 429
`rate_limited`; 409 `CodeTripChanged` means the trip was restarted meanwhile.

### Project and task ids

```go
_, _, err := client.Geofences.Upsert(ctx, "zones", "z1", &mapsocket.GeofenceParams{
	Type:              mapsocket.GeofenceCircle,
	Center:            mapsocket.NewPoint(38.7101, -9.1405),
	Radius:            mapsocket.Ptr(150.0),
	ExternalProjectID: mapsocket.String("proj-17"),
	ExternalTaskID:    mapsocket.String("task-204"),
})
zones, err := client.Geofences.List(ctx, &mapsocket.GeofenceListParams{ExternalProjectID: "proj-17", ExternalTaskID: "task-204"})

res, err := client.Trips.Create(ctx, &mapsocket.TripCreateParams{ // secret key
	ExternalID:        "order-1041",
	UserID:            "courier-118",
	ExternalProjectID: mapsocket.String("proj-17"),
	ExternalTaskID:    mapsocket.String("task-204"),
})
trips, err := client.Trips.List(ctx, &mapsocket.TripListParams{ExternalProjectID: "proj-17"})
events, err := client.Events.List(ctx, &mapsocket.EventListParams{TripID: res.Trip.ID})
```

Your own project and task ids, 1–128 characters each, both or neither, on a geofence or a trip. Each pair can have one
geofence, and one active trip: a pair another geofence has, or starting another user's trip for it while one is still
active, is a 409 `CodeTaskTaken` (completed, canceled and expired trips don't count). On a trip they're secret key
only (a publishable key gets 403 `CodeSecretKeyRequired`, and can't restart a trip linked to a task either). `Geofence` and `Trip` have them (nil when not set); events
and users carry them in `GeofenceRef` and `Event.Trip` when set. `EventListParams.TripID` is the trip's MapSocket id, not your `ExternalID`, and
`EventListParams.ExternalProjectID` / `ExternalTaskID` match events at a geofence or on a trip with them.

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
429 `monthly_quota_exceeded`, are returned immediately, and so is a 429 whose `Retry-After` is over a minute (an
hourly allowance used up), with `RetryAfter` set. Calls that aren't safe to send twice are retried only after
429 `rate_limited`, which the API sends before doing anything: `Fraud.Attest` (its nonce is single use),
`Datasets.Create`, `Datasets.AddColumn` and `Datasets.Import` (an append import sent twice would load the file
twice), `Tilesets.Create`, `Tilesets.Build`, `Georef.Upload`, `Georef.Publish`, `Trips.SkipStop`, `Geofences.Refresh` and
`Geofences.RefreshIsochrones`.
After a network error, timeout or 5xx the first attempt may have worked, so those errors are returned. A 503
`worker_unavailable` (a tileset edit saved but not applied yet) is never retried. `Code*` constants name the codes
the API returns, e.g. `mapsocket.CodeWorkerUnavailable`, `CodeNotPublished`, `CodeRefreshRunning`.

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
