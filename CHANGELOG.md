# Changelog

All notable changes to this module are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the module uses
[semantic versioning](https://semver.org/); until v1.0.0 any release may change the API.

## [0.1.0] - 2026-12-21

### Added

- Package `rms`: a client for every operation of the RMS API, in 26 services that follow
  the RMS API reference, generated from Teltonika's OpenAPI document.
- Background jobs (`Job`, `Job.Wait`, `StatusReport`) that follow RMS's status channels,
  which RMS serves from its own host.
- Lists as pages (`Page`) and as iterators over every page.
- Constants for the allowed values of request and parameter fields.
- `Error` with `errors.Is` support, retries for 429 and, for GET, PUT and DELETE, for
  502, 503, 504 and failed connections, and the request quota (`Client.RateLimit`).
- Decoding that accepts the JSON types RMS actually sends where its document says
  otherwise, and keeps each answer's raw JSON in `Raw`.
- `FormatTime` and `ParseTime` for RMS's timestamp format.
- `Devices.RunCommand` (run a command and get its output), `Devices.Reboot`, and
  `Device.Online` and `Device.LastConnection`.
- `WithLogger` logs every request at debug level, without secrets.
- `Client.Do` for endpoints without a method, and request options (`WithHeader`,
  `WithQuery`, `WithResponse`) on every method.
- The `go-teltonika` command: `whoami`, `devices` (list, get, add, tag, untag, command,
  reboot), `job` (status, wait), `tasks` (groups, run), `tags`, `companies`, `credits`,
  `files` (list, upload, download), `device` for a device on the network, and `api` for any
  endpoint. Release archives include a build for RutOS routers.
- The `device` package for the local web API of RutOS devices: login with renewal,
  certificate pinning by fingerprint or on first use, HTTP-to-HTTPS redirects, the Package
  Manager, configuration sections, and typed calls for identity, firmware, the device's
  RMS connection, SSH and web access, Wi-Fi radios, NTP, interfaces, the CAN gateway and
  modems. The CLI's `device` command uses it.
