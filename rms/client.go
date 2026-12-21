package rms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/slimcdk/go-teltonika/internal/lenient"
	"github.com/slimcdk/go-teltonika/internal/transport"
)

// DefaultBaseURL is the RMS API that New talks to unless WithBaseURL says otherwise.
const DefaultBaseURL = "https://api.rms.teltonika-networks.com"

// DefaultStatusURL is where RMS serves the status channels of background jobs. It is
// not the API's own host: GET /status/channel/{channel} answers 404 there.
const DefaultStatusURL = "https://rms.teltonika-networks.com"

// Option configures a Client.
type Option func(*core)

// WithBaseURL sets the API's base URL, for a test server or a proxy. Unless
// WithStatusURL says otherwise, status channels are then read from the same URL.
func WithBaseURL(baseURL string) Option {
	return func(c *core) {
		c.baseURL = strings.TrimRight(baseURL, "/")
		c.baseSet = true
	}
}

// WithStatusURL sets the base URL of the status channels of background jobs.
func WithStatusURL(statusURL string) Option {
	return func(c *core) { c.statusURL = strings.TrimRight(statusURL, "/") }
}

// WithHTTPClient sets the HTTP client requests go through. Its Timeout bounds every
// attempt; the context passed to each call bounds the call as a whole.
//
// For OAuth 2.0, either pass the *http.Client that golang.org/x/oauth2 returns, which
// adds and refreshes the access token itself, and give New an empty token, or use
// WithTokenFunc.
func WithHTTPClient(hc *http.Client) Option {
	return func(c *core) {
		if hc != nil {
			c.hc = hc
		}
	}
}

// WithTokenFunc makes the client ask fn for the bearer token before every request,
// for tokens that expire, such as OAuth 2.0 access tokens. It replaces the token
// given to New. With golang.org/x/oauth2:
//
//	rms.WithTokenFunc(func(context.Context) (string, error) {
//		t, err := tokenSource.Token()
//		if err != nil {
//			return "", err
//		}
//		return t.AccessToken, nil
//	})
func WithTokenFunc(fn func(ctx context.Context) (string, error)) Option {
	return func(c *core) { c.tokenFunc = fn }
}

// WithLogger logs every request at debug level: method, path, status, attempt and
// duration. Tokens, query strings and bodies are never logged.
func WithLogger(l *slog.Logger) Option {
	return func(c *core) { c.log = l }
}

// WithUserAgent sets the User-Agent header sent with every request.
func WithUserAgent(userAgent string) Option {
	return func(c *core) { c.userAgent = userAgent }
}

// WithRetryPolicy sets how failed requests are retried. RetryPolicy{} turns retries
// off.
func WithRetryPolicy(p RetryPolicy) Option {
	return func(c *core) { c.retry = p }
}

// RetryPolicy decides how a request is retried. A request that RMS answers with 429
// Too Many Requests is retried whatever its method, since RMS did not act on it. An
// answer of 502, 503 or 504, or a failed connection, is retried only for GET, PUT and
// DELETE, which may be repeated without harm, so an action such as a reboot is never
// sent twice.
type RetryPolicy struct {
	// MaxRetries is the number of retries after the first attempt. 0 turns retries off.
	MaxRetries int
	// MinWait is the wait before the first retry. It doubles with every retry.
	MinWait time.Duration
	// MaxWait caps a single wait. When RMS asks, with Retry-After, for a longer wait
	// than this, the request is not retried and the error carries the requested wait.
	MaxWait time.Duration
}

// DefaultRetryPolicy is the policy New uses: up to 2 retries, after about 1 and 2
// seconds, or after what Retry-After says if that is at most a minute.
var DefaultRetryPolicy = RetryPolicy{MaxRetries: 2, MinWait: time.Second, MaxWait: time.Minute}

// RateLimit is RMS's request quota, as an answer reported it in its X-RateLimit
// headers. RMS allows 100,000 requests a month per application.
type RateLimit struct {
	// Limit is the number of requests the quota allows in its period.
	Limit int
	// Remaining is the number of requests left in the period.
	Remaining int
	// Reset is when the period ends and the quota refills.
	Reset time.Time
}

// core holds what every service of a Client shares.
type core struct {
	baseURL   string
	baseSet   bool
	statusURL string
	token     string
	tokenFunc func(ctx context.Context) (string, error)
	hc        *http.Client
	userAgent string
	retry     RetryPolicy
	rate      atomic.Pointer[RateLimit]
	log       *slog.Logger
}

// New returns a Client that authenticates with token: a personal access token, which
// RMS issues under Account settings → API access, or an OAuth 2.0 access token. With
// an empty token no Authorization header is sent, for an HTTP client that adds its own
// (see WithHTTPClient).
func New(token string, opts ...Option) *Client {
	c := &core{
		baseURL:   DefaultBaseURL,
		token:     token,
		hc:        &http.Client{Timeout: 2 * time.Minute},
		userAgent: defaultUserAgent(),
		retry:     DefaultRetryPolicy,
	}
	for _, o := range opts {
		o(c)
	}
	if c.statusURL == "" {
		if c.baseSet {
			c.statusURL = c.baseURL
		} else {
			c.statusURL = DefaultStatusURL
		}
	}
	return newClient(c)
}

// RateLimit returns the request quota that RMS reported in its last answer, and false
// before the first answer that carried one.
func (c *Client) RateLimit() (RateLimit, bool) {
	r := c.core.rate.Load()
	if r == nil {
		return RateLimit{}, false
	}
	return *r, true
}

// Meta is the "meta" object of an answer.
type Meta struct {
	// Total counts the entries that match a list request, across all pages.
	Total int64 `json:"total"`
	// Channel is set when RMS runs the request in the background: see Job.
	Channel string `json:"channel"`
	// Raw holds the whole object, including fields Meta has no field for.
	Raw json.RawMessage `json:"-"`
}

// Do sends a request to an endpoint this package has no method for, and returns the
// answer's "meta" object. path is relative to the base URL, such as "/devices/7/notes",
// with any path parameters already escaped (url.PathEscape). query may be nil. A body
// other than nil is sent as JSON. When out is not nil, the answer's "data" is decoded
// into it.
func (c *Client) Do(ctx context.Context, method, path string, query url.Values, body, out any, opts ...RequestOption) (*Meta, error) {
	b, err := transport.JSON(body)
	if err != nil {
		return nil, err
	}
	return c.core.call(ctx, request{method: method, path: path, query: query, body: b, opts: opts}, out)
}

// Job returns the background job of a status channel that an earlier call returned,
// to follow it again, for example from another process. It does not know the devices
// the action was started for: set the Job's Devices, or name them in WaitOptions.
func (c *Client) Job(channel string) *Job {
	return &Job{Channel: channel, core: c.core}
}

// RequestOption adjusts a single request. Every method of the services takes them
// last.
type RequestOption func(*requestConfig)

type requestConfig struct {
	header   http.Header
	query    url.Values
	response *Response
}

// WithHeader sets a header of the request. It replaces the value the client would
// send for that header, such as Accept; several WithHeader options with the same key
// send several values.
func WithHeader(key, value string) RequestOption {
	return func(rc *requestConfig) {
		if rc.header == nil {
			rc.header = http.Header{}
		}
		rc.header.Add(key, value)
	}
}

// WithQuery adds a query parameter to the request, for one that the method's
// parameters have no field for.
func WithQuery(key, value string) RequestOption {
	return func(rc *requestConfig) {
		if rc.query == nil {
			rc.query = url.Values{}
		}
		rc.query.Add(key, value)
	}
}

// WithResponse stores the status and headers of the request's final answer in resp,
// also when the call fails.
func WithResponse(resp *Response) RequestOption {
	return func(rc *requestConfig) { rc.response = resp }
}

// Response describes an answer, for WithResponse.
type Response struct {
	StatusCode int
	Header     http.Header
	// Attempts counts the requests sent, retries included.
	Attempts int
}

// request is one API call.
type request struct {
	method string
	path   string
	query  url.Values
	body   *transport.Body
	// accept is the Accept header; empty means application/json.
	accept string
	// base overrides the client's base URL.
	base string
	opts []RequestOption
}

func idempotent(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPut, http.MethodDelete, http.MethodOptions:
		return true
	}
	return false
}

// send performs a request, retrying as the retry policy allows, and returns the
// answer whatever its status code.
func (c *core) send(ctx context.Context, r request) (*transport.Response, error) {
	var rc requestConfig
	for _, o := range r.opts {
		o(&rc)
	}
	base := c.baseURL
	if r.base != "" {
		base = r.base
	}
	u := base + "/" + strings.TrimLeft(r.path, "/")
	query := r.query
	if len(rc.query) > 0 {
		query = url.Values{}
		for k, vs := range r.query {
			query[k] = append([]string(nil), vs...)
		}
		for k, vs := range rc.query {
			query[k] = append(query[k], vs...)
		}
	}
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	h := http.Header{}
	accept := r.accept
	if accept == "" {
		accept = "application/json"
	}
	h.Set("Accept", accept)
	if c.userAgent != "" {
		h.Set("User-Agent", c.userAgent)
	}
	for k, vs := range rc.header {
		h[k] = append([]string(nil), vs...)
	}
	for attempt := 0; ; attempt++ {
		token := c.token
		if c.tokenFunc != nil {
			t, err := c.tokenFunc(ctx)
			if err != nil {
				return nil, fmt.Errorf("rms: %s %s: get token: %w", r.method, r.path, err)
			}
			token = t
		}
		if token != "" {
			h.Set("Authorization", "Bearer "+token)
		}
		start := time.Now()
		resp, err := transport.Send(ctx, c.hc, r.method, u, h, r.body)
		if rc.response != nil {
			rc.response.Attempts = attempt + 1
		}
		if c.log != nil {
			attrs := []any{"method", r.method, "path", r.path, "attempt", attempt + 1, "duration", time.Since(start)}
			if err != nil {
				attrs = append(attrs, "error", withoutURL(err))
			} else {
				attrs = append(attrs, "status", resp.StatusCode)
			}
			c.log.DebugContext(ctx, "rms request", attrs...)
		}
		if err != nil {
			if ctx.Err() == nil && idempotent(r.method) && attempt < c.retry.MaxRetries {
				if serr := transport.Sleep(ctx, transport.Backoff(attempt, c.retry.MinWait, c.retry.MaxWait)); serr == nil {
					continue
				}
			}
			return nil, fmt.Errorf("rms: %s %s: %w", r.method, r.path, err)
		}
		if rc.response != nil {
			rc.response.StatusCode, rc.response.Header = resp.StatusCode, resp.Header
		}
		c.noteRateLimit(resp.Header)
		if !c.retryable(r.method, resp.StatusCode) || attempt >= c.retry.MaxRetries {
			return resp, nil
		}
		wait := transport.Backoff(attempt, c.retry.MinWait, c.retry.MaxWait)
		if d, ok := transport.RetryAfter(resp.Header, time.Now()); ok {
			if d > c.retry.MaxWait {
				return resp, nil
			}
			wait = d
		}
		if err := transport.Sleep(ctx, wait); err != nil {
			return nil, fmt.Errorf("rms: %s %s: %w", r.method, r.path, err)
		}
	}
}

// withoutURL returns the text of a failed request's error without the request's URL,
// whose query the log must not hold.
func withoutURL(err error) string {
	if ue, ok := errors.AsType[*url.Error](err); ok && ue.Err != nil {
		return ue.Err.Error()
	}
	return err.Error()
}

func (c *core) retryable(method string, status int) bool {
	switch status {
	case http.StatusTooManyRequests:
		return true
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return idempotent(method)
	}
	return false
}

// call performs a request and decodes a JSON answer: "data" into out when out is not
// nil, and "meta" into the returned Meta. An error answer gives an *Error. An answer
// of 207 Multi-Status with errors gives both its data and an *Error that matches
// ErrPartial.
func (c *core) call(ctx context.Context, r request, out any) (*Meta, error) {
	resp, err := c.send(ctx, r)
	if err != nil {
		return nil, err
	}
	env, decErr := transport.Decode[ErrorDetail](resp.Body)
	if resp.StatusCode >= 300 || (env != nil && env.Success != nil && !*env.Success && resp.StatusCode != http.StatusMultiStatus) {
		return nil, newError(r, resp, env)
	}
	if decErr != nil {
		return nil, fmt.Errorf("rms: %s %s: %w", r.method, r.path, decErr)
	}
	if out != nil && transport.Present(env.Data) {
		if err := lenient.Unmarshal(env.Data, out); err != nil {
			return nil, fmt.Errorf("rms: %s %s: decode data: %w", r.method, r.path, err)
		}
	}
	meta := &Meta{}
	if transport.Present(env.Meta) {
		meta.Raw = env.Meta
		// RMS sends other things than an object here on some endpoints; Raw keeps them.
		_ = lenient.Unmarshal(env.Meta, meta)
	}
	if resp.StatusCode == http.StatusMultiStatus && len(env.Errors) > 0 {
		return meta, newError(r, resp, env)
	}
	return meta, nil
}

// callUnwrapped performs a request whose answer carries its fields beside "success"
// instead of in "data", and decodes the whole answer into out.
func (c *core) callUnwrapped(ctx context.Context, r request, out any) (*Meta, error) {
	resp, err := c.send(ctx, r)
	if err != nil {
		return nil, err
	}
	env, decErr := transport.Decode[ErrorDetail](resp.Body)
	if resp.StatusCode >= 300 || (env != nil && env.Success != nil && !*env.Success) {
		return nil, newError(r, resp, env)
	}
	if decErr != nil {
		return nil, fmt.Errorf("rms: %s %s: %w", r.method, r.path, decErr)
	}
	if err := lenient.Unmarshal(resp.Body, out); err != nil {
		return nil, fmt.Errorf("rms: %s %s: decode answer: %w", r.method, r.path, err)
	}
	return &Meta{}, nil
}

// job returns the Job of an answer's status channel, for an action that the request
// started for devices, when it named them.
func (c *core) job(m *Meta, devices []int64) *Job {
	return &Job{Channel: m.Channel, Devices: slices.Clone(devices), core: c}
}

// metaID returns the "id" of an answer's meta object, which RMS sets for a created
// file.
func metaID(m *Meta) int64 {
	var v struct {
		ID int64 `json:"id"`
	}
	_ = lenient.Unmarshal(m.Raw, &v)
	return v.ID
}

// partial reports whether err is nil or only says that some entries failed, in which
// case the answer's data is still returned.
func partial(err error) bool {
	return err == nil || errors.Is(err, ErrPartial)
}

// download performs a request whose successful answer is a file.
func (c *core) download(ctx context.Context, r request) (*Download, error) {
	if r.accept == "" {
		r.accept = "*/*"
	}
	resp, err := c.send(ctx, r)
	if err != nil {
		return nil, err
	}
	ct := resp.Header.Get("Content-Type")
	if resp.StatusCode >= 300 || strings.HasPrefix(ct, "application/json") {
		env, _ := transport.Decode[ErrorDetail](resp.Body)
		if resp.StatusCode >= 300 || (env != nil && env.Success != nil && !*env.Success) {
			return nil, newError(r, resp, env)
		}
	}
	d := &Download{ContentType: ct, Data: resp.Body}
	if _, params, err := mime.ParseMediaType(resp.Header.Get("Content-Disposition")); err == nil {
		d.FileName = params["filename"]
	}
	return d, nil
}

// noteRateLimit keeps the quota an answer's X-RateLimit headers report.
func (c *core) noteRateLimit(h http.Header) {
	r, ok := rateLimitOf(h)
	if ok {
		c.rate.Store(&r)
	}
}

func rateLimitOf(h http.Header) (RateLimit, bool) {
	limit, err1 := strconv.Atoi(h.Get("X-RateLimit-Limit"))
	remaining, err2 := strconv.Atoi(h.Get("X-RateLimit-Remaining"))
	if err1 != nil || err2 != nil {
		return RateLimit{}, false
	}
	r := RateLimit{Limit: limit, Remaining: remaining}
	if reset, err := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64); err == nil {
		r.Reset = time.Unix(reset, 0)
	}
	return r, true
}

// Download is a file that RMS sent.
type Download struct {
	// ContentType is the file's media type, such as "application/zip".
	ContentType string
	// FileName is the name RMS gave the file, when it gave one.
	FileName string
	// Data is the file's content.
	Data []byte
}

// modulePath is the path of the module this package belongs to, as builds record it.
const modulePath = "github.com/slimcdk/go-teltonika"

func defaultUserAgent() string {
	bi, _ := debug.ReadBuildInfo()
	return userAgent(bi)
}

// userAgent names the module's version, as the build records it.
func userAgent(bi *debug.BuildInfo) string {
	v := "devel"
	if bi != nil {
		if bi.Main.Path == modulePath && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
			v = bi.Main.Version
		}
		for _, d := range bi.Deps {
			if d.Path == modulePath {
				v = d.Version
			}
		}
	}
	return "go-teltonika/" + v + " (+https://" + modulePath + ")"
}
