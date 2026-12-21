package transport

import (
	"net/http"
	"testing"
	"time"
)

type detail struct {
	Code    any    `json:"code"`
	Message string `json:"message"`
}

// FuzzDecode checks that no answer makes Decode panic.
func FuzzDecode(f *testing.F) {
	for _, s := range []string{
		``, `null`, `{"success":true,"data":{},"meta":{"total":1}}`,
		`{"success":false,"errors":[{"code":"NOT_FOUND","message":"x"}]}`,
		`{"success":"yes","errors":{}}`, `[1,2]`, `<html>`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, body []byte) {
		env, err := Decode[detail](body)
		if err == nil && env == nil {
			t.Fatal("no envelope and no error")
		}
	})
}

// FuzzRetryAfter checks that any Retry-After header gives a wait of zero or more.
func FuzzRetryAfter(f *testing.F) {
	for _, s := range []string{"", "0", "120", "-5", "99999999999999", "Wed, 21 Oct 2015 07:28:00 GMT", "soon"} {
		f.Add(s)
	}
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	f.Fuzz(func(t *testing.T, v string) {
		h := http.Header{}
		h.Set("Retry-After", v)
		if d, ok := RetryAfter(h, now); ok && d < 0 {
			t.Fatalf("Retry-After %q gives %v", v, d)
		}
	})
}

// FuzzBackoff checks that a wait stays within the cap and its jitter.
func FuzzBackoff(f *testing.F) {
	f.Add(0, int64(time.Second), int64(time.Minute))
	f.Add(70, int64(time.Second), int64(time.Hour))
	f.Add(3, int64(1<<62), int64(1<<62))
	f.Fuzz(func(t *testing.T, attempt int, base, maxWait int64) {
		if attempt < 0 || base <= 0 || maxWait <= 0 || maxWait > int64(24*time.Hour) {
			return
		}
		d := Backoff(attempt, time.Duration(base), time.Duration(maxWait))
		if d < 0 || d > time.Duration(maxWait)+time.Duration(maxWait)/5 {
			t.Fatalf("Backoff(%d, %v, %v) = %v", attempt, time.Duration(base), time.Duration(maxWait), d)
		}
	})
}
