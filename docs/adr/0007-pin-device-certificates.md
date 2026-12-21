# 0007. Pin device certificates; never turn verification off

- Status: Accepted
- Date: 2026-12-20

## Context

A device's web API uses a self-signed certificate of its own, and the device makes a new
one after a factory reset. Scripts for such devices usually turn certificate verification
off. Then anyone on the network path can read the admin password the script sends.

## Decision

The device client verifies the certificate in one of three ways:

- by its SHA-256 fingerprint (`WithFingerprint`);
- against the caller's root certificates (`WithRootCAs`);
- by trust on first use (`WithTrustOnFirstUse`), which pins the first certificate it sees
  and reports its fingerprint (`Fingerprint`) so it can be kept.

`FetchFingerprint` reads a device's fingerprint to compare with the one its web interface
shows. There is no option to skip verification.

## Consequences

- Callers keep a fingerprint per device.
- After a factory reset the fingerprint changes. A `FingerprintError` then shows the
  pinned fingerprint and the one presented.
