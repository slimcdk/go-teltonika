package device

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/slimcdk/go-teltonika/internal/lenient"
	"github.com/slimcdk/go-teltonika/internal/transport"
)

// DefaultUsername is the administrator account of a RutOS device.
const DefaultUsername = "admin"

// Client talks to the web API of one device. Create one with New. A Client is safe for
// concurrent use; its goroutines share one login.
type Client struct {
	hc        *http.Client
	username  string
	password  string
	userAgent string
	pin       *pinner
	plainHTTP bool // log in over HTTP without encryption too

	mu      sync.Mutex // guards base, token and expires
	base    string     // such as "https://192.168.1.1/api"
	token   string
	expires time.Time

	loginMu sync.Mutex // one login at a time
}

type config struct {
	username, password string
	fingerprint        string
	tofu               bool
	rootCAs            *x509.CertPool
	hc                 *http.Client
	timeout            time.Duration
	userAgent          string
	plainHTTP          bool
}

// Option configures a Client.
type Option func(*config) error

// WithCredentials sets the account the client logs in with.
func WithCredentials(username, password string) Option {
	return func(c *config) error {
		c.username, c.password = username, password
		return nil
	}
}

// WithPassword sets the password of the admin account, which the client logs in with.
func WithPassword(password string) Option {
	return WithCredentials(DefaultUsername, password)
}

// WithFingerprint makes the client accept exactly the certificate with this SHA-256
// fingerprint, as hex with or without colons, such as Fingerprint returns. It replaces
// certificate verification, since a device's own certificate is self-signed.
func WithFingerprint(sha256 string) Option {
	return func(c *config) error {
		if _, err := parseFingerprint(sha256); err != nil {
			return err
		}
		c.fingerprint = sha256
		return nil
	}
}

// WithTrustOnFirstUse makes the client accept the certificate the device presents on
// the first connection and pin it for the client's life. Store Client.Fingerprint
// afterwards and pass it to WithFingerprint the next time.
func WithTrustOnFirstUse() Option {
	return func(c *config) error {
		c.tofu = true
		return nil
	}
}

// WithRootCAs verifies the device's certificate against these authorities and its host
// name, for a device that has a certificate from a real authority.
func WithRootCAs(pool *x509.CertPool) Option {
	return func(c *config) error {
		c.rootCAs = pool
		return nil
	}
}

// WithHTTPClient sets the HTTP client requests go through. It cannot be combined with
// WithFingerprint, WithTrustOnFirstUse or WithRootCAs: certificates are then the HTTP
// client's business.
func WithHTTPClient(hc *http.Client) Option {
	return func(c *config) error {
		c.hc = hc
		return nil
	}
}

// WithInsecureHTTP lets the client log in over HTTP without encryption, for a device
// whose web server has HTTPS turned off. Anyone on the network between the client and
// the device can then read the password and the session's token.
//
// Without it the client logs in over HTTPS only. Given an http:// address, it first
// asks the device for something that needs no login, follows the device's redirect to
// HTTPS, and logs in there; a device that does not redirect gets no login, and the
// call fails with ErrPlainHTTP.
func WithInsecureHTTP() Option {
	return func(c *config) error {
		c.plainHTTP = true
		return nil
	}
}

// WithTimeout bounds each request. The default is two minutes, enough for a package
// upload over a slow link.
func WithTimeout(d time.Duration) Option {
	return func(c *config) error {
		c.timeout = d
		return nil
	}
}

// WithUserAgent sets the User-Agent header.
func WithUserAgent(userAgent string) Option {
	return func(c *config) error {
		c.userAgent = userAgent
		return nil
	}
}

// New returns a client for the device at addr: an IP address or host name, optionally
// with a port or a scheme, such as "192.168.1.1", "router.lan:8443" or
// "http://192.168.1.1". Without a scheme the client uses HTTPS. A device that redirects
// HTTP to HTTPS is followed, before the client logs in, and the client keeps using
// HTTPS. The password is never sent over HTTP without encryption, unless
// WithInsecureHTTP allows it.
//
// A device's certificate is self-signed, so pass WithFingerprint or
// WithTrustOnFirstUse, or WithRootCAs for a certificate from an authority. Without
// any of them the system's authorities verify the certificate, which fails for the
// factory certificate.
func New(addr string, opts ...Option) (*Client, error) {
	var cfg config
	cfg.username = DefaultUsername
	cfg.timeout = 2 * time.Minute
	cfg.userAgent = "go-teltonika/device"
	for _, o := range opts {
		if err := o(&cfg); err != nil {
			return nil, err
		}
	}
	base, err := baseURL(addr)
	if err != nil {
		return nil, err
	}
	c := &Client{base: base, username: cfg.username, password: cfg.password, userAgent: cfg.userAgent, plainHTTP: cfg.plainHTTP}
	certOpts := cfg.fingerprint != "" || cfg.tofu || cfg.rootCAs != nil
	if cfg.hc != nil {
		if certOpts {
			return nil, errors.New("device: WithHTTPClient cannot be combined with certificate options")
		}
		c.hc = cfg.hc
		return c, nil
	}
	tlsConf := &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: cfg.rootCAs}
	if cfg.fingerprint != "" || cfg.tofu {
		fp, _ := parseFingerprint(cfg.fingerprint)
		c.pin = &pinner{sum: fp, tofu: cfg.tofu}
		// Pinning replaces the verification of chain and host name, which a
		// self-signed certificate cannot pass.
		tlsConf.InsecureSkipVerify = true //nolint:gosec // VerifyConnection checks the pinned fingerprint instead
		tlsConf.VerifyConnection = c.pin.verify
	}
	tr := newTransport()
	tr.TLSClientConfig = tlsConf
	c.hc = &http.Client{Transport: tr, Timeout: cfg.timeout}
	return c, nil
}

// newTransport returns a transport with the standard library's defaults. A program may
// have replaced http.DefaultTransport with something that is not an *http.Transport,
// such as a tracing wrapper, which cannot be cloned.
func newTransport() *http.Transport {
	if t, ok := http.DefaultTransport.(*http.Transport); ok {
		return t.Clone()
	}
	return &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
}

func baseURL(addr string) (string, error) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return "", errors.New("device: no address")
	}
	if !strings.Contains(addr, "://") {
		addr = "https://" + addr
	}
	u, err := url.Parse(addr)
	if err != nil {
		return "", fmt.Errorf("device: address %q: %w", addr, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("device: address %q: scheme must be http or https", addr)
	}
	if u.Host == "" {
		return "", fmt.Errorf("device: address %q has no host", addr)
	}
	return u.Scheme + "://" + u.Host + "/api", nil
}

// Fingerprint returns the SHA-256 fingerprint of the certificate the client pinned,
// with WithFingerprint or on first use, and "" before that.
func (c *Client) Fingerprint() string {
	if c.pin == nil {
		return ""
	}
	return c.pin.fingerprint()
}

// Session is a login.
type Session struct {
	// Username and Group are the account the session belongs to and its group,
	// such as "admin".
	Username string
	Group    string
	// Token is what the client sends with each request.
	Token string
	// Expires is when the device ends the session unless the client logs in again.
	Expires time.Time
}

// renewBefore makes the client log in again this long before a token expires.
var renewBefore = 30 * time.Second

// Login logs in and keeps the token for the requests that follow. Calls log in by
// themselves when needed, so Login is only needed to check the credentials.
func (c *Client) Login(ctx context.Context) (*Session, error) {
	c.loginMu.Lock()
	defer c.loginMu.Unlock()
	return c.login(ctx)
}

func (c *Client) login(ctx context.Context) (*Session, error) {
	if err := c.encrypted(ctx); err != nil {
		return nil, err
	}
	var data struct {
		Username string `json:"username"`
		Group    string `json:"group"`
		Token    string `json:"token"`
		Expires  int64  `json:"expires"`
		TwoFA    bool   `json:"2fa_login"`
	}
	body := map[string]string{"username": c.username, "password": c.password}
	if err := c.call(ctx, http.MethodPost, "/login", body, &data, false); err != nil {
		return nil, err
	}
	if data.TwoFA {
		return nil, ErrTwoFactorRequired
	}
	if data.Token == "" {
		return nil, errors.New("device: login answered without a token")
	}
	s := &Session{Username: data.Username, Group: data.Group, Token: data.Token, Expires: time.Now().Add(time.Duration(data.Expires) * time.Second)}
	c.mu.Lock()
	c.token, c.expires = s.Token, s.Expires
	c.mu.Unlock()
	return s, nil
}

// encrypted makes sure that the login which follows goes over HTTPS, unless plain HTTP
// was allowed. Given an http:// address, it asks the device for something that needs
// no login, so that a redirect to HTTPS is found before the password is sent.
func (c *Client) encrypted(ctx context.Context) error {
	if c.plainHTTP || c.scheme() == "https" {
		return nil
	}
	var info Info
	err := c.call(ctx, http.MethodGet, "/unauthorized/status", nil, &info, false)
	if c.scheme() == "https" {
		return nil
	}
	if _, answered := errors.AsType[*Error](err); err != nil && !answered {
		// The device was not reached, or its HTTPS certificate was refused.
		return err
	}
	return ErrPlainHTTP
}

func (c *Client) scheme() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	s, _, _ := strings.Cut(c.base, "://")
	return s
}

// Logout ends the session on the device.
func (c *Client) Logout(ctx context.Context) error {
	c.mu.Lock()
	had := c.token != ""
	c.mu.Unlock()
	if !had {
		return nil
	}
	err := c.call(ctx, http.MethodPost, "/logout", nil, nil, true)
	c.forget()
	return err
}

func (c *Client) forget() {
	c.mu.Lock()
	c.token, c.expires = "", time.Time{}
	c.mu.Unlock()
}

// bearer returns a valid token, logging in when there is none or it is about to expire.
func (c *Client) bearer(ctx context.Context) (string, error) {
	c.mu.Lock()
	tok, exp := c.token, c.expires
	c.mu.Unlock()
	if tok != "" && time.Until(exp) > renewBefore {
		return tok, nil
	}
	c.loginMu.Lock()
	defer c.loginMu.Unlock()
	// Another goroutine may have logged in while this one waited.
	c.mu.Lock()
	tok, exp = c.token, c.expires
	c.mu.Unlock()
	if tok != "" && time.Until(exp) > renewBefore {
		return tok, nil
	}
	s, err := c.login(ctx)
	if err != nil {
		return "", err
	}
	return s.Token, nil
}

// Do sends a request to an endpoint this package has no method for. path is relative
// to /api, such as "/system/device/status". A body other than nil is sent as JSON as
// it is; most endpoints that change something take it wrapped as {"data": …}, which
// Data does. The answer's "data" is decoded into out when out is not nil.
func (c *Client) Do(ctx context.Context, method, path string, body, out any) error {
	return c.call(ctx, method, path, body, out, true)
}

// Data wraps v as {"data": v}, the body most RutOS endpoints take.
func Data(v any) any {
	return struct {
		Data any `json:"data"`
	}{v}
}

func (c *Client) call(ctx context.Context, method, path string, body, out any, auth bool) error {
	b, err := transport.JSON(body)
	if err != nil {
		return err
	}
	return c.send(ctx, method, path, b, out, auth)
}

func (c *Client) send(ctx context.Context, method, path string, body *transport.Body, out any, auth bool) error {
	for attempt := 0; ; attempt++ {
		h := http.Header{}
		h.Set("Accept", "application/json")
		if c.userAgent != "" {
			h.Set("User-Agent", c.userAgent)
		}
		if auth {
			tok, err := c.bearer(ctx)
			if err != nil {
				return err
			}
			h.Set("Authorization", "Bearer "+tok)
		}
		c.mu.Lock()
		base := c.base
		c.mu.Unlock()
		resp, err := transport.Send(ctx, c.hc, method, base+"/"+strings.TrimLeft(path, "/"), h, body)
		if err != nil {
			return c.wrapTransportError(method, path, err)
		}
		c.followRedirect(resp)
		if auth && resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			// The token ended early, for example because the device rebooted: log in
			// again once.
			c.forget()
			continue
		}
		env, decErr := transport.Decode[ErrorDetail](resp.Body)
		if resp.StatusCode >= 300 || (env != nil && env.Success != nil && !*env.Success) {
			e := &Error{Method: method, Path: path, StatusCode: resp.StatusCode}
			if env != nil {
				e.Errors = env.Errors
			}
			if len(e.Errors) == 0 {
				e.Body = transport.Snippet(resp.Body)
			}
			return e
		}
		if decErr != nil {
			return fmt.Errorf("device: %s %s: %w", method, path, decErr)
		}
		if out != nil && transport.Present(env.Data) {
			if err := lenient.Unmarshal(env.Data, out); err != nil {
				return fmt.Errorf("device: %s %s: decode data: %w", method, path, err)
			}
		}
		return nil
	}
}

// followRedirect keeps the scheme and host that answered, so a device that redirects
// HTTP to HTTPS is asked over HTTPS from then on.
func (c *Client) followRedirect(resp *transport.Response) {
	if resp.URL == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	cur, err := url.Parse(c.base)
	if err != nil || (cur.Scheme == resp.URL.Scheme && cur.Host == resp.URL.Host) {
		return
	}
	c.base = resp.URL.Scheme + "://" + resp.URL.Host + "/api"
}

func (c *Client) wrapTransportError(method, path string, err error) error {
	if _, ok := errors.AsType[*FingerprintError](err); ok {
		return err
	}
	var unknown x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	var hostErr x509.HostnameError
	if errors.As(err, &unknown) || errors.As(err, &invalid) || errors.As(err, &hostErr) {
		return fmt.Errorf("device: %s %s: %w (a device's own certificate is self-signed: use WithFingerprint or WithTrustOnFirstUse)", method, path, err)
	}
	if _, ok := errors.AsType[*net.OpError](err); ok {
		return fmt.Errorf("device: %s %s: cannot reach the device: %w", method, path, err)
	}
	return fmt.Errorf("device: %s %s: %w", method, path, err)
}

// decodeData decodes raw JSON leniently, for answers this package reads itself.
func decodeData(raw json.RawMessage, out any) error {
	return lenient.Unmarshal(raw, out)
}
