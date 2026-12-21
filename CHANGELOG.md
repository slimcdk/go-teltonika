# Changelog

All notable changes to this module are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the module uses
[semantic versioning](https://semver.org/); until v1.0.0 any release may change the API.

## [Unreleased]

## [0.1.1] - 2026-12-21

### Added

- Each generated method's documentation links to its operation in Teltonika's API
  reference.
- More examples, among them runnable ones that test code against a fake RMS and a fake
  device.
- The `device` package's documentation lists the firmware versions it is checked
  against: everything from RutOS 7.24 on, and RutOS 7.18 to 7.23 without
  `Package.Source`.
- `llms.txt` (formerly `llms.md`), and design decisions in `docs/adr`.

### Fixed

- The User-Agent of v0.1.0 always named the version "devel"; it names the module's
  version again.
- A Retry-After longer than a `time.Duration` holds overflowed into a negative wait, so
  the client retried at once instead of giving up.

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
