package mapsocket

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"time"
)

// GeorefService is client.Georef: georeferenced image maps. Upload a scanned map, site plan or aerial photo, match
// points on it to coordinates, and publish it as raster tiles and a Cloud-Optimized GeoTIFF. Every method needs a
// secret key, and reaches only the key's project's maps (any other id is 404).
type GeorefService struct{ c *Client }

// MaxGeorefUploadBytes is the largest image Georef.Upload sends (the API answers 413 payload_too_large above it).
const MaxGeorefUploadBytes = 200 << 20

// georefUploadLimit is MaxGeorefUploadBytes, lowered by tests.
var georefUploadLimit int64 = MaxGeorefUploadBytes

const (
	// georefUploadTimeout is the least each upload attempt waits: the API waits up to a minute for the project's
	// previous upload, gives the image 10 minutes to arrive, then reads it.
	georefUploadTimeout = 15 * time.Minute
	// defaultPublishPoll is how often WaitForPublish asks by default.
	defaultPublishPoll = 2 * time.Second
)

// GeorefStatus is where a map is.
type GeorefStatus string

const (
	GeorefDraft      GeorefStatus = "draft"      // not published yet
	GeorefProcessing GeorefStatus = "processing" // being warped and tiled
	GeorefReady      GeorefStatus = "ready"
	GeorefFailed     GeorefStatus = "failed" // StatusMessage says why
)

// GeorefTransform fits image pixels to the map.
type GeorefTransform string

const (
	TransformPolynomial1 GeorefTransform = "polynomial1" // affine: shift, scale, rotate, shear; 3+ points
	TransformPolynomial2 GeorefTransform = "polynomial2" // bends to follow a distorted scan; 6+ points
	TransformTPS         GeorefTransform = "tps"         // thin-plate spline, exact at every point; 3+ points
)

// GeorefResampling is how pixels are interpolated when the image is warped.
type GeorefResampling string

const (
	ResamplingNear     GeorefResampling = "near"
	ResamplingBilinear GeorefResampling = "bilinear" // the default
	ResamplingCubic    GeorefResampling = "cubic"
	ResamplingLanczos  GeorefResampling = "lanczos"
)

// GeorefGCP is a ground control point: a pixel in the image and the coordinate it shows.
type GeorefGCP struct {
	ID string `json:"id"`
	// Pixel is [x, y] in the full-resolution image, origin at its top-left corner.
	Pixel [2]float64 `json:"pixel"`
	// LngLat is [longitude, latitude].
	LngLat [2]float64 `json:"lngLat"`
	// Enabled: nil sends nothing (enabled). A disabled point is kept but not used in the fit.
	Enabled *bool `json:"enabled,omitempty"`
}

// IsEnabled reports whether the point is used in the fit.
func (g GeorefGCP) IsEnabled() bool { return g.Enabled == nil || *g.Enabled }

// GcpResidual is one point's error under the fitted transform.
type GcpResidual struct {
	ID     string  `json:"id"`
	Meters float64 `json:"meters"` // on the ground
}

// GeorefFit is how well the enabled points fit the transform.
type GeorefFit struct {
	Transform GeorefTransform `json:"transform"`
	OK        bool            `json:"ok"` // enough enabled points for the transform
	Needed    int             `json:"needed"`
	Residuals []GcpResidual   `json:"residuals"`
	// RMSE is the root mean square of the residuals in meters (0 for tps); nil without a fit.
	RMSE *float64 `json:"rmse"`
}

// GeorefMap is a georeferenced image map.
type GeorefMap struct {
	ID        string       `json:"id"`
	ProjectID string       `json:"projectId"`
	Name      string       `json:"name"`
	Status    GeorefStatus `json:"status"`
	// StatusMessage is progress while processing ("Queued", "Warping and tiling"), or why it failed.
	StatusMessage *string `json:"statusMessage"`
	Width         int     `json:"width"`
	Height        int     `json:"height"`
	// ImageURL is the preview image (Georef.Image).
	ImageURL string `json:"imageUrl"`
	// PreviewScale is the preview's width over the image's: divide preview pixel coordinates by it for Pixel.
	PreviewScale float64          `json:"previewScale"`
	GCPs         []GeorefGCP      `json:"gcps"`
	Transform    GeorefTransform  `json:"transform"`
	Resampling   GeorefResampling `json:"resampling"`
	CropPixels   [][2]float64     `json:"cropPixels"`
	Fit          *GeorefFit       `json:"fit"`
	// Bounds is [west, south, east, north], once published.
	Bounds  *[4]float64 `json:"bounds"`
	MinZoom *int        `json:"minZoom"`
	MaxZoom *int        `json:"maxZoom"`
	// TileJSONURL is the raster TileJSON once published; it needs a publishable key (?key=pk_live_…).
	TileJSONURL *string `json:"tileJsonUrl"`
	TileURL     *string `json:"tileUrl"`
	// DownloadURL is the warped GeoTIFF (Georef.Download), once published.
	DownloadURL *string `json:"downloadUrl"`
	PublishedAt Time    `json:"publishedAt"`
	CreatedAt   Time    `json:"createdAt"`
	UpdatedAt   Time    `json:"updatedAt"`
}

// GeorefUploadParams names an upload. Everything is optional.
type GeorefUploadParams struct {
	// Filename is the form's file name; default "image". The API tells the format from the contents, never the name.
	Filename string
	// Name is the map's name (at most 120 characters); default Filename without its extension.
	Name string
	// Timeout bounds each attempt. Default the client's timeout or 15 minutes, whichever is longer.
	Timeout time.Duration
}

// GeorefUpdateParams changes a map. Nil and empty fields are left as they are.
type GeorefUpdateParams struct {
	Name *string
	// GCPs replaces the whole list (up to 500) when not nil; an empty non-nil slice removes every point.
	GCPs       []GeorefGCP
	Transform  GeorefTransform
	Resampling GeorefResampling
	// CropPixels is a polygon in image pixels (3–200 [x, y] points) that hides the image's margin.
	CropPixels [][2]float64
	// ClearCrop sends cropPixels: null, removing the crop.
	ClearCrop bool
}

// MarshalJSON sends only what's set.
func (p GeorefUpdateParams) MarshalJSON() ([]byte, error) {
	m := map[string]any{}
	if p.Name != nil {
		m["name"] = *p.Name
	}
	if p.GCPs != nil {
		m["gcps"] = p.GCPs
	}
	if p.Transform != "" {
		m["transform"] = p.Transform
	}
	if p.Resampling != "" {
		m["resampling"] = p.Resampling
	}
	switch {
	case p.ClearCrop:
		m["cropPixels"] = nil
	case p.CropPixels != nil:
		m["cropPixels"] = p.CropPixels
	}
	return json.Marshal(m)
}

func georefPath(id string) string { return "/georef/maps/" + esc(id) }

type georefEnvelope struct {
	Map *GeorefMap `json:"map"`
}

// List returns the project's maps, most recently changed first: GET /v1/georef/maps.
func (s *GeorefService) List(ctx context.Context) ([]GeorefMap, error) {
	var out struct {
		Maps []GeorefMap `json:"maps"`
	}
	if _, err := s.c.do(ctx, "GET", "/georef/maps", nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Maps, nil
}

// Upload sends an image as multipart/form-data (file and name): POST /v1/georef/maps. PNG, JPEG, TIFF, WebP,
// JPEG 2000, GIF or BMP, told apart by its contents.
//
// The image is read into memory first, up to MaxGeorefUploadBytes (200 MB; a larger one is refused with
// CodePayloadTooLarge before anything is sent), so that a 429 rate_limited can be retried with the same body. That's
// the only error it's retried after: each upload makes a new map, and one that timed out on the client may still have
// made one, so check List before uploading again. Errors: 402 plan_limit over the plan's maps, 400 for
// anything that isn't one of those images, 503 busy while another upload to the project is arriving.
func (s *GeorefService) Upload(ctx context.Context, image io.Reader, params *GeorefUploadParams) (*GeorefMap, error) {
	if image == nil {
		return nil, errors.New("mapsocket: Georef.Upload needs an image")
	}
	p := GeorefUploadParams{}
	if params != nil {
		p = *params
	}
	if p.Filename == "" {
		p.Filename = "image"
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if p.Name != "" {
		if err := form.WriteField("name", p.Name); err != nil {
			return nil, err
		}
	}
	part, err := form.CreateFormFile("file", p.Filename)
	if err != nil {
		return nil, err
	}
	n, err := io.Copy(part, io.LimitReader(image, georefUploadLimit+1))
	if err != nil {
		return nil, fmt.Errorf("mapsocket: reading the image to upload: %w", err)
	}
	if n > georefUploadLimit {
		return nil, &Error{Code: CodePayloadTooLarge, Message: fmt.Sprintf("the georeferencer takes images up to %d bytes (200 MB)", georefUploadLimit)}
	}
	if err := form.Close(); err != nil {
		return nil, err
	}
	var out georefEnvelope
	_, err = s.c.run(ctx, &request{
		method:      "POST",
		path:        "/georef/maps",
		payload:     body.Bytes(),
		contentType: form.FormDataContentType(),
		timeout:     s.c.atLeast(p.Timeout, georefUploadTimeout),
		unsafe:      true,
	}, &out)
	if err != nil {
		return nil, err
	}
	return out.Map, nil
}

// Get returns one map and its status: GET /v1/georef/maps/{id}.
func (s *GeorefService) Get(ctx context.Context, id string) (*GeorefMap, error) {
	var out georefEnvelope
	if _, err := s.c.do(ctx, "GET", georefPath(id), nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Map, nil
}

// Update sets a map's control points, transform, resampling, crop or name: PATCH /v1/georef/maps/{id}. Points or a
// crop outside the image, or two points with one id, are 400. Nothing published changes until it's published again.
func (s *GeorefService) Update(ctx context.Context, id string, params *GeorefUpdateParams) (*GeorefMap, error) {
	if params == nil {
		params = &GeorefUpdateParams{}
	}
	var out georefEnvelope
	if _, err := s.c.do(ctx, "PATCH", georefPath(id), nil, params, &out); err != nil {
		return nil, err
	}
	return out.Map, nil
}

// Publish queues a map for warping and tiling: POST /v1/georef/maps/{id}/publish (202, Status GeorefProcessing). It
// publishes what was saved when it's called. 400 with too few enabled points for the transform, or while it's already
// processing. It's retried only after 429 rate_limited. Follow it with WaitForPublish.
func (s *GeorefService) Publish(ctx context.Context, id string) (*GeorefMap, error) {
	var out georefEnvelope
	if _, err := s.c.doUnsafe(ctx, "POST", georefPath(id)+"/publish", nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Map, nil
}

// WaitForPublish polls Get every interval (default 2 s when 0) until the map isn't processing, and returns it:
// GeorefReady (with Bounds, zooms and URLs) or GeorefFailed (StatusMessage says why). Bound the wait with the
// context, e.g. context.WithTimeout.
func (s *GeorefService) WaitForPublish(ctx context.Context, id string, interval time.Duration) (*GeorefMap, error) {
	if interval <= 0 {
		interval = defaultPublishPoll
	}
	for {
		m, err := s.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		if m == nil {
			return nil, &Error{Code: CodeInvalidResponse, Message: "the API returned no map"}
		}
		if m.Status != GeorefProcessing {
			return m, nil
		}
		if err := s.c.sleep(ctx, interval); err != nil {
			return nil, err
		}
	}
}

// Delete removes a map, its image, its GeoTIFF and its tiles: DELETE /v1/georef/maps/{id}.
func (s *GeorefService) Delete(ctx context.Context, id string) error {
	_, err := s.c.do(ctx, "DELETE", georefPath(id), nil, nil, nil)
	return err
}

// Image returns the preview image to place points on (PNG or JPEG, at most 4096 px on the long side):
// GET /v1/georef/maps/{id}/image. Read it and close it. Divide its pixel coordinates by PreviewScale for GCPs.
//
// Like Download, it's retried only before the body starts; the client's timeout bounds the wait for the response to
// start, and reading the body is bounded by ctx.
func (s *GeorefService) Image(ctx context.Context, id string) (io.ReadCloser, error) {
	return s.c.stream(ctx, &request{method: "GET", path: georefPath(id) + "/image", accept: "*/*"})
}

// Download returns the warped Cloud-Optimized GeoTIFF (EPSG:3857): GET /v1/georef/maps/{id}/download. Read it and
// close it, e.g. io.Copy to a file. 404 not_published (CodeNotPublished) until the map has been published once.
//
// Failures before the body starts are retried as usual; an error while reading it is returned by Read, not retried.
// The client's timeout bounds the wait for the response to start, not the transfer: bound that with ctx.
func (s *GeorefService) Download(ctx context.Context, id string) (io.ReadCloser, error) {
	return s.c.stream(ctx, &request{method: "GET", path: georefPath(id) + "/download", accept: "*/*"})
}
