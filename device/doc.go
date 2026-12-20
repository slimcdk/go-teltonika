// Package device is a client for the local web API of Teltonika's devices, at
// https://<device>/api: routers, gateways and access points with RutOS 7, and the TSW
// and SWM switches, whose firmware has the same API without the CAN, modem and Wi-Fi
// endpoints. Every endpoint the package uses is in the documents of RutOS 7.24.12 and
// 7.27.1 and of the switches' firmware 1.11.3.
//
// The client logs in with the device's admin password and renews the session before
// its token expires (after five minutes), sharing one login between goroutines. A
// device's certificate is self-signed, so the client pins it by its SHA-256 fingerprint
// instead of turning verification off:
//
//	dev, err := device.New("192.168.1.1",
//		device.WithPassword(password),
//		device.WithFingerprint("AB:CD:…"), // or device.WithTrustOnFirstUse()
//	)
//	status, err := dev.SystemStatus(ctx)
//	fmt.Println(status.Manufacturing.Serial, status.Static.FirmwareVersion)
//
// FetchFingerprint reads a device's fingerprint to compare with what its web
// interface shows.
//
// The API has more than a thousand endpoints, and which ones a device has depends on
// its model, hardware and firmware: a device without a modem has no modem endpoints,
// and answers 404, which matches ErrNotFound. The package has methods for the common
// tasks (identity, firmware, the first login's password change, reboot and reset, the
// Package Manager, NTP, network interfaces, the CAN gateway, modems); Config and
// SetConfig read and change any configuration section, and Do sends any request.
// Teltonika documents the API per firmware version at
// https://developers.teltonika-networks.com.
package device
