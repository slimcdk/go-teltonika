package device

import (
	"context"
	"fmt"
	"net/http"
)

// RMSStatus is the state of a device's connection to RMS, as the device sees it.
type RMSStatus struct {
	// Status says whether the RMS service runs.
	Status string `json:"status"`
	// ConnectionState describes the connection, such as whether it is connected.
	ConnectionState string `json:"connection_state"`
	// Error is non-zero when the last connection attempt failed; ErrorCode and
	// ErrorText say why.
	Error     int    `json:"error"`
	ErrorCode int    `json:"error_code"`
	ErrorText string `json:"error_text"`
	// NextTry is when the device tries again, as the device reports it.
	NextTry int64 `json:"next_try"`
	// Serial is the serial number the device presents to RMS.
	Serial string `json:"serial_nbr"`
	// LANMAC is the MAC address the device presents to RMS.
	LANMAC string `json:"lan_mac"`
}

// RMSStatus reads the state of the device's connection to RMS: whether it is
// connected and, if not, why.
func (c *Client) RMSStatus(ctx context.Context) (*RMSStatus, error) {
	var out RMSStatus
	if err := c.Do(ctx, http.MethodGet, "/rms/status", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RMSConfig is the device's RMS connection setting. Empty options are not sent by
// SetRMSConfig.
type RMSConfig struct {
	// ID is the entry's ID in its configuration section. The Set method finds it on
	// the device, and ignores this one.
	ID string `json:"id,omitempty"`
	// Enable is "1" to stay connected to RMS, "2" to connect only when an action
	// waits, and "0" for off.
	Enable string `json:"enable,omitempty"`
	// Remote and Port name the RMS server, for a self-hosted one.
	Remote string `json:"remote,omitempty"`
	Port   string `json:"port,omitempty"`
}

// RMSConfig reads the device's RMS connection setting.
func (c *Client) RMSConfig(ctx context.Context) (*RMSConfig, error) {
	return first[RMSConfig](ctx, c, "rms")
}

// SetRMSConfig changes the RMS connection options that cfg sets.
func (c *Client) SetRMSConfig(ctx context.Context, cfg *RMSConfig) (*RMSConfig, error) {
	cur, err := c.RMSConfig(ctx)
	if err != nil {
		return nil, err
	}
	in := *cfg
	in.ID = ""
	var out RMSConfig
	if err := c.SetConfig(ctx, "rms", cur.ID, &in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ConnectRMS makes the device connect to RMS now, instead of at its next try.
func (c *Client) ConnectRMS(ctx context.Context) error {
	return c.Do(ctx, http.MethodPost, "/rms/actions/connect", nil, nil)
}

// SSHAccess is the device's SSH server setting. Empty options are not sent by
// SetSSHAccess.
type SSHAccess struct {
	// ID is the entry's ID in its configuration section. The Set method finds it on
	// the device, and ignores this one.
	ID string `json:"id,omitempty"`
	// Enabled turns SSH on the LAN on ("1") or off ("0").
	Enabled string `json:"enabled,omitempty"`
	// WANAccess allows SSH from remote networks.
	WANAccess string `json:"wan_access,omitempty"`
	// Port is the SSH port on the LAN, and WANPort the one remote networks use.
	Port    string `json:"port,omitempty"`
	WANPort string `json:"wan_port,omitempty"`
	// KeyAuth is "0" for passwords only, "1" for keys and passwords, "2" for keys only.
	KeyAuth string `json:"enable_key_ssh,omitempty"`
	// Keys holds public keys for key-based logins.
	Keys string `json:"ssh_keys,omitempty"`
}

// SSHAccess reads the device's SSH server setting.
func (c *Client) SSHAccess(ctx context.Context) (*SSHAccess, error) {
	return first[SSHAccess](ctx, c, "access_control/ssh")
}

// SetSSHAccess changes the SSH options that cfg sets. Turning SSH off ends the SSH
// access of everyone, this client's API access excepted.
func (c *Client) SetSSHAccess(ctx context.Context, cfg *SSHAccess) (*SSHAccess, error) {
	cur, err := c.SSHAccess(ctx)
	if err != nil {
		return nil, err
	}
	in := *cfg
	in.ID = ""
	var out SSHAccess
	if err := c.SetConfig(ctx, "access_control/ssh", cur.ID, &in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// WebUIAccess is the device's web server setting, which this API runs on too. Empty
// options are not sent by SetWebUIAccess.
type WebUIAccess struct {
	// ID is the entry's ID in its configuration section. The Set method finds it on
	// the device, and ignores this one.
	ID string `json:"id,omitempty"`
	// EnableHTTP and EnableHTTPS allow the web interface from the LAN.
	EnableHTTP  string `json:"enable_http,omitempty"`
	EnableHTTPS string `json:"enable_https,omitempty"`
	// RedirectHTTPS sends HTTP visitors to HTTPS.
	RedirectHTTPS string `json:"redirect_https,omitempty"`
	// HTTPWANAccess and HTTPSWANAccess allow the web interface from remote networks.
	HTTPWANAccess  string `json:"http_wan_access,omitempty"`
	HTTPSWANAccess string `json:"https_wan_access,omitempty"`
}

// WebUIAccess reads the device's web server setting.
func (c *Client) WebUIAccess(ctx context.Context) (*WebUIAccess, error) {
	return first[WebUIAccess](ctx, c, "access_control/webui")
}

// SetWebUIAccess changes the web server options that cfg sets. Turning HTTPS off on
// the LAN also ends this API on the LAN; RMS reaches the device regardless.
func (c *Client) SetWebUIAccess(ctx context.Context, cfg *WebUIAccess) (*WebUIAccess, error) {
	cur, err := c.WebUIAccess(ctx)
	if err != nil {
		return nil, err
	}
	in := *cfg
	in.ID = ""
	var out WebUIAccess
	if err := c.SetConfig(ctx, "access_control/webui", cur.ID, &in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// WirelessRadio is the setting of a Wi-Fi radio, such as "radio0". Empty options are
// not sent by SetWirelessRadio.
type WirelessRadio struct {
	// ID names the radio, such as "radio0". SetWirelessRadio takes it as an argument
	// and ignores this one.
	ID string `json:"id,omitempty"`
	// Enabled turns the radio on ("1") or off ("0").
	Enabled string `json:"enabled,omitempty"`
	// Channel is a channel number, or "auto".
	Channel string `json:"channel,omitempty"`
	// Country is a two-letter ISO 3166 code; it decides the channels and the power
	// the radio may use.
	Country string `json:"country,omitempty"`
	// Mode is the protocol, such as "n" or "ac".
	Mode string `json:"hwmode,omitempty"`
}

// WirelessRadios lists the device's Wi-Fi radios. A device without Wi-Fi answers with
// an error that matches ErrNotFound.
func (c *Client) WirelessRadios(ctx context.Context) ([]WirelessRadio, error) {
	var out []WirelessRadio
	if err := c.Config(ctx, "wireless/devices", "", &out); err != nil {
		return nil, err
	}
	return out, nil
}

// SetWirelessRadio changes a Wi-Fi radio's options that cfg sets, such as
// &WirelessRadio{Enabled: Bool(false)} to switch it off.
func (c *Client) SetWirelessRadio(ctx context.Context, id string, cfg *WirelessRadio) (*WirelessRadio, error) {
	in := *cfg
	in.ID = ""
	var out WirelessRadio
	if err := c.SetConfig(ctx, "wireless/devices", id, &in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// first reads a configuration section that holds a single entry.
func first[T any](ctx context.Context, c *Client, section string) (*T, error) {
	var out []T
	if err := c.Config(ctx, section, "", &out); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("device: %s has no configuration entry", section)
	}
	return &out[0], nil
}
