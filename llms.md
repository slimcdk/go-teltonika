# go-teltonika for LLMs

Go clients for the routers, gateways, switches and access points of Teltonika Networks.
Module `github.com/slimcdk/go-teltonika`, Go 1.26+, no dependencies:

- `github.com/slimcdk/go-teltonika/rms`, package `rms`: the RMS API (cloud management).
- `github.com/slimcdk/go-teltonika/device`, package `device`: a device's local web API.

Full reference: `go doc github.com/slimcdk/go-teltonika/rms` and
`go doc github.com/slimcdk/go-teltonika/device`.

## RMS client (package rms)

```go
client := rms.New(token)                         // personal access token
client := rms.New("", rms.WithTokenFunc(fn))     // OAuth 2.0: fn returns the access token
```

Options: `WithBaseURL`, `WithStatusURL`, `WithHTTPClient`, `WithUserAgent`, `WithLogger`,
`WithRetryPolicy` (default: 2 retries; 429 for every method; 502/503/504 and connection
errors only for GET, PUT and DELETE).

## Calls

`client.<Service>.<Method>(ctx, pathArgs..., requiredQueryArgs..., body, params, opts...)`

- Services by area. Account and organization: Companies, Users, Roles, Credits, Tags,
  Files, Images, Reports, Alerts, EmailConfigurations, Automations, Statistics,
  DataUsage. Devices: Devices, DeviceAccess, DeviceConfigurations, DeviceGraphs,
  DevicePasswords, DeviceTasks, DeviceUpdates, DataCollect, Hotspots, Wireless, ESIM.
  Networks: VPN, WANPlex.
- Common methods: List/Get/Create/Update/Delete; Devices.ExecuteCommand,
  Devices.ExecuteAction (reboot, …), Devices.Add, Devices.AssignTags,
  DeviceTasks.CreateGroup/ExecuteGroup, DevicePasswords.Generate/Set,
  DeviceAccess.CreateWebUILink/CreateCLILink, Files.Upload, Credits.Summary,
  Users.Current.
- `body` is a pointer to the request type (`*rms.<Service><Method>Request`, or a named one
  such as `NewDevice`, `TagAssignment`, `NewTaskGroup`, `NewTag`, `FileUpload`,
  `AccessLinkRequest`). `params` is a pointer to `rms.<Service><Method>Params`; nil means
  none. Optional request fields are pointers: `Name: new("router")`.
- Request options: `rms.WithHeader`, `rms.WithQuery`, `rms.WithResponse(&resp)`.
- Anything else: `client.Do(ctx, method, path, query, body, &out)`.

## Results

- One object: `*T`. Lists: `*rms.Page[T]` (`Items`, `Total`, `Offset`, `Limit`), with an
  iterator `<Method>All(ctx, ..., params)` returning `iter.Seq2[T, error]`.
- `client.Devices.RunCommand(ctx, id, "uptime")` runs a command and returns its output;
  `client.Devices.Reboot(ctx, ids)` reboots. `Device.Online()`, `Device.LastConnection()`.
- Background actions return `*rms.Job`. `job.Wait(ctx, nil)` returns a
  `rms.StatusReport` (device ID → messages); check `report.Err()` for failed devices and
  `report.Last(id).Value` for output. `client.Job(channel)` resumes a job.
- Files: `*rms.Download` (`ContentType`, `FileName`, `Data`).
- Answer types have `Raw json.RawMessage` with the whole object.

## Errors

`*rms.Error` (`StatusCode`, `Errors []ErrorDetail{Code, Source, Message}`, `RetryAfter`,
`RateLimit`). Match with `errors.Is`: `ErrUnauthorized`, `ErrForbidden`, `ErrNotFound`
(404, or 422 with code NOT_FOUND), `ErrConflict`, `ErrInvalid`, `ErrRateLimited`,
`ErrUnavailable`, `ErrPartial` (207: the result is returned too). Jobs: `ErrJobExpired`,
`ErrJobNotStarted`.

## Gotchas

- Lists return 10 entries unless `Limit` is set; the All iterators use 100.
- Date parameters must be `"2006-01-02 15:04:05"` in UTC: `rms.FormatTime(t)`. Timestamps
  in answers have the same form: `rms.ParseTime(s)`.
- An action on an offline device fails with a "warning" message (error code -91, "Failed
  to find assigned broker"), not with an HTTP error.
- The quota is 100,000 requests a month; `client.RateLimit()`.

## A device's own API (package device)

```go
dev, err := device.New("192.168.1.1", device.WithPassword(pw), device.WithFingerprint(fp)) // or WithTrustOnFirstUse()
```

Methods: `Info` (no login), `SystemStatus` (`Manufacturing.Serial`, `Static.FirmwareVersion`,
`HasCapability("mobile")`, `Raw`), `Firmware`, `ChangePasswordFirstLogin`, `Reboot`,
`ResetSettings`, `InstalledPackages`, `UploadPackage`, `InstallPackage`, `RemovePackage`,
`NTPClient`/`SetNTPClient`, `Interface`/`SetInterface`, `CANGateways`/`CANGateway`/`SetCANGateway`,
`Modems`, `UnlockSIM`, `RMSStatus` (why a device does not reach RMS), `RMSConfig`/`SetRMSConfig`,
`ConnectRMS`, `SSHAccess`/`SetSSHAccess`, `WebUIAccess`/`SetWebUIAccess`, `WirelessRadios`/`SetWirelessRadio`,
`Config`/`SetConfig(ctx, section, id, …)`, `Do(ctx, method, path, body, out)`
with `device.Data(v)` for `{"data": v}` bodies. Options are strings ("1"/"0": `device.Bool`).
Errors: `*device.Error` (`Errors []{Source, Message, Code}`), `ErrUnauthorized` (wrong password:
code 120), `ErrNotFound` (also: the model lacks the feature), `ErrInvalid`, `ErrTwoFactorRequired`,
`*device.FingerprintError`.
