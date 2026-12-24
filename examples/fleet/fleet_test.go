package fleet

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/slimcdk/go-teltonika/device"
	"github.com/slimcdk/go-teltonika/rms"
)

var quiet = slog.New(slog.DiscardHandler)

// fakeRMS answers a request, by method and path, in RMS's place.
func fakeRMS(t *testing.T, answers map[string]string) *RMS {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer, ok := answers[r.Method+" "+r.URL.Path]
		w.Header().Set("Content-Type", "application/json")
		if !ok {
			w.WriteHeader(http.StatusUnprocessableEntity)
			answer = `{"success":false,"errors":[{"code":"NOT_FOUND","message":"Device not found"}]}`
		}
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(srv.Close)
	return NewRMS("test-token", quiet, rms.WithBaseURL(srv.URL), rms.WithRetryPolicy(rms.RetryPolicy{}))
}

func TestRouters(t *testing.T) {
	r := fakeRMS(t, map[string]string{
		"GET /devices": `{"success":true,"data":[{"id":7,"name":"Workshop","model":"RUT204","status":1,"signal":-71}],"meta":{"total":1}}`,
	})
	routers, err := r.Routers(t.Context())
	if err != nil || len(routers) != 1 || routers[0].Name != "Workshop" || !routers[0].Online {
		t.Errorf("routers = %+v, %v", routers, err)
	}
	readings, err := r.Readings(t.Context())
	if err != nil || len(readings) != 1 || readings[0].Signal != -71 {
		t.Errorf("readings = %+v, %v", readings, err)
	}
}

func TestRestart(t *testing.T) {
	r := fakeRMS(t, map[string]string{
		"POST /devices/actions":         `{"success":true,"meta":{"channel":"private-9"}}`,
		"GET /status/channel/private-9": `{"success":true,"data":{"7":[{"status":"warning","value":"Failed to find assigned broker","errorcode":-91}]}}`,
	})
	channel, err := r.Restart(t.Context(), 7)
	if err != nil || channel != "private-9" {
		t.Fatalf("channel %q, %v", channel, err)
	}
	if err := r.Restarted(t.Context(), 7, channel); err == nil {
		t.Error("a router that is not connected was restarted")
	}
	if _, err := fakeRMS(t, nil).Restart(t.Context(), 8); !errors.Is(err, ErrUnknownRouter) {
		t.Errorf("a router that RMS does not know: %v", err)
	}
}

// list is a Source without RMS.
type list []Router

func (l list) Routers(context.Context) ([]Router, error) {
	if l == nil {
		return nil, errors.New("away")
	}
	return l, nil
}

func TestWatch(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	var seen []Router
	Watch(ctx, list{{ID: 7, Name: "Workshop"}}, time.Hour, quiet, func(routers []Router) {
		seen = routers
		cancel()
	})
	if len(seen) != 1 || seen[0].Name != "Workshop" {
		t.Errorf("seen %+v", seen)
	}
	stopped, stop := context.WithCancel(t.Context())
	stop()
	Watch(stopped, list(nil), time.Hour, quiet, func([]Router) { t.Error("updated after a round that failed") })
}

func TestSerialNumber(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/login" {
			_, _ = io.WriteString(w, `{"success":true,"data":{"token":"t","expires":299}}`)
			return
		}
		_, _ = io.WriteString(w, `{"success":true,"data":{"mnfinfo":{"serial":"1100000001"}}}`)
	}))
	defer srv.Close()
	fingerprint, err := Enroll(t.Context(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if serial, err := SerialNumber(t.Context(), srv.URL, "password", fingerprint); err != nil || serial != "1100000001" {
		t.Errorf("serial %q, %v", serial, err)
	}
	var changed *device.FingerprintError
	if _, err := SerialNumber(t.Context(), srv.URL, "password", strings.Repeat("00", 32)); !errors.As(err, &changed) {
		t.Errorf("another certificate: %v", err)
	}
}

// What docs/integration.md shows is this package's code, so it compiles and does what the tests say.
func TestTheGuideShowsThisCode(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(string(b), "\r\n", "\n") // git writes it so on Windows
	}
	code := read("rms.go") + read("watch.go") + read("local.go") + read("fleet_test.go")
	blocks := regexp.MustCompile("(?s)```go\n(.*?)```").FindAllStringSubmatch(read("../../docs/integration.md"), -1)
	if len(blocks) < 5 {
		t.Fatalf("%d blocks of Go in the guide", len(blocks))
	}
	for _, b := range blocks {
		if !strings.Contains(code, b[1]) {
			t.Errorf("not in this package:\n%s", b[1])
		}
	}
}
