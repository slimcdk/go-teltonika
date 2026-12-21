// Package transport holds the HTTP plumbing that the rms and device packages share:
// request bodies that can be sent more than once, the {"success", "data", "meta",
// "errors"} envelope both Teltonika APIs answer with, and retry delays.
package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"mime/multipart"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// MaxResponseSize caps how much of a response body is read: 256 MiB, which holds
// the largest firmware image RMS stores.
const MaxResponseSize = 256 << 20

// Body is a request body that can be sent again after a redirect or a retry.
type Body struct {
	Bytes       []byte
	ContentType string
}

// JSON encodes v as a JSON request body. A nil v gives a nil body, and so does a nil
// pointer: a request type that was not filled in means no body, not the body "null".
func JSON(v any) (*Body, error) {
	if v == nil {
		return nil, nil
	}
	if rv := reflect.ValueOf(v); rv.Kind() == reflect.Pointer && rv.IsNil() {
		return nil, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("encode request body: %w", err)
	}
	return &Body{Bytes: b, ContentType: "application/json"}, nil
}

// Field is a plain form field of a multipart body.
type Field struct {
	Name  string
	Value string
}

// File is a file part of a multipart body.
type File struct {
	Field   string
	Name    string
	Content io.Reader
}

// Multipart builds a multipart/form-data body from fields and files, in that order.
// The files are read into memory, so the body can be sent again on a retry.
func Multipart(fields []Field, files []File) (*Body, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, f := range fields {
		if err := w.WriteField(f.Name, f.Value); err != nil {
			return nil, fmt.Errorf("write form field %s: %w", f.Name, err)
		}
	}
	for _, f := range files {
		if f.Content == nil {
			return nil, fmt.Errorf("form file %s has no content", f.Field)
		}
		name := f.Name
		if name == "" {
			name = f.Field
		}
		part, err := w.CreateFormFile(f.Field, name)
		if err != nil {
			return nil, fmt.Errorf("write form file %s: %w", f.Field, err)
		}
		if _, err := io.Copy(part, f.Content); err != nil {
			return nil, fmt.Errorf("read form file %s: %w", f.Field, err)
		}
	}
	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("close multipart body: %w", err)
	}
	return &Body{Bytes: buf.Bytes(), ContentType: w.FormDataContentType()}, nil
}

// Response is an HTTP response with its body read.
type Response struct {
	StatusCode int
	Header     http.Header
	Body       []byte
	// URL is the URL that answered, after any redirects.
	URL *url.URL
}

// Send performs one HTTP request and reads the whole response body.
func Send(ctx context.Context, hc *http.Client, method, rawURL string, header http.Header, body *Body) (*Response, error) {
	var r io.Reader
	if body != nil {
		// A *bytes.Reader lets http.NewRequest set GetBody, so a 307 or 308 redirect
		// can send the body again.
		r = bytes.NewReader(body.Bytes)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, r)
	if err != nil {
		return nil, err
	}
	for k, vs := range header {
		req.Header[k] = append([]string(nil), vs...)
	}
	if body != nil && body.ContentType != "" {
		req.Header.Set("Content-Type", body.ContentType)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, MaxResponseSize+1))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if len(b) > MaxResponseSize {
		return nil, fmt.Errorf("response body is larger than %d bytes", MaxResponseSize)
	}
	out := &Response{StatusCode: resp.StatusCode, Header: resp.Header, Body: b, URL: req.URL}
	if resp.Request != nil && resp.Request.URL != nil {
		out.URL = resp.Request.URL
	}
	return out, nil
}

// Envelope is the JSON object both APIs wrap their answers in. E is the type of one
// entry of "errors", which differs between the two APIs.
type Envelope[E any] struct {
	Success *bool           `json:"success"`
	Data    json.RawMessage `json:"data"`
	Meta    json.RawMessage `json:"meta"`
	Errors  []E             `json:"errors"`
}

// Decode parses body as an Envelope. An empty body gives an empty Envelope.
func Decode[E any](body []byte) (*Envelope[E], error) {
	var env Envelope[E]
	if len(bytes.TrimSpace(body)) == 0 {
		return &env, nil
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("decode response: %w (body starts %q)", err, Snippet(body))
	}
	return &env, nil
}

// Present reports whether raw holds a JSON value other than null.
func Present(raw json.RawMessage) bool {
	s := bytes.TrimSpace(raw)
	return len(s) > 0 && !bytes.Equal(s, []byte("null"))
}

// Snippet returns the start of a response body for an error message.
func Snippet(b []byte) string {
	const n = 200
	s := strings.TrimSpace(string(b))
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

// RetryAfter reads a Retry-After header, in seconds or as an HTTP date.
func RetryAfter(h http.Header, now time.Time) (time.Duration, bool) {
	v := strings.TrimSpace(h.Get("Retry-After"))
	if v == "" {
		return 0, false
	}
	if secs, err := strconv.ParseInt(v, 10, 64); err == nil || errors.Is(err, strconv.ErrRange) {
		// Out of range, ParseInt gives the nearest int64; a wait longer than a Duration
		// holds is as good as forever.
		const maxSecs = math.MaxInt64 / int64(time.Second)
		return time.Duration(min(max(secs, 0), maxSecs)) * time.Second, true
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(t.Sub(now), 0), true
	}
	return 0, false
}

// Backoff returns the wait before retry number attempt (0 for the first retry):
// base doubled per attempt, capped at maxWait, with up to 20 % jitter either way.
func Backoff(attempt int, base, maxWait time.Duration) time.Duration {
	d := base
	for i := 0; i < attempt && d < maxWait; i++ {
		d *= 2
	}
	d = min(d, maxWait)
	if d <= 0 {
		return 0
	}
	spread := int64(d) / 5
	if spread > 0 {
		d += time.Duration(rand.Int64N(2*spread+1) - spread) //nolint:gosec // jitter needs no cryptographic randomness
	}
	return d
}

// Sleep waits for d, or until ctx is done.
func Sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
