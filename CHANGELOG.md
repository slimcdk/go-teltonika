# Changelog

All notable changes to this module are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the module uses
[semantic versioning](https://semver.org/); until v1.0.0 any release may change the API.

## [Unreleased]

### Added

- [`docs/integration.md`](docs/integration.md): how to take the clients into an application
  that exists, step by step, with the tested example in `examples/fleet`.
- [`docs/cli.md`](docs/cli.md): every command of the command line tool, with its options and
  examples. A test keeps it the same as the program.

### Changed

- The command line tool: `--help` explains every command, with examples, and lists the
  commands in groups. JSON has `<`, `>` and `&` as they are, instead of `\u003c`, `\u003e` and
  `\u0026`.
- The command line tool: `device upload-package` fails when the device refuses a package or
  cannot install it. Until now only its answer said so.
- The command line tool: a command under `device` that logs in says when there is no password,
  instead of trying without one.
- The command line tool: the message about a job that was started for several devices names
  them, so that `job wait` waits for all of them.

### Fixed

- `Do` of both packages fills fields that decode themselves from text, such as a `netip.Addr`,
  and `[]byte`. Until now they stayed empty, without an error.
- The command line tool: `files download` without `-o` writes to the current folder, also when
  the file's name in RMS has a path in it.

## [0.1.2] - 2026-12-22

### Changed

- `device`: the password is sent over HTTPS only. Given an `http://` address, the client
  follows the device's redirect to HTTPS before it logs in. A device with HTTPS turned
  off gets no login, and the call fails with `ErrPlainHTTP`, unless the new
  `WithInsecureHTTP` option (`--insecure-http` on the command line) allows it. Until now
  the login went to the `http://` address first, password included.
- `rms`: a `Job` knows the devices its request named (`Job.Devices`), by a device ID in
  the path or by the body's `device_id`, and `Wait` waits for all of them. Until now
  `Wait` without `WaitOptions.Devices` returned as soon as the devices that had reported
  so far had ended, which could leave out a device that started later.
- `rms`: `WithHeader` replaces the client's own value for a header, such as `Accept`,
  instead of sending both.

### Fixed

- `rms`: `DevicePasswords.Upload` returned neither its result nor its `Job` when RMS
  carried the request out for some entries only (207); it returns both with the error,
  as documented.
- `rms`: the logger no longer sees a request's query when the request fails before an
  answer.
- `rms`: an answer with keys that differ only by case no longer decodes differently from
  one time to the next. The key that equals the field's name wins.
- `rms` and `device`: a nil pointer as the body of `Do` sends no body instead of `null`.
- `device`: `New` no longer panics in a program that replaced `http.DefaultTransport`.
- The documentation said that RutOS 7.18 to 7.23 have every endpoint the `device` package
  uses; the CAN gateway's endpoints come with RutOS 7.22.

### Security

- The code generator refuses an RMS API document with names or values that would change
  what the generated code means, such as a line break in an operation ID. The daily
  workflow, which compiles and runs the generated code, does so in a job that can only
  read the repository.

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
