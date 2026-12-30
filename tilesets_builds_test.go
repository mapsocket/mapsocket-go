package mapsocket

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"
)

var testBuild = map[string]any{
	"id": "b1", "reason": "manual", "status": "queued", "attempt": 0, "step": nil, "rows": nil, "tiles": nil,
	"bytes": nil, "error": nil, "requestedAt": "2026-12-30T10:00:00.000Z", "startedAt": nil, "finishedAt": nil,
}

func TestTilesetBuilds(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	var patched map[string]any
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, r.Method+" "+r.URL.EscapedPath())
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.EscapedPath() {
		case "PATCH /v1/tilesets/stores-live":
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &patched)
			ts := map[string]any{}
			for k, v := range testTileset {
				ts[k] = v
			}
			done := map[string]any{}
			for k, v := range testBuild {
				done[k] = v
			}
			done["status"], done["bytes"], done["finishedAt"] = "done", 1234, "2026-12-30T10:05:00.000Z"
			ts["tilesMode"], ts["build"], ts["builtAt"], ts["builtBytes"] = "built", done, "2026-12-30T10:05:00.000Z", 1234
			_ = json.NewEncoder(w).Encode(map[string]any{"tileset": ts})
		case "POST /v1/tilesets/stores-live/build":
			w.WriteHeader(202)
			_ = json.NewEncoder(w).Encode(map[string]any{"build": testBuild})
		case "GET /v1/tilesets/stores-live/builds":
			_ = json.NewEncoder(w).Encode(map[string]any{"builds": []any{testBuild}})
		case "DELETE /v1/tilesets/stores-live/builds/b%2F1":
			canceled := map[string]any{}
			for k, v := range testBuild {
				canceled[k] = v
			}
			canceled["status"] = "canceled"
			_ = json.NewEncoder(w).Encode(map[string]any{"build": canceled})
		default:
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"error":{"code":"not_found","message":"no"}}`))
		}
	})
	ctx := context.Background()

	ts, err := c.Tilesets.Update(ctx, "stores-live", &TilesetUpdateParams{Tiles: TilesBuilt})
	if err != nil {
		t.Fatal(err)
	}
	if len(patched) != 1 || patched["tiles"] != "built" {
		t.Fatalf("PATCH body = %v, want only tiles: built", patched)
	}
	if ts.TilesMode != TilesBuilt || ts.Build == nil || ts.Build.Status != BuildDone || ts.BuiltBytes == nil || *ts.BuiltBytes != 1234 {
		t.Fatalf("tileset = %+v", ts)
	}
	if want := time.Date(2026, 12, 30, 10, 5, 0, 0, time.UTC); !ts.BuiltAt.Equal(want) {
		t.Fatalf("BuiltAt = %v, want %v", ts.BuiltAt, want)
	}

	b, err := c.Tilesets.Build(ctx, "stores-live")
	if err != nil || b.ID != "b1" || b.Status != BuildQueued || b.Reason != BuildManual || b.Step != nil || b.Attempt == nil || *b.Attempt != 0 {
		t.Fatalf("Build = %+v, %v", b, err)
	}
	if !b.StartedAt.IsZero() {
		t.Fatalf("StartedAt = %v, want zero", b.StartedAt)
	}
	list, err := c.Tilesets.ListBuilds(ctx, "stores-live")
	if err != nil || len(list) != 1 || list[0].ID != "b1" {
		t.Fatalf("ListBuilds = %+v, %v", list, err)
	}
	canceled, err := c.Tilesets.CancelBuild(ctx, "stores-live", "b/1")
	if err != nil || canceled.Status != BuildCanceled {
		t.Fatalf("CancelBuild = %+v, %v", canceled, err)
	}
	want := []string{
		"PATCH /v1/tilesets/stores-live",
		"POST /v1/tilesets/stores-live/build",
		"GET /v1/tilesets/stores-live/builds",
		"DELETE /v1/tilesets/stores-live/builds/b%2F1",
	}
	if len(seen) != len(want) {
		t.Fatalf("calls = %v, want %v", seen, want)
	}
	for i := range want {
		if seen[i] != want[i] {
			t.Fatalf("calls = %v, want %v", seen, want)
		}
	}
}

func TestTilesetUpdateWithoutTilesSendsNoTiles(t *testing.T) {
	b, err := json.Marshal(TilesetUpdateParams{MaxZoom: intp(12)})
	if err != nil || string(b) != `{"maxZoom":12}` {
		t.Fatalf("body = %s, %v", b, err)
	}
	b, _ = json.Marshal(TilesetUpdateParams{Tiles: TilesOnDemand})
	if string(b) != `{"tiles":"on_demand"}` {
		t.Fatalf("body = %s", b)
	}
}

func TestTilesetBuildErrorsAndRetries(t *testing.T) {
	var mu sync.Mutex
	calls := map[string]int{}
	c, waits := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls[r.URL.Path]++
		n := calls[r.URL.Path]
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/tilesets/backoff/build":
			w.Header().Set("Retry-After", "3600")
			w.WriteHeader(429)
			_, _ = w.Write([]byte(`{"error":{"code":"build_backoff","message":"Its last two builds failed."}}`))
		case "/v1/tilesets/off/build":
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":{"code":"not_built","message":"Pre-built tiles are off."}}`))
		case "/v1/tilesets/flaky/build":
			if n == 1 {
				w.WriteHeader(503)
				_, _ = w.Write([]byte(`{"error":{"code":"unavailable","message":"Try again"}}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"build": testBuild})
		case "/v1/tilesets/limited/build":
			if n == 1 {
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(429)
				_, _ = w.Write([]byte(`{"error":{"code":"rate_limited","message":"Slow down"}}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"build": testBuild})
		case "/v1/tilesets/empty/builds":
			_, _ = w.Write([]byte(`{}`))
		}
	})
	ctx := context.Background()

	_, err := c.Tilesets.Build(ctx, "backoff")
	var e *Error
	if !errors.As(err, &e) || e.Status != 429 || e.Code != CodeBuildBackoff || e.RetryAfter != time.Hour {
		t.Fatalf("err = %v", err)
	}
	if calls["/v1/tilesets/backoff/build"] != 1 || len(*waits) != 0 {
		t.Fatalf("build_backoff was retried: %d calls, waits %v", calls["/v1/tilesets/backoff/build"], *waits)
	}
	if _, err := c.Tilesets.Build(ctx, "off"); !errors.As(err, &e) || e.Code != CodeNotBuilt {
		t.Fatalf("err = %v", err)
	}
	// A 503 may come after the build was queued, and that build may end before a retry: not retried.
	if _, err := c.Tilesets.Build(ctx, "flaky"); !errors.As(err, &e) || e.Status != 503 || calls["/v1/tilesets/flaky/build"] != 1 {
		t.Fatalf("err = %v (%d calls)", err, calls["/v1/tilesets/flaky/build"])
	}
	if len(*waits) != 0 {
		t.Fatalf("waits = %v", *waits)
	}
	// 429 rate_limited is: the API turned the call away before doing anything.
	if b, err := c.Tilesets.Build(ctx, "limited"); err != nil || b.ID != "b1" || calls["/v1/tilesets/limited/build"] != 2 {
		t.Fatalf("Build = %+v, %v (%d calls)", b, err, calls["/v1/tilesets/limited/build"])
	}
	if list, err := c.Tilesets.ListBuilds(ctx, "empty"); err != nil || len(list) != 0 {
		t.Fatalf("ListBuilds = %v, %v", list, err)
	}
}
