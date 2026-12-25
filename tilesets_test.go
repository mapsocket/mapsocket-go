package mapsocket

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
)

var testTileset = map[string]any{
	"id": "t1", "name": "stores-live", "minZoom": 0, "maxZoom": 16,
	"layers": []map[string]any{{
		"dataset": "stores", "properties": []string{"status"}, "allProperties": false,
		"minZoom": nil, "maxZoom": nil, "simplifyTolerance": nil, "derivedPoints": []string{"point_on_surface"},
	}},
	"layerNames": []string{"stores", "stores_labels"}, "attribution": nil, "description": nil, "status": "live",
	"statusMessage": nil, "tileJsonUrl": "https://tiles.mapsocket.com/t1/tiles.json",
	"tileUrl": "https://tiles.mapsocket.com/t1/{z}/{x}/{y}.mvt", "eventsUrl": "https://tiles.mapsocket.com/t1/events",
	"lastUpdateAt": nil, "createdAt": "2026-12-24T09:00:00.000Z",
}

func intp(n int) *int           { return &n }
func strp(s string) *string     { return &s }
func floatp(f float64) *float64 { return &f }

func TestTilesetsCRUDAndDeploy(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	bodies := map[string]map[string]any{}
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.EscapedPath())
		if r.Body != nil {
			if b, _ := io.ReadAll(r.Body); len(b) > 0 {
				var m map[string]any
				_ = json.Unmarshal(b, &m)
				bodies[r.Method] = m
			}
		}
		mu.Unlock()
		switch {
		case r.Method == "GET" && r.URL.Path == "/v1/tilesets":
			writeJSON(w, 200, map[string]any{"tilesets": []any{testTileset}})
		case r.Method == "POST" && r.URL.Path == "/v1/tilesets":
			writeJSON(w, 201, map[string]any{"tileset": testTileset})
		case r.Method == "DELETE":
			w.WriteHeader(204)
		default:
			writeJSON(w, 200, map[string]any{"tileset": testTileset})
		}
	})
	ctx := context.Background()

	list, err := c.Tilesets.List(ctx)
	if err != nil || len(list) != 1 || list[0].Status != TilesetLive || list[0].LayerNames[1] != "stores_labels" {
		t.Fatalf("List = %+v, %v", list, err)
	}
	if l := list[0].Layers[0]; l.Dataset != "stores" || l.DerivedPoints[0] != DerivedPointOnSurface || l.MinZoom != nil {
		t.Errorf("layer = %+v", l)
	}
	created, err := c.Tilesets.Create(ctx, &TilesetCreateParams{
		Name:    "stores-live",
		MaxZoom: intp(16),
		Layers: []HostedLayerInput{
			{Dataset: "stores", Properties: []string{"status"}, DerivedPoints: []DerivedPoints{DerivedPointOnSurface}},
			{Dataset: "roads", Properties: []string{}, MinZoom: intp(8), SimplifyTolerance: floatp(0.5)},
			{Dataset: "parcels"},
		},
		Attribution: strp("© Example"),
	})
	if err != nil || created.Tileset.ID != "t1" || created.DeployError != nil {
		t.Fatalf("Create = %+v, %v", created, err)
	}
	want := map[string]any{
		"name": "stores-live", "maxZoom": 16.0, "attribution": "© Example",
		"layers": []any{
			map[string]any{"dataset": "stores", "properties": []any{"status"}, "derivedPoints": []any{"point_on_surface"}},
			map[string]any{"dataset": "roads", "properties": []any{}, "minZoom": 8.0, "simplifyTolerance": 0.5},
			map[string]any{"dataset": "parcels"},
		},
	}
	if !reflect.DeepEqual(bodies["POST"], want) {
		t.Errorf("create body = %v", bodies["POST"])
	}
	if _, err := c.Tilesets.Get(ctx, "stores/live"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Tilesets.Update(ctx, "stores-live", &TilesetUpdateParams{
		MinZoom: intp(2), Layers: []HostedLayerInput{{Dataset: "stores"}}, ClearAttribution: true, Description: strp("Live"),
	}); err != nil {
		t.Fatal(err)
	}
	wantPatch := map[string]any{"minZoom": 2.0, "layers": []any{map[string]any{"dataset": "stores"}}, "attribution": nil, "description": "Live"}
	if !reflect.DeepEqual(bodies["PATCH"], wantPatch) {
		t.Errorf("update body = %v", bodies["PATCH"])
	}
	if _, err := c.Tilesets.Update(ctx, "stores-live", nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Tilesets.Delete(ctx, "stores-live"); err != nil {
		t.Fatal(err)
	}
	if ts, err := c.Tilesets.Deploy(ctx, "stores-live"); err != nil || ts.Name != "stores-live" {
		t.Fatalf("Deploy = %+v, %v", ts, err)
	}
	wantSeen := []string{
		"GET /v1/tilesets", "POST /v1/tilesets", "GET /v1/tilesets/stores%2Flive", "PATCH /v1/tilesets/stores-live",
		"PATCH /v1/tilesets/stores-live", "DELETE /v1/tilesets/stores-live", "POST /v1/tilesets/stores-live/deploy",
	}
	if !reflect.DeepEqual(seen, wantSeen) {
		t.Errorf("requests = %v", seen)
	}
	if _, err := c.Tilesets.Create(ctx, nil); err == nil {
		t.Error("Create(nil) should fail")
	}
	var e *Error
	if _, err := c.Tilesets.Get(ctx, ".."); !errors.As(err, &e) || e.Code != CodeInvalidRequest {
		t.Errorf(`Get("..") err = %v`, err)
	}
}

func TestTilesetCreateReportsDeployError(t *testing.T) {
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 201, map[string]any{
			"tileset":     map[string]any{"id": "t1", "name": "a", "status": "failed", "statusMessage": "no worker"},
			"deployError": map[string]any{"code": CodeWorkerUnavailable, "message": "Couldn't start the tileset."},
		})
	})
	res, err := c.Tilesets.Create(context.Background(), &TilesetCreateParams{Name: "a", Layers: []HostedLayerInput{{Dataset: "stores"}}})
	if err != nil || res.DeployError == nil || res.DeployError.Code != CodeWorkerUnavailable || res.Tileset.Status != TilesetFailed {
		t.Fatalf("Create = %+v, %v", res, err)
	}
}

func TestTilesetUpdateWorkerUnavailableIsNotRetried(t *testing.T) {
	var calls atomic.Int32
	c, waits := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		apiError(w, 503, CodeWorkerUnavailable, "The tileset was saved, but its worker couldn't take the change.")
	})
	_, err := c.Tilesets.Update(context.Background(), "a", &TilesetUpdateParams{MaxZoom: intp(15)})
	var e *Error
	if !errors.As(err, &e) || e.Status != 503 || e.Code != CodeWorkerUnavailable {
		t.Fatalf("err = %v", err)
	}
	if calls.Load() != 1 || len(*waits) != 0 {
		t.Errorf("calls = %d, waits = %v", calls.Load(), *waits)
	}
}

func TestTilesetCreateRetriesOnlyAfterRateLimited(t *testing.T) {
	ctx := context.Background()
	params := &TilesetCreateParams{Name: "a", Layers: []HostedLayerInput{{Dataset: "stores"}}}
	var calls atomic.Int32
	c, waits := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		apiError(w, 503, "unavailable", "down")
	})
	if _, err := c.Tilesets.Create(ctx, params); err == nil || calls.Load() != 1 || len(*waits) != 0 {
		t.Errorf("503: err = %v, %d calls", err, calls.Load())
	}
	calls.Store(0)
	c, waits = newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			apiError(w, 429, CodeRateLimited, "slow down")
			return
		}
		writeJSON(w, 201, map[string]any{"tileset": testTileset})
	})
	if _, err := c.Tilesets.Create(ctx, params); err != nil || calls.Load() != 2 || len(*waits) != 1 {
		t.Errorf("429: err = %v, %d calls", err, calls.Load())
	}

	// Deploy, Get and the rest keep the usual retries.
	calls.Store(0)
	c, _ = newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			apiError(w, 503, "unavailable", "down")
			return
		}
		writeJSON(w, 200, map[string]any{"tileset": testTileset})
	})
	if _, err := c.Tilesets.Deploy(ctx, "a"); err != nil || calls.Load() != 2 {
		t.Errorf("Deploy: err = %v, %d calls", err, calls.Load())
	}
}

func TestTilesetErrors(t *testing.T) {
	for _, tc := range []struct {
		status int
		code   string
	}{{402, CodePlanLimit}, {400, CodeDashboardOnly}, {409, CodeConflict}, {400, CodeInvalidTileset}} {
		c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) { apiError(w, tc.status, tc.code, "no") })
		_, err := c.Tilesets.Create(context.Background(), &TilesetCreateParams{Name: "a", Layers: []HostedLayerInput{{Dataset: "s"}}})
		var e *Error
		if !errors.As(err, &e) || e.Status != tc.status || e.Code != tc.code {
			t.Errorf("err = %v, want %d %s", err, tc.status, tc.code)
		}
	}
}
