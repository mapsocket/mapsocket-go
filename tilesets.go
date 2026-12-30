package mapsocket

import (
	"context"
	"encoding/json"
	"errors"
)

// TilesetsService is client.Tilesets: tilesets over hosted datasets, vector tiles made when they're first asked for
// and following every write. Every method needs a secret key. Tilesets are named in paths. Tile sources over your
// own database (Enterprise) stay in the dashboard: by name they answer 400 dashboard_only, and List leaves them out.
type TilesetsService struct{ c *Client }

// DerivedPoints is a point layer made from a polygon dataset: its centroid (ST_Centroid) or a point always inside it
// (ST_PointOnSurface).
type DerivedPoints string

const (
	DerivedCentroid       DerivedPoints = "centroid"         // a {dataset}_centroids layer
	DerivedPointOnSurface DerivedPoints = "point_on_surface" // a {dataset}_labels layer
)

// TilesetStatus is where a tileset's worker is.
type TilesetStatus string

const (
	TilesetDraft        TilesetStatus = "draft"
	TilesetProvisioning TilesetStatus = "provisioning"
	TilesetBuilding     TilesetStatus = "building"
	TilesetLive         TilesetStatus = "live" // its worker is up; until then tiles answer 503
	TilesetPaused       TilesetStatus = "paused"
	TilesetFailed       TilesetStatus = "failed"
)

// TilesMode is how a tileset's tiles are made.
type TilesMode string

const (
	TilesBuilt    TilesMode = "built"     // pre-built into a file, still following every write
	TilesOnDemand TilesMode = "on_demand" // drawn when first asked for (the default)
)

// TileBuildReason is why a build was made.
type TileBuildReason string

const (
	BuildFirst      TileBuildReason = "first"      // pre-built tiles turned on
	BuildManual     TileBuildReason = "manual"     // Tilesets.Build
	BuildDefinition TileBuildReason = "definition" // zooms or layers changed
	BuildStale      TileBuildReason = "stale"      // rebuilt after a pause
	BuildCompact    TileBuildReason = "compact"    // MapSocket's own, to fold in many edits
)

// TileBuildStatus is where a build is. Open: queued, running, built, swapping. Ended: done (served), failed, canceled.
type TileBuildStatus string

const (
	BuildQueued   TileBuildStatus = "queued"
	BuildRunning  TileBuildStatus = "running"
	BuildBuilt    TileBuildStatus = "built"
	BuildSwapping TileBuildStatus = "swapping"
	BuildDone     TileBuildStatus = "done"
	BuildFailed   TileBuildStatus = "failed"
	BuildCanceled TileBuildStatus = "canceled"
)

// TileBuild is one build of a tileset's pre-built tiles.
type TileBuild struct {
	ID     string          `json:"id"`
	Reason TileBuildReason `json:"reason"`
	Status TileBuildStatus `json:"status"`
	// Attempt counts the attempts so far (a build is retried after a crash, up to 3 times).
	Attempt *int `json:"attempt"`
	// Step is the builder's current step while it runs; nil otherwise.
	Step *string `json:"step"`
	// Rows read, tiles written and the file's size, as far as the build got; nil before.
	Rows  *int64 `json:"rows"`
	Tiles *int64 `json:"tiles"`
	Bytes *int64 `json:"bytes"`
	// Error says why it failed; nil otherwise.
	Error       *string `json:"error"`
	RequestedAt Time    `json:"requestedAt"`
	StartedAt   Time    `json:"startedAt"`
	FinishedAt  Time    `json:"finishedAt"`
}

// HostedLayerInput is a tileset layer: one of the project's hosted datasets. At most 20 layers per tileset, derived
// ones included.
type HostedLayerInput struct {
	Dataset string
	// Properties are the columns the tiles carry. Nil: the dataset's columns now, plus external_id. An empty
	// non-nil slice: none (features keep their ids).
	Properties        []string
	MinZoom           *int
	MaxZoom           *int
	SimplifyTolerance *float64
	// DerivedPoints (polygon datasets) add {dataset}_centroids and {dataset}_labels point layers.
	DerivedPoints []DerivedPoints
}

// MarshalJSON sends properties only when Properties isn't nil, so an empty list means "none".
func (l HostedLayerInput) MarshalJSON() ([]byte, error) {
	m := map[string]any{"dataset": l.Dataset}
	if l.Properties != nil {
		m["properties"] = l.Properties
	}
	if l.MinZoom != nil {
		m["minZoom"] = *l.MinZoom
	}
	if l.MaxZoom != nil {
		m["maxZoom"] = *l.MaxZoom
	}
	if l.SimplifyTolerance != nil {
		m["simplifyTolerance"] = *l.SimplifyTolerance
	}
	if len(l.DerivedPoints) > 0 {
		m["derivedPoints"] = l.DerivedPoints
	}
	return json.Marshal(m)
}

// TilesetLayer is a layer of a tileset, named by its dataset.
type TilesetLayer struct {
	Dataset    string   `json:"dataset"`
	Properties []string `json:"properties"`
	// AllProperties: made with every column (Properties left out); Properties is the list that gave then.
	AllProperties     bool            `json:"allProperties"`
	MinZoom           *int            `json:"minZoom"`
	MaxZoom           *int            `json:"maxZoom"`
	SimplifyTolerance *float64        `json:"simplifyTolerance"`
	DerivedPoints     []DerivedPoints `json:"derivedPoints"`
}

// Tileset is a tileset over hosted datasets.
type Tileset struct {
	ID      string         `json:"id"`
	Name    string         `json:"name"`
	MinZoom int            `json:"minZoom"`
	MaxZoom int            `json:"maxZoom"`
	Layers  []TilesetLayer `json:"layers"`
	// LayerNames are the layers its tiles carry, derived point layers included: a style's source-layer.
	LayerNames    []string      `json:"layerNames"`
	Attribution   *string       `json:"attribution"`
	Description   *string       `json:"description"`
	Status        TilesetStatus `json:"status"`
	StatusMessage *string       `json:"statusMessage"`
	// TileJSONURL is what to give a map, with a publishable key (?key=pk_live_…).
	TileJSONURL string `json:"tileJsonUrl"`
	TileURL     string `json:"tileUrl"`
	EventsURL   string `json:"eventsUrl"`
	// TilesStatus is TilesLive or TilesQuarantined, and "" (null) while Status isn't TilesetLive.
	TilesStatus TilesStatus `json:"tilesStatus"`
	// TilesStatusReason says why, and until when, while TilesQuarantined; nil otherwise.
	TilesStatusReason *string `json:"tilesStatusReason"`
	// TilesQuarantinedUntil is set while TilesQuarantined; zero otherwise.
	TilesQuarantinedUntil Time `json:"tilesQuarantinedUntil"`
	LastUpdateAt          Time `json:"lastUpdateAt"`
	CreatedAt             Time `json:"createdAt"`
	// TilesMode is TilesBuilt while pre-built tiles are on (TilesetUpdateParams.Tiles), TilesOnDemand otherwise.
	TilesMode TilesMode `json:"tilesMode"`
	// Build is its open build, or else its last one; nil when it was never built.
	Build *TileBuild `json:"build"`
	// BuiltAt and BuiltBytes describe the file it serves; zero and nil while it's served on demand.
	BuiltAt    Time   `json:"builtAt"`
	BuiltBytes *int64 `json:"builtBytes"`
}

// ErrorDetail is an error the API reports inside a successful response.
type ErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// TilesetCreateParams makes a tileset. Name and at least one layer are required.
type TilesetCreateParams struct {
	Name        string             `json:"name"`
	MinZoom     *int               `json:"minZoom,omitempty"` // default 0
	MaxZoom     *int               `json:"maxZoom,omitempty"` // default 14
	Layers      []HostedLayerInput `json:"layers"`
	Attribution *string            `json:"attribution,omitempty"`
	Description *string            `json:"description,omitempty"`
}

// TilesetCreateResult is the new tileset and, when its worker couldn't start, why. The tileset is made either way;
// Tilesets.Deploy tries again.
type TilesetCreateResult struct {
	Tileset     *Tileset     `json:"tileset"`
	DeployError *ErrorDetail `json:"deployError"`
}

// TilesetUpdateParams changes a tileset. Nil and empty fields are left as they are.
type TilesetUpdateParams struct {
	MinZoom *int
	MaxZoom *int
	// Layers replaces the whole list when not empty.
	Layers      []HostedLayerInput
	Attribution *string
	Description *string
	// ClearAttribution and ClearDescription send null, removing them.
	ClearAttribution bool
	ClearDescription bool
	// Tiles turns pre-built tiles on (TilesBuilt) or off (TilesOnDemand); "" leaves them. On, MapSocket builds the
	// whole tileset into a file and serves that, on demand until the first build is in; within the plan's
	// tileBuilds (402 plan_limit over it, and nothing in the call is saved). Off cancels open builds and drops the file.
	Tiles TilesMode
}

// MarshalJSON sends only what's set, and null for ClearAttribution and ClearDescription.
func (p TilesetUpdateParams) MarshalJSON() ([]byte, error) {
	m := map[string]any{}
	if p.MinZoom != nil {
		m["minZoom"] = *p.MinZoom
	}
	if p.MaxZoom != nil {
		m["maxZoom"] = *p.MaxZoom
	}
	if len(p.Layers) > 0 {
		m["layers"] = p.Layers
	}
	switch {
	case p.ClearAttribution:
		m["attribution"] = nil
	case p.Attribution != nil:
		m["attribution"] = *p.Attribution
	}
	switch {
	case p.ClearDescription:
		m["description"] = nil
	case p.Description != nil:
		m["description"] = *p.Description
	}
	if p.Tiles != "" {
		m["tiles"] = p.Tiles
	}
	return json.Marshal(m)
}

func tilesetPath(name string) string { return "/tilesets/" + esc(name) }

type tilesetEnvelope struct {
	Tileset *Tileset `json:"tileset"`
}

// List returns the project's tilesets over hosted datasets, oldest first: GET /v1/tilesets.
func (s *TilesetsService) List(ctx context.Context) ([]Tileset, error) {
	var out struct {
		Tilesets []Tileset `json:"tilesets"`
	}
	if _, err := s.c.do(ctx, "GET", "/tilesets", nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Tilesets, nil
}

// Create makes a tileset and starts it: POST /v1/tilesets. When its worker can't start, the tileset is still made
// (its Status and StatusMessage say why) and DeployError is set. A taken name is 409 conflict; over the plan's
// tilesets or layers, 402 plan_limit. It's retried only after 429 rate_limited: after a timeout or a 5xx the first
// attempt may have made it.
func (s *TilesetsService) Create(ctx context.Context, params *TilesetCreateParams) (*TilesetCreateResult, error) {
	if params == nil {
		return nil, errors.New("mapsocket: Tilesets.Create needs params")
	}
	var out TilesetCreateResult
	if _, err := s.c.doUnsafe(ctx, "POST", "/tilesets", nil, params, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Get returns one tileset: GET /v1/tilesets/{name}.
func (s *TilesetsService) Get(ctx context.Context, name string) (*Tileset, error) {
	var out tilesetEnvelope
	if _, err := s.c.do(ctx, "GET", tilesetPath(name), nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Tileset, nil
}

// Update changes a tileset's zooms, layers or credits: PATCH /v1/tilesets/{name}. New layers reach a running
// tileset by restarting its worker (with empty tiles). If that can't happen yet the change is saved anyway and the
// error is a *Error with Status 503 and Code CodeWorkerUnavailable, which isn't retried: Deploy applies it.
func (s *TilesetsService) Update(ctx context.Context, name string, params *TilesetUpdateParams) (*Tileset, error) {
	if params == nil {
		params = &TilesetUpdateParams{}
	}
	var out tilesetEnvelope
	if _, err := s.c.do(ctx, "PATCH", tilesetPath(name), nil, params, &out); err != nil {
		return nil, err
	}
	return out.Tileset, nil
}

// Delete stops a tileset and deletes it with its tiles: DELETE /v1/tilesets/{name}. Its datasets stay.
func (s *TilesetsService) Delete(ctx context.Context, name string) error {
	_, err := s.c.do(ctx, "DELETE", tilesetPath(name), nil, nil, nil)
	return err
}

// Deploy starts a tileset's worker again, after a failed start, a CodeWorkerUnavailable from Update, or a pause in
// the dashboard: POST /v1/tilesets/{name}/deploy.
func (s *TilesetsService) Deploy(ctx context.Context, name string) (*Tileset, error) {
	var out tilesetEnvelope
	if _, err := s.c.do(ctx, "POST", tilesetPath(name)+"/deploy", nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Tileset, nil
}

type buildEnvelope struct {
	Build *TileBuild `json:"build"`
}

// Build builds a tileset with pre-built tiles on again now: POST /v1/tilesets/{name}/build. It returns the build
// queued, or the open one if there is one. It counts against the plan's tileBuildsPerMonth once it starts. It's
// retried only after 429 rate_limited: after a timeout or a 5xx the build may have been queued, and may have ended
// before a retry, which would queue another (check ListBuilds). Errors: 400 CodeNotBuilt (pre-built tiles off), 409 CodeNotRunning (paused or
// failed: Deploy it), 402 CodePlanLimit, 429 CodeBuildBackoff after two failed builds in a row of the same
// definition (RetryAfter says when; never retried).
func (s *TilesetsService) Build(ctx context.Context, name string) (*TileBuild, error) {
	var out buildEnvelope
	if _, err := s.c.doUnsafe(ctx, "POST", tilesetPath(name)+"/build", nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Build, nil
}

// ListBuilds returns a tileset's last 20 builds, newest first: GET /v1/tilesets/{name}/builds.
func (s *TilesetsService) ListBuilds(ctx context.Context, name string) ([]TileBuild, error) {
	var out struct {
		Builds []TileBuild `json:"builds"`
	}
	if _, err := s.c.do(ctx, "GET", tilesetPath(name)+"/builds", nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Builds, nil
}

// CancelBuild cancels an open build: DELETE /v1/tilesets/{name}/builds/{buildID}. One that already ended is
// returned as it is.
func (s *TilesetsService) CancelBuild(ctx context.Context, name, buildID string) (*TileBuild, error) {
	var out buildEnvelope
	if _, err := s.c.do(ctx, "DELETE", tilesetPath(name)+"/builds/"+esc(buildID), nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Build, nil
}
