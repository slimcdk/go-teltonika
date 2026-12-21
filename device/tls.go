package device

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"
)

// FingerprintError says that the device presented another certificate than the pinned
// one: the device was reset, which makes a new certificate, or another machine answers
// at its address.
type FingerprintError struct {
	// Want is the pinned fingerprint, and Got the one the device presented.
	Want string
	Got  string
}

func (e *FingerprintError) Error() string {
	return fmt.Sprintf("device: the certificate's fingerprint is %s, not the pinned %s", e.Got, e.Want)
}

// pinner checks a connection's certificate against a pinned SHA-256 fingerprint, and
// pins the first one it sees when trusting on first use.
type pinner struct {
	mu   sync.Mutex
	sum  []byte
	tofu bool
}

func (p *pinner) verify(cs tls.ConnectionState) error {
	if len(cs.PeerCertificates) == 0 {
		return errors.New("device: the server presented no certificate")
	}
	got := sha256.Sum256(cs.PeerCertificates[0].Raw)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sum == nil {
		if !p.tofu {
			return errors.New("device: no fingerprint pinned")
		}
		p.sum = got[:]
		return nil
	}
	if !bytes.Equal(p.sum, got[:]) {
		return &FingerprintError{Want: formatFingerprint(p.sum), Got: formatFingerprint(got[:])}
	}
	return nil
}

func (p *pinner) fingerprint() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sum == nil {
		return ""
	}
	return formatFingerprint(p.sum)
}

// formatFingerprint writes a SHA-256 sum as OpenSSL does: upper-case hex pairs joined
// by colons.
func formatFingerprint(sum []byte) string {
	s := strings.ToUpper(hex.EncodeToString(sum))
	parts := make([]string, 0, len(s)/2)
	for i := 0; i < len(s); i += 2 {
		parts = append(parts, s[i:i+2])
	}
	return strings.Join(parts, ":")
}

func parseFingerprint(s string) ([]byte, error) {
	if s == "" {
		return nil, nil
	}
	clean := strings.NewReplacer(":", "", " ", "", "-", "").Replace(strings.TrimSpace(s))
	if strings.HasPrefix(strings.ToLower(clean), "sha256") {
		clean = clean[len("sha256"):]
		clean = strings.TrimLeft(clean, "=")
	}
	b, err := hex.DecodeString(clean)
	if err != nil || len(b) != sha256.Size {
		return nil, fmt.Errorf("device: %q is not a SHA-256 fingerprint", s)
	}
	return b, nil
}

// FetchFingerprint connects to the device at addr and returns the SHA-256 fingerprint
// of the certificate it presents, without trusting it. Compare it with the one the
// device's web interface shows, or that a technician read on site, before pinning it.
func FetchFingerprint(ctx context.Context, addr string) (string, error) {
	base, err := baseURL(addr)
	if err != nil {
		return "", err
	}
	host := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(base, "https://"), "http://"), "/api")
	if _, _, err := net.SplitHostPort(host); err != nil {
		host = net.JoinHostPort(host, "443")
	}
	d := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: 15 * time.Second},
		// Only to read the certificate; nothing is sent over the connection.
		Config: &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}, //nolint:gosec // reads the certificate to show its fingerprint
	}
	conn, err := d.DialContext(ctx, "tcp", host)
	if err != nil {
		return "", fmt.Errorf("device: connect to %s: %w", host, err)
	}
	defer func() { _ = conn.Close() }()
	certs := conn.(*tls.Conn).ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return "", errors.New("device: the server presented no certificate")
	}
	sum := sha256.Sum256(certs[0].Raw)
	return formatFingerprint(sum[:]), nil
}
