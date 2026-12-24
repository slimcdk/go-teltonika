package device

import (
	"context"
	"encoding/json"
	"net/http"
)

// Info is what a device tells about itself without a login.
type Info struct {
	// DeviceName is the product name, such as "RUT204", and DeviceModel the model.
	DeviceName  string `json:"device_name"`
	DeviceModel string `json:"device_model"`
	// DeviceIdentifier identifies the device among others of its model.
	DeviceIdentifier string `json:"device_identifier"`
	// APIVersion is the version of the device's API, such as "1.19.1". Teltonika's
	// document of the device's firmware describes that version.
	APIVersion string `json:"api_version"`
	// Lang is the language of the web interface.
	Lang string `json:"lang"`
}

// Info reads the device's name, model and API version, without logging in. It answers
// before the first login's password change too, so it tells whether a device is up.
func (c *Client) Info(ctx context.Context) (*Info, error) {
	var out Info
	if err := c.call(ctx, http.MethodGet, "/unauthorized/status", nil, &out, false); err != nil {
		return nil, err
	}
	return &out, nil
}

// SystemStatus is the device's hardware and firmware identity.
type SystemStatus struct {
	// Manufacturing holds what the factory wrote: serial number, MAC addresses,
	// product code, hardware revision and batch.
	Manufacturing Manufacturing `json:"mnfinfo"`
	// Static describes the firmware and the board.
	Static SystemStatic `json:"static"`
	// Capabilities says which hardware the device has, such as "mobile", "wifi",
	// "gps", "rs232" or "dual_sim", as the device reports it.
	Capabilities map[string]bool `json:"-"`
	// Raw holds the whole answer, including the parts SystemStatus has no field for.
	Raw json.RawMessage `json:"-"`
}

// Manufacturing is the factory data of a device.
type Manufacturing struct {
	// Serial is the serial number, which RMS also knows the device by.
	Serial string `json:"serial"`
	// MAC is the MAC address of the LAN, by which RMS registers a router, and MACEth that
	// of the Ethernet WAN port.
	MAC    string `json:"mac"`
	MACEth string `json:"macEth"`
	// ProductCode is the ordering code, such as "RUT2040AXXXX".
	ProductCode string `json:"name"`
	// HardwareRevision, Batch, BootloaderVersion and Branch identify the build of the
	// hardware.
	HardwareRevision  string `json:"hwver"`
	Batch             string `json:"batch"`
	BootloaderVersion string `json:"blver"`
	Branch            string `json:"branch"`
}

// SystemStatic describes a device's firmware and board.
type SystemStatic struct {
	// FirmwareVersion is the full firmware version, such as "RUTE_R_00.07.24.12",
	// which the Package Manager matches packages against; FirmwareBuildDate is when
	// it was built.
	FirmwareVersion   string `json:"fw_version"`
	FirmwareBuildDate string `json:"fw_build_date"`
	// Kernel is the Linux kernel's version.
	Kernel string `json:"kernel"`
	// Model and DeviceName name the product; Hostname is the device's host name.
	Model      string `json:"model"`
	DeviceName string `json:"device_name"`
	Hostname   string `json:"hostname"`
	// BoardName names the circuit board, and CPUCount its processor cores.
	BoardName string `json:"board_name"`
	CPUCount  int    `json:"cpu_count"`
}

// HasCapability reports whether the device says it has a piece of hardware, by the
// device's name for it, such as "mobile" or "wifi".
func (s *SystemStatus) HasCapability(name string) bool {
	return s.Capabilities[name]
}

// SystemStatus reads the device's serial number, MAC addresses, firmware and hardware.
func (c *Client) SystemStatus(ctx context.Context) (*SystemStatus, error) {
	var raw json.RawMessage
	if err := c.Do(ctx, http.MethodGet, "/system/device/status", nil, &raw); err != nil {
		return nil, err
	}
	var out SystemStatus
	if err := decodeData(raw, &out); err != nil {
		return nil, err
	}
	var board struct {
		Board struct {
			HWInfo map[string]bool `json:"hwinfo"`
		} `json:"board"`
	}
	if err := decodeData(raw, &board); err == nil {
		out.Capabilities = board.Board.HWInfo
	}
	out.Raw = raw
	return &out, nil
}

// Firmware is the firmware a device runs.
type Firmware struct {
	// Version is the full firmware version, such as "RUTE_R_00.07.24.12".
	Version string `json:"version"`
	// BuildDate is when the firmware was built, and KernelVersion the Linux kernel's
	// version.
	BuildDate     string `json:"build_date"`
	KernelVersion string `json:"kernel_version"`
}

// Firmware reads the version of the firmware the device runs.
func (c *Client) Firmware(ctx context.Context) (*Firmware, error) {
	var out Firmware
	if err := c.Do(ctx, http.MethodGet, "/firmware/device/status", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ChangePasswordFirstLogin sets the admin password of a device that still has its
// factory password, which RutOS requires on the first login. The client uses the new
// password from then on.
func (c *Client) ChangePasswordFirstLogin(ctx context.Context, password string) error {
	body := Data(map[string]string{"password": password, "password_confirm": password})
	if err := c.Do(ctx, http.MethodPost, "/system/actions/change_password_firstlogin", body, nil); err != nil {
		return err
	}
	c.mu.Lock()
	c.password = password
	c.mu.Unlock()
	c.forget()
	return nil
}

// Reboot restarts the device. It answers before it goes down.
func (c *Client) Reboot(ctx context.Context) error {
	err := c.Do(ctx, http.MethodPost, "/system/actions/reboot", nil, nil)
	c.forget()
	return err
}

// ResetType says how much a reset clears.
type ResetType string

const (
	// ResetFactory restores the factory settings, password included.
	ResetFactory ResetType = "factory"
	// ResetUser restores the user's default configuration, when one was saved.
	ResetUser ResetType = "user"
	// ResetSystem restores the system settings.
	ResetSystem ResetType = "system"
)

// ResetResult tells where the device answers after a reset.
type ResetResult struct {
	// LANIP and LANIPv6 are the device's LAN addresses after the reset.
	LANIP   string `json:"lan_ip"`
	LANIPv6 string `json:"lan_ipv6"`
	// HTTPPort and HTTPSPort are the ports its web server listens on.
	HTTPPort  string `json:"http_port"`
	HTTPSPort string `json:"https_port"`
}

// ResetSettings resets the device's configuration and reboots it. After ResetFactory
// the device has its factory password and a new certificate.
func (c *Client) ResetSettings(ctx context.Context, kind ResetType) (*ResetResult, error) {
	var out ResetResult
	err := c.Do(ctx, http.MethodPost, "/backup/actions/reset_settings", Data(map[string]ResetType{"type": kind}), &out)
	c.forget()
	if err != nil {
		return nil, err
	}
	return &out, nil
}
