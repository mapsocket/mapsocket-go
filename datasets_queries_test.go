package mapsocket

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"testing"
	"time"
)

func datasetWith(extra map[string]any) map[string]any {
	d := map[string]any{}
	for k, v := range testDataset {
		d[k] = v
	}
	for k, v := range extra {
		d[k] = v
	}
	return d
}

func TestDatasetTilesFields(t *testing.T) {
	on := datasetWith(map[string]any{
		"featuresUrl": "https://api.mapsocket.com/v1/datasets/stores/features", "tiles": true,
		"tilesStatus": "quarantined", "tilesStatusReason": "The tile server crashed repeatedly.",
		"tilesQuarantinedUntil": "2026-12-27T10:00:00Z",
		"tileJsonUrl":           "https://tiles.mapsocket.com/ana/maps/datasets/stores.json",
		"tileUrl":               "https://tiles.mapsocket.com/ana/maps/datasets/stores/{z}/{x}/{y}.pbf",
		"eventsUrl":             "https://tiles.mapsocket.com/ana/maps/datasets/stores/events",
	})
	off := datasetWith(map[string]any{
		"featuresUrl": "https://api.mapsocket.com/v1/datasets/stores/features", "tiles": false, "tilesStatus": "off",
		"tilesStatusReason": nil, "tilesQuarantinedUntil": nil, "tileJsonUrl": nil, "tileUrl": nil, "eventsUrl": nil,
	})
	bodies := map[string]string{}
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies[r.Method] += string(b) + "\n"
		if r.URL.Path == "/v1/datasets/on" {
			writeJSON(w, 200, map[string]any{"dataset": on})
			return
		}
		writeJSON(w, 200, map[string]any{"dataset": off})
	})
	ctx := context.Background()

	d, err := c.Datasets.Get(ctx, "on")
	if err != nil || !d.Tiles || d.TilesStatus != TilesQuarantined || d.TilesStatusReason == nil ||
		d.TilesQuarantinedUntil.IsZero() || d.TileJSONURL == nil || *d.TileJSONURL != on["tileJsonUrl"] ||
		d.TileURL == nil || d.EventsURL == nil || d.FeaturesURL != on["featuresUrl"] {
		t.Fatalf("Get (tiles on) = %+v, %v", d, err)
	}
	d, err = c.Datasets.Get(ctx, "off")
	if err != nil || d.Tiles || d.TilesStatus != TilesOff || d.TilesStatusReason != nil ||
		!d.TilesQuarantinedUntil.IsZero() || d.TileJSONURL != nil || d.TileURL != nil || d.EventsURL != nil {
		t.Fatalf("Get (tiles off) = %+v, %v", d, err)
	}

	if _, err := c.Datasets.Create(ctx, &DatasetCreateParams{Name: "a"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Datasets.Create(ctx, &DatasetCreateParams{Name: "b", Tiles: true}); err != nil {
		t.Fatal(err)
	}
	if want := "{\"name\":\"a\"}\n{\"name\":\"b\",\"tiles\":true}\n"; bodies["POST"] != want {
		t.Errorf("Create bodies = %q, want %q", bodies["POST"], want)
	}
	for _, p := range []*DatasetUpdateParams{
		{Tiles: Bool(false)},
		{Tiles: Bool(true), ClearDescription: true},
		{Name: String("shops")},
	} {
		if _, err := c.Datasets.Update(ctx, "stores", p); err != nil {
			t.Fatal(err)
		}
	}
	var got []map[string]any
	for _, line := range splitLines(bodies["PATCH"]) {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("PATCH body %q: %v", line, err)
		}
		got = append(got, m)
	}
	want := []map[string]any{{"tiles": false}, {"tiles": true, "description": nil}, {"name": "shops"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Update bodies = %v, want %v", got, want)
	}
}

func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			if i > start {
				out = append(out, s[start:i])
			}
			start = i + 1
		}
	}
	return out
}

func TestFeatureFilterString(t *testing.T) {
	at := time.Date(2026, 12, 22, 15, 0, 0, 0, time.FixedZone("PKT", 5*3600))
	for _, tc := range []struct {
		f    FeatureFilter
		want string
	}{
		{FeatureFilter{Column: "status", Op: FilterEq, Value: "open"}, "status:eq:open"},
		{FeatureFilter{Column: "pop", Op: FilterGte, Value: 1000}, "pop:gte:1000"},
		{FeatureFilter{Column: "rating", Op: FilterLt, Value: 4.5}, "rating:lt:4.5"},
		{FeatureFilter{Column: "open", Op: FilterNe, Value: true}, "open:ne:true"},
		{FeatureFilter{Column: "opened", Op: FilterGt, Value: at}, "opened:gt:2026-12-22T10:00:00Z"},
		{FeatureFilter{Column: "opened", Op: FilterLte, Value: Time{at}}, "opened:lte:2026-12-22T10:00:00Z"},
		{FeatureFilter{Column: "name", Op: FilterPrefix, Value: "a:b"}, "name:prefix:a:b"},
		{FeatureFilter{Column: "name", Op: FilterIn, Values: []any{"a,b", `c\d`, 3}}, `name:in:a\,b,c\\d,3`},
		{FeatureFilter{Column: "name", Op: FilterIsNull, Value: "ignored"}, "name:isnull"},
		{FeatureFilter{Column: "name", Op: FilterNotNull}, "name:notnull"},
	} {
		if got := tc.f.String(); got != tc.want {
			t.Errorf("%+v.String() = %q, want %q", tc.f, got, tc.want)
		}
	}
}

func TestListFeaturesFiltersPropertiesAndCount(t *testing.T) {
	var queries []url.Values
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/v1/datasets/stores/features" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		q := r.URL.Query()
		queries = append(queries, q)
		page := map[string]any{"type": "FeatureCollection", "features": []any{testFeature("a")}, "nextCursor": nil}
		if q.Get("count") == "true" {
			page["count"] = 100000
			page["countCapped"] = true
		}
		writeJSON(w, 200, page)
	})
	ctx := context.Background()
	page, err := c.Datasets.ListFeatures(ctx, "stores", &DatasetFeatureListParams{
		BBox: &[4]float64{2, 48, 3, 49},
		Filters: []FeatureFilter{
			{Column: "status", Op: FilterEq, Value: "open"},
			{Column: "pop", Op: FilterGt, Value: 10},
		},
		Properties: []string{"status", "pop"},
		Limit:      50,
		Count:      true,
	})
	if err != nil || len(page.Features) != 1 || page.Count == nil || *page.Count != 100000 || !page.CountCapped {
		t.Fatalf("ListFeatures = %+v, %v", page, err)
	}
	want := url.Values{
		"bbox": {"2,48,3,49"}, "filter": {"status:eq:open", "pop:gt:10"}, "properties": {"status,pop"},
		"limit": {"50"}, "count": {"true"},
	}
	if !reflect.DeepEqual(queries[0], want) {
		t.Errorf("query = %v, want %v", queries[0], want)
	}

	// CountOnly: limit=0 with count; an empty non-nil Properties asks for none.
	if _, err := c.Datasets.ListFeatures(ctx, "stores", &DatasetFeatureListParams{CountOnly: true, Limit: 5, Properties: []string{}}); err != nil {
		t.Fatal(err)
	}
	if want := (url.Values{"limit": {"0"}, "count": {"true"}, "properties": {""}}); !reflect.DeepEqual(queries[1], want) {
		t.Errorf("CountOnly query = %v, want %v", queries[1], want)
	}

	// No count asked: Count stays nil.
	page, err = c.Datasets.ListFeatures(ctx, "stores", nil)
	if err != nil || page.Count != nil || page.CountCapped || len(queries[2]) != 0 {
		t.Fatalf("ListFeatures(nil) = %+v, %v, query %v", page, err, queries[2])
	}

	// EachFeature keeps the filters but doesn't count every page.
	n := 0
	err = c.Datasets.EachFeature(ctx, "stores", &DatasetFeatureListParams{
		Filters: []FeatureFilter{{Column: "status", Op: FilterNotNull}}, Count: true, CountOnly: true,
	}, func(*DatasetFeature) error { n++; return nil })
	if err != nil || n != 1 {
		t.Fatalf("EachFeature = %d features, %v", n, err)
	}
	if want := (url.Values{"filter": {"status:notnull"}}); !reflect.DeepEqual(queries[3], want) {
		t.Errorf("EachFeature query = %v, want %v", queries[3], want)
	}
}

func TestListFeaturesFilterErrors(t *testing.T) {
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		apiError(w, 400, CodeInvalidFilter, `filter: "colour" isn't a column of this dataset`)
	})
	_, err := c.Datasets.ListFeatures(context.Background(), "stores", &DatasetFeatureListParams{
		Filters: []FeatureFilter{{Column: "colour", Op: FilterEq, Value: "red"}},
	})
	var e *Error
	if !errors.As(err, &e) || e.Status != 400 || e.Code != CodeInvalidFilter {
		t.Fatalf("err = %v, want 400 invalid_filter", err)
	}
}

func TestWriteFeaturesPatch(t *testing.T) {
	var body map[string]any
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/datasets/stores/features" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		body = decodeBody(t, r)
		writeJSON(w, 200, map[string]any{"inserted": 1, "updated": 2, "deleted": 1})
	})
	res, err := c.Datasets.WriteFeatures(context.Background(), "stores", &WriteFeaturesParams{
		Upsert: []FeatureInput{{ID: "a", Geometry: NewPoint(48.86, 2.35)}},
		Patch: []FeaturePatch{
			{ID: "b", Properties: map[string]any{"status": "closed", "note": nil}},
			{ID: "c", Geometry: NewPoint(45.76, 4.83)},
		},
		Delete: []FeatureID{"d"},
	})
	if err != nil || *res != (WriteFeaturesResult{Inserted: 1, Updated: 2, Deleted: 1}) {
		t.Fatalf("WriteFeatures = %+v, %v", res, err)
	}
	want := []any{
		map[string]any{"id": "b", "properties": map[string]any{"status": "closed", "note": nil}},
		map[string]any{"id": "c", "geometry": map[string]any{"type": "Point", "coordinates": []any{4.83, 45.76}}},
	}
	if !reflect.DeepEqual(body["patch"], want) {
		t.Errorf("patch = %#v, want %#v", body["patch"], want)
	}
	if len(body["upsert"].([]any)) != 1 || !reflect.DeepEqual(body["delete"], []any{"d"}) {
		t.Errorf("body = %v", body)
	}
}

func TestPatchFeature(t *testing.T) {
	var raw string
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() == "/v1/datasets/stores/features/gone" {
			apiError(w, 404, CodeNotFound, "Feature not found")
			return
		}
		if r.Method != "PATCH" || r.URL.EscapedPath() != "/v1/datasets/stores/features/store%2F17" {
			t.Errorf("got %s %s", r.Method, r.URL.EscapedPath())
		}
		b, _ := io.ReadAll(r.Body)
		raw = string(b)
		writeJSON(w, 200, testFeature("store/17"))
	})
	ctx := context.Background()
	f, err := c.Datasets.PatchFeature(ctx, "stores", "store/17", &FeaturePatch{
		ID: "ignored", Properties: map[string]any{"status": "open", "note": nil},
	})
	if err != nil || f.ID != "store/17" || f.Properties["status"] != "open" {
		t.Fatalf("PatchFeature = %+v, %v", f, err)
	}
	if want := `{"properties":{"note":null,"status":"open"}}`; raw != want {
		t.Errorf("body = %s, want %s", raw, want)
	}
	_, err = c.Datasets.PatchFeature(ctx, "stores", "gone", &FeaturePatch{Geometry: NewPoint(1, 2)})
	var e *Error
	if !errors.As(err, &e) || e.Status != 404 {
		t.Errorf("err = %v, want 404", err)
	}
	if _, err := c.Datasets.PatchFeature(ctx, "stores", "a", nil); err == nil {
		t.Error("PatchFeature(nil) didn't fail")
	}
}

func TestExportFilters(t *testing.T) {
	var q url.Values
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		q = r.URL.Query()
		w.Header().Set("Content-Type", "application/geo+json")
		_, _ = io.WriteString(w, `{"type":"FeatureCollection","features":[]}`)
	})
	_, err := c.Datasets.Export(context.Background(), "stores", &DatasetExportParams{
		BBox:       &[4]float64{-1.5, 40, 2, 51.25},
		Filters:    []FeatureFilter{{Column: "status", Op: FilterIn, Values: []any{"open", "soon"}}},
		Properties: []string{"status"},
		Timeout:    time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := url.Values{"bbox": {"-1.5,40,2,51.25"}, "filter": {"status:in:open,soon"}, "properties": {"status"}}
	if !reflect.DeepEqual(q, want) {
		t.Errorf("query = %v, want %v", q, want)
	}
}

func TestTilesetTilesStatus(t *testing.T) {
	quarantined := map[string]any{}
	for k, v := range testTileset {
		quarantined[k] = v
	}
	quarantined["tilesStatus"] = "quarantined"
	quarantined["tilesStatusReason"] = "The tile server crashed repeatedly while serving this tileset's tiles."
	quarantined["tilesQuarantinedUntil"] = "2026-12-27T11:30:00Z"
	building := map[string]any{}
	for k, v := range testTileset {
		building[k] = v
	}
	building["status"] = "building"
	building["tilesStatus"] = nil
	building["tilesStatusReason"] = nil
	building["tilesQuarantinedUntil"] = nil
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"tilesets": []any{quarantined, building}})
	})
	list, err := c.Tilesets.List(context.Background())
	if err != nil || len(list) != 2 {
		t.Fatalf("List = %+v, %v", list, err)
	}
	q, b := list[0], list[1]
	if q.TilesStatus != TilesQuarantined || q.TilesStatusReason == nil ||
		!q.TilesQuarantinedUntil.Equal(time.Date(2026, 12, 27, 11, 30, 0, 0, time.UTC)) {
		t.Errorf("quarantined = %+v", q)
	}
	if b.TilesStatus != "" || b.TilesStatusReason != nil || !b.TilesQuarantinedUntil.IsZero() {
		t.Errorf("building = %+v", b)
	}
}

func TestTrackedUserRecordedAt(t *testing.T) {
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"user": map[string]any{
			"userId": "u1", "lastSeenAt": "2026-12-27T09:00:05Z", "recordedAt": "2026-12-27T08:59:58.5Z",
		}})
	})
	u, err := c.Users.Get(context.Background(), "u1")
	if err != nil || u.RecordedAt == nil || !u.RecordedAt.Equal(time.Date(2026, 12, 27, 8, 59, 58, 5e8, time.UTC)) {
		t.Fatalf("Get = %+v, %v", u, err)
	}
}
