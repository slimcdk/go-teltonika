// Package rms is a client for the RMS API, the cloud API of Teltonika's Remote
// Management System (https://rms.teltonika-networks.com), which manages Teltonika
// routers, gateways, switches and access points.
//
// It covers every operation of the API's OpenAPI document. The services and types
// are generated from that document (see internal/gen); the authentication, errors,
// retries, paging and background jobs around them are written by hand.
//
// # Getting started
//
// Create a personal access token in RMS under Account settings → API access, then:
//
//	client := rms.New(os.Getenv("TELTONIKA_RMS_TOKEN"))
//	page, err := client.Devices.List(ctx, &rms.DevicesListParams{Status: "online"})
//
// A Client is safe for concurrent use. Its fields group the endpoints the way the RMS
// API reference does: the account and organization (Companies, Users, Credits, Tags,
// Files, …), the devices (Devices, DeviceAccess, DeviceTasks, DevicePasswords, …) and
// networks (VPN, WANPlex). Every method takes a context first and request options
// (RequestOption) last. Optional query parameters come in a params struct, where a nil
// pointer means none.
//
// For OAuth 2.0 instead of a personal access token, see WithTokenFunc and
// WithHTTPClient.
//
// # Lists
//
// List methods return one Page. Without a Limit, RMS returns 10 entries. The matching
// All method walks every page and yields each entry:
//
//	for d, err := range client.Devices.ListAll(ctx, nil) {
//		if err != nil {
//			return err
//		}
//		fmt.Println(d.ID, d.Name, d.Serial)
//	}
//
// # Background jobs
//
// Many actions, such as commands, reboots, configuration uploads and adding devices,
// run in the background in RMS. Their methods return a *Job, whose Wait polls the
// job's status channel until the action has ended on every device:
//
//	job, err := client.Devices.ExecuteCommand(ctx, id, &rms.DevicesExecuteCommandRequest{Command: "uptime"})
//	if err != nil {
//		return err
//	}
//	report, err := job.Wait(ctx, nil)
//	if err != nil {
//		return err
//	}
//	if err := report.Err(); err != nil {
//		return err // the action failed on some devices
//	}
//	last, _ := report.Last(id)
//	fmt.Println(last.Value)
//
// A Job knows the devices its request named, by a device ID in the path or by the
// body's "device_id", and Wait waits for all of them. When the request names devices
// another way, such as by a tag, name them in WaitOptions: RMS reports on each device
// as its action starts, and without names Wait ends with the devices that have
// reported.
//
// RMS keeps a channel's messages for 20 minutes, and serves them from its own host
// (DefaultStatusURL), not from the API's.
//
// # Errors
//
// Error answers come back as *Error, which matches the Err values of this package
// with errors.Is:
//
//	if errors.Is(err, rms.ErrNotFound) { … }
//
// RMS answers an unknown ID with 422 and the code NOT_FOUND rather than 404;
// ErrNotFound matches both.
//
// Requests answered with 429 Too Many Requests are retried, whatever their method, and
// so are answers of 502, 503 and 504 and failed connections for GET, PUT and DELETE,
// up to twice by default (DefaultRetryPolicy). RMS allows 100,000 requests a month per
// application; Client.RateLimit reports what is left.
//
// # Types
//
// The generated types follow the API's document, which is not always right about the
// JSON types RMS sends: numbers come as text, booleans as 0 and 1. The client decodes
// such fields anyway. Answer types also keep the whole JSON object in a Raw field, for
// fields the document does not list.
//
// RMS writes timestamps as "2006-01-02 15:04:05" in UTC, and expects date parameters
// in the same form: see FormatTime and ParseTime.
//
// For an endpoint this package has no method for, use Client.Do.
//
// Package github.com/slimcdk/go-teltonika/device calls a device's own web API, without
// RMS.
package rms

//go:generate go run ../internal/gen
