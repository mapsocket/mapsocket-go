package mapsocket

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

var testDataset = map[string]any{
	"id": "d1", "name": "stores", "description": nil, "geometryType": "Point",
	"columns": []map[string]any{{"name": "status", "type": "text"}}, "featureCount": 2, "sizeBytes": 81920,
	"bounds": []float64{2.35, 45.76, 4.83, 48.85}, "createdAt": "2026-12-23T08:18:33.057Z", "updatedAt": "2026-12-23T08:18:33.057Z",
}

func testFeature(id any) map[string]any {
	return map[string]any{
		"type": "Feature", "id": id,
		"geometry":   map[string]any{"type": "Point", "coordinates": []float64{2.35, 48.86}},
		"properties": map[string]any{"status": "open"},
	}
}

func decodeBody(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		t.Fatalf("body: %v", err)
	}
	return body
}

func TestDatasetsCRUDAndColumns(t *testing.T) {
	var seen []string
	bodies := map[string]map[string]any{}
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + r.URL.EscapedPath()
		seen = append(seen, key)
		if r.ContentLength > 0 {
			bodies[key] = decodeBody(t, r)
		}
		switch key {
		case "GET /v1/datasets":
			writeJSON(w, 200, map[string]any{"datasets": []any{testDataset}})
		case "POST /v1/datasets", "POST /v1/datasets/stores/columns":
			writeJSON(w, 201, map[string]any{"dataset": testDataset})
		case "DELETE /v1/datasets/stores":
			w.WriteHeader(204)
		default:
			writeJSON(w, 200, map[string]any{"dataset": testDataset})
		}
	})
	ctx := context.Background()
	list, err := c.Datasets.List(ctx)
	if err != nil || len(list) != 1 || list[0].Name != "stores" || list[0].FeatureCount != 2 ||
		list[0].Bounds == nil || list[0].Bounds[3] != 48.85 || *list[0].GeometryType != DatasetPoint ||
		list[0].Description != nil || list[0].CreatedAt.IsZero() {
		t.Fatalf("List = %+v, %v", list, err)
	}
	if d, err := c.Datasets.Create(ctx, &DatasetCreateParams{Name: "stores", GeometryType: DatasetPoint,
		Columns: []DatasetColumn{{Name: "status", Type: ColumnText}}}); err != nil || d.ID != "d1" {
		t.Fatalf("Create = %+v, %v", d, err)
	}
	if _, err := c.Datasets.Get(ctx, "stores"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Datasets.Update(ctx, "stores", &DatasetUpdateParams{Name: String("shops")}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Datasets.Update(ctx, "stores", &DatasetUpdateParams{ClearDescription: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Datasets.AddColumn(ctx, "stores", DatasetColumn{Name: "rating", Type: ColumnNumber}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Datasets.DropColumn(ctx, "stores", "rating"); err != nil {
		t.Fatal(err)
	}
	if err := c.Datasets.Delete(ctx, "stores"); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"GET /v1/datasets", "POST /v1/datasets", "GET /v1/datasets/stores", "PATCH /v1/datasets/stores",
		"PATCH /v1/datasets/stores", "POST /v1/datasets/stores/columns", "DELETE /v1/datasets/stores/columns/rating",
		"DELETE /v1/datasets/stores",
	}
	if !reflect.DeepEqual(seen, want) {
		t.Errorf("calls = %v\nwant %v", seen, want)
	}
	if got := bodies["POST /v1/datasets"]; !reflect.DeepEqual(got, map[string]any{
		"name": "stores", "geometryType": "Point", "columns": []any{map[string]any{"name": "status", "type": "text"}},
	}) {
		t.Errorf("create body = %v", got)
	}
	if got := bodies["POST /v1/datasets/stores/columns"]; !reflect.DeepEqual(got, map[string]any{"name": "rating", "type": "number"}) {
		t.Errorf("column body = %v", got)
	}
	// The second PATCH (ClearDescription) overwrote the first in the map.
	if got := bodies["PATCH /v1/datasets/stores"]; !reflect.DeepEqual(got, map[string]any{"description": nil}) {
		t.Errorf("clear description body = %v", got)
	}
}

func TestDatasetUpdateBodies(t *testing.T) {
	for _, tc := range []struct {
		params DatasetUpdateParams
		want   string
	}{
		{DatasetUpdateParams{Name: String("shops")}, `{"name":"shops"}`},
		{DatasetUpdateParams{Description: String("Ours")}, `{"description":"Ours"}`},
		{DatasetUpdateParams{Name: String("shops"), ClearDescription: true}, `{"name":"shops","description":null}`},
	} {
		b, err := json.Marshal(tc.params)
		if err != nil || string(b) != tc.want {
			t.Errorf("%+v = %s, %v; want %s", tc.params, b, err, tc.want)
		}
	}
}

func TestListFeaturesQueryAndEachFeaturePages(t *testing.T) {
	var queries []string
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/v1/datasets/stores/features" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		queries = append(queries, r.URL.RawQuery)
		if r.URL.Query().Get("cursor") == "" {
			writeJSON(w, 200, map[string]any{"type": "FeatureCollection", "features": []any{testFeature("a")}, "nextCursor": "1"})
			return
		}
		// A numeric id and a page without nextCursor.
		writeJSON(w, 200, map[string]any{"type": "FeatureCollection", "features": []any{testFeature(17)}})
	})
	var ids []FeatureID
	err := c.Datasets.EachFeature(context.Background(), "stores", &DatasetFeatureListParams{BBox: &[4]float64{2, 48, 5.5, 49}, Limit: 1},
		func(f *DatasetFeature) error {
			ids = append(ids, f.ID)
			if f.Geometry == nil || f.Geometry.Type != "Point" || f.Properties["status"] != "open" {
				t.Errorf("feature = %+v", f)
			}
			return nil
		})
	if err != nil || !reflect.DeepEqual(ids, []FeatureID{"a", "17"}) {
		t.Fatalf("ids = %v, err = %v", ids, err)
	}
	want := []string{"bbox=2%2C48%2C5.5%2C49&limit=1", "bbox=2%2C48%2C5.5%2C49&cursor=1&limit=1"}
	if !reflect.DeepEqual(queries, want) {
		t.Errorf("queries = %v, want %v", queries, want)
	}

	page, err := c.Datasets.ListFeatures(context.Background(), "stores", nil)
	if err != nil || page.NextCursor != "1" || len(page.Features) != 1 || page.Type != "FeatureCollection" {
		t.Errorf("page = %+v, %v", page, err)
	}
	if queries[len(queries)-1] != "" {
		t.Errorf("nil params sent %q", queries[len(queries)-1])
	}
}

func TestEachFeatureStopsOnARepeatedPageAndOnFnErrors(t *testing.T) {
	calls := 0
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		writeJSON(w, 200, map[string]any{"features": []any{testFeature("a")}, "nextCursor": 5})
	})
	err := c.Datasets.EachFeature(context.Background(), "stores", nil, func(*DatasetFeature) error { return nil })
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeInvalidResponse || calls != 2 {
		t.Errorf("repeat: err = %v, %d calls", err, calls)
	}

	calls = 0
	stop := errors.New("stop")
	if err := c.Datasets.EachFeature(context.Background(), "stores", nil, func(*DatasetFeature) error { return stop }); err != stop || calls != 1 {
		t.Errorf("fn error: err = %v, %d calls", err, calls)
	}
}

func TestFeatureByIDIsEscaped(t *testing.T) {
	var seen []string
	var putBody map[string]any
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.EscapedPath())
		switch r.Method {
		case "PUT":
			putBody = decodeBody(t, r)
			writeJSON(w, 201, testFeature("a/b c"))
		case "DELETE":
			w.WriteHeader(204)
		default:
			writeJSON(w, 200, testFeature("17"))
		}
	})
	ctx := context.Background()
	f, created, err := c.Datasets.PutFeature(ctx, "stores", "a/b c", &FeatureInput{
		ID: "ignored", Geometry: NewPoint(48.86, 2.35), Properties: map[string]any{"status": "open"},
	})
	if err != nil || !created || f.ID != "a/b c" {
		t.Fatalf("PutFeature = %+v, %v, %v", f, created, err)
	}
	if want := map[string]any{"type": "Feature", "geometry": map[string]any{"type": "Point", "coordinates": []any{2.35, 48.86}},
		"properties": map[string]any{"status": "open"}}; !reflect.DeepEqual(putBody, want) {
		t.Errorf("put body = %v", putBody)
	}
	if f, err := c.Datasets.GetFeature(ctx, "stores", "17"); err != nil || f.ID != "17" {
		t.Errorf("GetFeature = %+v, %v", f, err)
	}
	if err := c.Datasets.DeleteFeature(ctx, "stores", "17"); err != nil {
		t.Error(err)
	}
	want := []string{"PUT /v1/datasets/stores/features/a%2Fb%20c", "GET /v1/datasets/stores/features/17", "DELETE /v1/datasets/stores/features/17"}
	if !reflect.DeepEqual(seen, want) {
		t.Errorf("calls = %v, want %v", seen, want)
	}
}

func TestWriteFeaturesAddsTypeFeature(t *testing.T) {
	var body string
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/datasets/stores/features" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		writeJSON(w, 200, map[string]any{"inserted": 1, "updated": 0, "deleted": 1})
	})
	res, err := c.Datasets.WriteFeatures(context.Background(), "stores", &WriteFeaturesParams{
		Upsert: []FeatureInput{{ID: "a", Geometry: json.RawMessage(`{"type":"Point","coordinates":[2.35,48.86]}`),
			Properties: map[string]any{"status": "open"}}},
		Delete: []FeatureID{"9"},
	})
	if err != nil || *res != (WriteFeaturesResult{Inserted: 1, Deleted: 1}) {
		t.Fatalf("res = %+v, %v", res, err)
	}
	want := `{"upsert":[{"type":"Feature","id":"a","geometry":{"type":"Point","coordinates":[2.35,48.86]},"properties":{"status":"open"}}],"delete":["9"]}`
	if body != want {
		t.Errorf("body = %s\nwant %s", body, want)
	}
}

func TestDatasetDotSegmentsAreRefused(t *testing.T) {
	calls := 0
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) { calls++ })
	ctx := context.Background()
	for _, bad := range []string{".", ".."} {
		errs := map[string]error{}
		_, errs["Get"] = c.Datasets.Get(ctx, bad)
		_, errs["Update"] = c.Datasets.Update(ctx, bad, nil)
		errs["Delete"] = c.Datasets.Delete(ctx, bad)
		_, errs["AddColumn"] = c.Datasets.AddColumn(ctx, bad, DatasetColumn{Name: "a", Type: ColumnText})
		_, errs["DropColumn"] = c.Datasets.DropColumn(ctx, "stores", bad)
		_, errs["ListFeatures"] = c.Datasets.ListFeatures(ctx, bad, nil)
		_, errs["GetFeature"] = c.Datasets.GetFeature(ctx, "stores", bad)
		_, _, errs["PutFeature"] = c.Datasets.PutFeature(ctx, "stores", bad, &FeatureInput{Geometry: NewPoint(1, 2)})
		_, errs["Import"] = c.Datasets.Import(ctx, bad, strings.NewReader("x"), &DatasetImportParams{Filename: "a.csv"})
		_, errs["GetImport"] = c.Datasets.GetImport(ctx, "stores", bad)
		_, errs["ListImports"] = c.Datasets.ListImports(ctx, bad)
		_, errs["Export"] = c.Datasets.Export(ctx, bad, nil)
		for name, err := range errs {
			var e *Error
			if !errors.As(err, &e) || e.Code != CodeInvalidRequest || e.Status != 0 {
				t.Errorf("%s(%q) err = %v", name, bad, err)
			}
		}
	}
	if calls != 0 {
		t.Errorf("%d requests reached the server", calls)
	}
}

func TestDeleteFeatureSendsDotIDsInABatch(t *testing.T) {
	for _, id := range []string{".", ".."} {
		var seen []string
		var body map[string]any
		c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
			seen = append(seen, r.Method+" "+r.URL.Path)
			body = decodeBody(t, r)
			writeJSON(w, 200, map[string]any{"inserted": 0, "updated": 0, "deleted": 1})
		})
		if err := c.Datasets.DeleteFeature(context.Background(), "stores", id); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(seen, []string{"POST /v1/datasets/stores/features"}) ||
			!reflect.DeepEqual(body, map[string]any{"delete": []any{id}}) {
			t.Errorf("%q: calls = %v, body = %v", id, seen, body)
		}
	}
}

func TestImportSendsTheFileAsTheBody(t *testing.T) {
	csv := "name,lat,lon\nstore-30,43.29,5.36\n"
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/datasets/stores/import" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		if got := r.URL.RawQuery; got != "autoColumns=true&filename=shops.csv&idProperty=name&layer=l1&mode=upsert" {
			t.Errorf("query = %s", got)
		}
		if got := r.Header.Get("Content-Type"); got != "application/octet-stream" {
			t.Errorf("Content-Type = %q", got)
		}
		if b, _ := io.ReadAll(r.Body); string(b) != csv {
			t.Errorf("body = %q", b)
		}
		writeJSON(w, 202, map[string]any{"import": map[string]any{"id": "i1", "dataset": "stores", "status": "queued",
			"mode": "upsert", "filename": "shops.csv", "message": nil, "rowsIn": nil, "rowsWritten": nil, "result": nil,
			"createdAt": "2026-12-23T08:18:33.057Z", "finishedAt": nil}})
	})
	imp, err := c.Datasets.Import(context.Background(), "stores", strings.NewReader(csv), &DatasetImportParams{
		Filename: "shops.csv", Mode: ImportUpsert, IDProperty: "name", Layer: "l1", AutoColumns: true,
	})
	if err != nil || imp.ID != "i1" || imp.Status != ImportQueued || imp.Status.Finished() || !imp.FinishedAt.IsZero() {
		t.Fatalf("Import = %+v, %v", imp, err)
	}

	if _, err := c.Datasets.Import(context.Background(), "stores", strings.NewReader(csv), &DatasetImportParams{}); err == nil {
		t.Error("Import without a filename was sent")
	}
	if _, err := c.Datasets.Import(context.Background(), "stores", nil, &DatasetImportParams{Filename: "a.csv"}); err == nil {
		t.Error("Import without a file was sent")
	}
}

func TestGetListAndWaitForImport(t *testing.T) {
	var polls atomic.Int32
	c, waits := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.EscapedPath() {
		case "/v1/datasets/stores/imports":
			writeJSON(w, 200, map[string]any{"imports": []any{map[string]any{"id": "i1", "status": "done"}}})
		case "/v1/datasets/stores/imports/i%2F1":
			status := "running"
			if polls.Add(1) >= 3 {
				status = "failed"
			}
			writeJSON(w, 200, map[string]any{"import": map[string]any{"id": "i/1", "status": status, "message": "bad file",
				"result": map[string]any{"rowsIn": 3, "columnsAdded": []string{"x"}}}})
		default:
			t.Errorf("got %s", r.URL.EscapedPath())
		}
	})
	ctx := context.Background()
	if list, err := c.Datasets.ListImports(ctx, "stores"); err != nil || len(list) != 1 || list[0].Status != ImportDone {
		t.Errorf("ListImports = %+v, %v", list, err)
	}
	imp, err := c.Datasets.WaitForImport(ctx, "stores", "i/1", 500*time.Millisecond)
	if err != nil || imp.Status != ImportFailed || *imp.Message != "bad file" || imp.Result.RowsIn != 3 {
		t.Fatalf("WaitForImport = %+v, %v", imp, err)
	}
	if polls.Load() != 3 || !reflect.DeepEqual(*waits, []time.Duration{500 * time.Millisecond, 500 * time.Millisecond}) {
		t.Errorf("%d polls, waits %v", polls.Load(), *waits)
	}
	if imp, err := c.Datasets.GetImport(ctx, "stores", "i/1"); err != nil || imp.ID != "i/1" {
		t.Errorf("GetImport = %+v, %v", imp, err)
	}
}

func TestWaitForImportStopsWithTheContext(t *testing.T) {
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"import": map[string]any{"id": "i1", "status": "queued"}})
	})
	ctx, cancel := context.WithCancel(context.Background())
	polls := 0
	c.sleep = func(ctx context.Context, d time.Duration) error {
		if d != defaultImportPoll {
			t.Errorf("wait %v, want the default", d)
		}
		if polls++; polls == 2 {
			cancel()
		}
		return ctx.Err()
	}
	if _, err := c.Datasets.WaitForImport(ctx, "stores", "i1", 0); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
}

func TestExport(t *testing.T) {
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/v1/datasets/stores/export" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/geo+json")
		_, _ = io.WriteString(w, `{"type":"FeatureCollection","features":[{"type":"Feature","id":"a","geometry":{"type":"Point","coordinates":[1,2]},"properties":null}]}`)
	})
	fc, err := c.Datasets.Export(context.Background(), "stores", nil)
	if err != nil || fc.Type != "FeatureCollection" || len(fc.Features) != 1 || fc.Features[0].ID != "a" {
		t.Errorf("Export = %+v, %v", fc, err)
	}
}

func TestUploadsAndExportsWaitAtLeastTwoMinutes(t *testing.T) {
	// A server slower than the client's timeout: plain calls time out, exports and imports don't.
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(150 * time.Millisecond)
		switch r.URL.Path {
		case "/v1/datasets/stores/export":
			writeJSON(w, 200, map[string]any{"type": "FeatureCollection", "features": []any{}})
		case "/v1/datasets/stores/import":
			writeJSON(w, 202, map[string]any{"import": map[string]any{"id": "i1"}})
		default:
			writeJSON(w, 200, map[string]any{"datasets": []any{}})
		}
	}, WithTimeout(50*time.Millisecond), WithMaxRetries(0))
	ctx := context.Background()
	if _, err := c.Datasets.Export(ctx, "stores", nil); err != nil {
		t.Errorf("Export: %v", err)
	}
	if _, err := c.Datasets.Import(ctx, "stores", strings.NewReader("x"), &DatasetImportParams{Filename: "a.csv"}); err != nil {
		t.Errorf("Import: %v", err)
	}
	var e *Error
	if _, err := c.Datasets.List(ctx); !errors.As(err, &e) || e.Code != CodeNetworkError {
		t.Errorf("List err = %v, want a timeout", err)
	}
	if _, err := c.Datasets.Export(ctx, "stores", &DatasetExportParams{Timeout: 20 * time.Millisecond}); !errors.As(err, &e) || e.Code != CodeNetworkError {
		t.Errorf("Export with a short Timeout err = %v, want a timeout", err)
	}

	for _, tc := range []struct{ client, override, want time.Duration }{
		{10 * time.Second, 0, longTimeout},
		{10 * time.Minute, 0, 10 * time.Minute},
		{10 * time.Second, 30 * time.Second, 30 * time.Second},
		{0, 0, -1},
	} {
		s := &DatasetsService{&Client{timeout: tc.client}}
		if got := s.long(tc.override); got != tc.want {
			t.Errorf("long(client %v, override %v) = %v, want %v", tc.client, tc.override, got, tc.want)
		}
	}
}

func TestDatasetCreatesAndImportsRetryOnlyAfterRateLimited(t *testing.T) {
	ctx := context.Background()
	unsafe := map[string]func(c *Client) error{
		"Create": func(c *Client) error {
			_, err := c.Datasets.Create(ctx, &DatasetCreateParams{Name: "stores"})
			return err
		},
		"AddColumn": func(c *Client) error {
			_, err := c.Datasets.AddColumn(ctx, "stores", DatasetColumn{Name: "a", Type: ColumnText})
			return err
		},
		"Import": func(c *Client) error {
			_, err := c.Datasets.Import(ctx, "stores", strings.NewReader("abc"), &DatasetImportParams{Filename: "a.csv"})
			return err
		},
	}
	for name, call := range unsafe {
		// 503 after the work may have been done: not retried.
		var calls atomic.Int32
		c, waits := newTest(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			apiError(w, 503, "unavailable", "down")
		})
		var e *Error
		if err := call(c); !errors.As(err, &e) || e.Status != 503 || calls.Load() != 1 || len(*waits) != 0 {
			t.Errorf("%s 503: err = %v, %d calls", name, err, calls.Load())
		}

		// A dropped connection: not retried either.
		calls.Store(0)
		c, _ = newTest(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			hj, _ := w.(http.Hijacker)
			conn, _, _ := hj.Hijack()
			_ = conn.Close()
		})
		if err := call(c); !errors.As(err, &e) || e.Code != CodeNetworkError || calls.Load() != 1 {
			t.Errorf("%s network: err = %v, %d calls", name, err, calls.Load())
		}

		// 429 rate_limited, which the API sends before doing anything: retried, with the same body.
		var bodies []string
		c, waits = newTest(t, func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			bodies = append(bodies, string(b))
			if len(bodies) == 1 {
				w.Header().Set("Retry-After", "0")
				apiError(w, 429, CodeRateLimited, "slow down")
				return
			}
			writeJSON(w, 201, map[string]any{"dataset": testDataset, "import": map[string]any{"id": "i1"}})
		})
		if err := call(c); err != nil || len(bodies) != 2 || bodies[0] != bodies[1] || bodies[0] == "" || len(*waits) != 1 {
			t.Errorf("%s 429: err = %v, bodies %q, waits %v", name, err, bodies, *waits)
		}
	}

	// Idempotent calls keep the usual retries.
	calls := 0
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			apiError(w, 503, "unavailable", "down")
			return
		}
		writeJSON(w, 200, map[string]any{"inserted": 1, "updated": 0, "deleted": 0})
	})
	if _, err := c.Datasets.WriteFeatures(ctx, "stores", &WriteFeaturesParams{Delete: []FeatureID{"a"}}); err != nil || calls != 2 {
		t.Errorf("WriteFeatures: err = %v, %d calls", err, calls)
	}
}

func TestDatasetPlanLimit(t *testing.T) {
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		apiError(w, 402, CodePlanLimit, "Your Starter plan includes 50,000 features per project. Upgrade for more.")
	})
	_, err := c.Datasets.WriteFeatures(context.Background(), "stores", &WriteFeaturesParams{
		Upsert: []FeatureInput{{ID: "a", Geometry: NewPoint(1, 2)}},
	})
	var e *Error
	if !errors.As(err, &e) || e.Status != 402 || e.Code != CodePlanLimit {
		t.Errorf("err = %v", err)
	}
}

func TestFeatureIDDecodesStringsAndIntegers(t *testing.T) {
	var f struct {
		A, B FeatureID
	}
	if err := json.Unmarshal([]byte(`{"A":"x/1","B":12345678901234}`), &f); err != nil || f.A != "x/1" || f.B != "12345678901234" {
		t.Errorf("f = %+v, %v", f, err)
	}
	if err := json.Unmarshal([]byte(`{"A":true}`), &f); err == nil {
		t.Error("a boolean id decoded")
	}
}
