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
