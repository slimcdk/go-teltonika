# 0006. No interfaces to mock; tests run against HTTP test servers

- Status: Accepted
- Date: 2026-12-20

## Context

Code that calls RMS needs tests. Libraries solve this in different ways:

- exporting an interface for every service, like the `*iface` packages of the AWS SDK
  for Go v1, which v2 dropped;
- shipping mocks;
- letting the caller set the base URL or the transport, like go-github and stripe-go.

With 26 services and about 300 methods, exported interfaces would be large. Every API
change would also change them, and break anything that implements them.

## Decision

The packages export concrete types only. Users can:

- define a small interface with the methods they call, where they use it;
- point the client at an `httptest` server: `rms.WithBaseURL` and `rms.WithStatusURL`,
  or for a device `httptest.NewTLSServer` with `device.WithFingerprint`.

Both packages have a runnable example of this, and the README describes it. Our own tests
work the same way: fake servers, no mocks of internals. A generated call of every RMS
operation and a recording fake device check the requests.

## Consequences

- New methods never break users.
- If users need an in-memory fake of RMS, it can come later as a package of its own.
