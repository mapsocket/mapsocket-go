# Changelog

All notable changes to the MapSocket Go SDK are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.7.0] - 2026-12-30

### Added

- Pre-built tiles for tilesets: `TilesetUpdateParams.Tiles` (`TilesBuilt` or `TilesOnDemand`, type `TilesMode`) turns
  them on and off; `Tilesets.Build` (`POST /v1/tilesets/{name}/build`: the build queued, or the open one),
  `Tilesets.ListBuilds` (`GET …/builds`, the last 20, newest first) and `Tilesets.CancelBuild`
  (`DELETE …/builds/{buildID}`). `Tileset` has `TilesMode`, `Build`, `BuiltAt` and `BuiltBytes`. Types `TileBuild`,
  `TileBuildReason` and `TileBuildStatus` with their constants; codes `CodeNotBuilt`, `CodeNotRunning`,
  `CodeBuildBackoff` and `CodeTileBuildsOff`. `Build` is retried only after 429 `rate_limited` (a build queued by a
  first attempt may end before a retry, which would then start another); 429 `build_backoff` is never retried.

## [0.6.0] - 2026-12-27

### Added

- Datasets' own tiles: `DatasetCreateParams.Tiles` and `DatasetUpdateParams.Tiles` turn them on and off, and
  `Dataset.Tiles`, `TilesStatus`, `TilesStatusReason`, `TilesQuarantinedUntil`, `TileJSONURL`, `TileURL` and
  `EventsURL` (nil while off) describe them. `Dataset.FeaturesURL` is the dataset's GeoJSON endpoint.
- `TilesStatus` with `TilesOff`, `TilesLive` and `TilesQuarantined`, and `Tileset.TilesStatus`,
  `TilesStatusReason` and `TilesQuarantinedUntil`.
- Feature queries: `DatasetFeatureListParams.Filters` (`FeatureFilter`, `FilterOp` and the `Filter*` ops),
  `Properties`, `Count` and `CountOnly`, and `DatasetFeaturePage.Count` and `CountCapped`. `EachFeature` takes the
  filters and leaves out the count.
- `DatasetExportParams.BBox`, `Filters` and `Properties`.
- `Datasets.PatchFeature` (`PATCH /v1/datasets/{name}/features/{id}`) and `WriteFeaturesParams.Patch`, with
  `FeaturePatch`: named properties set (nil clears one), the rest kept; a geometry replaces the one there.
- `TrackedUser.RecordedAt`.
- Error codes `CodeHostedDatasetsUnavailable`, `CodeInvalidDataset`, `CodeInvalidFeature`, `CodeWriteConflict`,
  `CodeInvalidFilter`, `CodeInvalidProperties`, `CodeFilterTooBroad` and `CodeReadsBusy`.

## [0.5.0] - 2026-12-26

### Added

- `client.Datasets` for hosted datasets, secret key: `List`, `Create`, `Get`, `Update` (rename or describe,
  `ClearDescription` for null) and `Delete` datasets; `AddColumn` and `DropColumn`; `ListFeatures` (one page, with
  `BBox`, `Limit` and `Cursor`) and `EachFeature` (every page, through a callback); `GetFeature`, `PutFeature` and
  `DeleteFeature` by your own id; `WriteFeatures` (up to 1000 upserts and deletes in one transaction); `Import` (an
  `io.Reader` and a filename, sent as the body), `GetImport`, `ListImports` and `WaitForImport` (polls until done or
  failed); and `Export` as one GeoJSON FeatureCollection. `Create`, `AddColumn` and `Import` are retried only after
  429 `rate_limited`; `Import` and `Export` wait at least 2 minutes per attempt. Ids and names of `.` or `..` are
  refused in paths, and `DeleteFeature` deletes such an id in a batch.
- Types `Dataset`, `DatasetColumn`, `DatasetFeature`, `FeatureID`, `FeatureInput`, `DatasetFeaturePage`,
  `WriteFeaturesResult`, `DatasetImport`, `DatasetImportResult`, `DatasetFeatureCollection`, their params, and
  constants for column types, geometry types, import modes and statuses.
- Error codes `CodeInvalidResponse` and `CodeDatasetInUse`.
- `EventUserUnblocked` (`user.unblocked`: a block lifted through the API or dashboard, or a timed block that ran
  out) and `Event.Data`: for `user.blocked` and `user.unblocked`, `source` (`rule`, `api`, `dashboard` or
  `expired`), `blockedUntil` and, for rule blocks, `rule`. `user.blocked` now also comes from API and dashboard blocks.
- `client.Tilesets` for tilesets over hosted datasets, secret key: `List`, `Create` (returns the tileset and a
  `DeployError` when its worker couldn't start), `Get`, `Update` (`ClearAttribution`, `ClearDescription`), `Delete`
  and `Deploy`. `Create` is retried only after 429 `rate_limited`. `HostedLayerInput.Properties`: nil for every
  column, an empty slice for none.
- `client.Georef` for georeferenced image maps, secret key: `List`, `Upload` (an `io.Reader`, sent as
  multipart/form-data; read into memory, at most 200 MB, so a 429 can be retried), `Get`, `Update` (control points,
  transform, resampling, crop; `ClearCrop`), `Publish` (202), `WaitForPublish` (polls until the map isn't
  processing), `Delete`, and `Image` and `Download` as an `io.ReadCloser`, retried only before the body starts and
  with the client's timeout bounding only the wait for the response. `Upload` and `Publish` are retried only after
  429 `rate_limited`.
- `client.ElevationProfile` (`POST /v1/elevation/profile`), `LineString` and `NewLineString`.
- `Geofences.Refresh` and `Geofences.RefreshIsochrones`, both retried only after 429 `rate_limited` (every attempt
  is charged) and waiting at least 30 and 60 seconds per attempt (`RefreshIsochronesParams.Timeout`), and
  `Geofence.IsochroneComputedAt`.
- `GeofenceListParams.ExternalProjectID` and `ExternalTaskID` (`GET /v1/geofences`).
- `Geofences.CheckOne`: `GeofenceCheckResult.Geofence.ExternalProjectID` / `ExternalTaskID` when the geofence has
  them, as the batch check's references have them.
- Docs: `TripCreateParams.ExternalProjectID` and `ExternalTaskID` are secret key only (a publishable key gets 403
  `secret_key_required`), and the pair rules on geofences and trips.
- Filters: `TripListParams.ExternalProjectID` and `ExternalTaskID` (`GET /v1/trips`), and
  `EventListParams.TripID` (one trip's events, by its MapSocket id), `ExternalProjectID` and `ExternalTaskID` (events
  at a geofence, or on a trip, with your project and/or task id).
- `CodeTaskTaken` (`task_taken`, 409): another active trip, or another geofence, already has the project + task pair.
- Trips with stops: `TripCreateParams.Stops` (`TripStopInput`), `Trip.Stops`, `Trip.CurrentStopIndex`,
  `Trip.StopCount` (in events), `TripStop` and `Trips.SkipStop` (retried only after 429 `rate_limited`).
- `EventUserApproachingTripStop` and `EventUserArrivedAtTripStop`, `TripStopEventData` and `Event.TripStopData`.
- Error codes `CodeConflict`, `CodePayloadTooLarge`, `CodeInvalidTileset`, `CodeDashboardOnly`,
  `CodeWorkerUnavailable`, `CodeNotPublished`, `CodeBusy`, `CodeNotIsochrone`, `CodeGeofenceChanged`,
  `CodeRefreshRunning`, `CodeRoutingUnavailable`, `CodeRoutingNotConfigured` and `CodeTripChanged`, and
  `ErrorDetail` for errors reported inside a response.

### Changed

- 503 `worker_unavailable` is never retried: the API answers it after saving the change.
- A 429 whose `Retry-After` is over 60 seconds is returned instead of slept through, as the JavaScript and Python
  SDKs do; isochrone recomputes answer one with up to an hour once the project's hourly allowance is used.

## [0.4.0] - 2026-12-25

### Added

- `Fraud.Challenge` (`POST /v1/fraud/challenge`) and `Fraud.Attest` (`POST /v1/fraud/attest`): relay device
  attestation (Play Integrity, App Attest) for your own app through your server, with either key. The mobile SDKs
  normally do this themselves. New types `FraudChallengeParams`, `FraudChallenge`, `FraudAttestParams`,
  `FraudAttestResult`, `FraudPlatform` and `FraudVerdict` (with `Known()`).
- `UserFraud.Device` and `FraudCheck.Device` (type `FraudDevice`): the device's platform, attestation verdict,
  `AttestedAt` and `ExpiresAt`, or nil.
- `TrackParams.TimeZone` (and so `FraudCheckParams.TimeZone`): the device's IANA time zone.
- `FraudSignalCode` constants `FraudSignalIntegrityFailed`, `FraudSignalAttestationFailed`,
  `FraudSignalNoAttestation` and `FraudSignalTimeZoneMismatch`.
- Error codes `CodeAttestationOff`, `CodeAttestationNotConfigured`, `CodeInvalidNonce`, `CodeInvalidAttestation`
  and `CodeAttestationKeyUnknown`.

## [0.3.0] - 2026-12-24

### Added

- `UserFraud.Network` and `FraudCheck.Network` (type `FraudNetwork`): the IP's country, ASN, AS organisation and
  network kinds, or nil when the network signals didn't run. The address itself is never returned.
- `TrackParams.IP` (and so `FraudCheckParams.IP`): the end user's IP for the network fraud signals, sent from your
  server.
- `FraudSignalCode` constants for the network codes: `FraudSignalIPTor`, `FraudSignalIPDatacenter`,
  `FraudSignalIPVPN`, `FraudSignalIPProxy`, `FraudSignalIPCountryMismatch` and `FraudSignalIPFar`.

## [0.2.0] - 2026-12-24

### Added

- `Fraud.Check` (`POST /v1/fraud/check`, paid plans): score a fix the way `Track` would, without storing it.
  `FraudCheckParams` has the fields of `TrackParams` with `UserID` optional; the result has the score, level,
  signals, `WouldSuppressEvents`, `WouldBlock` and the country.
- `Fraud.GetUser` (`GET /v1/fraud/users/{userId}`): a user's fraud state and latest signals.
- `Fraud.ListSignals` (`GET /v1/fraud/signals`): signal history, newest first, filtered by user, code and time,
  paged with `Before`.
- `TrackParams` fields `Speed` (m/s), `Course` (degrees), `Emulator`, `Rooted` and `Webdriver`.
- `UserFraud` gains `Score`, `Level`, `Signals` and `BlockDescription`. New types `FraudSignal`,
  `FraudSignalRecord`, `FraudCheck`, `FraudCheckResult`, `FraudUserResult`, `FraudSignalListParams`, and
  `FraudLevel` and `FraudSignalCode` with constants and `Known()`; unknown values decode as they are.
- Event types `EventUserFailedFraudCheck` (`user.failed_fraud_check`) and `EventUserBlocked` (`user.blocked`).

### Fixed

- A path segment of `.` or `..` (a geofence tag, a user id...) is refused with an `*Error` with code
  `invalid_request` before any request is sent. URLs resolve these, escaped or not, so the request could reach a
  different endpoint.

## [0.1.0] - 2026-12-11

### Added

- `mapsocket.NewClient(key, ...Option)` with `WithBaseURL`, `WithHTTPClient`, `WithTimeout` (10 s per attempt by
  default) and `WithMaxRetries` (3 by default).
- `client.Track`, `client.Context`, `client.SearchPlaces` and `client.Elevation`.
- Services `client.Geofences` (CRUD, upsert, GeoJSON import, search, point checks, users inside),
  `client.Trips`, `client.Events` (including verification), `client.Users` (including search near a point),
  `client.Beacons`, `client.Places` and `client.Fraud`.
- `*mapsocket.Error{Status, Code, Message, RetryAfter}` for every failed call.
- Automatic retries with exponential backoff and jitter on 429 `rate_limited` (honouring `Retry-After`),
  502/503/504 and network errors.
- `webhook.Verify` to check `mapsocket-signature` headers (HMAC-SHA256, constant-time, 5-minute tolerance) and
  parse deliveries; `webhook.Sign` for tests.
