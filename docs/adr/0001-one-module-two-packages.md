# 0001. One module with the packages rms and device, and a command

- Status: Accepted
- Date: 2026-12-20

## Context

Teltonika's routers, gateways, switches and access points are managed in two ways:

- through RMS, Teltonika's cloud service, with a token and the RMS API;
- through each device's own web API on the local network, with the device's admin
  password and a self-signed certificate.

Code that sets devices up usually needs both. It prepares a device on the bench through
its own API, then manages it through RMS. The two APIs share conventions: the same
`{"success", "data", "errors"}` envelope and the same kinds of mistyped fields. They
differ in authentication, error codes and size. RMS has 263 operations, described in one
document. The device API has more than a thousand endpoints, which vary with the model,
the hardware and the firmware.

## Decision

One module, `github.com/slimcdk/go-teltonika`, holds:

- package `rms` for the RMS API;
- package `device` for a device's web API;
- the command `go-teltonika`, which uses only the public API of the two packages.

The packages share `internal/transport` (request bodies, the envelope, Retry-After) and
`internal/lenient` (decoding, [0004](0004-lenient-decoding.md)). The module root has no
package.

The module was first published as `go-teltonika-rms`. It was renamed before anyone
depended on it, so that the device client fits under the same name.

## Consequences

- One version covers both packages, so a release of one also releases the other.
- Users import `github.com/slimcdk/go-teltonika/rms` or `.../device`.
- In Go, "teltonika" mostly means parsers for Teltonika's GPS trackers. The README says
  that this module is for Teltonika Networks' devices and not for the trackers.
