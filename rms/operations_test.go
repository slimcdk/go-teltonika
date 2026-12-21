package rms_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/slimcdk/go-teltonika/rms"
)

// operation is a call of one RMS API operation and the request the OpenAPI document
// says it makes. operations_gen_test.go lists one for every operation the client
// generates a method for.
type operation struct {
	id     string     // the operation ID, or the method and path when it has none
	method string     // the HTTP method
	path   string     // the escaped path, with the call's arguments in it
	query  url.Values // the query the call sends
	body   string     // "json", "multipart", or "" for none
	answer string     // what the server answers; "" for a file
	call   func(ctx context.Context, c *rms.Client) error
}

func ptr[T any](v T) *T { return &v }

func unexpected(v any) error { return fmt.Errorf("unexpected result %+v", v) }

type recorded struct {
	method, path, contentType string
	query                     url.Values
	body                      []byte
}

// TestEveryOperation sends every generated method's call to a server that records the
// request and answers successfully, and compares the request with the document's.
func TestEveryOperation(t *testing.T) {
	if len(operations) < 200 {
		t.Fatalf("only %d operations", len(operations))
	}
	seen := map[string]bool{}
	for _, op := range operations {
		if seen[op.id] {
			t.Errorf("%s is listed twice", op.id)
		}
		seen[op.id] = true
		t.Run(op.id, func(t *testing.T) {
			t.Parallel()
			got := make(chan recorded, 1)
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				select {
				case got <- recorded{r.Method, r.URL.EscapedPath(), r.Header.Get("Content-Type"), r.URL.Query(), b}:
				default:
					t.Errorf("more than one request: %s %s", r.Method, r.URL)
				}
				if op.answer == "" {
					w.Header().Set("Content-Type", "application/octet-stream")
					w.Header().Set("Content-Disposition", `attachment; filename="f.bin"`)
					_, _ = io.WriteString(w, "file")
					return
				}
				writeJSON(w, http.StatusOK, op.answer)
			})
			if err := op.call(context.Background(), c); err != nil {
				t.Fatalf("call: %v", err)
			}
			var req recorded
			select {
			case req = <-got:
			case <-time.After(5 * time.Second):
				t.Fatal("no request")
			}
			if req.method != op.method || req.path != op.path {
				t.Errorf("request = %s %s, want %s %s", req.method, req.path, op.method, op.path)
			}
			if len(req.query) > 0 || len(op.query) > 0 {
				if !reflect.DeepEqual(req.query, op.query) {
					t.Errorf("query = %v, want %v", req.query, op.query)
				}
			}
			switch op.body {
			case "json":
				if !strings.HasPrefix(req.contentType, "application/json") || !json.Valid(req.body) {
					t.Errorf("body = %q (%s), want JSON", req.body, req.contentType)
				}
			case "multipart":
				if !strings.HasPrefix(req.contentType, "multipart/form-data") {
					t.Errorf("Content-Type = %q, want multipart/form-data", req.contentType)
				}
			default:
				if len(req.body) > 0 {
					t.Errorf("body = %q, want none", req.body)
				}
			}
		})
	}
}
