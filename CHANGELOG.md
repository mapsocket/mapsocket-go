# Changelog

All notable changes to the MapSocket Go SDK are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses [Semantic Versioning](https://semver.org/).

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
