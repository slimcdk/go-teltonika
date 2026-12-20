package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// deviceDocsIndex lists the device API documents Teltonika publishes, per device family
// and firmware version.
const deviceDocsIndex = "https://developers.teltonika-networks.com/docs/available-docs.json"

// DeviceDocsLock records the newest device API document of each firmware line, so a new
// firmware with a new API shows as a change. The package device is written against
// these documents.
type DeviceDocsLock struct {
	Lines []DeviceDocsLine `json:"lines"`
}

type DeviceDocsLine struct {
	// Line names the devices and firmware, such as "router 7".
	Line     string `json:"line"`
	Firmware string `json:"firmware"`
	File     string `json:"file"`
	SHA256   string `json:"sha256"`
	Paths    int    `json:"paths"`
}

type deviceFamily struct {
	FamilyName string `json:"familyName"`
	Type       string `json:"type"`
	Devices    []struct {
		DeviceName string `json:"deviceName"`
		Versions   map[string][]struct {
			Name string `json:"name"`
		} `json:"versions"`
	} `json:"devices"`
}

func updateDeviceDocs(path string) error {
	client := &http.Client{Timeout: 2 * time.Minute}
	get := func(u string) ([]byte, error) {
		resp, err := client.Get(u)
		if err != nil {
			return nil, err
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("GET %s: %s", u, resp.Status)
		}
		return io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	}
	b, err := get(deviceDocsIndex)
	if err != nil {
		return err
	}
	var families []deviceFamily
	if err := json.Unmarshal(b, &families); err != nil {
		return fmt.Errorf("read %s: %w", deviceDocsIndex, err)
	}
	type newest struct{ firmware, file string }
	lines := map[string]newest{}
	for _, f := range families {
		for _, d := range f.Devices {
			for fw, docs := range d.Versions {
				for _, doc := range docs {
					line := f.Type + " " + strings.SplitN(fw, ".", 2)[0]
					if cur, ok := lines[line]; !ok || versionLess(cur.firmware, fw) {
						lines[line] = newest{fw, doc.Name}
					}
				}
			}
		}
	}
	names := make([]string, 0, len(lines))
	for n := range lines {
		names = append(names, n)
	}
	sort.Strings(names)
	var lock DeviceDocsLock
	for _, n := range names {
		l := lines[n]
		doc, err := get("https://developers.teltonika-networks.com/docs/" + l.file)
		if err != nil {
			return err
		}
		var spec struct {
			Paths map[string]json.RawMessage `json:"paths"`
		}
		if err := json.Unmarshal(doc, &spec); err != nil {
			return fmt.Errorf("read %s: %w", l.file, err)
		}
		sum := sha256.Sum256(doc)
		lock.Lines = append(lock.Lines, DeviceDocsLine{Line: n, Firmware: l.firmware, File: l.file, SHA256: hex.EncodeToString(sum[:]), Paths: len(spec.Paths)})
	}
	out, err := json.MarshalIndent(lock, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(out, '\n'), 0o644)
}

// versionLess compares firmware versions such as "7.24.12" and "7.27.1" by their
// numbers.
func versionLess(a, b string) bool {
	as, bs := strings.FieldsFunc(a, isSep), strings.FieldsFunc(b, isSep)
	for i := 0; i < len(as) && i < len(bs); i++ {
		x, errX := strconv.Atoi(as[i])
		y, errY := strconv.Atoi(bs[i])
		if errX != nil || errY != nil {
			if as[i] != bs[i] {
				return as[i] < bs[i]
			}
			continue
		}
		if x != y {
			return x < y
		}
	}
	return len(as) < len(bs)
}

func isSep(r rune) bool { return r == '.' || r == '-' || r == '_' }
