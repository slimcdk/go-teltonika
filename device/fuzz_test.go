package device

import (
	"bytes"
	"testing"
)

// FuzzParseFingerprint checks that any text either parses to a SHA-256 sum or fails,
// and that a sum survives formatting and parsing.
func FuzzParseFingerprint(f *testing.F) {
	for _, s := range []string{
		"", "AB:CD", "sha256=" + string(bytes.Repeat([]byte("ab"), 32)),
		"SHA256 Fingerprint=" + formatFingerprint(bytes.Repeat([]byte{0xef}, 32)),
		formatFingerprint(make([]byte, 32)),
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		b, err := parseFingerprint(s)
		if err == nil && b != nil && len(b) != 32 {
			t.Fatalf("parseFingerprint(%q) = %d bytes", s, len(b))
		}
		if err == nil && b != nil {
			again, err := parseFingerprint(formatFingerprint(b))
			if err != nil || !bytes.Equal(again, b) {
				t.Fatalf("%q does not survive formatting: %x, %v", s, again, err)
			}
		}
	})
}
