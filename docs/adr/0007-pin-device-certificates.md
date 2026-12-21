# 0007. Pin device certificates; never turn verification off

- Status: Accepted
- Date: 2026-12-20
- Corrected: 2026-12-21. Up to v0.1.1 the client sent the login to an `http://` address
  before it followed the device's redirect to HTTPS, which the record did not say and
  did not intend. The section on plain HTTP below is new.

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

The password and the session's token go over HTTPS only:

- An address without a scheme means HTTPS.
- Given an `http://` address, the client first asks the device for something that needs
  no login. If the device redirects to HTTPS, the client logs in there, under the rules
  above.
- If the device answers over HTTP, the login fails with `ErrPlainHTTP`.
  `WithInsecureHTTP` allows it, for a device whose web server has HTTPS turned off. The
  name says what it costs.

## Consequences

- Callers keep a fingerprint per device.
- A device with HTTPS turned off needs `WithInsecureHTTP`. Up to v0.1.1 the client
  logged in over HTTP without a word.
- After a factory reset the fingerprint changes. A `FingerprintError` then shows the
  pinned fingerprint and the one presented.
