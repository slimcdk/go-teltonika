package device

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

// Most of the API reads and writes configuration sections the same way:
//
//	GET  /<section>/config        every entry of the section
//	GET  /<section>/config/<id>   one entry
//	PUT  /<section>/config/<id>   change one entry, with {"data": {...}}
//
// Options are strings, also numbers and booleans ("1" and "0"), and an update sends
// only the options it sets. Config and SetConfig work for any section; the typed
// methods below cover a few common ones.

// Config reads one entry of a configuration section into out, such as
// Config(ctx, "date_time/ntp/client", "ntpclient", &v).
func (c *Client) Config(ctx context.Context, section, id string, out any) error {
	return c.Do(ctx, http.MethodGet, configPath(section, id), nil, out)
}

// SetConfig changes the options of one entry of a configuration section that values
// sets, and decodes the entry as the device stored it into out when out is not nil.
// values is typically a map[string]string or a struct with omitempty fields.
func (c *Client) SetConfig(ctx context.Context, section, id string, values, out any) error {
	return c.Do(ctx, http.MethodPut, configPath(section, id), Data(values), out)
}

func configPath(section, id string) string {
	p := "/" + strings.Trim(section, "/") + "/config"
	if id != "" {
		p += "/" + url.PathEscape(id)
	}
	return p
}

// Bool returns the "1" or "0" the API uses for a boolean option.
func Bool(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// NTPClientID is the ID of the NTP client's configuration entry.
const NTPClientID = "ntpclient"

// NTPClient is the configuration of the device's NTP client. Empty options are not
// sent by SetNTPClient.
type NTPClient struct {
	// ID is the entry's ID, NTPClientID. SetNTPClient ignores it.
	ID string `json:"id,omitempty"`
	// Enabled turns the NTP client on ("1") or off ("0").
	Enabled string `json:"enabled,omitempty"`
	// ZoneName is a time zone such as "Europe/Copenhagen", and Timezone its POSIX
	// form such as "CET-1CEST,M3.5.0,M10.5.0/3".
	ZoneName string `json:"zoneName,omitempty"`
	Timezone string `json:"timezone,omitempty"`
	// Interval is the time between synchronizations, in seconds.
	Interval string `json:"interval,omitempty"`
	// Save keeps the last synchronized time in flash.
	Save string `json:"save,omitempty"`
	// Force trusts the servers without the cross-checks RFC 4330 recommends.
	Force string `json:"force,omitempty"`
	// Count is how many times the client synchronizes; 0 means forever.
	Count string `json:"count,omitempty"`
	// SyncEnabled synchronizes with the mobile operator's station.
	SyncEnabled string `json:"sync_enabled,omitempty"`
	// GPSSync synchronizes from the GNSS receiver, every GPSInterval seconds.
	GPSSync     string `json:"gps_sync,omitempty"`
	GPSInterval string `json:"gps_interval,omitempty"`
}

// NTPClient reads the NTP client's configuration.
func (c *Client) NTPClient(ctx context.Context) (*NTPClient, error) {
	var out NTPClient
	if err := c.Config(ctx, "date_time/ntp/client", NTPClientID, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetNTPClient changes the NTP client's options that cfg sets.
func (c *Client) SetNTPClient(ctx context.Context, cfg *NTPClient) (*NTPClient, error) {
	in := *cfg
	in.ID = ""
	var out NTPClient
	if err := c.SetConfig(ctx, "date_time/ntp/client", NTPClientID, &in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Interface is the configuration of a network interface, such as "lan". Empty options
// are not sent by SetInterface. Interfaces have more options than these, depending on
// their protocol; use Config and SetConfig with section "interfaces" for those.
type Interface struct {
	// ID names the interface, such as "lan". SetInterface takes it as an argument and
	// ignores this one.
	ID string `json:"id,omitempty"`
	// Name is the interface's name as the web interface shows it.
	Name string `json:"name,omitempty"`
	// Enabled turns the interface on ("1") or off ("0").
	Enabled string `json:"enabled,omitempty"`
	// Proto is the protocol, such as "static", "dhcp" or "wwan".
	Proto string `json:"proto,omitempty"`
	// IPAddr, Netmask, Gateway and Broadcast are the IPv4 settings of a static
	// interface.
	IPAddr    string `json:"ipaddr,omitempty"`
	Netmask   string `json:"netmask,omitempty"`
	Gateway   string `json:"gateway,omitempty"`
	Broadcast string `json:"broadcast,omitempty"`
	// Hostname is the name a DHCP interface asks the DHCP server to register.
	Hostname string `json:"hostname,omitempty"`
	// DNS lists DNS servers, where the interface has them.
	DNS []string `json:"dns,omitzero"`
}

// Interface reads a network interface's configuration.
func (c *Client) Interface(ctx context.Context, id string) (*Interface, error) {
	var out Interface
	if err := c.Config(ctx, "interfaces", id, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetInterface changes a network interface's options that cfg sets. Changing the LAN
// address moves the device: talk to it at the new address afterwards.
func (c *Client) SetInterface(ctx context.Context, id string, cfg *Interface) (*Interface, error) {
	in := *cfg
	in.ID = ""
	var out Interface
	if err := c.SetConfig(ctx, "interfaces", id, &in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CANGateway is the configuration of the CAN gateway of a device with a CAN port,
// which forwards CAN frames over TCP or UDP. Empty options are not sent by
// SetCANGateway.
type CANGateway struct {
	// ID is the configuration's ID. SetCANGateway takes it as an argument and ignores
	// this one.
	ID string `json:"id,omitempty"`
	// Enabled turns the gateway on ("1") or off ("0").
	Enabled string `json:"enabled,omitempty"`
	// Device is the CAN interface, "can0".
	Device string `json:"device,omitempty"`
	// Bitrate in bit/s, such as "250000".
	Bitrate string `json:"bitrate,omitempty"`
	// Protocol is "tcp" or "udp", and Mode "server", "client" or "client_server".
	Protocol string `json:"protocol,omitempty"`
	Mode     string `json:"mode,omitempty"`
	// Raw sends the frames as they are.
	Raw string `json:"raw,omitempty"`
	// PortListen is the port a server listens on, and MaxClients how many clients it
	// serves at once (1 to 32).
	PortListen string `json:"port_listen,omitempty"`
	MaxClients string `json:"max_clients,omitempty"`
	// Addresses are the servers a client connects to, as host:port.
	Addresses []string `json:"address_connect,omitzero"`
	// Timeout is how long a server keeps a client that sends nothing.
	Timeout string `json:"timeout,omitempty"`
	// UseTLS encrypts the connections ("1").
	UseTLS string `json:"use_tls,omitempty"`
}

// CANGateway reads a CAN gateway configuration by its ID.
func (c *Client) CANGateway(ctx context.Context, id string) (*CANGateway, error) {
	var out CANGateway
	if err := c.Config(ctx, "can/gateway", id, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CANGateways lists the CAN gateway configurations.
func (c *Client) CANGateways(ctx context.Context) ([]CANGateway, error) {
	var out []CANGateway
	if err := c.Config(ctx, "can/gateway", "", &out); err != nil {
		return nil, err
	}
	return out, nil
}

// SetCANGateway changes a CAN gateway configuration's options that cfg sets.
func (c *Client) SetCANGateway(ctx context.Context, id string, cfg *CANGateway) (*CANGateway, error) {
	in := *cfg
	in.ID = ""
	var out CANGateway
	if err := c.SetConfig(ctx, "can/gateway", id, &in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Modem is the state of a mobile modem.
type Modem struct {
	// ID identifies the modem in other calls, such as UnlockSIM; it is often "1-1".
	ID string `json:"id"`
	// Name and Model describe the modem.
	Name  string `json:"name"`
	Model string `json:"model"`
	// IMEI identifies the modem, IMSI the subscription and ICCID the SIM card.
	IMEI  string `json:"imei"`
	IMSI  string `json:"imsi"`
	ICCID string `json:"iccid"`
	// Operator is the name of the mobile network the modem uses.
	Operator string `json:"operator"`
	// PINState says whether the SIM is there and whether it waits for its PIN or PUK,
	// in the device's words.
	PINState string `json:"pinstate"`
	// ActiveSIM is the SIM slot in use, counted from 1, of SIMCount slots.
	ActiveSIM int `json:"active_sim"`
	SIMCount  int `json:"sim_count"`
}

// Modems reads the state of the device's mobile modems. A device without a modem
// answers with an error that matches ErrNotFound.
func (c *Client) Modems(ctx context.Context) ([]Modem, error) {
	var out []Modem
	if err := c.Do(ctx, http.MethodGet, "/modems/status", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// UnlockSIM enters the PIN of the SIM in a modem, by the modem's ID, such as "1-1".
func (c *Client) UnlockSIM(ctx context.Context, modemID, pin string) error {
	return c.Do(ctx, http.MethodPost, "/modems/"+url.PathEscape(modemID)+"/actions/sim_unlock", Data(map[string]string{"pin": pin}), nil)
}
