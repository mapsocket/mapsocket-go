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
	"time"
)

// DatasetsService is client.Datasets: hosted datasets, your features stored by MapSocket and served as live tiles
// by tilesets made in the dashboard. Every method needs a secret key. Datasets are named in paths, features by
// your own id.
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

// DatasetColumn is a column of a dataset.
type DatasetColumn struct {
	Name string            `json:"name"`
	Type DatasetColumnType `json:"type"`
}

// Dataset is a hosted dataset.
type Dataset struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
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
}

// DatasetUpdateParams renames a dataset or changes its description. Nil fields are left as they are.
type DatasetUpdateParams struct {
	// Name is refused with 409 dataset_in_use while a tileset uses the dataset.
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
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

// DatasetFeaturePage is one page of features.
type DatasetFeaturePage struct {
	Type     string           `json:"type"` // "FeatureCollection"
	Features []DatasetFeature `json:"features"`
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

// DatasetFeatureListParams pages through ListFeatures. Zero values are not sent.
type DatasetFeatureListParams struct {
	// BBox is [west, south, east, north]: features whose bounding box overlaps it. Nil for every feature.
	BBox *[4]float64
	// Limit is 1–1000, default 100.
	Limit int
	// Cursor is the previous page's NextCursor.
	Cursor string
}

func (p *DatasetFeatureListParams) query() url.Values {
	q := query{}
	if p != nil {
		if b := p.BBox; b != nil {
			url.Values(q).Set("bbox", formatFloat(b[0])+","+formatFloat(b[1])+","+formatFloat(b[2])+","+formatFloat(b[3]))
		}
		q.int("limit", p.Limit)
		q.str("cursor", p.Cursor)
	}
	return url.Values(q)
}

// WriteFeaturesParams is a batch: up to 1000 upserts and deletes together, in one transaction.
type WriteFeaturesParams struct {
	// Upsert features are added, or replace the feature with the same id.
	Upsert []FeatureInput `json:"upsert,omitempty"`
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
	switch {
	case override != 0:
		return override
	case s.c.timeout <= 0:
		return -1 // no per-attempt timeout, as the client
	case s.c.timeout > longTimeout:
		return s.c.timeout
	default:
		return longTimeout
	}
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

// Update renames a dataset or changes its description: PATCH /v1/datasets/{name}.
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

// ListFeatures returns one page of features, in the order they were added: GET /v1/datasets/{name}/features.
func (s *DatasetsService) ListFeatures(ctx context.Context, name string, params *DatasetFeatureListParams) (*DatasetFeaturePage, error) {
	var out DatasetFeaturePage
	if _, err := s.c.do(ctx, "GET", datasetPath(name)+"/features", params.query(), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// EachFeature calls fn with every feature (in params.BBox), page after page, until the last page or fn returns an
// error, which EachFeature then returns. params.Cursor is where it starts ("" for the beginning).
func (s *DatasetsService) EachFeature(ctx context.Context, name string, params *DatasetFeatureListParams, fn func(*DatasetFeature) error) error {
	p := DatasetFeatureListParams{}
	if params != nil {
		p = *params
	}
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

// WriteFeatures upserts and deletes up to 1000 features together, in one transaction:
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

// DatasetExportParams tunes Export.
type DatasetExportParams struct {
	// Timeout bounds each attempt. Default the client's timeout or 2 minutes, whichever is longer.
	Timeout time.Duration
}

// Export returns the whole dataset as one GeoJSON FeatureCollection: GET /v1/datasets/{name}/export.
func (s *DatasetsService) Export(ctx context.Context, name string, params *DatasetExportParams) (*DatasetFeatureCollection, error) {
	var override time.Duration
	if params != nil {
		override = params.Timeout
	}
	var out DatasetFeatureCollection
	if _, err := s.c.run(ctx, &request{method: "GET", path: datasetPath(name) + "/export", timeout: s.long(override)}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
