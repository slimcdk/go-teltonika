# Architecture decision records

Each file records one decision about how this module is built: the situation, what was
decided, and what follows from it. The numbers only give the order.

A record is not edited once accepted, except to fix mistakes. To change a decision, add a
record that replaces it and set the old one's status to "Superseded by NNNN".

| | Decision | Status |
|---|---|---|
| [0001](0001-one-module-two-packages.md) | One module with the packages `rms` and `device`, and a command | Accepted |
| [0002](0002-generate-the-rms-client.md) | Generate the RMS client from Teltonika's OpenAPI document, with our own generator | Accepted |
| [0003](0003-standard-library-only.md) | The packages use only the standard library | Accepted |
| [0004](0004-lenient-decoding.md) | Decode answers leniently and keep the raw JSON | Accepted |
| [0005](0005-retry-what-is-safe-to-repeat.md) | Retry only what is safe to repeat | Accepted |
| [0006](0006-no-interfaces-test-against-servers.md) | No interfaces to mock; tests run against HTTP test servers | Accepted |
| [0007](0007-pin-device-certificates.md) | Pin device certificates; never turn verification off | Accepted |
| [0008](0008-check-against-teltonikas-documents.md) | Check the clients against Teltonika's documents continuously | Accepted |
| [0009](0009-versions.md) | Versions of the module, the RMS API and the device firmware | Accepted |
