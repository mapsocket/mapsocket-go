package mapsocket

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var testMap = map[string]any{
	"id": "6f0c2a8e-0000-4000-8000-000000000001", "projectId": "p1", "name": "Harbour 1890", "status": "draft",
	"statusMessage": nil, "width": 8000, "height": 6000, "imageUrl": "https://api.mapsocket.com/v1/georef/maps/m/image",
	"previewScale": 0.512, "gcps": []map[string]any{{"id": "a", "pixel": []float64{412, 388}, "lngLat": []float64{-9.14, 38.7}, "enabled": false}},
	"transform": "polynomial1", "resampling": "bilinear", "cropPixels": nil,
	"fit":    map[string]any{"transform": "polynomial1", "ok": false, "needed": 3, "residuals": []any{}, "rmse": nil},
	"bounds": nil, "minZoom": nil, "maxZoom": nil, "tileJsonUrl": nil, "tileUrl": nil, "downloadUrl": nil,
	"publishedAt": nil, "createdAt": "2026-12-24T09:00:00.000Z", "updatedAt": "2026-12-24T09:00:00.000Z",
}

const testMapID = "6f0c2a8e-0000-4000-8000-000000000001"

func withMap(status string) map[string]any {
	m := map[string]any{}
	for k, v := range testMap {
		m[k] = v
	}
	m["status"] = status
	return m
}

func TestGeorefCRUD(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	var patch map[string]any
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.EscapedPath())
		if r.Method == "PATCH" {
			patch = decodeBody(t, r)
		}
		mu.Unlock()
		switch {
		case r.Method == "GET" && r.URL.Path == "/v1/georef/maps":
			writeJSON(w, 200, map[string]any{"maps": []any{testMap}})
		case r.Method == "DELETE":
			w.WriteHeader(204)
		case strings.HasSuffix(r.URL.Path, "/publish"):
			writeJSON(w, 202, map[string]any{"map": withMap("processing")})
		default:
			writeJSON(w, 200, map[string]any{"map": testMap})
		}
	})
	ctx := context.Background()

	maps, err := c.Georef.List(ctx)
	if err != nil || len(maps) != 1 || maps[0].Width != 8000 || maps[0].GCPs[0].IsEnabled() || maps[0].Fit.Needed != 3 {
		t.Fatalf("List = %+v, %v", maps, err)
	}
	if m, err := c.Georef.Get(ctx, testMapID); err != nil || m.Transform != TransformPolynomial1 || m.PreviewScale != 0.512 {
		t.Fatalf("Get = %+v, %v", m, err)
	}
	if _, err := c.Georef.Update(ctx, testMapID, &GeorefUpdateParams{
		Name:       strp("Harbour"),
		GCPs:       []GeorefGCP{{ID: "a", Pixel: [2]float64{1, 2}, LngLat: [2]float64{-9.1, 38.7}}},
		Transform:  TransformTPS,
		Resampling: ResamplingLanczos,
		CropPixels: [][2]float64{{0, 0}, {10, 0}, {10, 10}},
	}); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"name": "Harbour", "transform": "tps", "resampling": "lanczos",
		"gcps":       []any{map[string]any{"id": "a", "pixel": []any{1.0, 2.0}, "lngLat": []any{-9.1, 38.7}}},
		"cropPixels": []any{[]any{0.0, 0.0}, []any{10.0, 0.0}, []any{10.0, 10.0}},
	}
	if !reflect.DeepEqual(patch, want) {
		t.Errorf("update body = %v", patch)
	}
	if _, err := c.Georef.Update(ctx, testMapID, &GeorefUpdateParams{GCPs: []GeorefGCP{}, ClearCrop: true}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(patch, map[string]any{"gcps": []any{}, "cropPixels": nil}) {
		t.Errorf("clearing body = %v", patch)
	}
	if m, err := c.Georef.Publish(ctx, testMapID); err != nil || m.Status != GeorefProcessing {
		t.Fatalf("Publish = %+v, %v", m, err)
	}
	if err := c.Georef.Delete(ctx, "a/b"); err != nil {
		t.Fatal(err)
	}
	wantSeen := []string{
		"GET /v1/georef/maps", "GET /v1/georef/maps/" + testMapID, "PATCH /v1/georef/maps/" + testMapID,
		"PATCH /v1/georef/maps/" + testMapID, "POST /v1/georef/maps/" + testMapID + "/publish", "DELETE /v1/georef/maps/a%2Fb",
	}
	if !reflect.DeepEqual(seen, wantSeen) {
		t.Errorf("requests = %v", seen)
	}
}

func TestGeorefUploadSendsAMultipartForm(t *testing.T) {
	type form struct{ name, filename, data string }
	var mu sync.Mutex
	var forms []form
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/georef/maps" || !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data; boundary=") {
			t.Errorf("got %s %s %s", r.Method, r.URL.Path, r.Header.Get("Content-Type"))
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("form: %v", err)
		}
		f, h, err := r.FormFile("file")
		if err != nil {
			t.Fatalf("file: %v", err)
		}
		b, _ := io.ReadAll(f)
		mu.Lock()
		forms = append(forms, form{r.FormValue("name"), h.Filename, string(b)})
		mu.Unlock()
		writeJSON(w, 201, map[string]any{"map": testMap})
	})
	ctx := context.Background()
	m, err := c.Georef.Upload(ctx, strings.NewReader("\x89PNG..."), &GeorefUploadParams{Filename: "harbour.png", Name: "Harbour 1890"})
	if err != nil || m.Name != "Harbour 1890" {
		t.Fatalf("Upload = %+v, %v", m, err)
	}
	if _, err := c.Georef.Upload(ctx, bytes.NewReader([]byte("II*\x00")), nil); err != nil {
		t.Fatal(err)
	}
	want := []form{{"Harbour 1890", "harbour.png", "\x89PNG..."}, {"", "image", "II*\x00"}}
	if !reflect.DeepEqual(forms, want) {
		t.Errorf("forms = %q", forms)
	}
	if _, err := c.Georef.Upload(ctx, nil, nil); err == nil {
		t.Error("Upload(nil) should fail")
	}
}

func TestGeorefUploadRefusesLargeImagesBeforeSending(t *testing.T) {
	old := georefUploadLimit
	georefUploadLimit = 16
	t.Cleanup(func() { georefUploadLimit = old })
	var calls atomic.Int32
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		writeJSON(w, 201, map[string]any{"map": testMap})
	})
	ctx := context.Background()
	var e *Error
	if _, err := c.Georef.Upload(ctx, strings.NewReader(strings.Repeat("x", 17)), nil); !errors.As(err, &e) || e.Code != CodePayloadTooLarge || e.Status != 0 {
		t.Errorf("err = %v", err)
	}
	if _, err := c.Georef.Upload(ctx, strings.NewReader(strings.Repeat("x", 16)), nil); err != nil {
		t.Errorf("16 bytes: %v", err)
	}
	if calls.Load() != 1 {
		t.Errorf("calls = %d", calls.Load())
	}
	if MaxGeorefUploadBytes != 200<<20 {
		t.Errorf("MaxGeorefUploadBytes = %d", MaxGeorefUploadBytes)
	}
}

func TestGeorefUploadAndPublishRetryOnlyAfterRateLimited(t *testing.T) {
	ctx := context.Background()
	unsafe := map[string]func(c *Client) error{
		"Upload": func(c *Client) error {
			_, err := c.Georef.Upload(ctx, strings.NewReader("\x89PNG"), &GeorefUploadParams{Name: "a"})
			return err
		},
		"Publish": func(c *Client) error {
			_, err := c.Georef.Publish(ctx, testMapID)
			return err
		},
	}
	for name, call := range unsafe {
		for _, status := range []int{502, 503, 504} {
			var calls atomic.Int32
			c, waits := newTest(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				apiError(w, status, CodeBusy, "Another upload is in progress.")
			})
			var e *Error
			if err := call(c); !errors.As(err, &e) || e.Status != status || calls.Load() != 1 || len(*waits) != 0 {
				t.Errorf("%s %d: err = %v, %d calls", name, status, err, calls.Load())
			}
		}
		var calls atomic.Int32
		c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			conn, _, _ := w.(http.Hijacker).Hijack()
			_ = conn.Close()
		})
		var e *Error
		if err := call(c); !errors.As(err, &e) || e.Code != CodeNetworkError || calls.Load() != 1 {
			t.Errorf("%s network: err = %v, %d calls", name, err, calls.Load())
		}

		var mu sync.Mutex
		var bodies []string
		c, waits := newTest(t, func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			mu.Lock()
			bodies = append(bodies, string(b))
			n := len(bodies)
			mu.Unlock()
			if n == 1 {
				w.Header().Set("Retry-After", "0")
				apiError(w, 429, CodeRateLimited, "slow down")
				return
			}
			writeJSON(w, 202, map[string]any{"map": testMap})
		})
		if err := call(c); err != nil || len(bodies) != 2 || bodies[0] != bodies[1] || len(*waits) != 1 {
			t.Errorf("%s 429: err = %v, bodies %q", name, err, bodies)
		}
		if name == "Upload" && !strings.Contains(bodies[0], "\x89PNG") {
			t.Errorf("upload body = %q", bodies[0])
		}
	}
}

func TestGeorefUploadWaitsAtLeastTenMinutes(t *testing.T) {
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(150 * time.Millisecond)
		writeJSON(w, 201, map[string]any{"map": testMap})
	}, WithTimeout(50*time.Millisecond), WithMaxRetries(0))
	ctx := context.Background()
	if _, err := c.Georef.Upload(ctx, strings.NewReader("x"), nil); err != nil {
		t.Errorf("Upload: %v", err)
	}
	var e *Error
	if _, err := c.Georef.Upload(ctx, strings.NewReader("x"), &GeorefUploadParams{Timeout: 20 * time.Millisecond}); !errors.As(err, &e) || e.Code != CodeNetworkError {
		t.Errorf("Upload with a short Timeout: err = %v", err)
	}
	for _, tc := range []struct{ client, override, want time.Duration }{
		{10 * time.Second, 0, georefUploadTimeout},
		{20 * time.Minute, 0, 20 * time.Minute},
		{10 * time.Second, time.Minute, time.Minute},
		{0, 0, -1},
	} {
		if got := (&Client{timeout: tc.client}).atLeast(tc.override, georefUploadTimeout); got != tc.want {
			t.Errorf("atLeast(client %v, override %v) = %v, want %v", tc.client, tc.override, got, tc.want)
		}
	}
}

func TestWaitForPublish(t *testing.T) {
	var calls atomic.Int32
	c, waits := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		status := "processing"
		if calls.Add(1) == 3 {
			status = "ready"
		}
		writeJSON(w, 200, map[string]any{"map": withMap(status)})
	})
	m, err := c.Georef.WaitForPublish(context.Background(), testMapID, 0)
	if err != nil || m.Status != GeorefReady || calls.Load() != 3 {
		t.Fatalf("WaitForPublish = %+v, %v (%d calls)", m, err, calls.Load())
	}
	if !reflect.DeepEqual(*waits, []time.Duration{2 * time.Second, 2 * time.Second}) {
		t.Errorf("waits = %v", *waits)
	}

	// A failed publish is returned, not an error.
	c, _ = newTest(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"map": withMap("failed")})
	})
	if m, err := c.Georef.WaitForPublish(context.Background(), testMapID, time.Second); err != nil || m.Status != GeorefFailed {
		t.Errorf("failed: %+v, %v", m, err)
	}

	// It stops with the context.
	c, _ = newTest(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"map": withMap("processing")})
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Georef.WaitForPublish(ctx, testMapID, time.Second); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: err = %v", err)
	}
}

func TestGeorefImageAndDownload(t *testing.T) {
	tiff := bytes.Repeat([]byte("II*\x00"), 1000)
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "*/*" || r.Header.Get("Authorization") != testKey {
			t.Errorf("headers = %v", r.Header)
		}
		switch r.URL.EscapedPath() {
		case "/v1/georef/maps/" + testMapID + "/image":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte("\xff\xd8jpeg"))
		case "/v1/georef/maps/" + testMapID + "/download":
			w.Header().Set("Content-Type", "image/tiff")
			_, _ = w.Write(tiff)
		default:
			apiError(w, 404, CodeNotPublished, "Publish this map first.")
		}
	})
	ctx := context.Background()
	img, err := c.Georef.Image(ctx, testMapID)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(img)
	if err != nil || string(b) != "\xff\xd8jpeg" {
		t.Errorf("image = %q, %v", b, err)
	}
	if err := img.Close(); err != nil {
		t.Error(err)
	}
	dl, err := c.Georef.Download(ctx, testMapID)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if n, err := io.Copy(&out, dl); err != nil || n != int64(len(tiff)) || !bytes.Equal(out.Bytes(), tiff) {
		t.Errorf("download: %d bytes, %v", n, err)
	}
	_ = dl.Close()

	var e *Error
	if _, err := c.Georef.Download(ctx, "other"); !errors.As(err, &e) || e.Status != 404 || e.Code != CodeNotPublished {
		t.Errorf("not published: err = %v", err)
	}
	if _, err := c.Georef.Download(ctx, "."); !errors.As(err, &e) || e.Code != CodeInvalidRequest {
		t.Errorf(`Download(".") err = %v`, err)
	}
}

func TestGeorefDownloadRetriesOnlyBeforeTheBody(t *testing.T) {
	var calls atomic.Int32
	c, waits := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			apiError(w, 503, "unavailable", "down")
		case 2:
			conn, _, _ := w.(http.Hijacker).Hijack()
			_ = conn.Close()
		default:
			_, _ = w.Write([]byte("tiff"))
		}
	})
	body, err := c.Georef.Download(context.Background(), testMapID)
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	// net/http itself may resend a GET whose reused connection closed without an answer, so 1 or 2 waits.
	if b, _ := io.ReadAll(body); string(b) != "tiff" || calls.Load() != 3 || len(*waits) < 1 || len(*waits) > 2 {
		t.Errorf("body %q, %d calls, waits %v", b, calls.Load(), *waits)
	}

	// Cut off in the middle of the body: Read fails and nothing is sent again.
	calls.Store(0)
	c, waits = newTest(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Length", strconv.Itoa(1000))
		w.WriteHeader(200)
		_, _ = w.Write([]byte("half"))
		w.(http.Flusher).Flush()
		conn, _, _ := w.(http.Hijacker).Hijack()
		_ = conn.Close()
	})
	body, err = c.Georef.Download(context.Background(), testMapID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadAll(body); err == nil {
		t.Error("a cut-off body should fail to read")
	}
	_ = body.Close()
	if calls.Load() != 1 || len(*waits) != 0 {
		t.Errorf("%d calls, waits %v", calls.Load(), *waits)
	}
}

func TestGeorefDownloadTimeoutBoundsOnlyTheWaitForHeaders(t *testing.T) {
	// Headers quickly, body slower than the client's timeout: the download completes.
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		time.Sleep(150 * time.Millisecond)
		_, _ = w.Write([]byte("tiff"))
	}, WithTimeout(50*time.Millisecond))
	body, err := c.Georef.Download(context.Background(), testMapID)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := io.ReadAll(body); err != nil || string(b) != "tiff" {
		t.Errorf("body %q, %v", b, err)
	}
	_ = body.Close()

	// No headers within the timeout: that attempt is abandoned and retried.
	var calls atomic.Int32
	c, waits := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
			return
		}
		_, _ = w.Write([]byte("png"))
	}, WithTimeout(50*time.Millisecond))
	body, err = c.Georef.Image(context.Background(), testMapID)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(body); string(b) != "png" || calls.Load() != 2 || len(*waits) != 1 {
		t.Errorf("body %q, %d calls", b, calls.Load())
	}
	_ = body.Close()

	// The context still bounds the transfer.
	c, _ = newTest(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	body, err = c.Georef.Download(ctx, testMapID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadAll(body); err == nil {
		t.Error("reading past the context's deadline should fail")
	}
	_ = body.Close()
}
