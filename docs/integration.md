[Overview](../README.md) · **In your code** · [Command line](cli.md) · [Reference](https://pkg.go.dev/github.com/slimcdk/go-teltonika)

# go-teltonika in a code base that you have

This is a way to take the clients into an application that exists already, a step at a time, without RMS
spreading through all of it. The code is from [`examples/fleet`](../examples/fleet), a small package that is
compiled and tested with the rest, so you can copy from there.

- [Before you begin](#before-you-begin)
- [1. Put RMS behind a type of your own](#1-put-rms-behind-a-type-of-your-own)
- [2. Let the rest ask for what it needs](#2-let-the-rest-ask-for-what-it-needs)
- [3. Replace the requests that you have, one at a time](#3-replace-the-requests-that-you-have-one-at-a-time)
- [4. Start actions without waiting for them](#4-start-actions-without-waiting-for-them)
- [5. Turn the errors into your own](#5-turn-the-errors-into-your-own)
- [6. Stay within the quota](#6-stay-within-the-quota)
- [7. Test it without RMS](#7-test-it-without-rms)
- [A device on the network, without RMS](#a-device-on-the-network-without-rms)
- [New versions](#new-versions)
- [Checklist](#checklist)

## Before you begin

```sh
go get github.com/slimcdk/go-teltonika
```

It takes Go 1.26 or newer. The two packages use only the standard library, so nothing else is built into your
program. The module's `go.mod` also names what the command line tool uses: if your application has `cobra`,
`pflag` or `go.yaml.in/yaml/v3` too, `go get` raises them to at least those versions.

| You want to | Use |
|---|---|
| see and manage many devices, wherever they are | [`rms`](https://pkg.go.dev/github.com/slimcdk/go-teltonika/rms), with a token for RMS |
| talk to one device on the same network, for example while it is set up | [`device`](https://pkg.go.dev/github.com/slimcdk/go-teltonika/device), with the device's password |
| do something once, or from a script | [the command line](cli.md) |

## 1. Put RMS behind a type of your own

Say what a router is in your application, with the fields that you use. RMS has over a hundred for a device,
and their names and types follow Teltonika's document.

```go
// Router is a router as this application thinks of one. The types of package rms stay in this file.
type Router struct {
	ID       int64
	Name     string
	Model    string
	Online   bool
	LastSeen time.Time // zero if it has never been connected
}
```

One type knows package `rms`. Everything else knows yours:

```go
// RMS is the application's access to Teltonika's Remote Management System. One is enough: make it when the
// program starts, and share it.
type RMS struct {
	client *rms.Client
}

// NewRMS takes what the application has already: its settings and its logger. A test adds options of its own.
func NewRMS(token string, logger *slog.Logger, opts ...rms.Option) *RMS {
	opts = append([]rms.Option{rms.WithLogger(logger), rms.WithUserAgent("inventory/1.4")}, opts...)
	return &RMS{client: rms.New(token, opts...)}
}

// Routers returns every router that the token can see.
func (r *RMS) Routers(ctx context.Context) ([]Router, error) {
	var routers []Router
	for d, err := range r.client.Devices.ListAll(ctx, nil) {
		if err != nil {
			return nil, fmt.Errorf("list the routers in RMS: %w", err)
		}
		seen, _ := d.LastConnection()
		routers = append(routers, Router{ID: d.ID, Name: d.Name, Model: d.Model, Online: d.Online(), LastSeen: seen})
	}
	return routers, nil
}
```

- **Make one client when the program starts, and share it.** It is safe for concurrent use, and reuses its
  connections.
- **Give it your logger.** It logs each request at debug level, never a token, a query or a body.
- **Get the token from where your other secrets are.** For a token that expires, such as one from OAuth 2.0,
  use [`rms.WithTokenFunc`](../README.md#oauth-20) instead: the client asks for it before every request.
- **Your HTTP client can go along,** with its proxy, tracing or metrics: `rms.WithHTTPClient`. Set its
  `Timeout`: it takes the place of the client's own, which gives up an attempt after two minutes.
- **The context bounds the call as a whole,** retries included. Give it a deadline where somebody waits.

## 2. Let the rest ask for what it needs

The packages have no interfaces, on purpose ([why](adr/0006-no-interfaces-test-against-servers.md)). Write
one where you use it, with the methods that you call there:

```go
// Source is all that Watch needs. *RMS has it, and a test can have one of its own.
type Source interface {
	Routers(ctx context.Context) ([]Router, error)
}
```

```go
// Watch gives update the routers at once and then every interval, until ctx is done. When a round fails, it
// says so in the log, and what update got the last time stays in place. A round has the interval to get its
// answer, so one that never comes does not stop the next.
func Watch(ctx context.Context, source Source, interval time.Duration, logger *slog.Logger, update func([]Router)) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		round, cancel := context.WithTimeout(ctx, interval)
		routers, err := source.Routers(round)
		cancel()
		if err != nil {
			logger.Warn("the routers could not be read", "error", err)
		} else {
			update(routers)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
```

## 3. Replace the requests that you have, one at a time

You may have code that calls RMS with `net/http`. `Client.Do` takes over the request and leaves your types as
they are, so each call can move on a day of its own:

```go
// Reading is from before the application had the client: it decoded RMS's JSON by itself.
type Reading struct {
	ID          int64 `json:"id"`
	Signal      int64 `json:"signal"`
	Temperature int64 `json:"temperature"`
}

// Readings has kept its type and lets the client send the request.
func (r *RMS) Readings(ctx context.Context) ([]Reading, error) {
	var readings []Reading
	query := url.Values{"status": {"online"}, "limit": {"100"}}
	_, err := r.client.Do(ctx, http.MethodGet, "/devices", query, nil, &readings)
	return readings, err
}
```

A value that does not fit its field leaves it at zero, without an error, because RMS does not always send what
its document says. And three answers have no `data` for `Do` to read: take `Users.Current`,
`DeviceConfigurations.Specification` and `Hotspots.ActiveUsers` for those.

Later, a method with types of its own can take its place. This is what goes away:

| What you have | What takes its place |
|---|---|
| `Authorization: Bearer …` on every request | `rms.New(token)` |
| a type with `success`, `data` and `meta` around every answer | nothing: methods and `Do` return what is in `data` |
| a loop with `offset` and `limit` | `for d, err := range client.Devices.ListAll(ctx, nil)` |
| a loop that asks `/status/channel/…` until something has happened | `job.Wait(ctx, nil)`, or `RunCommand` for a command |
| `time.Sleep` after a 429 | the client, which waits as long as RMS asks for and tries twice more. If that is more than a minute, the call fails with `rms.ErrRateLimited` at once |
| fields that are a number one day and text the next | the client, which decodes both |
| a field that Teltonika's document does not have | `Raw`, which every answer's type has |

The documentation of every method begins with the request that it sends: search
[the reference of package `rms`](https://pkg.go.dev/github.com/slimcdk/go-teltonika/rms) for the path that you
call today. [`api-surface.txt`](../api-surface.txt) has the parameters and the fields of every request.

## 4. Start actions without waiting for them

RMS carries out restarts, commands and uploads in the background. In a service, start one, keep the
channel, and ask how it went later, so that nobody holds a connection open for minutes:

```go
// ErrUnknownRouter spares the callers from knowing the errors of package rms.
var ErrUnknownRouter = errors.New("fleet: unknown router")
```

```go
// Restart asks RMS to restart a router, and returns the channel on which RMS tells how it goes.
func (r *RMS) Restart(ctx context.Context, id int64) (channel string, err error) {
	job, err := r.client.Devices.Reboot(ctx, []int64{id})
	if errors.Is(err, rms.ErrNotFound) {
		return "", ErrUnknownRouter
	}
	if err != nil {
		return "", fmt.Errorf("restart router %d: %w", id, err)
	}
	return job.Channel, nil
}

// Restarted waits until a restart has ended, and says whether it worked. It takes nothing but the router's ID and
// the channel, so another process can ask, for as long as RMS keeps the channel: 20 minutes.
func (r *RMS) Restarted(ctx context.Context, id int64, channel string) error {
	report, err := r.client.Job(channel).Wait(ctx, &rms.WaitOptions{Devices: []int64{id}})
	if err != nil {
		return fmt.Errorf("follow the restart of router %d: %w", id, err)
	}
	return report.Err()
}
```

- Name the devices in `WaitOptions` when you follow a job by its channel. Without them `Wait` ends with those
  that have reported so far.
- Stopping `Wait` stops the waiting and not the action.
- To answer at once instead, such as in a web handler, ask with `r.client.Job(channel).Status(ctx)`:
  `report.Done(id)` says whether the restart has ended. Until the first message has come, its error matches
  `rms.ErrNotFound`.
- Once RMS has dropped the channel, `Wait` asks for it for two minutes and gives `rms.ErrJobNotStarted`: nobody
  knows any more how it went. That error matches `rms.ErrNotFound` too, so look for it first.
- A device that is not connected to RMS does not make the request fail. It shows in `report.Err()`.

## 5. Turn the errors into your own

`Restart` above turns `rms.ErrNotFound` into `ErrUnknownRouter`, so whoever calls it need not know package `rms`.
These are worth telling apart:

| Error | What it means for you |
|---|---|
| `rms.ErrNotFound` | The ID is not there, or not for this token. RMS says so with a 404 or a 422, and this matches both |
| `rms.ErrUnauthorized`, `rms.ErrForbidden` | The token is wrong, has expired or lacks a permission. Trying again does not help: tell an operator |
| `rms.ErrInvalid` | RMS did not take the request. `Errors` of `*rms.Error` names the fields |
| `rms.ErrPartial` | It worked for some of the entries. The result comes with the error, so use both |
| `rms.ErrRateLimited` | The quota is used up, see below |
| `rms.ErrUnavailable` | RMS answered 502, 503 or 504. The client has tried again already, so go on with what you have. It has not repeated an action such as a restart: find out whether that happened before you send it again |
| an error that is no `*rms.Error` | Usually no answer came: there was no connection, or the time ran out. It matches none of the others. Treat it like `rms.ErrUnavailable` |

Do not add retries around the client. It repeats what can be repeated. An action such as a restart it sends again
only after a 429, with which RMS says that it did not take the first one.

## 6. Stay within the quota

RMS takes 100,000 requests a month for an application. `ListAll` reads 100 devices in a request, so this is
what it costs to read them all, for every 100 devices:

| Every | Requests in 30 days |
|---|---|
| minute | 43,200 |
| 2 minutes | 21,600 |
| 5 minutes | 8,640 |
| 15 minutes | 2,880 |

So read the list in one place, as `Watch` does, and let everything else use what it got the last time, instead
of asking RMS once for every visitor. `client.RateLimit()` tells how much is left.

## 7. Test it without RMS

Most tests need only your own interface: a slice with a method will do. For the type that calls RMS, let a
server in the test answer in its place:

```go
var quiet = slog.New(slog.DiscardHandler)

// fakeRMS answers a request, by method and path, in RMS's place.
func fakeRMS(t *testing.T, answers map[string]string) *RMS {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer, ok := answers[r.Method+" "+r.URL.Path]
		w.Header().Set("Content-Type", "application/json")
		if !ok {
			w.WriteHeader(http.StatusUnprocessableEntity)
			answer = `{"success":false,"errors":[{"code":"NOT_FOUND","message":"Device not found"}]}`
		}
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(srv.Close)
	return NewRMS("test-token", quiet, rms.WithBaseURL(srv.URL), rms.WithRetryPolicy(rms.RetryPolicy{}))
}
```

```go
func TestRouters(t *testing.T) {
	r := fakeRMS(t, map[string]string{
		"GET /devices": `{"success":true,"data":[{"id":7,"name":"Workshop","model":"RUT204","status":1,"signal":-71}],"meta":{"total":1}}`,
	})
	routers, err := r.Routers(t.Context())
	if err != nil || len(routers) != 1 || routers[0].Name != "Workshop" || !routers[0].Online {
		t.Errorf("routers = %+v, %v", routers, err)
	}
	readings, err := r.Readings(t.Context())
	if err != nil || len(readings) != 1 || readings[0].Signal != -71 {
		t.Errorf("readings = %+v, %v", readings, err)
	}
}
```

`RetryPolicy{}` turns retries off, so a test that answers with an error does not wait. For package `device`,
use `httptest.NewTLSServer`, as [`fleet_test.go`](../examples/fleet/fleet_test.go) does.

## A device on the network, without RMS

A device makes its own certificate, so no authority vouches for it. Read its fingerprint while you have the
device in front of you, and keep it with the address. The client then talks to that device and to no other:

```go
// Enroll reads the certificate of a router that is being set up. Do it once, over a cable, and keep the
// fingerprint beside the router's address.
func Enroll(ctx context.Context, address string) (fingerprint string, err error) {
	return device.FetchFingerprint(ctx, address)
}

// SerialNumber asks a router on the network for its serial number, without RMS. It gives the password to no
// other device than the one that Enroll saw.
func SerialNumber(ctx context.Context, address, password, fingerprint string) (string, error) {
	router, err := device.New(address, device.WithPassword(password), device.WithFingerprint(fingerprint))
	if err != nil {
		return "", err
	}
	status, err := router.SystemStatus(ctx)
	if _, changed := errors.AsType[*device.FingerprintError](err); changed {
		return "", fmt.Errorf("%s has another certificate than when it was set up; was it reset or replaced? %w", address, err)
	}
	if err != nil {
		return "", err
	}
	return status.Manufacturing.Serial, nil
}
```

Which endpoints a device has depends on its model and firmware. What it lacks matches `device.ErrNotFound`,
and the [README](../README.md#firmware-versions) says which firmware the package is checked against.

## New versions

- The module is at v0, so a new version can change its API. `go.mod` keeps you on the one that you chose, and
  the [changelog](../CHANGELOG.md) says what is different.
- Teltonika changes RMS too. The client is compared with their documents every day, and follows them in a new
  version.
- With one type around the client, whatever changes is in one file of yours.

## Checklist

- [ ] One client, made at start-up, with your logger and a `User-Agent` that names your application
- [ ] The token comes from your secrets, and has only
  [the permissions](https://developers.rms.teltonika-networks.com/pages/scopes.html) that you use
- [ ] Only one file or package imports `rms`
- [ ] Every call has a context with a deadline
- [ ] The list of devices is read in one place, at an interval that the quota allows
- [ ] Actions are started and followed separately
- [ ] Your errors, not RMS's, reach the rest of the application
- [ ] The fingerprint of a device is stored, and `device.WithTrustOnFirstUse()` is not in the finished program
