package mapsocket

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DatasetsService is client.Datasets: hosted datasets, your features stored by MapSocket and served as live tiles,
// by the dataset itself (Tiles) or by tilesets. Every method needs a secret key; without hosted datasets on the
// account each answers 403 CodeHostedDatasetsUnavailable. Datasets are named in paths, features by your own id.
type DatasetsService struct{ c *Client }

// longTimeout is the least each attempt of an upload or export waits (or the client's timeout, if it's longer).
const longTimeout = 2 * time.Minute

// defaultImportPoll is how often WaitForImport asks by default.
const defaultImportPoll = 2 * time.Second

// DatasetColumnType is a column's type.
type DatasetColumnType string

const (
	ColumnText      DatasetColumnType = "text"
	ColumnInteger   DatasetColumnType = "integer"
	ColumnNumber    DatasetColumnType = "number"
	ColumnBoolean   DatasetColumnType = "boolean"
	ColumnTimestamp DatasetColumnType = "timestamp"
)

// DatasetGeometryType is the one geometry type a dataset takes. Polygon datasets take MultiPolygons too, and so on.
type DatasetGeometryType string

const (
	DatasetPoint      DatasetGeometryType = "Point"
	DatasetLineString DatasetGeometryType = "LineString"
	DatasetPolygon    DatasetGeometryType = "Polygon"
)

// TilesStatus is whether a dataset's or tileset's tiles are served.
type TilesStatus string

const (
	TilesOff  TilesStatus = "off"  // a dataset's Tiles is false (datasets only)
	TilesLive TilesStatus = "live" // served
	// TilesQuarantined: paused after crashes of the tile server (tile requests answer 503 source_quarantined), until
	// TilesQuarantinedUntil; TilesStatusReason says why.
	TilesQuarantined TilesStatus = "quarantined"
)

// DatasetColumn is a column of a dataset.
type DatasetColumn struct {
	Name string            `json:"name"`
	Type DatasetColumnType `json:"type"`
}

// Dataset is a hosted dataset.
type Dataset struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// FeaturesURL is the dataset's GeoJSON endpoint, GET /v1/datasets/{name}/features (a secret key).
	FeaturesURL string `json:"featuresUrl"`
	// Tiles: the dataset serves its own live vector tiles, one layer named after it with every column and
	// external_id, to any key of the project (publishable keys in browsers too). Off by default; a tileset serves
	// only some columns.
	Tiles bool `json:"tiles"`
	// TilesStatus is TilesOff, TilesLive or TilesQuarantined.
	TilesStatus TilesStatus `json:"tilesStatus"`
	// TilesStatusReason says why, and until when, while TilesQuarantined; nil otherwise.
	TilesStatusReason *string `json:"tilesStatusReason"`
	// TilesQuarantinedUntil is set while TilesQuarantined; zero otherwise.
	TilesQuarantinedUntil Time `json:"tilesQuarantinedUntil"`
	// TileJSONURL, TileURL ({z}/{x}/{y}.pbf) and EventsURL (the live update stream) are the dataset's own tiles,
	// for a publishable key (?key=pk_live_…) within its allowed origins; nil while Tiles is off.
	TileJSONURL *string `json:"tileJsonUrl"`
	TileURL     *string `json:"tileUrl"`
	EventsURL   *string `json:"eventsUrl"`
	Description *string `json:"description"`
	// GeometryType is nil for mixed geometry.
	GeometryType *DatasetGeometryType `json:"geometryType"`
	Columns      []DatasetColumn      `json:"columns"`
	FeatureCount int64                `json:"featureCount"`
	// SizeBytes is measured every 15 minutes.
	SizeBytes int64 `json:"sizeBytes"`
	// Bounds is [west, south, east, north], measured every 15 minutes; nil while empty or not measured yet.
	Bounds    *[4]float64 `json:"bounds"`
	CreatedAt Time        `json:"createdAt"`
	UpdatedAt Time        `json:"updatedAt"`
}

// DatasetCreateParams makes an empty dataset. Name is required.
type DatasetCreateParams struct {
	// Name: lowercase letters, digits and _, starting with a letter or _, at most 63. Also the tile layer's name.
	Name string `json:"name"`
	// GeometryType: leave empty for mixed geometry.
	GeometryType DatasetGeometryType `json:"geometryType,omitempty"`
	Description  *string             `json:"description,omitempty"`
	// Columns: up to 50. Names can't start with _; id, external_id, geom and updated_at are reserved.
	Columns []DatasetColumn `json:"columns,omitempty"`
	// Tiles turns on the dataset's own tiles (Dataset.Tiles). Default off.
	Tiles bool `json:"tiles,omitempty"`
}

// DatasetUpdateParams renames a dataset, changes its description or turns its tiles on or off. Nil fields are left
// as they are.
type DatasetUpdateParams struct {
	// Name is refused with 409 dataset_in_use while a tileset uses the dataset.
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
	// Tiles turns the dataset's own tiles on (Bool(true)) or off (Bool(false)). Off, its tile URLs answer 404
	// dataset_tiles_off at once.
	Tiles *bool `json:"tiles,omitempty"`
	// ClearDescription sends description: null, removing it.
	ClearDescription bool `json:"-"`
}

// MarshalJSON sends description: null when ClearDescription is set.
func (p DatasetUpdateParams) MarshalJSON() ([]byte, error) {
	type plain DatasetUpdateParams
	if !p.ClearDescription {
		return json.Marshal(plain(p))
	}
	return json.Marshal(struct {
		plain
		Description *string `json:"description"`
	}{plain: plain(p)})
}

// FeatureID is your id for a feature, unique in its dataset: 1–128 characters, not "." or "..". An integer id is
// the same as its decimal string, so FeatureID decodes JSON numbers too.
type FeatureID string

// UnmarshalJSON implements json.Unmarshaler: a string, or an integer as its decimal digits.
func (id *FeatureID) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*id = FeatureID(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return fmt.Errorf("mapsocket: feature id %s is neither a string nor a number", b)
	}
	*id = FeatureID(n.String())
	return nil
}

// DatasetFeature is a GeoJSON Feature in a dataset.
type DatasetFeature struct {
	Type string    `json:"type"` // "Feature"
	ID   FeatureID `json:"id"`
	// Geometry is GeoJSON in WGS84, [longitude, latitude] order.
	Geometry *Geometry `json:"geometry"`
	// Properties has one value per column; columns it leaves out are null.
	Properties map[string]any `json:"properties"`
}

// FeatureInput is a feature to write. Geometry is any GeoJSON geometry in WGS84: a *Geometry, *Point,
// json.RawMessage or a map. Type "Feature" is added for you.
type FeatureInput struct {
	ID         FeatureID      `json:"id"`
	Geometry   any            `json:"geometry"`
	Properties map[string]any `json:"properties,omitempty"`
}

func (f FeatureInput) MarshalJSON() ([]byte, error) {
	type plain FeatureInput
	return json.Marshal(struct {
		Type string `json:"type"`
		plain
	}{"Feature", plain(f)})
}

// FeaturePatch changes a feature in place: the properties it names are set (a nil value clears one) and the rest
// kept; a Geometry replaces the one there. A batch item needs ID; Datasets.PatchFeature uses its id argument.
type FeaturePatch struct {
	ID FeatureID `json:"id,omitempty"`
	// Geometry is any GeoJSON geometry in WGS84, as in FeatureInput; nil keeps the one there.
	Geometry   any            `json:"geometry,omitempty"`
	Properties map[string]any `json:"properties,omitempty"`
}

// DatasetFeaturePage is one page of features.
type DatasetFeaturePage struct {
	Type     string           `json:"type"` // "FeatureCollection"
	Features []DatasetFeature `json:"features"`
	// Count is how many features match the BBox and Filters, whatever the cursor; set only with Count or
	// CountOnly. It stops past 100,000, with CountCapped true; with no BBox or Filters it's the dataset's exact count.
	Count       *int64 `json:"count"`
	CountCapped bool   `json:"countCapped"`
	// NextCursor goes in DatasetFeatureListParams.Cursor for the next page; "" on the last one.
	NextCursor string `json:"-"`
}

func (p *DatasetFeaturePage) UnmarshalJSON(b []byte) error {
	type plain DatasetFeaturePage
	var raw struct {
		plain
		NextCursor json.RawMessage `json:"nextCursor"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*p = DatasetFeaturePage(raw.plain)
	var s string
	var n json.Number
	switch {
	case len(raw.NextCursor) == 0 || bytes.Equal(raw.NextCursor, []byte("null")):
	case json.Unmarshal(raw.NextCursor, &s) == nil:
		p.NextCursor = s
	case json.Unmarshal(raw.NextCursor, &n) == nil:
		p.NextCursor = n.String()
	default:
		return fmt.Errorf("mapsocket: nextCursor %s is not a string", raw.NextCursor)
	}
	return nil
}

// FilterOp is how a FeatureFilter compares a column.
type FilterOp string

const (
	FilterEq  FilterOp = "eq"
	FilterNe  FilterOp = "ne" // features with no value match too
	FilterLt  FilterOp = "lt" // lt, lte, gt and gte: not on boolean columns
	FilterLte FilterOp = "lte"
	FilterGt  FilterOp = "gt"
	FilterGte FilterOp = "gte"
	FilterIn  FilterOp = "in" // any of Values
	// FilterPrefix and FilterContains: text columns only, case-insensitive, % and _ taken literally.
	FilterPrefix   FilterOp = "prefix"
	FilterContains FilterOp = "contains"
	FilterIsNull   FilterOp = "isnull" // no value
	FilterNotNull  FilterOp = "notnull"
)

// FeatureFilter keeps the features whose Column (one of the dataset's columns) compares to Value by Op. It's sent as
// filter=column:op:value. An unknown column or op, or a value that isn't the column's type, is 400
// CodeInvalidFilter.
type FeatureFilter struct {
	Column string
	Op     FilterOp
	// Value is the column's type: a string, an integer, a float, a bool or a time.Time (sent as RFC 3339, in the
	// years 1 to 9999). Not used by FilterIn, FilterIsNull and FilterNotNull.
	Value any
	// Values are FilterIn's, at most 100. Commas and backslashes in them are escaped for you.
	Values []any
}

// String is the filter as the API takes it: column:op[:value].
func (f FeatureFilter) String() string {
	head := f.Column + ":" + string(f.Op)
	switch f.Op {
	case FilterIsNull, FilterNotNull:
		return head
	case FilterIn:
		parts := make([]string, len(f.Values))
		for i, v := range f.Values {
			parts[i] = inEscaper.Replace(filterValue(v))
		}
		return head + ":" + strings.Join(parts, ",")
	}
	return head + ":" + filterValue(f.Value)
}

// inEscaper escapes a value of an in list: \, is a comma in it, \\ a backslash.
var inEscaper = strings.NewReplacer(`\`, `\\`, ",", `\,`)

func filterValue(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	case time.Time:
		return formatTime(v)
	case *time.Time:
		if v == nil {
			return ""
		}
		return formatTime(*v)
	case Time:
		return formatTime(v.Time)
	case float64:
		return formatFloat(v)
	case float32:
		return formatFloat(float64(v))
	case fmt.Stringer:
		return v.String()
	}
	return fmt.Sprint(v)
}

// featureQuery adds bbox, filter and properties, as ListFeatures and Export take them.
func featureQuery(q url.Values, bbox *[4]float64, filters []FeatureFilter, properties []string) {
	if b := bbox; b != nil {
		q.Set("bbox", formatFloat(b[0])+","+formatFloat(b[1])+","+formatFloat(b[2])+","+formatFloat(b[3]))
	}
	for _, f := range filters {
		q.Add("filter", f.String())
	}
	if properties != nil {
		q.Set("properties", strings.Join(properties, ","))
	}
}

// DatasetFeatureListParams pages through ListFeatures. Zero values are not sent.
type DatasetFeatureListParams struct {
	// BBox is [west, south, east, north]: features whose bounding box overlaps it. Nil for every feature.
	BBox *[4]float64
	// Filters all apply; at most 10. Property filters aren't indexed: a filtered read runs at most 8 s (400
	// CodeFilterTooBroad past it) and waits its turn (503 CodeReadsBusy, retried).
	Filters []FeatureFilter
	// Properties are the columns each feature carries. Nil: every column. An empty non-nil slice: none. An unknown
	// column is 400 CodeInvalidProperties.
	Properties []string
	// Limit is 1–1000, default 100.
	Limit int
	// Cursor is the previous page's NextCursor.
	Cursor string
	// Count adds DatasetFeaturePage.Count, the features BBox and Filters match.
	Count bool
	// CountOnly asks for Count and no features (limit=0).
	CountOnly bool
}

func (p *DatasetFeatureListParams) query() url.Values {
	q := query{}
	if p != nil {
		featureQuery(url.Values(q), p.BBox, p.Filters, p.Properties)
		if p.CountOnly {
			url.Values(q).Set("limit", "0")
		} else {
			q.int("limit", p.Limit)
		}
		q.str("cursor", p.Cursor)
		if p.Count || p.CountOnly {
			url.Values(q).Set("count", "true")
		}
	}
	return url.Values(q)
}

// WriteFeaturesParams is a batch: up to 1000 upserts, patches and deletes together, in one transaction. An id may
// appear once across Upsert and Patch.
type WriteFeaturesParams struct {
	// Upsert features are added, or replace the feature with the same id.
	Upsert []FeatureInput `json:"upsert,omitempty"`
	// Patch changes features in place (FeaturePatch); each needs its ID.
	Patch []FeaturePatch `json:"patch,omitempty"`
	// Delete ids that aren't in the dataset are skipped.
	Delete []FeatureID `json:"delete,omitempty"`
}

// WriteFeaturesResult counts what a write did.
type WriteFeaturesResult struct {
	Inserted int `json:"inserted"`
	Updated  int `json:"updated"`
	Deleted  int `json:"deleted"`
}

// DatasetImportMode is how an import loads the file.
type DatasetImportMode string

const (
	// ImportAppend adds every feature, each with a new UUID unless IDProperty is set.
	ImportAppend DatasetImportMode = "append"
	// ImportUpsert adds or replaces features by IDProperty, which it requires.
	ImportUpsert DatasetImportMode = "upsert"
	// ImportReplace swaps the dataset's features for the file's, in one transaction.
	ImportReplace DatasetImportMode = "replace"
)

// DatasetImportStatus is where an import is.
type DatasetImportStatus string

const (
	ImportQueued  DatasetImportStatus = "queued"
	ImportRunning DatasetImportStatus = "running"
	ImportDone    DatasetImportStatus = "done"
	ImportFailed  DatasetImportStatus = "failed"
)

// Finished reports whether the import is done or failed.
func (s DatasetImportStatus) Finished() bool { return s == ImportDone || s == ImportFailed }

// DatasetImportParams describes a file to import. Filename is required.
type DatasetImportParams struct {
	// Filename's extension says what the file is: .geojson, .json, .csv, .gpkg, .zip, .kml, .kmz, .fgb, .gml or
	// .gpx (a shapefile goes in a .zip).
	Filename string
	// Mode defaults to ImportUpsert with IDProperty, ImportAppend without.
	Mode DatasetImportMode
	// IDProperty is the field holding each feature's id. Required for ImportUpsert; without it every feature gets
	// a new UUID.
	IDProperty string
	// Layer picks a layer of a file that has several, such as a GeoPackage.
	Layer string
	// AutoColumns adds a column for each field the dataset doesn't have yet.
	AutoColumns bool
	// Timeout bounds each attempt of the upload. Default the client's timeout or 2 minutes, whichever is longer.
	Timeout time.Duration
}

// DatasetImportResult counts what a finished import did.
type DatasetImportResult struct {
	RowsIn       int      `json:"rowsIn"`
	Inserted     int      `json:"inserted"`
	Updated      int      `json:"updated"`
	Deleted      int      `json:"deleted"`
	Skipped      int      `json:"skipped"`
	ColumnsAdded []string `json:"columnsAdded"`
}

// DatasetImport is a file import and its status.
type DatasetImport struct {
	ID       string              `json:"id"`
	Dataset  string              `json:"dataset"`
	Status   DatasetImportStatus `json:"status"`
	Mode     DatasetImportMode   `json:"mode"`
	Filename string              `json:"filename"`
	// Message is GDAL's reason when it failed.
	Message     *string              `json:"message"`
	RowsIn      *int64               `json:"rowsIn"`
	RowsWritten *int64               `json:"rowsWritten"`
	Result      *DatasetImportResult `json:"result"`
	CreatedAt   Time                 `json:"createdAt"`
	FinishedAt  Time                 `json:"finishedAt"`
}

// DatasetFeatureCollection is a whole dataset, from Export.
type DatasetFeatureCollection struct {
	Type     string           `json:"type"` // "FeatureCollection"
	Features []DatasetFeature `json:"features"`
}

func datasetPath(name string) string { return "/datasets/" + esc(name) }

func featurePath(name, id string) string { return datasetPath(name) + "/features/" + esc(id) }

// long is the per-attempt timeout of an upload or export: the client's or 2 minutes, whichever is longer, unless
// the client has none.
func (s *DatasetsService) long(override time.Duration) time.Duration {
	return s.c.atLeast(override, longTimeout)
}

type datasetEnvelope struct {
	Dataset *Dataset `json:"dataset"`
}

type importEnvelope struct {
	Import *DatasetImport `json:"import"`
}

// List returns every dataset: GET /v1/datasets.
func (s *DatasetsService) List(ctx context.Context) ([]Dataset, error) {
	var out struct {
		Datasets []Dataset `json:"datasets"`
	}
	if _, err := s.c.do(ctx, "GET", "/datasets", nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Datasets, nil
}

// Create makes an empty dataset: POST /v1/datasets. It's retried only after 429 rate_limited: after a timeout or
// a 5xx the first attempt may have made it.
func (s *DatasetsService) Create(ctx context.Context, params *DatasetCreateParams) (*Dataset, error) {
	if params == nil {
		return nil, errors.New("mapsocket: Datasets.Create needs params")
	}
	var out datasetEnvelope
	if _, err := s.c.doUnsafe(ctx, "POST", "/datasets", nil, params, &out); err != nil {
		return nil, err
	}
	return out.Dataset, nil
}

// Get returns one dataset: GET /v1/datasets/{name}.
func (s *DatasetsService) Get(ctx context.Context, name string) (*Dataset, error) {
	var out datasetEnvelope
	if _, err := s.c.do(ctx, "GET", datasetPath(name), nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Dataset, nil
}

// Update renames a dataset, changes its description or turns its tiles on or off: PATCH /v1/datasets/{name}.
func (s *DatasetsService) Update(ctx context.Context, name string, params *DatasetUpdateParams) (*Dataset, error) {
	if params == nil {
		params = &DatasetUpdateParams{}
	}
	var out datasetEnvelope
	if _, err := s.c.do(ctx, "PATCH", datasetPath(name), nil, params, &out); err != nil {
		return nil, err
	}
	return out.Dataset, nil
}

// Delete removes a dataset and every feature in it: DELETE /v1/datasets/{name}.
func (s *DatasetsService) Delete(ctx context.Context, name string) error {
	_, err := s.c.do(ctx, "DELETE", datasetPath(name), nil, nil, nil)
	return err
}

// AddColumn adds a column, null on every feature so far: POST /v1/datasets/{name}/columns. It's retried only after
// 429 rate_limited.
func (s *DatasetsService) AddColumn(ctx context.Context, name string, column DatasetColumn) (*Dataset, error) {
	var out datasetEnvelope
	if _, err := s.c.doUnsafe(ctx, "POST", datasetPath(name)+"/columns", nil, column, &out); err != nil {
		return nil, err
	}
	return out.Dataset, nil
}

// DropColumn removes a column and its values: DELETE /v1/datasets/{name}/columns/{column}.
func (s *DatasetsService) DropColumn(ctx context.Context, name, column string) (*Dataset, error) {
	var out datasetEnvelope
	if _, err := s.c.do(ctx, "DELETE", datasetPath(name)+"/columns/"+esc(column), nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Dataset, nil
}

// ListFeatures returns one page of features, in the order they were added, with params' BBox, Filters and
// Properties, and the Count when asked: GET /v1/datasets/{name}/features.
func (s *DatasetsService) ListFeatures(ctx context.Context, name string, params *DatasetFeatureListParams) (*DatasetFeaturePage, error) {
	var out DatasetFeaturePage
	if _, err := s.c.do(ctx, "GET", datasetPath(name)+"/features", params.query(), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// EachFeature calls fn with every feature params' BBox and Filters match, page after page, until the last page or fn
// returns an error, which EachFeature then returns. params.Cursor is where it starts ("" for the beginning); Count
// and CountOnly are ignored.
func (s *DatasetsService) EachFeature(ctx context.Context, name string, params *DatasetFeatureListParams, fn func(*DatasetFeature) error) error {
	p := DatasetFeatureListParams{}
	if params != nil {
		p = *params
	}
	p.Count, p.CountOnly = false, false
	for {
		page, err := s.ListFeatures(ctx, name, &p)
		if err != nil {
			return err
		}
		for i := range page.Features {
			if err := fn(&page.Features[i]); err != nil {
				return err
			}
		}
		if page.NextCursor == "" {
			return nil
		}
		if page.NextCursor == p.Cursor {
			return &Error{Code: CodeInvalidResponse, Message: fmt.Sprintf("the features of %q returned the same page twice", name)}
		}
		p.Cursor = page.NextCursor
	}
}

// GetFeature returns one feature by your id: GET /v1/datasets/{name}/features/{id}.
func (s *DatasetsService) GetFeature(ctx context.Context, name, id string) (*DatasetFeature, error) {
	var out DatasetFeature
	if _, err := s.c.do(ctx, "GET", featurePath(name, id), nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// PutFeature creates or replaces one feature: PUT /v1/datasets/{name}/features/{id}. feature.ID is ignored; id is
// used. created is true when it was new.
func (s *DatasetsService) PutFeature(ctx context.Context, name, id string, feature *FeatureInput) (out *DatasetFeature, created bool, err error) {
	if feature == nil {
		return nil, false, errors.New("mapsocket: Datasets.PutFeature needs a feature")
	}
	body := struct {
		Type       string         `json:"type"`
		Geometry   any            `json:"geometry"`
		Properties map[string]any `json:"properties,omitempty"`
	}{"Feature", feature.Geometry, feature.Properties}
	var f DatasetFeature
	status, err := s.c.do(ctx, "PUT", featurePath(name, id), nil, body, &f)
	if err != nil {
		return nil, false, err
	}
	return &f, status == http.StatusCreated, nil
}

// PatchFeature changes one feature in place and returns it: PATCH /v1/datasets/{name}/features/{id}. The properties
// patch names are set (a nil value clears one) and the rest kept; a Geometry replaces the one there. patch.ID is
// ignored; id is used. A feature that isn't there is 404 not_found.
func (s *DatasetsService) PatchFeature(ctx context.Context, name, id string, patch *FeaturePatch) (*DatasetFeature, error) {
	if patch == nil {
		return nil, errors.New("mapsocket: Datasets.PatchFeature needs a patch")
	}
	body := struct {
		Geometry   any            `json:"geometry,omitempty"`
		Properties map[string]any `json:"properties,omitempty"`
	}{patch.Geometry, patch.Properties}
	var out DatasetFeature
	if _, err := s.c.do(ctx, "PATCH", featurePath(name, id), nil, body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteFeature removes one feature: DELETE /v1/datasets/{name}/features/{id}. An id of "." or ".." can't go in a
// URL, so it's deleted in a batch.
func (s *DatasetsService) DeleteFeature(ctx context.Context, name, id string) error {
	if id == "." || id == ".." {
		_, err := s.WriteFeatures(ctx, name, &WriteFeaturesParams{Delete: []FeatureID{FeatureID(id)}})
		return err
	}
	_, err := s.c.do(ctx, "DELETE", featurePath(name, id), nil, nil, nil)
	return err
}

// WriteFeatures upserts, patches and deletes up to 1000 features together, in one transaction:
// POST /v1/datasets/{name}/features.
func (s *DatasetsService) WriteFeatures(ctx context.Context, name string, params *WriteFeaturesParams) (*WriteFeaturesResult, error) {
	if params == nil {
		params = &WriteFeaturesParams{}
	}
	var out WriteFeaturesResult
	if _, err := s.c.do(ctx, "POST", datasetPath(name)+"/features", nil, params, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Import queues a file, loaded in one transaction: POST /v1/datasets/{name}/import. The file is read into memory
// and sent as the request body, with params in the query string. Follow it with GetImport or WaitForImport.
//
// It's retried only after 429 rate_limited (the API turned it away unread): an append import sent twice would load
// the file twice.
func (s *DatasetsService) Import(ctx context.Context, name string, file io.Reader, params *DatasetImportParams) (*DatasetImport, error) {
	if file == nil {
		return nil, errors.New("mapsocket: Datasets.Import needs a file")
	}
	if params == nil || params.Filename == "" {
		return nil, errors.New("mapsocket: Datasets.Import needs params.Filename (its extension says what the file is)")
	}
	data, err := io.ReadAll(file)
	if err != nil {
		return nil, fmt.Errorf("mapsocket: reading the file to import: %w", err)
	}
	q := query{}
	q.str("filename", params.Filename)
	q.str("mode", string(params.Mode))
	q.str("idProperty", params.IDProperty)
	q.str("layer", params.Layer)
	if params.AutoColumns {
		url.Values(q).Set("autoColumns", strconv.FormatBool(true))
	}
	var out importEnvelope
	_, err = s.c.run(ctx, &request{
		method:      "POST",
		path:        datasetPath(name) + "/import",
		query:       url.Values(q),
		payload:     data,
		contentType: "application/octet-stream",
		timeout:     s.long(params.Timeout),
		unsafe:      true,
	}, &out)
	if err != nil {
		return nil, err
	}
	return out.Import, nil
}

// GetImport returns an import and its status: GET /v1/datasets/{name}/imports/{id}.
func (s *DatasetsService) GetImport(ctx context.Context, name, id string) (*DatasetImport, error) {
	var out importEnvelope
	if _, err := s.c.do(ctx, "GET", datasetPath(name)+"/imports/"+esc(id), nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Import, nil
}

// ListImports returns the dataset's last 50 imports, newest first: GET /v1/datasets/{name}/imports.
func (s *DatasetsService) ListImports(ctx context.Context, name string) ([]DatasetImport, error) {
	var out struct {
		Imports []DatasetImport `json:"imports"`
	}
	if _, err := s.c.do(ctx, "GET", datasetPath(name)+"/imports", nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Imports, nil
}

// WaitForImport polls GetImport every interval (default 2 s when 0) until the import is done or failed, and returns
// it: check Status, and Message for why it failed. Bound the wait with the context, e.g. context.WithTimeout.
func (s *DatasetsService) WaitForImport(ctx context.Context, name, id string, interval time.Duration) (*DatasetImport, error) {
	if interval <= 0 {
		interval = defaultImportPoll
	}
	for {
		imp, err := s.GetImport(ctx, name, id)
		if err != nil {
			return nil, err
		}
		if imp == nil {
			return nil, &Error{Code: CodeInvalidResponse, Message: "the API returned no import"}
		}
		if imp.Status.Finished() {
			return imp, nil
		}
		if err := s.c.sleep(ctx, interval); err != nil {
			return nil, err
		}
	}
}

// DatasetExportParams tunes Export: what it returns (BBox, Filters, Properties) and how long it waits.
type DatasetExportParams struct {
	// BBox, Filters and Properties are as in DatasetFeatureListParams.
	BBox       *[4]float64
	Filters    []FeatureFilter
	Properties []string
	// Timeout bounds each attempt. Default the client's timeout or 2 minutes, whichever is longer.
	Timeout time.Duration
}

// Export returns the whole dataset, or what BBox and Filters match, as one GeoJSON FeatureCollection:
// GET /v1/datasets/{name}/export. A bad query is a 400 before the download starts.
func (s *DatasetsService) Export(ctx context.Context, name string, params *DatasetExportParams) (*DatasetFeatureCollection, error) {
	var override time.Duration
	q := url.Values{}
	if params != nil {
		override = params.Timeout
		featureQuery(q, params.BBox, params.Filters, params.Properties)
	}
	var out DatasetFeatureCollection
	if _, err := s.c.run(ctx, &request{method: "GET", path: datasetPath(name) + "/export", query: q, timeout: s.long(override)}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
