# AGENTS.md

Instructions for coding agents working on this repository. Code that uses the module
never sees this file: it gets `go doc` (pkg.go.dev) and `llms.txt`. Whatever a caller must
know belongs in the godoc of the exported identifier, not only in README.md.

## Map

- `rms/`: the RMS client, package `rms`, imported as `github.com/slimcdk/go-teltonika/rms`.
  The module root has no package.
  - Written by hand: `client.go` (Client options, requests, retries, rate limit),
    `devices.go` (helpers for devices), `errors.go`, `job.go` (background jobs and status
    channels), `page.go`, `time.go`, `doc.go`.
  - Generated, never edited by hand: `rms/*_gen.go`, `rms/operations_gen_test.go` (a call
    of every operation, which `rms/operations_test.go` checks), and `api-surface.txt` at
    the root.
- `device/`: the client for a device's local web API (RutOS), written by hand. Its API
  differs by model and firmware, so it types only the common tasks; `Config`, `SetConfig`
  and `Do` cover the rest. Never disable certificate verification: pin fingerprints.
  Every method that makes a request belongs in `deviceCalls` in `methods_test.go`, which
  checks it against a fake device and, with the build tag `docs`, against Teltonika's
  device API documents (`docs_test.go`); a test fails when one is missing.
- `cmd/go-teltonika`: the CLI (cobra). It uses only the public API of `rms` and `device`;
  results go to stdout as the raw JSON RMS sent, messages to stderr.
  - The help texts are the source of `docs/cli.md`. After a change to a command, run
    `go test ./cmd/go-teltonika -run TestGuide -update`; a test fails when a command has no
    explanation or example, or the page differs from the program.
- `docs/integration.md`: how to take the clients into an application that exists. Its Go
  code is copied from `examples/fleet`, where it is compiled and tested; a test fails when
  the two differ.
- `internal/gen`: the generator. `rmsconfig.go` holds every naming decision: which tag
  becomes which service, method names, result and request type names, type fixes where
  the document is wrong.
- `internal/transport`: request bodies, the response envelope, Retry-After and backoff.
- `internal/lenient`: JSON decoding that forgives the API's type mismatches.
- `spec.lock` records the OpenAPI document the code was generated from; `docs.lock`
  records the developer pages the client follows, by the hash of their text;
  `device-docs.lock` records the newest device API document of each firmware line
  (`go run ./internal/gen -device-docs device-docs.lock`). The docs test checks the
  package device against those documents and against `oldestDocuments`.
- `docs/adr`: the design decisions and why. Add one when a decision changes or a new one
  is made.

## Teltonika's documents

The RMS OpenAPI document and the developer pages carry no license. Never commit them,
copy their text into code, comments or docs, or vendor them in any form. The generator
reads the document from `.cache/` (git-ignored); generated doc comments state facts only
(method, path, operation ID, allowed values) and link to the operation in Teltonika's
reference. The device API documents are downloaded by the docs test and never kept.

The documents are someone else's input, and the daily workflow compiles and runs what is
generated from them. `internal/gen/validate.go` refuses names and values that would
change what the generated source means. When the generator starts writing another kind
of text from the document into source, add it to that check, and write it with `%q` or
through `wrap` where possible. In `.github/workflows/upstream.yml`, keep everything that
touches the documents or runs generated code in the job that can only read the
repository.

## Generating

```sh
go run ./internal/gen -fetch        # download the current document, update spec.lock, generate
go run ./internal/gen               # generate from the cached document that spec.lock names
go run ./internal/gen -table        # print every operation with its service, method and result
go run ./internal/gen -docs docs.lock
```

The generator works from the module root wherever it runs, and writes to `rms/`;
`go generate ./...` runs the plain form.

A method that returns a Job records the devices its request names (`jobDevices` in
`model.go`): the body's `device_id`, or the device ID after `/devices/` in the path, for
operations under `/devices` only, whose status channels report per device.

When the document adds an operation, it lands in a service by its tag. Give it a method
name in `rmsconfig.go` (Methods) if the derived one is poor, and a type name (Results,
Requests) if it returns an entity. The generator fails when two methods of a service would
share a name.

When the live tests show that RMS sends a different JSON type than the document says,
prefer fixing the model in `rmsconfig.go` (FieldTypes, ListResults) over relying on the
lenient decoder, which only keeps the call from failing.

## Checks

Run all of these before every commit. They must pass, and golangci-lint must report 0
issues.

```sh
go mod verify
gofmt -l $(git ls-files '*.go')     # must print nothing
go vet ./... && go vet -tags live,docs ./...
go test -race ./...
go test -tags docs ./device/        # downloads Teltonika's device API documents
GOARCH=386 go test ./...
golangci-lint run --timeout=5m
go mod tidy -diff                   # must print nothing
go run ./internal/gen && git diff --exit-code   # the generated code matches spec.lock
```

Fuzz tests (`Fuzz*`) run their seeds with `go test`. Run them with `-fuzz` after changing
the code they cover, and commit any failing input that `testdata/fuzz` receives, with the
fix.

## Live tests

`rms/live_test.go` (build tag `live`) calls the real API with `TELTONIKA_RMS_TOKEN`. By
default it only reads. `TELTONIKA_RMS_TEST_DEVICE` adds a harmless command (`uptime`) on
that device, and `TELTONIKA_RMS_WRITE_TESTS=1` creates, changes and deletes objects of its
own (a tag, a file, a task group). `device/live_test.go` only reads from a device on the
network (`TELTONIKA_DEVICE_HOST`, `TELTONIKA_DEVICE_PASSWORD`,
`TELTONIKA_DEVICE_FINGERPRINT`). Never add live tests that change devices, credits, users or companies
without a separate opt-in variable, and never write a token, serial number, MAC, IMEI or
other identifier of a real account into the repository: test data is made up.

## Releases

The library is v0: anything may change. Record every user-visible change in CHANGELOG.md
under Unreleased, and move it under a version when tagging `vX.Y.Z`. A pushed tag runs
`release.yml`, which tests again and publishes the CLI with GoReleaser; the release notes
are the tag's section of CHANGELOG.md. `goreleaser check` validates `.goreleaser.yaml`.
