// Command gen writes the RMS client's services and types from Teltonika's OpenAPI
// document of the RMS API.
//
// The document carries no license, so it is not part of the repository. Fetch it
// first, then generate:
//
//	go run ./internal/gen -fetch
//	go run ./internal/gen
//
// -fetch downloads the document to .cache/ and records its address, size and SHA-256
// in spec.lock; a plain run checks the cached document against spec.lock, so the
// generated code always matches the recorded document. -docs docs.lock records the
// developer pages the client follows, by the SHA-256 of their text, and -device-docs
// device-docs.lock the newest device API document of each firmware line.
//
// Paths are relative to the module root, wherever gen runs: go generate runs it in
// rms/, which it writes to.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// SpecURL is where Teltonika publishes the RMS API's OpenAPI document.
const SpecURL = "https://api.rms.teltonika-networks.com/openapi/compiled.yaml"

// Lock records the document the generated code was made from.
type Lock struct {
	URL          string `json:"url"`
	SHA256       string `json:"sha256"`
	Size         int64  `json:"size"`
	LastModified string `json:"lastModified,omitempty"`
	Title        string `json:"title"`
	Version      string `json:"version"`
	Operations   int    `json:"operations"`
}

func main() {
	var (
		fetch   = flag.Bool("fetch", false, "download the document and update the lock file")
		spec    = flag.String("spec", ".cache/rms-openapi.yaml", "path of the cached OpenAPI document")
		lock    = flag.String("lock", "spec.lock", "path of the lock file")
		out     = flag.String("out", "rms", "directory of the generated package")
		table   = flag.Bool("table", false, "print the operation table instead of generating")
		surface = flag.String("surface", "api-surface.txt", "path of the API surface listing (empty to skip)")
		docs    = flag.String("docs", "", "update this lock file of the developer pages' text, and do nothing else")
		devDocs = flag.String("device-docs", "", "update this lock file of the newest device API documents, and do nothing else")
	)
	flag.Parse()
	if err := chdirModuleRoot(); err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
	if *devDocs != "" {
		if err := updateDeviceDocs(*devDocs); err != nil {
			fmt.Fprintln(os.Stderr, "gen:", err)
			os.Exit(1)
		}
		return
	}
	if *docs != "" {
		if err := updateDocs(*docs); err != nil {
			fmt.Fprintln(os.Stderr, "gen:", err)
			os.Exit(1)
		}
		return
	}
	if err := run(*fetch, *spec, *lock, *out, *surface, *table); err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
}

func run(fetch bool, spec, lockPath, out, surfacePath string, table bool) error {
	if fetch {
		if err := download(spec, lockPath); err != nil {
			return err
		}
	}
	data, err := os.ReadFile(spec)
	if err != nil {
		return fmt.Errorf("%w (run with -fetch first)", err)
	}
	var lock Lock
	if b, err := os.ReadFile(lockPath); err == nil {
		if err := json.Unmarshal(b, &lock); err != nil {
			return fmt.Errorf("read %s: %w", lockPath, err)
		}
		if sum := sha256.Sum256(data); lock.SHA256 != "" && hex.EncodeToString(sum[:]) != lock.SHA256 {
			return fmt.Errorf("%s does not match %s: run with -fetch to take the new document", spec, lockPath)
		}
	}
	if err := checkDocument(data); err != nil {
		return err
	}
	doc, err := Load(spec)
	if err != nil {
		return err
	}
	api, err := NewBuilder(doc, rmsConfig()).Build()
	if err != nil {
		return err
	}
	for _, w := range api.Warnings {
		fmt.Fprintln(os.Stderr, "warning:", w)
	}
	if table {
		printTable(api)
		for _, d := range api.Duplicates {
			fmt.Fprintln(os.Stderr, "duplicate:", d)
		}
		return nil
	}
	if len(api.Duplicates) > 0 {
		return fmt.Errorf("%d methods share a name, first: %s", len(api.Duplicates), api.Duplicates[0])
	}
	if err := emit(api, out); err != nil {
		return err
	}
	if surfacePath != "" {
		if err := os.WriteFile(surfacePath, []byte(surface(doc)), 0o644); err != nil {
			return err
		}
	}
	if fetch {
		lock, err = readLock(lockPath)
		if err != nil {
			return err
		}
		lock.Title, lock.Version, lock.Operations = doc.Info.Title, doc.Info.Version, countOperations(doc)
		return writeLock(lockPath, lock)
	}
	return nil
}

func printTable(api *API) {
	for _, s := range api.Services {
		for _, m := range s.Methods {
			flags := ""
			if m.Paged {
				flags += " paged"
			}
			if m.Result.Job {
				flags += " job"
			}
			if m.Body != nil {
				if m.Body.Multipart {
					flags += " multipart:" + m.Body.Type.Name
				} else {
					flags += " body:" + m.Body.Type.Name
				}
			}
			fmt.Printf("%-24s %-28s %-6s %-58s %-34s %s:%s%s\n", s.Field, m.Name, m.HTTPMethod, m.Path, m.OperationID, m.Result.Kind, m.Result.Type, flags)
		}
	}
}

func countOperations(doc *Document) int {
	n := 0
	for _, item := range doc.Paths {
		n += len(item.operations())
	}
	return n
}

func download(spec, lockPath string) error {
	client := &http.Client{Timeout: 2 * time.Minute}
	resp, err := client.Get(SpecURL)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", SpecURL, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(spec), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(spec, data, 0o644); err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	lock := Lock{URL: SpecURL, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(data)), LastModified: resp.Header.Get("Last-Modified")}
	return writeLock(lockPath, keepRecordedTime(lockPath, lock))
}

// keepRecordedTime keeps the recorded Last-Modified while the document is the same.
// Teltonika's servers report different times for the same document, and the lock must
// change only when the document does.
func keepRecordedTime(lockPath string, l Lock) Lock {
	if old, err := readLock(lockPath); err == nil && old.SHA256 == l.SHA256 {
		l.LastModified = old.LastModified
	}
	return l
}

func readLock(path string) (Lock, error) {
	var l Lock
	b, err := os.ReadFile(path)
	if err != nil {
		return l, err
	}
	return l, json.Unmarshal(b, &l)
}

func writeLock(path string, l Lock) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	if err := enc.Encode(l); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

// surface lists the API as facts only, one line per operation, parameter and field,
// so a change in Teltonika's document shows as a readable diff without copying the
// document's text.
func surface(doc *Document) string {
	var b strings.Builder
	b.WriteString("# The RMS API's operations, parameters and fields, as the recorded OpenAPI\n")
	b.WriteString("# document lists them. Written by internal/gen; do not edit.\n")
	for _, line := range surfaceLines(doc) {
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String()
}

// chdirModuleRoot changes to the module root, so that paths mean the same from any
// directory of the module.
func chdirModuleRoot() error {
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	root, err := moduleRoot(dir)
	if err != nil {
		return err
	}
	return os.Chdir(root)
}

// moduleRoot returns the nearest directory at or above dir that holds go.mod.
func moduleRoot(dir string) (string, error) {
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no go.mod in %s or above", dir)
		}
		dir = parent
	}
}
