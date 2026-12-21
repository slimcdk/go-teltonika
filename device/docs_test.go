//go:build docs

package device

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The docs test checks the package against Teltonika's device API documents, one
// OpenAPI document per firmware version. Every request in deviceCalls must be in each
// document, with the fields it sends, and every field that the package's types send
// or read must be in the request or answer the document describes. Endpoints that
// depend on the hardware may be missing from a document (a device without that
// hardware answers 404), but where a document has them, they must match.
//
// It checks the documents device-docs.lock names, the newest of each firmware line,
// and oldestDocuments; TELTONIKA_DEVICE_DOCS adds more by file name, separated by
// commas. It downloads them, so it runs only with the docs build tag:
//
//	go test -tags docs ./device/

// oldestDocuments are documents of older firmware the package supports: the newest
// RutOS 7.24, from which everything matches, and the newest RutOS 7.18, from which
// every endpoint and every option the package sends is there.
var oldestDocuments = []string{"7.24.12_v1.16.10.json", "7.18.3_v1.10.1.json"}

// readSince names fields the package reads that older firmware does not send, with the
// first RutOS version that does. On older firmware the field stays empty.
var readSince = map[string]string{
	"src": "7.24", // Package.Source
}

// hardwareDependent are the methods whose endpoints only devices with the hardware
// have: a CAN port, a modem, Wi-Fi.
var hardwareDependent = []string{"CANGateway", "CANGateways", "SetCANGateway", "Modems", "UnlockSIM", "WirelessRadios", "SetWirelessRadio"}

const documentsURL = "https://developers.teltonika-networks.com/docs/"

func TestAgainstTeltonikasDocuments(t *testing.T) {
	calls := recordDeviceCalls(t)
	for _, name := range documentsToCheck(t) {
		t.Run(name, func(t *testing.T) {
			doc := fetchDocument(t, name)
			for _, c := range calls {
				checkCall(t, doc, c)
			}
		})
	}
}

// recordedCall is a method's call with the requests it made.
type recordedCall struct {
	method string
	reqs   []recordedRequest
}

type recordedRequest struct {
	method, path string
	fields       []string // the body's fields: under "data" when wrapped, or the form's parts
	wrapped      bool
	form         bool
}

func recordDeviceCalls(t *testing.T) []recordedCall {
	t.Helper()
	rec, client := newRecordingDevice(t)
	calls := []recordedCall{{method: "Login", reqs: []recordedRequest{{method: "POST", path: "/login", fields: []string{"password", "username"}}}}}
	for _, dc := range deviceCalls {
		if err := dc.call(context.Background(), client()); err != nil {
			t.Fatalf("%s: %v", dc.method, err)
		}
		rc := recordedCall{method: dc.method}
		for _, d := range rec.take() {
			rc.reqs = append(rc.reqs, parseDescription(t, d))
		}
		calls = append(calls, rc)
	}
	return calls
}

// parseDescription reads back what describeRequest wrote.
func parseDescription(t *testing.T, d string) recordedRequest {
	t.Helper()
	parts := strings.SplitN(d, " ", 3)
	r := recordedRequest{method: parts[0], path: parts[1]}
	if len(parts) < 3 {
		return r
	}
	if form, ok := strings.CutPrefix(parts[2], "form:"); ok {
		r.form, r.fields = true, strings.Split(form, ",")
		return r
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal([]byte(parts[2]), &body); err != nil {
		t.Fatalf("body of %s: %v", d, err)
	}
	if data, ok := body["data"]; ok && len(body) == 1 {
		var inner map[string]json.RawMessage
		if json.Unmarshal(data, &inner) == nil {
			body, r.wrapped = inner, true
		}
	}
	for k := range body {
		r.fields = append(r.fields, k)
	}
	sort.Strings(r.fields)
	return r
}

func documentsToCheck(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile("../device-docs.lock")
	if err != nil {
		t.Fatal(err)
	}
	var lock struct {
		Lines []struct{ File string } `json:"lines"`
	}
	if err := json.Unmarshal(b, &lock); err != nil {
		t.Fatal(err)
	}
	names := slices.Clone(oldestDocuments)
	for _, l := range lock.Lines {
		names = append(names, l.File)
	}
	for _, n := range strings.Split(os.Getenv("TELTONIKA_DEVICE_DOCS"), ",") {
		if n = strings.TrimSpace(n); n != "" {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	return slices.Compact(names)
}

// document is a device API document, decoded far enough to walk its paths and schemas.
type document struct {
	firmware string // such as "7.27.2", from the document's file name
	root     map[string]any
	paths    map[string]any
}

func fetchDocument(t *testing.T, name string) *document {
	t.Helper()
	client := &http.Client{Timeout: 2 * time.Minute}
	var body []byte
	var err error
	for attempt := range 3 {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * 5 * time.Second)
		}
		var resp *http.Response
		resp, err = client.Get(documentsURL + name)
		if err != nil {
			continue
		}
		body, err = io.ReadAll(io.LimitReader(resp.Body, 64<<20))
		_ = resp.Body.Close()
		if err == nil && resp.StatusCode != http.StatusOK {
			err = fmt.Errorf("GET %s: %s", name, resp.Status)
		}
		if err == nil {
			break
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(body, &root); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	paths, _ := root["paths"].(map[string]any)
	if len(paths) == 0 {
		t.Fatalf("%s has no paths", name)
	}
	firmware, _, _ := strings.Cut(name, "_")
	return &document{firmware: firmware, root: root, paths: paths}
}

// operation finds the document's operation for a request's method and concrete path.
// A path parameter matches any segment; the template with the most literal segments
// wins.
func (d *document) operation(method, path string) (map[string]any, string) {
	segs := strings.Split(strings.Trim(path, "/"), "/")
	best, bestLiteral := "", -1
	for tmpl := range d.paths {
		ts := strings.Split(strings.Trim(tmpl, "/"), "/")
		if len(ts) != len(segs) {
			continue
		}
		literal, ok := 0, true
		for i, s := range ts {
			switch {
			case strings.HasPrefix(s, "{") && strings.HasSuffix(s, "}"):
			case s == segs[i]:
				literal++
			default:
				ok = false
			}
			if !ok {
				break
			}
		}
		if ok && literal > bestLiteral {
			best, bestLiteral = tmpl, literal
		}
	}
	if best == "" {
		return nil, ""
	}
	item, _ := d.paths[best].(map[string]any)
	op, _ := item[strings.ToLower(method)].(map[string]any)
	return op, best
}

// resolve follows local references, such as "#/components/schemas/x".
func (d *document) resolve(v any) map[string]any {
	m, _ := v.(map[string]any)
	for range 20 {
		ref, ok := m["$ref"].(string)
		if !ok {
			return m
		}
		var cur any = d.root
		for _, p := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
			next, _ := cur.(map[string]any)
			cur = next[strings.ReplaceAll(strings.ReplaceAll(p, "~1", "/"), "~0", "~")]
		}
		m, _ = cur.(map[string]any)
	}
	return m
}

// properties returns the properties of a schema, through allOf, oneOf and anyOf, and
// of the entries of an array.
func (d *document) properties(schema any) map[string]any {
	props := map[string]any{}
	var walk func(v any, depth int)
	walk = func(v any, depth int) {
		s := d.resolve(v)
		if s == nil || depth > 10 {
			return
		}
		for _, k := range []string{"allOf", "oneOf", "anyOf"} {
			list, _ := s[k].([]any)
			for _, x := range list {
				walk(x, depth+1)
			}
		}
		if items, ok := s["items"]; ok {
			walk(items, depth+1)
		}
		ps, _ := s["properties"].(map[string]any)
		for k, p := range ps {
			props[k] = p
		}
	}
	walk(schema, 0)
	return props
}

// jsonSchema returns the JSON schema of a request body or of an operation's answer.
func (d *document) jsonSchema(v any) any {
	content, _ := d.resolve(v)["content"].(map[string]any)
	for mt, c := range content {
		if strings.HasPrefix(mt, "application/json") || strings.HasPrefix(mt, "multipart/") {
			return d.resolve(c)["schema"]
		}
	}
	return nil
}

// dataProperties returns the properties of a body's or answer's "data", or of the
// body itself when it has no "data".
func (d *document) dataProperties(schema any) map[string]any {
	props := d.properties(schema)
	if data, ok := props["data"]; ok {
		return d.properties(data)
	}
	return props
}

func checkCall(t *testing.T, d *document, c recordedCall) {
	t.Helper()
	optional := slices.Contains(hardwareDependent, c.method)
	sends, reads := methodTypes(c.method)
	for _, r := range c.reqs {
		op, tmpl := d.operation(r.method, r.path)
		if op == nil {
			if optional {
				t.Logf("%s: %s %s is not in this document (it depends on the hardware)", c.method, r.method, r.path)
				continue
			}
			t.Errorf("%s: %s %s is not in the document", c.method, r.method, r.path)
			continue
		}
		where := fmt.Sprintf("%s: %s %s", c.method, r.method, tmpl)
		if len(r.fields) > 0 || (sends != nil && r.method != http.MethodGet) {
			var props map[string]any
			if rb, ok := op["requestBody"]; ok {
				props = d.dataProperties(d.jsonSchema(rb))
			}
			fields := slices.Clone(r.fields)
			if sends != nil && r.method != http.MethodGet {
				fields = append(fields, jsonNames(sends, "id")...)
			}
			sort.Strings(fields)
			for _, f := range slices.Compact(fields) {
				if _, ok := props[f]; !ok {
					t.Errorf("%s sends %q, which the document's request has no field for", where, f)
				}
			}
		}
		if reads != nil {
			resp, _ := op["responses"].(map[string]any)
			props := d.dataProperties(d.jsonSchema(resp["200"]))
			checkReads(t, d, where, reads, props)
		}
	}
}

// methodTypes returns the struct a method sends as its options, and the struct it
// reads from the answer, either nil when there is none.
func methodTypes(name string) (sends, reads reflect.Type) {
	m, ok := reflect.TypeFor[*Client]().MethodByName(name)
	if !ok {
		return nil, nil
	}
	for i := 1; i < m.Type.NumIn(); i++ {
		if st := structOf(m.Type.In(i)); st != nil && m.Type.In(i).Kind() == reflect.Pointer {
			sends = st
		}
	}
	if m.Type.NumOut() > 1 {
		reads = structOf(m.Type.Out(0))
	}
	return sends, reads
}

func structOf(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice {
		t = t.Elem()
	}
	if t.Kind() == reflect.Struct {
		return t
	}
	return nil
}

// jsonNames lists the JSON names of a struct's fields, skipping those in skip.
func jsonNames(st reflect.Type, skip ...string) []string {
	var names []string
	for f := range st.Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if !f.IsExported() || name == "-" || name == "" || slices.Contains(skip, name) {
			continue
		}
		names = append(names, name)
	}
	return names
}

// checkReads checks that the answer has every field the struct reads, and the fields
// of its nested structs.
func checkReads(t *testing.T, d *document, where string, st reflect.Type, props map[string]any) {
	t.Helper()
	for f := range st.Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if !f.IsExported() || name == "-" || name == "" {
			continue
		}
		p, ok := props[name]
		if !ok {
			if since, known := readSince[name]; known && versionBefore(d.firmware, since) {
				t.Logf("%s reads %q (%s.%s), which RutOS sends from %s on", where, name, st.Name(), f.Name, since)
				continue
			}
			t.Errorf("%s reads %q (%s.%s), which the document's answer has no field for", where, name, st.Name(), f.Name)
			continue
		}
		if nested := structOf(f.Type); nested != nil && nested.PkgPath() == st.PkgPath() {
			checkReads(t, d, where, nested, d.properties(p))
		}
	}
}

// versionBefore reports whether firmware version a, such as "7.18.3", is older than b,
// such as "7.24", comparing the numbers b has.
func versionBefore(a, b string) bool {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i, bn := range bs {
		if i >= len(as) {
			return true
		}
		x, errX := strconv.Atoi(strings.SplitN(as[i], "-", 2)[0])
		y, errY := strconv.Atoi(bn)
		if errX != nil || errY != nil || x == y {
			continue
		}
		return x < y
	}
	return false
}
