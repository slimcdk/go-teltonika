package device

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
)

// deviceCall is a call of one of the package's methods and the requests it must make,
// each written as "METHOD /path" and, for a JSON body, the body with sorted keys, or
// for a form the names of its parts.
type deviceCall struct {
	method string
	call   func(ctx context.Context, c *Client) error
	want   []string
}

// deviceCalls covers every method of Client that makes a request of its own.
// TestMethodsMakeTheirRequests checks the requests against a fake device, and the docs
// test checks them against Teltonika's device API documents.
var deviceCalls = []deviceCall{
	{"Info", func(ctx context.Context, c *Client) error { _, err := c.Info(ctx); return err },
		[]string{"GET /unauthorized/status"}},
	{"Logout", func(ctx context.Context, c *Client) error { return c.Logout(ctx) },
		[]string{"POST /logout"}},
	{"SystemStatus", func(ctx context.Context, c *Client) error { _, err := c.SystemStatus(ctx); return err },
		[]string{"GET /system/device/status"}},
	{"Firmware", func(ctx context.Context, c *Client) error { _, err := c.Firmware(ctx); return err },
		[]string{"GET /firmware/device/status"}},
	{"ChangePasswordFirstLogin", func(ctx context.Context, c *Client) error { return c.ChangePasswordFirstLogin(ctx, "n3w-pass") },
		[]string{`POST /system/actions/change_password_firstlogin {"data":{"password":"n3w-pass","password_confirm":"n3w-pass"}}`}},
	{"Reboot", func(ctx context.Context, c *Client) error { return c.Reboot(ctx) },
		[]string{"POST /system/actions/reboot"}},
	{"ResetSettings", func(ctx context.Context, c *Client) error { _, err := c.ResetSettings(ctx, ResetUser); return err },
		[]string{`POST /backup/actions/reset_settings {"data":{"type":"user"}}`}},
	{"InstalledPackages", func(ctx context.Context, c *Client) error { _, err := c.InstalledPackages(ctx); return err },
		[]string{"GET /package_manager/installed_packages/status"}},
	{"UploadPackage", func(ctx context.Context, c *Client) error {
		_, err := c.UploadPackage(ctx, "pkg.tar.gz", strings.NewReader("archive"))
		return err
	}, []string{"POST /package_manager/actions/upload_package form:file"}},
	{"InstallPackage", func(ctx context.Context, c *Client) error { _, err := c.InstallPackage(ctx, "tool", true); return err },
		[]string{`POST /package_manager/actions/install_package {"data":{"custom":"1","package":"tool"}}`}},
	{"RemovePackage", func(ctx context.Context, c *Client) error { return c.RemovePackage(ctx, "tool") },
		[]string{`POST /package_manager/actions/remove_package {"data":{"package":"tool"}}`}},
	{"RMSStatus", func(ctx context.Context, c *Client) error { _, err := c.RMSStatus(ctx); return err },
		[]string{"GET /rms/status"}},
	{"RMSConfig", func(ctx context.Context, c *Client) error { _, err := c.RMSConfig(ctx); return err },
		[]string{"GET /rms/config"}},
	{"SetRMSConfig", func(ctx context.Context, c *Client) error {
		_, err := c.SetRMSConfig(ctx, &RMSConfig{ID: "ignored", Enable: "1"})
		return err
	}, []string{"GET /rms/config", `PUT /rms/config/cfg1 {"data":{"enable":"1"}}`}},
	{"ConnectRMS", func(ctx context.Context, c *Client) error { return c.ConnectRMS(ctx) },
		[]string{"POST /rms/actions/connect"}},
	{"SSHAccess", func(ctx context.Context, c *Client) error { _, err := c.SSHAccess(ctx); return err },
		[]string{"GET /access_control/ssh/config"}},
	{"SetSSHAccess", func(ctx context.Context, c *Client) error {
		_, err := c.SetSSHAccess(ctx, &SSHAccess{Enabled: Bool(false), KeyAuth: "2"})
		return err
	}, []string{"GET /access_control/ssh/config", `PUT /access_control/ssh/config/cfg1 {"data":{"enable_key_ssh":"2","enabled":"0"}}`}},
	{"WebUIAccess", func(ctx context.Context, c *Client) error { _, err := c.WebUIAccess(ctx); return err },
		[]string{"GET /access_control/webui/config"}},
	{"SetWebUIAccess", func(ctx context.Context, c *Client) error {
		_, err := c.SetWebUIAccess(ctx, &WebUIAccess{RedirectHTTPS: "1"})
		return err
	}, []string{"GET /access_control/webui/config", `PUT /access_control/webui/config/cfg1 {"data":{"redirect_https":"1"}}`}},
	{"WirelessRadios", func(ctx context.Context, c *Client) error { _, err := c.WirelessRadios(ctx); return err },
		[]string{"GET /wireless/devices/config"}},
	{"SetWirelessRadio", func(ctx context.Context, c *Client) error {
		_, err := c.SetWirelessRadio(ctx, "radio0", &WirelessRadio{Enabled: Bool(false)})
		return err
	}, []string{`PUT /wireless/devices/config/radio0 {"data":{"enabled":"0"}}`}},
	{"NTPClient", func(ctx context.Context, c *Client) error { _, err := c.NTPClient(ctx); return err },
		[]string{"GET /date_time/ntp/client/config/ntpclient"}},
	{"SetNTPClient", func(ctx context.Context, c *Client) error {
		_, err := c.SetNTPClient(ctx, &NTPClient{ZoneName: "Europe/Copenhagen"})
		return err
	}, []string{`PUT /date_time/ntp/client/config/ntpclient {"data":{"zoneName":"Europe/Copenhagen"}}`}},
	{"Interface", func(ctx context.Context, c *Client) error { _, err := c.Interface(ctx, "lan"); return err },
		[]string{"GET /interfaces/config/lan"}},
	{"SetInterface", func(ctx context.Context, c *Client) error {
		_, err := c.SetInterface(ctx, "lan", &Interface{IPAddr: "192.168.2.1", DNS: []string{"1.1.1.1"}})
		return err
	}, []string{`PUT /interfaces/config/lan {"data":{"dns":["1.1.1.1"],"ipaddr":"192.168.2.1"}}`}},
	{"CANGateway", func(ctx context.Context, c *Client) error { _, err := c.CANGateway(ctx, "can1"); return err },
		[]string{"GET /can/gateway/config/can1"}},
	{"CANGateways", func(ctx context.Context, c *Client) error { _, err := c.CANGateways(ctx); return err },
		[]string{"GET /can/gateway/config"}},
	{"SetCANGateway", func(ctx context.Context, c *Client) error {
		_, err := c.SetCANGateway(ctx, "can1", &CANGateway{Enabled: Bool(true), Bitrate: "250000"})
		return err
	}, []string{`PUT /can/gateway/config/can1 {"data":{"bitrate":"250000","enabled":"1"}}`}},
	{"Modems", func(ctx context.Context, c *Client) error { _, err := c.Modems(ctx); return err },
		[]string{"GET /modems/status"}},
	{"UnlockSIM", func(ctx context.Context, c *Client) error { return c.UnlockSIM(ctx, "1-1", "1234") },
		[]string{`POST /modems/1-1/actions/sim_unlock {"data":{"pin":"1234"}}`}},
}

// noRequestOfTheirOwn are Client's methods that deviceCalls leaves out: they make the
// requests their callers describe, or none.
var noRequestOfTheirOwn = []string{"Do", "Config", "SetConfig", "Login", "Fingerprint"}

// recorder notes the requests a fake device receives.
type recorder struct {
	next http.Handler
	mu   sync.Mutex
	reqs []string
}

func (rec *recorder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(b))
	rec.mu.Lock()
	rec.reqs = append(rec.reqs, describeRequest(r, b))
	rec.mu.Unlock()
	rec.next.ServeHTTP(w, r)
}

func (rec *recorder) take() []string {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	reqs := rec.reqs
	rec.reqs = nil
	return reqs
}

func describeRequest(r *http.Request, body []byte) string {
	s := r.Method + " " + strings.TrimPrefix(r.URL.EscapedPath(), "/api")
	if len(body) == 0 {
		return s
	}
	if mt, params, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err == nil && mt == "multipart/form-data" {
		var parts []string
		mr := multipart.NewReader(bytes.NewReader(body), params["boundary"])
		for p, err := mr.NextPart(); err == nil; p, err = mr.NextPart() {
			parts = append(parts, p.FormName())
		}
		sort.Strings(parts)
		return s + " form:" + strings.Join(parts, ",")
	}
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return s + " " + string(body)
	}
	norm, _ := json.Marshal(v) // maps marshal with sorted keys
	return s + " " + string(norm)
}

// newRecordingDevice starts a fake device that records its requests and answers every
// authenticated one successfully: a configuration section with one entry "cfg1", and
// anything else with an empty object.
func newRecordingDevice(t *testing.T) (*recorder, func() *Client) {
	t.Helper()
	d := &fakeDevice{t: t, expires: 299, password: "s3cret"}
	d.handler = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/config") {
			_, _ = io.WriteString(w, `{"success":true,"data":[{"id":"cfg1"}]}`)
		} else {
			_, _ = io.WriteString(w, `{"success":true,"data":{}}`)
		}
		return true
	}
	rec := &recorder{next: d}
	srv := httptest.NewTLSServer(rec)
	t.Cleanup(srv.Close)
	fp := fingerprintOf(srv)
	return rec, func() *Client {
		c, err := New(srv.URL, WithPassword("s3cret"), WithFingerprint(fp))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Login(context.Background()); err != nil {
			t.Fatal(err)
		}
		rec.take()
		return c
	}
}

func TestMethodsMakeTheirRequests(t *testing.T) {
	rec, client := newRecordingDevice(t)
	for _, dc := range deviceCalls {
		c := client()
		if err := dc.call(context.Background(), c); err != nil {
			t.Errorf("%s: %v", dc.method, err)
			continue
		}
		if got := rec.take(); !slices.Equal(got, dc.want) {
			t.Errorf("%s made\n  %q\nwant\n  %q", dc.method, got, dc.want)
		}
	}
}

func TestEveryMethodIsCovered(t *testing.T) {
	covered := map[string]bool{}
	for _, dc := range deviceCalls {
		covered[dc.method] = true
	}
	for _, m := range noRequestOfTheirOwn {
		covered[m] = true
	}
	typ := reflect.TypeFor[*Client]()
	for i := range typ.NumMethod() {
		if name := typ.Method(i).Name; !covered[name] {
			t.Errorf("Client.%s is in neither deviceCalls nor noRequestOfTheirOwn", name)
		}
	}
}
