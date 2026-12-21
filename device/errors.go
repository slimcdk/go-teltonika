package device

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// Errors that an *Error matches with errors.Is.
var (
	// ErrUnauthorized: the device refused the login, or the session (401).
	ErrUnauthorized = errors.New("device: unauthorized")
	// ErrForbidden: the account may not do this (403).
	ErrForbidden = errors.New("device: forbidden")
	// ErrNotFound: the object does not exist, or the device has no such endpoint
	// because its model or firmware lacks the feature (404).
	ErrNotFound = errors.New("device: not found")
	// ErrInvalid: the device rejected the request's values (400 or 422).
	ErrInvalid = errors.New("device: invalid request")
)

// ErrTwoFactorRequired is returned by a login when the account requires a second
// factor, which this package does not support.
var ErrTwoFactorRequired = errors.New("device: the account requires two-factor authentication")

// ErrPlainHTTP is returned instead of logging in when the device answers over HTTP
// without encryption, where anyone on the network could read the password. Use an
// https address, or allow it with WithInsecureHTTP.
var ErrPlainHTTP = errors.New("device: the device answers over HTTP without encryption, so the password was not sent")

// Error is an error answer from a device.
type Error struct {
	// Method and Path are the request's, Path without the /api prefix.
	Method string
	Path   string
	// StatusCode is the HTTP status of the answer.
	StatusCode int
	// Errors lists what the device reported, often one entry per rejected option.
	Errors []ErrorDetail
	// Body is the start of an answer that was not the API's JSON error format.
	Body string
}

// ErrorDetail is one entry of an error answer's "errors" list.
type ErrorDetail struct {
	// Source names the option or part of the request the error concerns.
	Source string `json:"source"`
	// Message describes the error.
	Message string `json:"error"`
	// Code is the device's error number, such as 120 for a wrong password.
	Code int `json:"code"`
}

func (e *Error) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "device: %s %s: %d %s", e.Method, e.Path, e.StatusCode, http.StatusText(e.StatusCode))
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
		if d.Code != 0 {
			fmt.Fprintf(&b, " (code %d)", d.Code)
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
		return e.StatusCode == http.StatusNotFound
	case ErrInvalid:
		return e.StatusCode == http.StatusBadRequest || e.StatusCode == http.StatusUnprocessableEntity
	}
	return false
}
