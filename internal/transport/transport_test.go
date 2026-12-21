package transport

import (
	"context"
	"errors"
	"io"
	"math"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	cases := map[string]struct {
		want time.Duration
		ok   bool
	}{
		"":                              {0, false},
		"5":                             {5 * time.Second, true},
		"-3":                            {0, true},
		"Sun, 20 Dec 2026 12:00:30 GMT": {30 * time.Second, true},
		"Sun, 20 Dec 2026 11:00:00 GMT": {0, true},
		"soon":                          {0, false},
		// Longer than a Duration holds: the longest wait, not an overflow.
		"9227000000":            {math.MaxInt64 / time.Second * time.Second, true},
		"99999999999999999999":  {math.MaxInt64 / time.Second * time.Second, true},
		"-99999999999999999999": {0, true},
	}
	for v, want := range cases {
		h := http.Header{}
		if v != "" {
			h.Set("Retry-After", v)
		}
		got, ok := RetryAfter(h, now)
		if got != want.want || ok != want.ok {
			t.Errorf("RetryAfter(%q) = %s, %v; want %s, %v", v, got, ok, want.want, want.ok)
		}
	}
}

func TestBackoffDoublesWithinTheCap(t *testing.T) {
	for attempt, base := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second} {
		d := Backoff(attempt, time.Second, 5*time.Second)
		want := min(base, 5*time.Second)
		if d < want*8/10 || d > want*12/10 {
			t.Errorf("Backoff(%d) = %s, want about %s", attempt, d, want)
		}
	}
	if d := Backoff(3, 0, time.Second); d != 0 {
		t.Errorf("Backoff with no base = %s", d)
	}
}

func TestSleepStopsWithTheContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Sleep(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Errorf("Sleep = %v", err)
	}
	if err := Sleep(context.Background(), time.Millisecond); err != nil {
		t.Errorf("Sleep = %v", err)
	}
}

func TestMultipartBody(t *testing.T) {
	b, err := Multipart([]Field{{"type", "config"}}, []File{{Field: "file", Name: "a.tar.gz", Content: strings.NewReader("data")}})
	if err != nil {
		t.Fatal(err)
	}
	_, params, err := mime.ParseMediaType(b.ContentType)
	if err != nil {
		t.Fatal(err)
	}
	r := multipart.NewReader(strings.NewReader(string(b.Bytes)), params["boundary"])
	form, err := r.ReadForm(1 << 20)
	if err != nil {
		t.Fatal(err)
	}
	if form.Value["type"][0] != "config" || form.File["file"][0].Filename != "a.tar.gz" {
		t.Errorf("form = %+v", form)
	}
	f, _ := form.File["file"][0].Open()
	data, _ := io.ReadAll(f)
	if string(data) != "data" {
		t.Errorf("file = %q", data)
	}
	if _, err := Multipart(nil, []File{{Field: "file"}}); err == nil {
		t.Error("a file without content was accepted")
	}
}

func TestDecodeEnvelope(t *testing.T) {
	type detail struct{ Code string }
	env, err := Decode[detail]([]byte(`{"success":false,"errors":[{"code":"X"}],"data":null}`))
	if err != nil || env.Success == nil || *env.Success || env.Errors[0].Code != "X" || Present(env.Data) {
		t.Errorf("env = %+v, err %v", env, err)
	}
	if env, err := Decode[detail](nil); err != nil || env.Success != nil {
		t.Errorf("empty body: %+v %v", env, err)
	}
	if _, err := Decode[detail]([]byte("<html>")); err == nil || !strings.Contains(err.Error(), "<html>") {
		t.Errorf("err = %v", err)
	}
}

func TestJSONOfNothingIsNoBody(t *testing.T) {
	type request struct {
		Name string `json:"name"`
	}
	var unset *request
	for name, v := range map[string]any{"nil": nil, "a nil pointer": unset} {
		b, err := JSON(v)
		if err != nil || b != nil {
			t.Errorf("JSON(%s) = %v, %v; want no body", name, b, err)
		}
	}
	b, err := JSON(&request{Name: "x"})
	if err != nil || string(b.Bytes) != `{"name":"x"}` || b.ContentType != "application/json" {
		t.Errorf("JSON = %+v, %v", b, err)
	}
}
