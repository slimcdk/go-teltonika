package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

// docPages are the RMS developer pages whose rules the client depends on: how to
// authenticate, the scopes, the rate limit and the Status API.
var docPages = []string{
	"https://developers.rms.teltonika-networks.com/pages/getting-started.html",
	"https://developers.rms.teltonika-networks.com/pages/authentication.html",
	"https://developers.rms.teltonika-networks.com/pages/using-oauth.html",
	"https://developers.rms.teltonika-networks.com/pages/scopes.html",
	"https://developers.rms.teltonika-networks.com/pages/web-api.html",
	"https://developers.rms.teltonika-networks.com/pages/status-api.html",
}

// DocLock records the visible text of each page by its SHA-256 and length, so a
// change shows in a diff without copying Teltonika's text into the repository.
type DocLock struct {
	Pages []DocPage `json:"pages"`
}

type DocPage struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Chars  int    `json:"chars"`
}

var (
	invisible = regexp.MustCompile(`(?is)<(script|style|noscript|template|svg|head)\b[^>]*>.*?</(script|style|noscript|template|svg|head)>`)
	tags      = regexp.MustCompile(`(?s)<[^>]+>`)
	spaces    = regexp.MustCompile(`\s+`)
)

// visibleText reduces an HTML page to its words, so markup and asset hashes that
// change with every build of the site do not count as changes.
func visibleText(page string) string {
	t := invisible.ReplaceAllString(page, " ")
	t = tags.ReplaceAllString(t, " ")
	t = html.UnescapeString(t)
	return strings.TrimSpace(spaces.ReplaceAllString(t, " "))
}

func updateDocs(path string) error {
	client := &http.Client{Timeout: time.Minute}
	var lock DocLock
	for _, u := range docPages {
		resp, err := client.Get(u)
		if err != nil {
			return err
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		_ = resp.Body.Close()
		if err != nil {
			return err
		}
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("GET %s: %s", u, resp.Status)
		}
		text := visibleText(string(b))
		sum := sha256.Sum256([]byte(text))
		lock.Pages = append(lock.Pages, DocPage{URL: u, SHA256: hex.EncodeToString(sum[:]), Chars: len([]rune(text))})
	}
	b, err := json.MarshalIndent(lock, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}
