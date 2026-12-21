# 0005. Retry only what is safe to repeat

- Status: Accepted
- Date: 2026-12-20

## Context

RMS limits requests. It answers 429 with Retry-After, reports the quota in `X-RateLimit`
headers, and now and then answers 502, 503 or 504. Many operations are actions, such as a
reboot, a command or a firmware update. Sending one of those twice is worse than failing
once.

## Decision

The RMS client retries:

- an answer of 429 for every method, since RMS did not act on the request;
- answers of 502, 503 and 504, and failed connections, only for GET, HEAD, PUT, DELETE
  and OPTIONS.

It waits `MinWait`, doubling up to `MaxWait`, with up to 20 % jitter either way. When RMS
sends Retry-After, the client waits that long if it is at most `MaxWait`. If RMS asks for
a longer wait, the client returns the error with the wait in it instead.

The default is 2 retries, starting at 1 second, with waits capped at 1 minute.
`RetryPolicy{}` turns retries off. Waiting for a background job (`Job.Wait`) is polling,
not retrying, and has its own loop.

The device client does not retry. When a device forgets the session (401), the client
logs in again and sends the request once more.

## Consequences

- The client never sends an action twice.
- Callers that want more retries set a policy, and long waits are their decision.
- A fuzz test found that a Retry-After of billions of seconds overflowed the wait. Waits
  are now capped at the longest `time.Duration`.
