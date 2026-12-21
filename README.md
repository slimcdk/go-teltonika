# go-teltonika

[![Go Reference](https://pkg.go.dev/badge/github.com/slimcdk/go-teltonika.svg)](https://pkg.go.dev/github.com/slimcdk/go-teltonika)
[![Tests](https://github.com/slimcdk/go-teltonika/actions/workflows/test.yml/badge.svg)](https://github.com/slimcdk/go-teltonika/actions/workflows/test.yml)

Go clients for the routers, gateways, switches and access points of Teltonika Networks:

- [`rms`](https://pkg.go.dev/github.com/slimcdk/go-teltonika/rms) for the RMS API, the
  cloud API of Teltonika's Remote Management System.
- [`device`](https://pkg.go.dev/github.com/slimcdk/go-teltonika/device) for the local web
  API of the devices themselves.
- [`go-teltonika`](#command-line), a command line tool for both.

The RMS client:

- Every operation of the RMS API: all 263, in 26 services that follow the RMS API
  reference.
- Background jobs (commands, reboots, configuration and firmware uploads) followed to
  the end through RMS's status channels.
- Lists as single pages or as Go iterators over every page.
- Typed errors that work with `errors.Is`, retries that never send an action twice, and
  the request quota RMS reports.
- Decoding that copes with the places where RMS's answers differ from its own
  documentation, and keeps every answer's raw JSON.

Neither package needs anything outside the standard library (the code generator alone
uses a YAML parser). The module is not made or endorsed by Teltonika, and it does not
cover Teltonika's GPS trackers.

## Install

```sh
go get github.com/slimcdk/go-teltonika
```

Go 1.26 or newer.

## Getting started

Create a personal access token in RMS under *Account settings → API access*.

```go
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/slimcdk/go-teltonika/rms"
)

func main() {
	client := rms.New(os.Getenv("TELTONIKA_RMS_TOKEN"))
	ctx := context.Background()

	for d, err := range client.Devices.ListAll(ctx, nil) {
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(d.ID, d.Model, d.Serial, d.Firmware)
	}
}
```

Every method takes a context first and request options last. Optional query parameters
come in a params struct, where `nil` means none. Fields with a fixed set of values have
constants, such as `rms.DevicesListParamsStatusOnline` or `rms.NewTaskGroupTaskTypeCommand`.

## Services

The fields of `rms.Client` group the endpoints the way the RMS API reference does.

| Area | Services |
|---|---|
| Account and organization | `Companies`, `Users`, `Roles`, `Credits`, `Tags`, `Files`, `Images`, `Reports`, `Alerts`, `EmailConfigurations`, `Automations`, `Statistics`, `DataUsage` |
| Devices | `Devices`, `DeviceAccess`, `DeviceConfigurations`, `DeviceGraphs`, `DevicePasswords`, `DeviceTasks`, `DeviceUpdates`, `DataCollect`, `Hotspots`, `Wireless`, `ESIM` |
| Networks | `VPN`, `WANPlex` |

A few examples:

```go
client.Devices.Get(ctx, id, nil)                    // one device
client.Devices.AssignTags(ctx, &rms.DevicesAssignTagsRequest{…})
client.DeviceAccess.CreateWebUILink(ctx, id, &rms.AccessLinkRequest{Duration: 3600})
client.DeviceTasks.ExecuteGroup(ctx, groupID, &rms.DeviceTasksExecuteGroupRequest{DeviceID: []int64{id}})
client.Files.Upload(ctx, &rms.FileUpload{Type: "device_task_manager_file", File: f, FileName: "package.ipk"})
client.Credits.Summary(ctx, nil)
```

For an endpoint without a method, `client.Do` sends any request and decodes the answer.

## Background jobs

Many actions run in the background in RMS. Their methods return a `*rms.Job`, and `Wait`
follows its status channel until the action has ended on every device:

```go
job, err := client.Devices.ExecuteCommand(ctx, id, &rms.DevicesExecuteCommandRequest{Command: "uptime"})
if err != nil {
	return err
}
report, err := job.Wait(ctx, nil)
if err != nil {
	return err
}
if err := report.Err(); err != nil {
	return err // failed on some devices, e.g. one that is offline
}
last, _ := report.Last(id)
fmt.Println(last.Value)
```

For a single command, `RunCommand` does all of this and returns the output:

```go
out, err := client.Devices.RunCommand(ctx, id, "uptime")
```

`Wait` polls with a growing interval, up to 10 seconds. Cancelling its context stops the
waiting, not the action. RMS keeps a channel's messages for 20 minutes; `client.Job(channel)`
picks a job up again, for example in another process.

## Errors, retries and the quota

Error answers come back as `*rms.Error`, which carries the status, RMS's error codes and
the fields they concern, and matches this package's `Err` values:

```go
switch {
case errors.Is(err, rms.ErrNotFound):     // also RMS's 422 with code NOT_FOUND
case errors.Is(err, rms.ErrUnauthorized):
case errors.Is(err, rms.ErrRateLimited):
}
```

`rms.WithLogger(slog.Default())` logs every request at debug level, without tokens,
queries or bodies.

A request that RMS answers with 429 is retried whatever its method. Answers of 502, 503
and 504 and failed connections are retried only for GET, PUT and DELETE, so an action is
never sent twice. RMS allows 100,000 requests a month per application, and
`client.RateLimit()` reports what is left.

## Things to know about the RMS API

- Lists return 10 entries unless a `Limit` is set. The `All` iterators ask for 100 per page.
- Timestamps are written as `2006-01-02 15:04:05` in UTC, and date parameters must use the
  same form: `rms.FormatTime` and `rms.ParseTime`.
- Status channels are served from `https://rms.teltonika-networks.com`, not from the API's
  host. The client takes care of it.
- The OpenAPI document is wrong about some JSON types: numbers arrive as text, booleans as
  0 and 1. The client decodes them anyway, and every answer type keeps the whole JSON
  object in its `Raw` field, for the fields the document does not list.

## OAuth 2.0

Pass a function that returns the current access token:

```go
client := rms.New("", rms.WithTokenFunc(func(ctx context.Context) (string, error) {
	t, err := tokenSource.Token() // golang.org/x/oauth2
	if err != nil {
		return "", err
	}
	return t.AccessToken, nil
}))
```

Or pass the `*http.Client` from `golang.org/x/oauth2` with `rms.WithHTTPClient` and an empty
token.

## A device's own API

The `device` package talks to the local web API of a device at `https://<device>/api`,
without RMS: on the bench, at installation, or where RMS is not used. It works with
routers, gateways and access points on RutOS 7 and with the TSW and SWM switches; every
endpoint it uses is in Teltonika's documents of RutOS 7.24.12 and 7.27.1 and of the
switches' firmware 1.11.3.

```go
import "github.com/slimcdk/go-teltonika/device"

dev, err := device.New("192.168.1.1",
	device.WithPassword(password),
	device.WithFingerprint("AB:CD:…"), // or device.WithTrustOnFirstUse()
)
status, err := dev.SystemStatus(ctx)
fmt.Println(status.Manufacturing.Serial, status.Static.FirmwareVersion)
```

- Logs in by itself and renews the session before its five minutes are up, with one login
  shared by all goroutines.
- Pins the device's self-signed certificate by its SHA-256 fingerprint instead of turning
  verification off. `device.FetchFingerprint` reads it, and trust on first use pins the
  first one seen.
- Follows a device that redirects HTTP to HTTPS.
- Methods for identity, firmware, the first login's password change, reboot and reset,
  the Package Manager (upload, install, remove), the device's own connection to RMS (state
  and setting), SSH and web access, Wi-Fi radios, NTP, network interfaces, the CAN gateway
  and modems. `Config` and `SetConfig` work with any configuration section, and `Do` sends
  any request.

Which endpoints a device has depends on its model and firmware. A missing one answers 404,
which matches `device.ErrNotFound`.

## Command line

`go-teltonika` calls the API from a shell, with the token in `TELTONIKA_RMS_TOKEN`:

```sh
go install github.com/slimcdk/go-teltonika/cmd/go-teltonika@latest

go-teltonika whoami
go-teltonika devices list --all
go-teltonika devices command 1234567 uptime --wait
go-teltonika devices reboot 1234567 --wait
go-teltonika devices add --serial 1100000001 --mac 00:11:22:33:44:55 --tag 7 --wait
go-teltonika devices tag 1234567 --tag 7
go-teltonika tasks run 140000 1234567 --wait
go-teltonika files upload package.ipk --type device_task_manager_file
go-teltonika job wait <channel>
go-teltonika api GET /devices -q status=online -q limit=100
go-teltonika api PUT /devices/1234567 -d '{"name":"Boat 7"}'
```

Results go to stdout as JSON, as RMS sent them; messages and errors go to stderr. `api`
reaches every endpoint. `device` talks to a device on the network:

```sh
go-teltonika device fingerprint -H 192.168.1.1
TELTONIKA_DEVICE_PASSWORD=… go-teltonika device status -H 192.168.1.1 --fingerprint AB:CD:…
go-teltonika device upload-package package.tar.gz --install -H 192.168.1.1 --fingerprint AB:CD:…
```

Release archives include a build for Teltonika's own routers (`linux_mipsle`).

## How the client is made

The services and types are generated from Teltonika's OpenAPI document of the RMS API by
[`internal/gen`](internal/gen), with names chosen by hand in
[`internal/gen/rmsconfig.go`](internal/gen/rmsconfig.go). The document has no license, so
it is not part of this repository: `go run ./internal/gen -fetch` downloads it, and
[`spec.lock`](spec.lock) records which version the code was generated from.
[`api-surface.txt`](api-surface.txt) lists its operations, parameters and fields.

A daily workflow fetches the document, the developer pages and the index of device API
documents, regenerates the client, and opens a pull request when anything changed:
[`docs.lock`](docs.lock) records the pages by the hash of their text, and
[`device-docs.lock`](device-docs.lock) the newest device API document of each firmware line.

## Tests

```sh
go test ./...
```

The live tests call the real API, read-only unless a device is named:

```sh
TELTONIKA_RMS_TOKEN=… go test -tags live -run Live ./rms/
TELTONIKA_RMS_TOKEN=… TELTONIKA_RMS_TEST_DEVICE=<device ID> go test -tags live -run LiveDevice ./rms/
```

The second runs `uptime` on that device. A device's own API has a read-only live test too:

```sh
TELTONIKA_DEVICE_HOST=192.168.1.1 TELTONIKA_DEVICE_PASSWORD=… go test -tags live -run Live ./device/
```

## License

MIT. RMS and Teltonika are trademarks of Teltonika.
