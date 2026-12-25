// Package mapsocket is the Go client for the MapSocket API (https://mapsocket.com/docs/api/).
//
// Create a client with a secret key (sk_live_…) on your server:
//
//	client := mapsocket.NewClient(os.Getenv("MAPSOCKET_SECRET_KEY"))
//	res, err := client.Track(ctx, &mapsocket.TrackParams{UserID: "courier-118", Latitude: 38.7102, Longitude: -9.1404})
//
// Every method takes a context.Context. Failed calls return a *Error carrying the HTTP status and the API's
// error code. Rate-limited calls (429 rate_limited), 502/503/504 responses and network errors are retried
// automatically with exponential backoff and jitter, honouring Retry-After.
package mapsocket

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultBaseURL is the MapSocket API host. Paths are under /v1.
	DefaultBaseURL = "https://api.mapsocket.com"
	// DefaultTimeout bounds each HTTP attempt.
	DefaultTimeout = 10 * time.Second
	// DefaultMaxRetries is how many times a retryable failure is retried.
	DefaultMaxRetries = 3

	userAgent   = "mapsocket-go/" + Version
	baseBackoff = 500 * time.Millisecond
	maxBackoff  = 8 * time.Second
	// maxRetryAfter is the longest Retry-After slept through; a longer one is returned with RetryAfter set.
	maxRetryAfter   = 60 * time.Second
	maxErrorBodyLen = 1 << 16
)

// Client calls the MapSocket API. It is safe for concurrent use.
type Client struct {
	// Geofences manages geofences and runs geofence checks and searches.
	Geofences *GeofencesService
	// Trips manages trips.
	Trips *TripsService
	// Events lists, reads, deletes and verifies geofencing events.
	Events *EventsService
	// Users lists, reads, searches and deletes tracked users.
	Users *UsersService
	// Beacons manages beacons.
	Beacons *BeaconsService
	// Places manages your custom places.
	Places *PlacesService
	// Fraud blocks and unblocks users.
	Fraud *FraudService
	// Datasets manages hosted datasets and their features (secret key).
	Datasets *DatasetsService
	// Tilesets manages tilesets over hosted datasets (secret key).
	Tilesets *TilesetsService
	// Georef manages georeferenced image maps (secret key).
	Georef *GeorefService

	key        string
	baseURL    string
	httpClient *http.Client
	timeout    time.Duration
	maxRetries int

	// sleep waits between retries; replaced in tests.
	sleep func(ctx context.Context, d time.Duration) error
}

// Option configures a Client.
type Option func(*Client)

// WithBaseURL points the client at another API host, e.g. a mock server in tests. Default https://api.mapsocket.com.
func WithBaseURL(baseURL string) Option {
	return func(c *Client) { c.baseURL = strings.TrimRight(baseURL, "/") }
}

// WithHTTPClient sets the http.Client used for requests. Default: a new http.Client.
func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) {
		if hc != nil {
			c.httpClient = hc
		}
	}
}

// WithTimeout bounds each HTTP attempt (default 10 s). Zero or less disables the per-attempt timeout; the
// context still applies.
func WithTimeout(d time.Duration) Option {
	return func(c *Client) { c.timeout = d }
}

// WithMaxRetries sets how many times a retryable failure is retried (default 3). Zero disables retries.
func WithMaxRetries(n int) Option {
	return func(c *Client) {
		if n < 0 {
			n = 0
		}
		c.maxRetries = n
	}
}

// NewClient returns a client authenticated with key. Server code should use a secret key (sk_live_…); a
// publishable key (pk_live_…) only works for Track, Context, SearchPlaces, Elevation, geofence checks,
// trip create/update, and Fraud.Challenge and Fraud.Attest.
func NewClient(key string, opts ...Option) *Client {
	c := &Client{
		key:        key,
		baseURL:    DefaultBaseURL,
		httpClient: &http.Client{},
		timeout:    DefaultTimeout,
		maxRetries: DefaultMaxRetries,
		sleep:      sleepCtx,
	}
	for _, o := range opts {
		o(c)
	}
	c.Geofences = &GeofencesService{c}
	c.Trips = &TripsService{c}
	c.Events = &EventsService{c}
	c.Users = &UsersService{c}
	c.Beacons = &BeaconsService{c}
	c.Places = &PlacesService{c}
	c.Fraud = &FraudService{c}
	c.Datasets = &DatasetsService{c}
	c.Tilesets = &TilesetsService{c}
	c.Georef = &GeorefService{c}
	return c
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// do sends a request to /v1+path and decodes a JSON response into out (if non-nil). It returns the final HTTP
// status. Retryable failures are retried per the SDK spec.
func (c *Client) do(ctx context.Context, method, path string, query url.Values, body, out any) (int, error) {
	return c.send(ctx, method, path, query, body, out, false)
}

// doUnsafe is do for a request that isn't safe to send twice: it's retried only after 429 rate_limited (the API
// turned it away before doing anything), never after a network error or 5xx that may have reached the API.
func (c *Client) doUnsafe(ctx context.Context, method, path string, query url.Values, body, out any) (int, error) {
	return c.send(ctx, method, path, query, body, out, true)
}

func (c *Client) send(ctx context.Context, method, path string, query url.Values, body, out any, unsafe bool) (int, error) {
	r := &request{method: method, path: path, query: query, unsafe: unsafe}
	if body != nil {
		var err error
		if r.payload, err = json.Marshal(body); err != nil {
			return 0, fmt.Errorf("mapsocket: encoding request body: %w", err)
		}
		r.contentType = "application/json"
	}
	return c.run(ctx, r, out)
}

// request is one API call as run sends it.
type request struct {
	method, path string
	query        url.Values
	payload      []byte
	contentType  string
	// accept replaces the Accept header (application/json), for binary downloads.
	accept string
	// timeout bounds each attempt instead of the client's; 0 means the client's, less than 0 none.
	timeout time.Duration
	// unsafe: retried only after 429 rate_limited (see doUnsafe).
	unsafe bool
}

// target is r's URL, or an error for a path that can't be sent.
func (c *Client) target(ctx context.Context, r *request) (string, error) {
	if ctx == nil {
		return "", errors.New("mapsocket: nil context")
	}
	for _, seg := range strings.Split(r.path, "/") {
		// Escaped values never contain "/", so a "." or ".." segment came from one: URLs resolve those, and the
		// request would reach a different endpoint.
		if seg == "." || seg == ".." {
			return "", &Error{Code: CodeInvalidRequest, Message: fmt.Sprintf("%q can't be used in a URL path", seg)}
		}
	}
	u := c.baseURL + "/v1" + r.path
	if len(r.query) > 0 {
		u += "?" + r.query.Encode()
	}
	return u, nil
}

func (c *Client) run(ctx context.Context, r *request, out any) (int, error) {
	u, err := c.target(ctx, r)
	if err != nil {
		return 0, err
	}
	for attempt := 0; ; attempt++ {
		status, err := c.once(ctx, r, u, out)
		if err == nil {
			return status, nil
		}
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		wait, retry := c.retryable(err, attempt, r.unsafe)
		if !retry {
			return status, err
		}
		if serr := c.sleep(ctx, wait); serr != nil {
			return 0, serr
		}
	}
}

// retryable reports whether err should be retried after this attempt, and after how long. With unsafe, only
// 429 rate_limited is.
func (c *Client) retryable(err error, attempt int, unsafe bool) (time.Duration, bool) {
	if attempt >= c.maxRetries {
		return 0, false
	}
	var e *Error
	if !errors.As(err, &e) {
		return 0, false
	}
	switch {
	// The API saved the change before answering this: sending it again changes nothing.
	case e.Code == CodeWorkerUnavailable:
		return 0, false
	case unsafe && !(e.Status == http.StatusTooManyRequests && e.Code == CodeRateLimited):
		return 0, false
	case e.Status == 0 && e.Code == CodeNetworkError:
	case e.Status == http.StatusTooManyRequests && (e.Code == CodeRateLimited || e.Code == ""):
	case e.Status == http.StatusBadGateway, e.Status == http.StatusServiceUnavailable, e.Status == http.StatusGatewayTimeout:
	default:
		return 0, false
	}
	if e.RetryAfter > maxRetryAfter {
		return 0, false
	}
	if e.RetryAfter > 0 {
		return e.RetryAfter, true
	}
	return backoff(attempt), true
}

// backoff is exponential with full jitter: a random wait in [0, min(maxBackoff, base*2^attempt)], at least
// a tenth of the ceiling so retries never spin.
func backoff(attempt int) time.Duration {
	ceil := baseBackoff << uint(attempt)
	if ceil > maxBackoff || ceil <= 0 {
		ceil = maxBackoff
	}
	floor := ceil / 10
	return floor + time.Duration(rand.Int63n(int64(ceil-floor)+1))
}

// attemptTimeout is how long one attempt of r may take: r's own timeout, else the client's. 0 or less is none.
func (c *Client) attemptTimeout(r *request) time.Duration {
	if r.timeout != 0 {
		return r.timeout
	}
	return c.timeout
}

// atLeast is the per-attempt timeout of a long call (an upload, a download): override if set, else the client's
// timeout or floor, whichever is longer, or none (-1) when the client has none.
func (c *Client) atLeast(override, floor time.Duration) time.Duration {
	switch {
	case override != 0:
		return override
	case c.timeout <= 0:
		return -1
	case c.timeout > floor:
		return c.timeout
	default:
		return floor
	}
}

func (c *Client) newRequest(ctx context.Context, r *request, u string) (*http.Request, error) {
	var rd io.Reader
	if r.payload != nil {
		rd = bytes.NewReader(r.payload)
	}
	req, err := http.NewRequestWithContext(ctx, r.method, u, rd)
	if err != nil {
		return nil, fmt.Errorf("mapsocket: building request: %w", err)
	}
	req.Header.Set("Authorization", c.key)
	req.Header.Set("User-Agent", userAgent)
	accept := "application/json"
	if r.accept != "" {
		accept = r.accept
	}
	req.Header.Set("Accept", accept)
	if r.payload != nil {
		req.Header.Set("Content-Type", r.contentType)
	}
	return req, nil
}

func (c *Client) once(ctx context.Context, r *request, u string, out any) (int, error) {
	actx := ctx
	if timeout := c.attemptTimeout(r); timeout > 0 {
		var cancel context.CancelFunc
		actx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	req, err := c.newRequest(actx, r, u)
	if err != nil {
		return 0, err
	}

	res, err := c.httpClient.Do(req)
	if err != nil {
		return 0, &Error{Code: CodeNetworkError, Message: err.Error(), err: err}
	}
	defer res.Body.Close()

	if res.StatusCode >= 300 {
		return res.StatusCode, parseError(res)
	}
	if out == nil || res.StatusCode == http.StatusNoContent {
		_, _ = io.Copy(io.Discard, res.Body)
		return res.StatusCode, nil
	}
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return res.StatusCode, &Error{Code: CodeNetworkError, Message: err.Error(), err: err}
	}
	if err := json.Unmarshal(data, out); err != nil {
		return res.StatusCode, fmt.Errorf("mapsocket: decoding %d response: %w", res.StatusCode, err)
	}
	return res.StatusCode, nil
}

// stream sends r and returns the body of its successful response, for the caller to read and close. Failures before
// a response starts are retried as run retries them. The per-attempt timeout bounds the wait for the response to
// start; reading the body is bounded by ctx only, so a large download isn't cut off.
func (c *Client) stream(ctx context.Context, r *request) (io.ReadCloser, error) {
	u, err := c.target(ctx, r)
	if err != nil {
		return nil, err
	}
	for attempt := 0; ; attempt++ {
		body, err := c.openOnce(ctx, r, u)
		if err == nil {
			return body, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		wait, retry := c.retryable(err, attempt, r.unsafe)
		if !retry {
			return nil, err
		}
		if serr := c.sleep(ctx, wait); serr != nil {
			return nil, serr
		}
	}
}

func (c *Client) openOnce(ctx context.Context, r *request, u string) (io.ReadCloser, error) {
	actx, cancel := context.WithCancel(ctx)
	var timer *time.Timer
	if timeout := c.attemptTimeout(r); timeout > 0 {
		timer = time.AfterFunc(timeout, cancel)
	}
	req, err := c.newRequest(actx, r, u)
	if err != nil {
		cancel()
		return nil, err
	}
	res, err := c.httpClient.Do(req)
	if timer != nil && !timer.Stop() {
		// The timeout fired before the response started (or as it did): this attempt is over.
		if err == nil {
			res.Body.Close()
		}
		cancel()
		return nil, &Error{Code: CodeNetworkError, Message: "timed out waiting for the response", err: context.DeadlineExceeded}
	}
	if err != nil {
		cancel()
		return nil, &Error{Code: CodeNetworkError, Message: err.Error(), err: err}
	}
	if res.StatusCode >= 300 {
		e := parseError(res)
		res.Body.Close()
		cancel()
		return nil, e
	}
	return &streamBody{ReadCloser: res.Body, cancel: cancel}, nil
}

// streamBody releases its request's context when it's closed.
type streamBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b *streamBody) Close() error {
	err := b.ReadCloser.Close()
	b.cancel()
	return err
}

func parseError(res *http.Response) *Error {
	data, _ := io.ReadAll(io.LimitReader(res.Body, maxErrorBodyLen))
	e := &Error{Status: res.StatusCode, RetryAfter: parseRetryAfter(res.Header.Get("Retry-After"))}
	var body struct {
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &body) == nil && body.Error != nil {
		e.Code, e.Message = body.Error.Code, body.Error.Message
	}
	if e.Message == "" {
		e.Message = strings.TrimSpace(string(data))
		if e.Message == "" {
			e.Message = http.StatusText(res.StatusCode)
		}
	}
	return e
}

// parseRetryAfter reads delay-seconds or an HTTP date.
func parseRetryAfter(v string) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if s, err := strconv.ParseFloat(v, 64); err == nil {
		if s <= 0 {
			return 0
		}
		return time.Duration(s * float64(time.Second))
	}
	if t, err := http.ParseTime(v); err == nil {
		if d := time.Until(t); d > 0 {
			return d
		}
	}
	return 0
}

/* ---------- small helpers ---------- */

// Ptr returns a pointer to v, for optional fields: mapsocket.Ptr(true), mapsocket.Ptr(12.5).
func Ptr[T any](v T) *T { return &v }

// String returns a pointer to s.
func String(s string) *string { return &s }

// Bool returns a pointer to b.
func Bool(b bool) *bool { return &b }

// Int returns a pointer to n.
func Int(n int) *int { return &n }

// Float64 returns a pointer to f.
func Float64(f float64) *float64 { return &f }

// formatFloat never uses exponent notation: the API parses "lat,lng" with a plain-decimal pattern.
func formatFloat(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

func latLng(lat, lng float64) string { return formatFloat(lat) + "," + formatFloat(lng) }

func formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func esc(s string) string { return url.PathEscape(s) }

// query collects optional query parameters, skipping zero values.
type query url.Values

func (q query) str(k, v string) {
	if v != "" {
		url.Values(q).Set(k, v)
	}
}
func (q query) list(k string, v []string) {
	if len(v) > 0 {
		url.Values(q).Set(k, strings.Join(v, ","))
	}
}
func (q query) int(k string, v int) {
	if v > 0 {
		url.Values(q).Set(k, strconv.Itoa(v))
	}
}
func (q query) float(k string, v float64) {
	if v > 0 {
		url.Values(q).Set(k, formatFloat(v))
	}
}
func (q query) time(k string, v time.Time) {
	if !v.IsZero() {
		url.Values(q).Set(k, formatTime(v))
	}
}
