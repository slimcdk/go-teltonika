package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeRMS answers the few endpoints the commands under test call.
func fakeRMS(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"success":false,"errors":[{"code":"UNAUTHORIZED","message":"Unauthorized."}]}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /user":
			_, _ = io.WriteString(w, `{"success":true,"id":5,"email":"someone@example.com"}`)
		case "GET /devices":
			_, _ = io.WriteString(w, `{"success":true,"data":[{"id":1,"serial":"1100000001","undocumented":"kept"}],"meta":{"total":3}}`)
		case "POST /devices/1/command":
			b, _ := io.ReadAll(r.Body)
			if string(b) != `{"command":"uptime -p"}` {
				t.Errorf("body = %s", b)
			}
			_, _ = io.WriteString(w, `{"success":true,"meta":{"channel":"private-9"}}`)
		case "GET /status/channel/private-9":
			_, _ = io.WriteString(w, `{"success":true,"data":{"1":[{"status":"completed","type":"text","value":"up 3 days <1 user>"}]}}`)
		case "GET /files/7/download":
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", `attachment; filename="../outside.txt"`)
			_, _ = io.WriteString(w, "contents")
		case "POST /tags":
			b, _ := io.ReadAll(r.Body)
			if !json.Valid(b) || !strings.Contains(string(b), `"name":"x"`) {
				t.Errorf("body = %s", b)
			}
			_, _ = io.WriteString(w, `{"success":true}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func runCLI(t *testing.T, srv *httptest.Server, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	t.Setenv("TELTONIKA_RMS_TOKEN", "test-token")
	var out, errb bytes.Buffer
	code = run(append([]string{"--base-url", srv.URL}, args...), &out, &errb)
	return code, out.String(), errb.String()
}

func TestWhoami(t *testing.T) {
	code, out, errOut := runCLI(t, fakeRMS(t), "whoami")
	if code != 0 || !strings.Contains(out, `"email": "someone@example.com"`) {
		t.Fatalf("code %d, out %q, err %q", code, out, errOut)
	}
}

func TestDevicesListKeepsUndocumentedFieldsAndSaysWhenMoreExist(t *testing.T) {
	code, out, errOut := runCLI(t, fakeRMS(t), "devices", "list", "--compact")
	if code != 0 || strings.TrimSpace(out) != `[{"id":1,"serial":"1100000001","undocumented":"kept"}]` {
		t.Fatalf("code %d, out %q", code, out)
	}
	if !strings.Contains(errOut, "showing 1 of 3 devices") {
		t.Errorf("stderr = %q", errOut)
	}
}

func TestDevicesCommandWaits(t *testing.T) {
	code, out, errOut := runCLI(t, fakeRMS(t), "devices", "command", "1", "--wait", "--", "uptime", "-p")
	if code != 0 || !strings.Contains(out, "up 3 days <1 user>") { // and no \u003c
		t.Fatalf("code %d, out %q, err %q", code, out, errOut)
	}
}

func TestDevicesCommandPrintsTheChannelWithoutWait(t *testing.T) {
	code, out, errOut := runCLI(t, fakeRMS(t), "devices", "command", "1", "uptime -p", "--compact")
	if code != 0 || strings.TrimSpace(out) != `{"channel":"private-9"}` || !strings.Contains(errOut, "job wait private-9") {
		t.Fatalf("code %d, out %q, err %q", code, out, errOut)
	}
}

func TestAPISendsABody(t *testing.T) {
	code, out, errOut := runCLI(t, fakeRMS(t), "api", "/tags", "-d", `{"name":"x"}`)
	if code != 0 || strings.TrimSpace(out) != "null" {
		t.Fatalf("code %d, out %q, err %q", code, out, errOut)
	}
	code, _, errOut = runCLI(t, fakeRMS(t), "api", "/tags", "-d", `{broken`)
	if code != 1 || !strings.Contains(errOut, "not valid JSON") {
		t.Errorf("code %d, err %q", code, errOut)
	}
}

func TestErrorsGoToStderrWithStatusOne(t *testing.T) {
	srv := fakeRMS(t)
	var out, errb bytes.Buffer
	t.Setenv("TELTONIKA_RMS_TOKEN", "wrong")
	code := run([]string{"--base-url", srv.URL, "whoami"}, &out, &errb)
	if code != 1 || out.Len() != 0 || !strings.Contains(errb.String(), "401 Unauthorized") {
		t.Errorf("code %d, out %q, err %q", code, out.String(), errb.String())
	}
	t.Setenv("TELTONIKA_RMS_TOKEN", "")
	code = run([]string{"whoami"}, &out, &errb)
	if code != 1 || !strings.Contains(errb.String(), "no token") {
		t.Errorf("code %d, err %q", code, errb.String())
	}
}

func TestBadDeviceID(t *testing.T) {
	code, _, errOut := runCLI(t, fakeRMS(t), "devices", "get", "abc")
	if code != 1 || !strings.Contains(errOut, `"abc" is not a device ID`) {
		t.Errorf("code %d, err %q", code, errOut)
	}
}

func TestDeviceStatusWithTrustOnFirstUse(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/login":
			_, _ = io.WriteString(w, `{"success":true,"data":{"token":"t","expires":299}}`)
		case "/api/system/device/status":
			if r.Header.Get("Authorization") != "Bearer t" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = io.WriteString(w, `{"success":true,"data":{"mnfinfo":{"serial":"1100000001"},"static":{"fw_version":"RUTE_R_00.07.24.12"}}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	t.Setenv("TELTONIKA_DEVICE_PASSWORD", "pw")
	var out, errb bytes.Buffer
	code := run([]string{"device", "status", "-H", srv.URL, "--trust-on-first-use", "--compact"}, &out, &errb)
	if code != 0 || !strings.Contains(out.String(), `"serial":"1100000001"`) || !strings.Contains(errb.String(), "pass --fingerprint") {
		t.Fatalf("code %d, out %q, err %q", code, out.String(), errb.String())
	}
	out.Reset()
	if code := run([]string{"device", "fingerprint", "-H", srv.URL, "--compact"}, &out, &errb); code != 0 || !strings.Contains(out.String(), `"fingerprint":"`) {
		t.Fatalf("fingerprint: code %d, out %q", code, out.String())
	}
	if code := run([]string{"device", "status", "-H", srv.URL}, &out, &errb); code != 1 {
		t.Error("status without a certificate option succeeded")
	}
}

func TestDevicesAddUsesTheTokensCompanyAndThePasswordFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /user":
			_, _ = io.WriteString(w, `{"success":true,"id":5,"company":{"id":77}}`)
		case "POST /devices":
			b, _ := io.ReadAll(r.Body)
			want := `{"data":[{"company_id":77,"device_series":"rut","serial":"1100000001","mac":"00:11:22:33:44:55","imei":"","password_confirmation":"from-file","tag_id":[3,4]}]}`
			if string(b) != want {
				t.Errorf("body = %s\nwant   %s", b, want)
			}
			_, _ = io.WriteString(w, `{"success":true,"meta":{"channel":"private-add"}}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()
	pw := t.TempDir() + "/pw"
	if err := os.WriteFile(pw, []byte("from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runCLI(t, srv, "devices", "add", "--serial", "1100000001", "--mac", "00:11:22:33:44:55", "--tag", "3", "--tag", "4", "--password-file", pw, "--compact")
	if code != 0 || strings.TrimSpace(out) != `{"channel":"private-add"}` {
		t.Fatalf("code %d, out %q, err %q", code, out, errOut)
	}
}

// A device with HTTPS turned off is refused unless --insecure-http allows it.
func TestDeviceOverPlainHTTPNeedsTheFlag(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/login":
			_, _ = io.WriteString(w, `{"success":true,"data":{"token":"t","expires":299}}`)
		case "/api/unauthorized/status":
			_, _ = io.WriteString(w, `{"success":true,"data":{"device_name":"RUT204"}}`)
		case "/api/system/device/status":
			_, _ = io.WriteString(w, `{"success":true,"data":{"mnfinfo":{"serial":"1100000001"}}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	t.Setenv("TELTONIKA_DEVICE_PASSWORD", "pw")
	var out, errb bytes.Buffer
	if code := run([]string{"device", "status", "-H", srv.URL, "--trust-on-first-use"}, &out, &errb); code != 1 || !strings.Contains(errb.String(), "without encryption") {
		t.Errorf("without the flag: code %d, err %q", code, errb.String())
	}
	out.Reset()
	errb.Reset()
	if code := run([]string{"device", "status", "-H", srv.URL, "--insecure-http", "--compact"}, &out, &errb); code != 0 || !strings.Contains(out.String(), `"serial":"1100000001"`) {
		t.Errorf("with --insecure-http: code %d, out %q, err %q", code, out.String(), errb.String())
	}
}

// The name of a file in RMS is not a place to put it.
func TestFilesDownloadStaysInTheCurrentFolder(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "current")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(folder)
	code, _, errOut := runCLI(t, fakeRMS(t), "files", "download", "7")
	if code != 0 || strings.TrimSpace(errOut) != "wrote outside.txt (8 bytes)" {
		t.Fatalf("code %d, err %q", code, errOut)
	}
	if b, err := os.ReadFile("outside.txt"); err != nil || string(b) != "contents" {
		t.Errorf("%q, %v", b, err)
	}
	if _, err := os.Stat("../outside.txt"); !os.IsNotExist(err) {
		t.Errorf("the file is in the folder above: %v", err)
	}
}

// What went wrong with a package is in the answer, and the exit status tells that something did.
func TestDeviceUploadPackageFailsWithThePackage(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "package.tar.gz")
	if err := os.WriteFile(archive, []byte("archive"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		uploaded, installed string
		args                []string
		code                int
		out, errOut         string
	}{
		"uploaded":         {`[{"package":"tool","code":0}]`, "", nil, 0, `"package":"tool"`, ""},
		"refused":          {`[{"package":"tool","code":3}]`, "", nil, 1, `"code":3`, "the device did not take tool"},
		"refused, install": {`[{"package":"tool","code":3}]`, "", []string{"--install"}, 1, `"code":3`, "the device did not take tool"},
		"installed":        {`[{"package":"tool","code":0}]`, `{"package":"tool","type_str":"INSTALLED"}`, []string{"--install"}, 0, "INSTALLED", ""},
		"not installed":    {`[{"package":"tool","code":0}]`, `{"package":"tool","type_str":"ERRORED"}`, []string{"--install"}, 1, "ERRORED", "the device could not install tool"},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/api/login":
					_, _ = io.WriteString(w, `{"success":true,"data":{"token":"t","expires":299}}`)
				case "/api/package_manager/actions/upload_package":
					_, _ = io.WriteString(w, `{"success":true,"data":`+tc.uploaded+`}`)
				case "/api/package_manager/actions/install_package":
					_, _ = io.WriteString(w, `{"success":true,"data":`+tc.installed+`}`)
				default:
					t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
				}
			}))
			defer srv.Close()
			t.Setenv("TELTONIKA_DEVICE_PASSWORD", "secret")
			var out, errb bytes.Buffer
			args := append([]string{"device", "upload-package", archive, "--compact", "-H", srv.URL, "--trust-on-first-use"}, tc.args...)
			code := run(args, &out, &errb)
			if code != tc.code || !strings.Contains(out.String(), tc.out) || !strings.Contains(errb.String(), tc.errOut) {
				t.Errorf("code %d, out %q, err %q", code, out.String(), errb.String())
			}
		})
	}
}

func TestDeviceSaysWhenThereIsNoPassword(t *testing.T) {
	t.Setenv("TELTONIKA_DEVICE_PASSWORD", "")
	var out, errb bytes.Buffer
	code := run([]string{"device", "status", "-H", "192.0.2.1", "--trust-on-first-use"}, &out, &errb)
	if code != 1 || !strings.Contains(errb.String(), "no device password") {
		t.Errorf("code %d, err %q", code, errb.String())
	}
}

// Without the IDs, "job wait" would end with the devices that have reported so far.
func TestAStartedJobTellsWhichDevicesToWaitFor(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"success":true,"meta":{"channel":"private-9"}}`)
	}))
	defer srv.Close()
	for want, ids := range map[string][]string{
		"job wait private-9\n":                {"1"},
		"job wait private-9 --device 1,2,3\n": {"1", "2", "3"},
	} {
		code, _, errOut := runCLI(t, srv, append([]string{"devices", "reboot"}, ids...)...)
		if code != 0 || !strings.HasSuffix(errOut, want) {
			t.Errorf("%v: code %d, err %q", ids, code, errOut)
		}
	}
}
