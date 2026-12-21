package rms_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slimcdk/go-teltonika/rms"
)

// fastRetries keeps the tests quick.
var fastRetries = rms.RetryPolicy{MaxRetries: 2, MinWait: time.Millisecond, MaxWait: 50 * time.Millisecond}

func newTestClient(t *testing.T, h http.HandlerFunc, opts ...rms.Option) *rms.Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return rms.New("test-token", append([]rms.Option{rms.WithBaseURL(srv.URL), rms.WithRetryPolicy(fastRetries)}, opts...)...)
}

func writeJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func TestRequestCarriesTokenUserAgentAndAccept(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Errorf("Authorization = %q", got)
		}
		if got := r.Header.Get("Accept"); got != "application/json" {
			t.Errorf("Accept = %q", got)
		}
		if got := r.Header.Get("User-Agent"); !strings.HasPrefix(got, "go-teltonika/") {
			t.Errorf("User-Agent = %q", got)
		}
		if r.Method != http.MethodGet || r.URL.Path != "/devices/7" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		writeJSON(w, 200, `{"success":true,"data":{"id":7,"serial":"1100000001","model":"RUT204"}}`)
	})
	d, err := c.Devices.Get(context.Background(), 7, nil)
	if err != nil {
		t.Fatal(err)
	}
	if d.ID != 7 || d.Serial != "1100000001" || d.Model != "RUT204" {
		t.Errorf("device = %+v", d)
	}
	if !strings.Contains(string(d.Raw), `"serial":"1100000001"`) {
		t.Errorf("Raw = %s", d.Raw)
	}
}

func TestTokenFuncIsAskedForEveryRequest(t *testing.T) {
	var n atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer fresh-"+strconv.Itoa(int(n.Load())) {
			t.Errorf("Authorization = %q", got)
		}
		writeJSON(w, 200, `{"success":true,"data":[]}`)
	}, rms.WithTokenFunc(func(context.Context) (string, error) {
		return "fresh-" + strconv.Itoa(int(n.Add(1))), nil
	}))
	for range 2 {
		if _, err := c.Tags.List(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
	}
	if n.Load() != 2 {
		t.Errorf("token func called %d times, want 2", n.Load())
	}
}

func TestErrorsMatchTheirClass(t *testing.T) {
	cases := []struct {
		status int
		body   string
		is     error
		isNot  error
		text   string
	}{
		{401, `{"success":false,"errors":[{"code":"UNAUTHORIZED","message":"Unauthorized."}]}`, rms.ErrUnauthorized, rms.ErrNotFound, "401 Unauthorized: Unauthorized. (UNAUTHORIZED)"},
		{403, `{"success":false,"errors":[{"code":"FORBIDDEN","message":"No."}]}`, rms.ErrForbidden, rms.ErrUnauthorized, "403"},
		// RMS answers 422 with NOT_FOUND for an unknown device ID.
		{422, `{"success":false,"errors":[{"code":"NOT_FOUND","source":"id","message":"Not found"}]}`, rms.ErrNotFound, rms.ErrInvalid, "id: Not found (NOT_FOUND)"},
		{422, `{"success":false,"errors":[{"code":"INVALID_DATE_FORMAT","source":"start_date","message":"Bad date."}]}`, rms.ErrInvalid, rms.ErrNotFound, "start_date: Bad date."},
		{409, `{"success":false,"errors":[]}`, rms.ErrConflict, rms.ErrInvalid, "409 Conflict"},
		{500, `<html>oops</html>`, nil, rms.ErrUnavailable, "<html>oops</html>"},
		// success false with 200 is an error too.
		{200, `{"success":false,"errors":[{"code":"X","message":"no"}]}`, nil, rms.ErrNotFound, "no (X)"},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprint(tc.status, tc.text), func(t *testing.T) {
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { writeJSON(w, tc.status, tc.body) })
			_, err := c.Devices.Get(context.Background(), 1, nil)
			var e *rms.Error
			if !errors.As(err, &e) {
				t.Fatalf("err = %v, want *rms.Error", err)
			}
			if e.StatusCode != tc.status {
				t.Errorf("StatusCode = %d", e.StatusCode)
			}
			if tc.is != nil && !errors.Is(err, tc.is) {
				t.Errorf("errors.Is(%v, %v) = false", err, tc.is)
			}
			if errors.Is(err, tc.isNot) {
				t.Errorf("errors.Is(%v, %v) = true", err, tc.isNot)
			}
			if !strings.Contains(err.Error(), tc.text) {
				t.Errorf("Error() = %q, want it to contain %q", err.Error(), tc.text)
			}
			if !strings.Contains(err.Error(), "GET /devices/1") {
				t.Errorf("Error() = %q, want the request", err.Error())
			}
		})
	}
}

func TestRetriesTooManyRequestsWhateverTheMethod(t *testing.T) {
	var calls atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			writeJSON(w, 429, `{"success":false,"errors":[{"code":"TOO_MANY_REQUESTS","message":"slow down"}]}`)
			return
		}
		writeJSON(w, 200, `{"success":true,"meta":{"channel":"private-abc"}}`)
	})
	var resp rms.Response
	job, err := c.Devices.ExecuteCommand(context.Background(), 1, &rms.DevicesExecuteCommandRequest{Command: "uptime"}, rms.WithResponse(&resp))
	if err != nil {
		t.Fatal(err)
	}
	if job.Channel != "private-abc" || calls.Load() != 2 || resp.Attempts != 2 || resp.StatusCode != http.StatusOK {
		t.Errorf("channel %q, calls %d, attempts %d, status %d", job.Channel, calls.Load(), resp.Attempts, resp.StatusCode)
	}
}

func TestServerErrorsAreRetriedOnlyForIdempotentMethods(t *testing.T) {
	var calls atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		writeJSON(w, 503, `{"success":false,"errors":[]}`)
	})
	_, err := c.Devices.ExecuteAction(context.Background(), &rms.DevicesExecuteActionRequest{Action: "reboot", DeviceID: []int64{1}})
	if !errors.Is(err, rms.ErrUnavailable) || calls.Load() != 1 {
		t.Fatalf("POST: err %v after %d calls, want one call", err, calls.Load())
	}
	calls.Store(0)
	_, err = c.Devices.List(context.Background(), nil)
	if !errors.Is(err, rms.ErrUnavailable) || calls.Load() != 1+int32(fastRetries.MaxRetries) {
		t.Fatalf("GET: err %v after %d calls, want %d", err, calls.Load(), 1+fastRetries.MaxRetries)
	}
}

func TestLongRetryAfterIsNotWaitedFor(t *testing.T) {
	var calls atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "3600")
		w.Header().Set("X-RateLimit-Limit", "100000")
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset", "1800000000")
		writeJSON(w, 429, `{"success":false,"errors":[{"code":"TOO_MANY_REQUESTS","message":"quota"}]}`)
	})
	_, err := c.Devices.List(context.Background(), nil)
	var e *rms.Error
	if !errors.As(err, &e) || !errors.Is(err, rms.ErrRateLimited) {
		t.Fatalf("err = %v", err)
	}
	if calls.Load() != 1 || e.RetryAfter != time.Hour || e.RateLimit == nil || e.RateLimit.Remaining != 0 {
		t.Errorf("calls %d, RetryAfter %s, RateLimit %+v", calls.Load(), e.RetryAfter, e.RateLimit)
	}
	rl, ok := c.RateLimit()
	if !ok || rl.Limit != 100000 || rl.Reset.Unix() != 1800000000 {
		t.Errorf("RateLimit() = %+v, %v", rl, ok)
	}
}

func TestLenientDecodingOfMistypedFields(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		// Numbers as text, text as a number, null, and a field the document lacks.
		writeJSON(w, 200, `{"success":true,"data":{"id":"42","company_id":7,"serial":1100000001,"signal":"-71","status":null,"firmware_information":{"latest":{"version":"7.27.1"}}}}`)
	})
	d, err := c.Devices.Get(context.Background(), 42, nil)
	if err != nil {
		t.Fatal(err)
	}
	if d.ID != 42 || d.Serial != "1100000001" || d.Signal != -71 || d.Status != nil {
		t.Errorf("device = id %d serial %q signal %d status %v", d.ID, d.Serial, d.Signal, d.Status)
	}
	var extra struct {
		FirmwareInformation struct {
			Latest struct{ Version string } `json:"latest"`
		} `json:"firmware_information"`
	}
	if err := json.Unmarshal(d.Raw, &extra); err != nil || extra.FirmwareInformation.Latest.Version != "7.27.1" {
		t.Errorf("Raw lost an undocumented field: %v %+v", err, extra)
	}
}

func TestUnwrappedAnswer(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user" {
			t.Errorf("path = %s", r.URL.Path)
		}
		writeJSON(w, 200, `{"success":true,"id":5,"email":"someone@example.com","company":{"id":9,"name":"Example"},"role":{"id":1,"title":"Admin"}}`)
	})
	u, err := c.Users.Current(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if u.ID != 5 || u.Email != "someone@example.com" || u.Company == nil || u.Company.ID != 9 {
		t.Errorf("user = %+v", u)
	}
}

func TestPartialSuccessReturnsDataAndError(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 207, `{"success":false,"data":[{"id":1}],"errors":[{"code":"FAILED","source":"2","message":"Could not move."}]}`)
	})
	moved, err := c.Files.Move(context.Background(), &rms.FilesMoveRequest{})
	if !errors.Is(err, rms.ErrPartial) {
		t.Fatalf("err = %v, want ErrPartial", err)
	}
	if len(moved) != 1 {
		t.Errorf("result = %+v, want the moved entry", moved)
	}
}

func TestQueryParametersAndRequestOptions(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("limit") != "5" || q.Get("offset") != "10" || q.Get("ne:status") != "offline" || q.Get("q") != "boat" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
		if q.Get("fields_only") != "" || q.Has("model") {
			t.Errorf("zero values were sent: %s", r.URL.RawQuery)
		}
		if q.Get("custom") != "1" || q.Get("extra") != "x" {
			t.Errorf("Extra or WithQuery missing: %s", r.URL.RawQuery)
		}
		if r.Header.Get("X-Trace") != "abc" {
			t.Errorf("WithHeader missing")
		}
		writeJSON(w, 200, `{"success":true,"data":[{"id":1}],"meta":{"total":11}}`)
	})
	page, err := c.Devices.List(context.Background(), &rms.DevicesListParams{
		Limit: 5, Offset: 10, NotStatus: "offline", Q: "boat",
		Extra: map[string][]string{"extra": {"x"}},
	}, rms.WithQuery("custom", "1"), rms.WithHeader("X-Trace", "abc"))
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 11 || page.Offset != 10 || page.Limit != 5 || len(page.Items) != 1 || page.HasMore() {
		t.Errorf("page = %+v", page)
	}
}

func TestListAllWalksEveryPage(t *testing.T) {
	const total = 5
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		var items []string
		for i := offset; i < min(offset+limit, total); i++ {
			items = append(items, fmt.Sprintf(`{"id":%d}`, i+1))
		}
		writeJSON(w, 200, fmt.Sprintf(`{"success":true,"data":[%s],"meta":{"total":%d}}`, strings.Join(items, ","), total))
	})
	var ids []int64
	for d, err := range c.Devices.ListAll(context.Background(), &rms.DevicesListParams{Limit: 2}) {
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, d.ID)
	}
	if fmt.Sprint(ids) != "[1 2 3 4 5]" {
		t.Errorf("ids = %v", ids)
	}
	// Breaking out of the loop stops the walk.
	n := 0
	for range c.Devices.ListAll(context.Background(), &rms.DevicesListParams{Limit: 2}) {
		n++
		break
	}
	if n != 1 {
		t.Errorf("yielded %d after break", n)
	}
}

func TestListAllYieldsTheError(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 401, `{"success":false,"errors":[{"code":"UNAUTHORIZED","message":"no"}]}`)
	})
	var got error
	for _, err := range c.Tags.ListAll(context.Background(), nil) {
		got = err
	}
	if !errors.Is(got, rms.ErrUnauthorized) {
		t.Errorf("err = %v", got)
	}
}

func TestMultipartUpload(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/files" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatal(err)
		}
		if r.FormValue("type") != "device_task_manager_file" || r.FormValue("company_id") != "9" {
			t.Errorf("form = %v", r.MultipartForm.Value)
		}
		f, hdr, err := r.FormFile("file")
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(f)
		if hdr.Filename != "package.ipk" || string(b) != "payload" {
			t.Errorf("file %q = %q", hdr.Filename, b)
		}
		writeJSON(w, 200, `{"success":true,"meta":{"id":321}}`)
	})
	id, err := c.Files.Upload(context.Background(), &rms.FileUpload{
		Type: "device_task_manager_file", CompanyID: 9, File: strings.NewReader("payload"), FileName: "package.ipk",
	})
	if err != nil || id != 321 {
		t.Fatalf("id %d, err %v", id, err)
	}
}

func TestDownloadKeepsTheFileName(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/csv")
		w.Header().Set("Content-Disposition", `attachment; filename="devices.csv"`)
		_, _ = io.WriteString(w, "id,serial\n1,1100000001\n")
	})
	d, err := c.Devices.ExportCSV(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if d.FileName != "devices.csv" || d.ContentType != "text/csv" || !strings.HasPrefix(string(d.Data), "id,serial") {
		t.Errorf("download = %+v", d)
	}
}

func TestDoForUncoveredEndpoints(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodPost || r.URL.Path != "/new/thing" || r.URL.Query().Get("x") != "1" || string(b) != `{"a":1}` {
			t.Errorf("request = %s %s?%s %s", r.Method, r.URL.Path, r.URL.RawQuery, b)
		}
		writeJSON(w, 200, `{"success":true,"data":{"ok":"yes"},"meta":{"total":3,"other":true}}`)
	})
	var out struct{ OK string }
	meta, err := c.Do(context.Background(), http.MethodPost, "/new/thing", map[string][]string{"x": {"1"}}, map[string]int{"a": 1}, &out)
	if err != nil {
		t.Fatal(err)
	}
	if out.OK != "yes" || meta.Total != 3 || !strings.Contains(string(meta.Raw), "other") {
		t.Errorf("out %+v, meta %+v", out, meta)
	}
}

func TestTimeFormat(t *testing.T) {
	ts := time.Date(2026, 12, 20, 21, 55, 47, 0, time.UTC)
	if got := rms.FormatTime(ts.In(time.FixedZone("CET", 3600))); got != "2026-12-20 21:55:47" {
		t.Errorf("FormatTime = %q", got)
	}
	for _, s := range []string{"2026-12-20 21:55:47", "2026-12-20T21:55:47Z"} {
		got, err := rms.ParseTime(s)
		if err != nil || !got.Equal(ts) {
			t.Errorf("ParseTime(%q) = %v, %v", s, got, err)
		}
	}
	if _, err := rms.ParseTime("yesterday"); err == nil {
		t.Error("ParseTime accepted nonsense")
	}
}

func TestListAllCopesWithASmallerPageThanAskedFor(t *testing.T) {
	const total, maxPage = 5, 2
	var requests atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		var items []string
		for i := offset; i < min(offset+maxPage, total); i++ {
			items = append(items, fmt.Sprintf(`{"id":%d}`, i+1))
		}
		writeJSON(w, 200, fmt.Sprintf(`{"success":true,"data":[%s],"meta":{"total":%d}}`, strings.Join(items, ","), total))
	})
	n := 0
	for _, err := range c.Devices.ListAll(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		n++
	}
	if n != total || requests.Load() != 3 {
		t.Errorf("got %d entries in %d requests, want %d in 3", n, requests.Load(), total)
	}
}

func TestRunCommandReturnsTheOutputOrTheDevicesError(t *testing.T) {
	var calls atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/devices/7/command", "/devices/8/command":
			writeJSON(w, 200, `{"success":true,"meta":{"channel":"private-`+strings.Split(r.URL.Path, "/")[2]+`"}}`)
		case "/status/channel/private-7":
			calls.Add(1)
			writeJSON(w, 200, `{"success":true,"data":{"7":[{"status":"completed","type":"text","value":"up 2 days"}]}}`)
		case "/status/channel/private-8":
			writeJSON(w, 200, `{"success":true,"data":{"8":[{"status":"warning","type":"text","value":"Failed to find assigned broker.","errorcode":-91}]}}`)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	})
	out, err := c.Devices.RunCommand(context.Background(), 7, "uptime")
	if err != nil || out != "up 2 days" {
		t.Fatalf("out %q, err %v", out, err)
	}
	if _, err := c.Devices.RunCommand(context.Background(), 8, "uptime"); err == nil || !strings.Contains(err.Error(), "error code -91") {
		t.Fatalf("err = %v", err)
	}
}

func TestDeviceHelpers(t *testing.T) {
	online, never := int64(1), int64(0)
	d := rms.Device{Status: &online, LastConnectionAt: "2026-12-20 21:55:47"}
	if !d.Online() {
		t.Error("Online() = false")
	}
	if ts, ok := d.LastConnection(); !ok || ts.Hour() != 21 {
		t.Errorf("LastConnection() = %v, %v", ts, ok)
	}
	d = rms.Device{Status: &never}
	if d.Online() {
		t.Error("Online() = true for an offline device")
	}
	if _, ok := d.LastConnection(); ok {
		t.Error("LastConnection() for a device that never connected")
	}
}

func TestLoggerSeesNoSecrets(t *testing.T) {
	var buf strings.Builder
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, `{"success":true,"data":[]}`)
	}, rms.WithLogger(logger))
	if _, err := c.Tags.List(context.Background(), &rms.TagsListParams{Q: "secret-query"}); err != nil {
		t.Fatal(err)
	}
	logged := buf.String()
	if !strings.Contains(logged, "path=/tags") || !strings.Contains(logged, "status=200") {
		t.Errorf("log = %q", logged)
	}
	if strings.Contains(logged, "test-token") || strings.Contains(logged, "secret-query") {
		t.Errorf("the log holds a secret: %q", logged)
	}
}

// A request that never gets an answer fails with an error that holds its URL. The log
// must still not hold the query.
func TestLoggerSeesNoQueryWhenARequestFails(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close() // nothing answers there any more
	var buf strings.Builder
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	c := rms.New("test-token", rms.WithBaseURL(url), rms.WithLogger(logger), rms.WithRetryPolicy(rms.RetryPolicy{}))
	if _, err := c.Tags.List(context.Background(), &rms.TagsListParams{Q: "secret-query"}); err == nil {
		t.Fatal("the request did not fail")
	}
	logged := buf.String()
	if !strings.Contains(logged, "path=/tags") || !strings.Contains(logged, "error=") {
		t.Errorf("log = %q", logged)
	}
	if strings.Contains(logged, "test-token") || strings.Contains(logged, "secret-query") || strings.Contains(logged, "?") {
		t.Errorf("the log holds the query or the token: %q", logged)
	}
}

func TestWithHeaderReplacesTheClientsValue(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Values("Accept"); len(got) != 1 || got[0] != "text/csv" {
			t.Errorf("Accept = %q, want only the option's value", got)
		}
		if got := r.Header.Values("X-Trace"); len(got) != 2 {
			t.Errorf("X-Trace = %q, want both values", got)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Errorf("Authorization = %q", got)
		}
		writeJSON(w, 200, `{"success":true,"data":[]}`)
	})
	_, err := c.Tags.List(context.Background(), nil,
		rms.WithHeader("Accept", "text/csv"), rms.WithHeader("X-Trace", "a"), rms.WithHeader("X-Trace", "b"))
	if err != nil {
		t.Fatal(err)
	}
}

// A request type that was not filled in means no body, not the body "null".
func TestDoSendsNoBodyForANilPointer(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if b, _ := io.ReadAll(r.Body); len(b) != 0 || r.Header.Get("Content-Type") != "" {
			t.Errorf("body = %q (%s), want none", b, r.Header.Get("Content-Type"))
		}
		writeJSON(w, 200, `{"success":true}`)
	})
	var body *rms.NewTag
	if _, err := c.Do(context.Background(), http.MethodPost, "/tags", nil, body, nil); err != nil {
		t.Fatal(err)
	}
}
