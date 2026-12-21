# 0009. Versions of the module, the RMS API and the device firmware

- Status: Accepted
- Date: 2026-12-21
- Corrected: 2026-12-21. The table said that RutOS 7.18 to 7.23 have every endpoint. The
  CAN gateway's endpoints come with RutOS 7.22.

## Context

Three things have versions of their own:

- this module;
- the RMS API, a single live API without versioned endpoints;
- the device API, with one document per firmware version. A device reports its API
  version, and its endpoints vary with the model and the hardware.

## Decision

**The module** follows semantic versioning, and stays at v0 while its API settles, so
anything may change in a minor release. Changes go into CHANGELOG.md under Unreleased. A
tag `vX.Y.Z` publishes a release through `release.yml` and GoReleaser.

**RMS:** the client follows Teltonika's current document
([0008](0008-check-against-teltonikas-documents.md)). RMS has only one live version, so
there is nothing older to support.

**Devices:** one code path serves every supported firmware, with no switches on the
version. Supported means checked by the docs test (`device/docs_test.go`):

| Firmware | Checked |
|---|---|
| RutOS 7.24 and newer | Everything matches. |
| RutOS 7.18 to 7.23 | `Package.Source` stays empty, and the CAN gateway's endpoints come with RutOS 7.22; the rest matches. |
| The switches' newest firmware | Everything but the CAN, modem and Wi-Fi endpoints, which switches lack. |

`oldestDocuments` in the test records the oldest documents checked. An endpoint a device
lacks answers 404, which matches `ErrNotFound`. `Info` reports the device's API version,
which names the document that applies.

A one-off check on 2026-12-21 ran the test against all 35 documents that list the RUT204,
RutOS 7.21.3 to 7.27.2. All pass. `TELTONIKA_DEVICE_DOCS` repeats such a check for any
documents.

## Consequences

- A firmware that removes or renames something the package uses fails the daily check
  before users meet it.
- Firmware older than RutOS 7.18 may work, but is not checked. A one-off check of older
  documents found that SSH's WAN port and the Package Manager's messages are missing
  before 7.15, and the hardware's branch before 7.16.
- Raising the oldest supported firmware, or adding a path for particular versions, needs
  a new record.
