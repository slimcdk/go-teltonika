package rms

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/slimcdk/go-teltonika-rms/internal/transport"
)

// Errors that an *Error matches with errors.Is, by its HTTP status and error codes.
var (
	// ErrUnauthorized: the token is missing, invalid or expired (401).
	ErrUnauthorized = errors.New("rms: unauthorized")
	// ErrForbidden: the token's scopes or the user's role do not allow the request (403).
	ErrForbidden = errors.New("rms: forbidden")
	// ErrNotFound: the resource does not exist (404), or RMS names it not found in
	// its error codes, which it does with 422 for an unknown device ID.
	ErrNotFound = errors.New("rms: not found")
	// ErrConflict: the request conflicts with the resource's state (409).
	ErrConflict = errors.New("rms: conflict")
	// ErrInvalid: RMS rejected the request's parameters or body (400 or 422).
	ErrInvalid = errors.New("rms: invalid request")
	// ErrRateLimited: the company's request quota is used up (429). See Client.RateLimit.
	ErrRateLimited = errors.New("rms: rate limited")
	// ErrUnavailable: RMS cannot take the request right now (502, 503 or 504).
	ErrUnavailable = errors.New("rms: unavailable")
	// ErrPartial: RMS carried out the request for some entries only (207). The method
	// returns its result as well as the error, whose Errors name the failed entries,
	// usually by device ID in Source.
	ErrPartial = errors.New("rms: partly failed")
)

// Error is an error answer from RMS.
type Error struct {
	// Method and Path name the request, without its query.
	Method string
	Path   string
	// StatusCode is the HTTP status of the answer.
	StatusCode int
	// Errors lists what RMS reported, often one entry per rejected field.
	Errors []ErrorDetail
	// RetryAfter is the wait RMS asked for with a Retry-After header, or 0.
	RetryAfter time.Duration
	// RateLimit is the quota the answer reported, if it did. On a 429 its Reset tells
	// when requests are accepted again.
	RateLimit *RateLimit
	// Body is the start of an answer that was not RMS's JSON error format.
	Body string
}

// ErrorDetail is one entry of an error answer's "errors" list.
type ErrorDetail struct {
	// Code is a constant such as "NOT_FOUND" or "UNAUTHORIZED".
	Code string `json:"code"`
	// Source names the field or parameter the error concerns, when there is one.
	Source string `json:"source"`
	// Message describes the error.
	Message string `json:"message"`
}

func (e *Error) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "rms: %s %s: %d %s", e.Method, e.Path, e.StatusCode, http.StatusText(e.StatusCode))
	for i, d := range e.Errors {
		if i == 0 {
			b.WriteString(": ")
		} else {
			b.WriteString("; ")
		}
		if d.Source != "" {
			b.WriteString(d.Source + ": ")
		}
		b.WriteString(d.Message)
		if d.Code != "" {
			b.WriteString(" (" + d.Code + ")")
		}
	}
	if len(e.Errors) == 0 && e.Body != "" {
		b.WriteString(": " + e.Body)
	}
	return b.String()
}

// Is reports whether the error falls in the class of target, one of the Err values of
// this package.
func (e *Error) Is(target error) bool {
	switch target {
	case ErrUnauthorized:
		return e.StatusCode == http.StatusUnauthorized
	case ErrForbidden:
		return e.StatusCode == http.StatusForbidden
	case ErrNotFound:
		return e.StatusCode == http.StatusNotFound || e.HasCode("NOT_FOUND", "RESOURCE_NOT_FOUND", "CHANNEL_NOT_FOUND")
	case ErrConflict:
		return e.StatusCode == http.StatusConflict
	case ErrInvalid:
		return (e.StatusCode == http.StatusBadRequest || e.StatusCode == http.StatusUnprocessableEntity) &&
			!e.HasCode("NOT_FOUND", "RESOURCE_NOT_FOUND")
	case ErrRateLimited:
		return e.StatusCode == http.StatusTooManyRequests
	case ErrPartial:
		return e.StatusCode == http.StatusMultiStatus
	case ErrUnavailable:
		return e.StatusCode == http.StatusBadGateway || e.StatusCode == http.StatusServiceUnavailable ||
			e.StatusCode == http.StatusGatewayTimeout
	}
	return false
}

// HasCode reports whether any entry of Errors has one of the codes.
func (e *Error) HasCode(codes ...string) bool {
	for _, d := range e.Errors {
		for _, c := range codes {
			if strings.EqualFold(d.Code, c) {
				return true
			}
		}
	}
	return false
}

func newError(r request, resp *transport.Response, env *transport.Envelope[ErrorDetail]) *Error {
	e := &Error{Method: r.method, Path: r.path, StatusCode: resp.StatusCode}
	if env != nil {
		e.Errors = env.Errors
	}
	if len(e.Errors) == 0 {
		e.Body = transport.Snippet(resp.Body)
	}
	if d, ok := transport.RetryAfter(resp.Header, time.Now()); ok {
		e.RetryAfter = d
	}
	if rl, ok := rateLimitOf(resp.Header); ok {
		e.RateLimit = &rl
	}
	return e
}
