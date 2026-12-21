package device

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeDevice imitates a RutOS device's API: a login that hands out numbered tokens, and
// a few endpoints that need one.
type fakeDevice struct {
	t        *testing.T
	logins   atomic.Int32
	expires  int
	reject   atomic.Int32 // reject this many authenticated requests with 401
	password string
	twoFA    bool
	handler  func(w http.ResponseWriter, r *http.Request) bool
}

func (d *fakeDevice) token() string { return fmt.Sprintf("token-%d", d.logins.Load()) }

func (d *fakeDevice) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/api/login":
		var body struct{ Username, Password string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Username != "admin" || body.Password != d.password {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"success":false,"errors":[{"source":"Authorization","error":"Invalid username and/or password! Please try again.","code":120}]}`)
			return
		}
		d.logins.Add(1)
		_, _ = fmt.Fprintf(w, `{"success":true,"data":{"username":"admin","group":"admin","token":%q,"expires":%d,"2fa_login":%v}}`, d.token(), d.expires, d.twoFA)
		return
	case "/api/unauthorized/status":
		_, _ = io.WriteString(w, `{"success":true,"data":{"device_name":"RUT204","device_model":"RUT204","api_version":"1.16.10","device_identifier":"x"}}`)
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+d.token() || d.reject.Load() > 0 {
		d.reject.Add(-1)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"success":false,"errors":[{"source":"Authorization","error":"Unauthorized","code":1}]}`)
		return
	}
	if d.handler != nil && d.handler(w, r) {
		return
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /api/system/device/status":
		_, _ = io.WriteString(w, `{"success":true,"data":{"mnfinfo":{"serial":"1100000001","mac":"00:11:22:33:44:55","name":"RUT2040AXXXX","hwver":"0202"},"static":{"fw_version":"RUTE_R_00.07.24.12","model":"RUT204","cpu_count":"1"},"board":{"hwinfo":{"mobile":true,"wifi":true,"gps":false}}}}`)
	case "GET /api/date_time/ntp/client/config/ntpclient":
		_, _ = io.WriteString(w, `{"success":true,"data":{"id":"ntpclient","enabled":"1","interval":"600","zoneName":"UTC"}}`)
	case "PUT /api/date_time/ntp/client/config/ntpclient":
		b, _ := io.ReadAll(r.Body)
		if string(b) != `{"data":{"enabled":"1","interval":"3600"}}` {
			d.t.Errorf("body = %s", b)
		}
		_, _ = io.WriteString(w, `{"success":true,"data":{"id":"ntpclient","enabled":"1","interval":"3600"}}`)
	case "GET /api/modems/status":
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"success":false,"errors":[{"source":"modems","error":"Not found","code":404}]}`)
	default:
		d.t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}
}

func newFake(t *testing.T) (*fakeDevice, *httptest.Server) {
	t.Helper()
	d := &fakeDevice{t: t, expires: 299, password: "s3cret"}
	srv := httptest.NewTLSServer(d)
	t.Cleanup(srv.Close)
	return d, srv
}

func fingerprintOf(srv *httptest.Server) string {
	sum := sha256.Sum256(srv.Certificate().Raw)
	return formatFingerprint(sum[:])
}

func TestLoginOnceAndUseTheToken(t *testing.T) {
	d, srv := newFake(t)
	c, err := New(srv.URL, WithPassword("s3cret"), WithFingerprint(fingerprintOf(srv)))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for range 3 {
		st, err := c.SystemStatus(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if st.Manufacturing.Serial != "1100000001" || st.Static.CPUCount != 1 || !st.HasCapability("mobile") || st.HasCapability("gps") {
			t.Errorf("status = %+v", st)
		}
		if !strings.Contains(string(st.Raw), `"hwinfo"`) {
			t.Errorf("Raw = %s", st.Raw)
		}
	}
	if d.logins.Load() != 1 {
		t.Errorf("logged in %d times, want once", d.logins.Load())
	}
}

func TestRenewsBeforeTheTokenExpires(t *testing.T) {
	d, srv := newFake(t)
	d.expires = 20 // inside renewBefore: every call logs in again
	c, _ := New(srv.URL, WithPassword("s3cret"), WithFingerprint(fingerprintOf(srv)))
	for range 2 {
		if _, err := c.NTPClient(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if d.logins.Load() != 2 {
		t.Errorf("logged in %d times, want 2", d.logins.Load())
	}
}

func TestLogsInAgainAfterAnEarly401(t *testing.T) {
	d, srv := newFake(t)
	c, _ := New(srv.URL, WithPassword("s3cret"), WithFingerprint(fingerprintOf(srv)))
	if _, err := c.Login(context.Background()); err != nil {
		t.Fatal(err)
	}
	d.reject.Store(1) // the device rebooted and forgot the session
	if _, err := c.NTPClient(context.Background()); err != nil {
		t.Fatal(err)
	}
	if d.logins.Load() != 2 {
		t.Errorf("logged in %d times, want 2", d.logins.Load())
	}
}

func TestWrongPassword(t *testing.T) {
	_, srv := newFake(t)
	c, _ := New(srv.URL, WithPassword("wrong"), WithFingerprint(fingerprintOf(srv)))
	_, err := c.SystemStatus(context.Background())
	if !errors.Is(err, ErrUnauthorized) || !strings.Contains(err.Error(), "(code 120)") {
		t.Fatalf("err = %v", err)
	}
}

func TestTwoFactorIsReported(t *testing.T) {
	d, srv := newFake(t)
	d.twoFA = true
	c, _ := New(srv.URL, WithPassword("s3cret"), WithFingerprint(fingerprintOf(srv)))
	if _, err := c.Login(context.Background()); !errors.Is(err, ErrTwoFactorRequired) {
		t.Fatalf("err = %v", err)
	}
}

func TestCertificateChecks(t *testing.T) {
	_, srv := newFake(t)
	ctx := context.Background()

	// Without a fingerprint the self-signed certificate fails, with a hint.
	c, _ := New(srv.URL, WithPassword("s3cret"))
	if _, err := c.Info(ctx); err == nil || !strings.Contains(err.Error(), "WithFingerprint") {
		t.Errorf("unpinned: err = %v", err)
	}

	// A wrong fingerprint is refused.
	wrong := formatFingerprint(make([]byte, 32))
	c, _ = New(srv.URL, WithPassword("s3cret"), WithFingerprint(wrong))
	_, err := c.Info(ctx)
	if fe, ok := errors.AsType[*FingerprintError](err); !ok || fe.Got != fingerprintOf(srv) {
		t.Errorf("wrong pin: err = %v", err)
	}

	// Trust on first use pins what it saw.
	c, _ = New(srv.URL, WithPassword("s3cret"), WithTrustOnFirstUse())
	if c.Fingerprint() != "" {
		t.Error("a fingerprint before the first connection")
	}
	if _, err := c.Info(ctx); err != nil {
		t.Fatal(err)
	}
	if c.Fingerprint() != fingerprintOf(srv) {
		t.Errorf("Fingerprint() = %s, want %s", c.Fingerprint(), fingerprintOf(srv))
	}

	got, err := FetchFingerprint(ctx, srv.URL)
	if err != nil || got != fingerprintOf(srv) {
		t.Errorf("FetchFingerprint = %s, %v", got, err)
	}
}

// An http:// address must not cost the password: the client finds the device's redirect
// to HTTPS with a request that needs no login, and logs in over HTTPS.
func TestFollowsTheRedirectToHTTPSBeforeItLogsIn(t *testing.T) {
	_, tlsSrv := newFake(t)
	for _, code := range []int{http.StatusMovedPermanently, http.StatusTemporaryRedirect} {
		var mu sync.Mutex
		var overHTTP []string
		plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			mu.Lock()
			overHTTP = append(overHTTP, r.Method+" "+r.URL.Path+" "+string(b))
			mu.Unlock()
			http.Redirect(w, r, tlsSrv.URL+r.URL.Path, code)
		}))
		c, err := New(plain.URL, WithPassword("s3cret"), WithTrustOnFirstUse())
		if err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if _, err := c.NTPClient(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
		plain.Close()
		// Only the question that needs no login went over HTTP; after it the client
		// asks HTTPS directly.
		if want := []string{"GET /api/unauthorized/status "}; !slices.Equal(overHTTP, want) {
			t.Errorf("redirect %d: over HTTP went %q, want %q", code, overHTTP, want)
		}
	}
}

// A device that answers over HTTP only gets no login, unless that was allowed.
func TestNoLoginOverPlainHTTP(t *testing.T) {
	d := &fakeDevice{t: t, expires: 299, password: "s3cret"}
	var logins atomic.Int32
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/login" {
			logins.Add(1)
		}
		d.ServeHTTP(w, r)
	}))
	defer plain.Close()

	c, err := New(plain.URL, WithPassword("s3cret"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.NTPClient(context.Background()); !errors.Is(err, ErrPlainHTTP) {
		t.Errorf("err = %v, want ErrPlainHTTP", err)
	}
	if _, err := c.Login(context.Background()); !errors.Is(err, ErrPlainHTTP) {
		t.Errorf("Login: err = %v, want ErrPlainHTTP", err)
	}
	if logins.Load() != 0 {
		t.Errorf("the password went over HTTP %d times", logins.Load())
	}
	// What needs no login is answered over HTTP as before.
	if info, err := c.Info(context.Background()); err != nil || info.DeviceName != "RUT204" {
		t.Errorf("Info = %+v, %v", info, err)
	}

	allowed, err := New(plain.URL, WithPassword("s3cret"), WithInsecureHTTP())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := allowed.NTPClient(context.Background()); err != nil {
		t.Errorf("with WithInsecureHTTP: %v", err)
	}
	if logins.Load() != 1 {
		t.Errorf("logged in %d times, want once", logins.Load())
	}
}

// An address nothing answers at gives the connection's error, not ErrPlainHTTP.
func TestUnreachablePlainHTTPAddress(t *testing.T) {
	gone := httptest.NewServer(http.NotFoundHandler())
	url := gone.URL
	gone.Close()
	c, err := New(url, WithPassword("s3cret"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.NTPClient(context.Background()); err == nil || errors.Is(err, ErrPlainHTTP) || !strings.Contains(err.Error(), "cannot reach the device") {
		t.Errorf("err = %v, want the connection's error", err)
	}
}

type wrappedTransport struct{ http.RoundTripper }

// A program may have replaced http.DefaultTransport, for tracing for example.
func TestNewWhenTheDefaultTransportWasReplaced(t *testing.T) {
	old := http.DefaultTransport
	http.DefaultTransport = wrappedTransport{old}
	defer func() { http.DefaultTransport = old }()

	_, srv := newFake(t)
	c, err := New(srv.URL, WithPassword("s3cret"), WithFingerprint(fingerprintOf(srv)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.NTPClient(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestSetNTPClientSendsOnlyTheSetOptions(t *testing.T) {
	_, srv := newFake(t)
	c, _ := New(srv.URL, WithPassword("s3cret"), WithFingerprint(fingerprintOf(srv)))
	out, err := c.SetNTPClient(context.Background(), &NTPClient{ID: "ignored", Enabled: Bool(true), Interval: "3600"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Interval != "3600" {
		t.Errorf("out = %+v", out)
	}
}

func TestMissingFeatureIsNotFound(t *testing.T) {
	_, srv := newFake(t)
	c, _ := New(srv.URL, WithPassword("s3cret"), WithFingerprint(fingerprintOf(srv)))
	if _, err := c.Modems(context.Background()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestUploadPackage(t *testing.T) {
	d, srv := newFake(t)
	d.handler = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/api/package_manager/actions/upload_package" {
			return false
		}
		f, hdr, err := r.FormFile("file")
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(f)
		if hdr.Filename != "pkg.tar.gz" || string(b) != "archive" {
			t.Errorf("file %q = %q", hdr.Filename, b)
		}
		_, _ = io.WriteString(w, `{"success":true,"data":[{"package":"my-config","name":"My config","code":0,"verified":false}]}`)
		return true
	}
	c, _ := New(srv.URL, WithPassword("s3cret"), WithFingerprint(fingerprintOf(srv)))
	pkgs, err := c.UploadPackage(context.Background(), "pkg.tar.gz", strings.NewReader("archive"))
	if err != nil || len(pkgs) != 1 || pkgs[0].Package != "my-config" {
		t.Fatalf("pkgs %+v, err %v", pkgs, err)
	}
}

func TestInfoNeedsNoLogin(t *testing.T) {
	d, srv := newFake(t)
	c, _ := New(srv.URL, WithFingerprint(fingerprintOf(srv)))
	info, err := c.Info(context.Background())
	if err != nil || info.DeviceModel != "RUT204" || d.logins.Load() != 0 {
		t.Fatalf("info %+v, err %v, logins %d", info, err, d.logins.Load())
	}
}

func TestAddresses(t *testing.T) {
	cases := map[string]string{
		"192.168.1.1":           "https://192.168.1.1/api",
		"router.lan:8443":       "https://router.lan:8443/api",
		"http://192.168.1.1":    "http://192.168.1.1/api",
		"https://192.168.1.1/x": "https://192.168.1.1/api",
	}
	for in, want := range cases {
		if got, err := baseURL(in); err != nil || got != want {
			t.Errorf("baseURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "ftp://x", "https://"} {
		if _, err := baseURL(bad); err == nil {
			t.Errorf("baseURL(%q) accepted", bad)
		}
	}
	if _, err := New("x", WithFingerprint("not hex")); err == nil {
		t.Error("a malformed fingerprint was accepted")
	}
	if _, err := New("x", WithHTTPClient(http.DefaultClient), WithTrustOnFirstUse()); err == nil {
		t.Error("WithHTTPClient with a certificate option was accepted")
	}
	if fp, err := parseFingerprint("sha256=" + strings.Repeat("ab", 32)); err != nil || len(fp) != 32 {
		t.Errorf("parseFingerprint with prefix: %v", err)
	}
}

func init() {
	// Keep the renewal test independent of the margin's production value.
	renewBefore = 30 * time.Second
}

func TestSingleEntrySectionsUseTheirID(t *testing.T) {
	d, srv := newFake(t)
	d.handler = func(w http.ResponseWriter, r *http.Request) bool {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/access_control/ssh/config":
			_, _ = io.WriteString(w, `{"success":true,"data":[{"id":"cfg01","enabled":"1","port":"22"}]}`)
		case "PUT /api/access_control/ssh/config/cfg01":
			b, _ := io.ReadAll(r.Body)
			if string(b) != `{"data":{"enabled":"0"}}` {
				t.Errorf("body = %s", b)
			}
			_, _ = io.WriteString(w, `{"success":true,"data":{"id":"cfg01","enabled":"0","port":"22"}}`)
		case "GET /api/rms/status":
			_, _ = io.WriteString(w, `{"success":true,"data":{"status":"enabled","connection_state":"Not connected","error":1,"error_code":"3","error_text":"Unauthorized","serial_nbr":"1100000001"}}`)
		default:
			return false
		}
		return true
	}
	c, _ := New(srv.URL, WithPassword("s3cret"), WithFingerprint(fingerprintOf(srv)))
	out, err := c.SetSSHAccess(context.Background(), &SSHAccess{Enabled: Bool(false)})
	if err != nil || out.Enabled != "0" {
		t.Fatalf("out %+v, err %v", out, err)
	}
	st, err := c.RMSStatus(context.Background())
	if err != nil || st.ErrorCode != 3 || st.Serial != "1100000001" {
		t.Fatalf("status %+v, err %v", st, err)
	}
}
