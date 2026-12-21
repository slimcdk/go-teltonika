# 0003. The packages use only the standard library

- Status: Accepted
- Date: 2026-12-20

## Context

A library's dependencies become its users' dependencies: versions to reconcile, licenses
to accept, more code to trust. There are good packages for much of what an API client
does. We weighed them against what these clients need:

| Need | Packages | What the clients need |
|---|---|---|
| Retries | cenkalti/backoff, hashicorp/go-retryablehttp, failsafe-go | Rules specific to RMS ([0005](0005-retry-what-is-safe-to-repeat.md)), about 100 lines. go-retryablehttp retries POST on 5xx by default, and is MPL-2.0. |
| OAuth 2.0 | golang.org/x/oauth2 | The caller picks the flow. `WithTokenFunc` or `WithHTTPClient` takes x/oauth2 in one line. |
| HTTP | resty, req | `net/http`, with the transport left to the caller. |
| Caching | bartventer/httpcache | Nothing to cache. RMS answers `Cache-Control: no-cache` and sends no ETag or Last-Modified. |
| Rate limits | golang.org/x/time/rate | The quota RMS reports in its headers, read and exposed. Throttling is the caller's choice. |

## Decision

`rms` and `device` import only the standard library. They offer extension points instead
of dependencies:

- `WithHTTPClient` for any transport: OAuth, caching, tracing or proxies;
- `WithTokenFunc`;
- `WithLogger` (`log/slog`);
- `WithRetryPolicy`.

Outside the two packages, other dependencies are allowed: the command uses cobra, and the
generator a YAML parser. Tests stay with the standard library where the alternative
saves little code ([0008](0008-check-against-teltonikas-documents.md)).

## Consequences

- Some code is ours to keep: the retry loop, multipart bodies and lenient decoding. Tests
  and fuzz tests cover it.
- Revisit `internal/lenient` when `encoding/json/v2` is stable. Its custom unmarshalers
  may replace most of it.
