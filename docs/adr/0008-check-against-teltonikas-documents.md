# 0008. Check the clients against Teltonika's documents continuously

- Status: Accepted
- Date: 2026-12-21
- Corrected: 2026-12-21. The first version ran everything in one job that could write to
  the repository. The section on what the workflow may do is new.

## Context

Teltonika changes the RMS API document and the developer pages without notice, and
publishes a new device API document with each firmware. None of them may be copied into
the repository.

## Decision

A workflow (`.github/workflows/upstream.yml`) runs every day:

1. It fetches the RMS document, the developer pages and the index of device API
   documents, and records them by hash in `spec.lock`, `docs.lock` and
   `device-docs.lock`.
2. It regenerates the client and runs the tests, including the generated call of every
   operation.
3. It checks the `device` package against the newest device API documents, with
   `go test -tags docs ./device/`.
4. It lists the changes to the RMS API with oasdiff, breaking ones marked. The previous
   document is kept in the Actions cache, not in the repository.
5. It opens or updates a pull request with all of this.

On every push, the Tests workflow checks that the generated code matches `spec.lock`, and
runs the device check too.

The workflow compiles and runs code that is generated from a document someone else
controls, and a tool from a third party (oasdiff). Neither gets the right to write to
the repository:

- The generator refuses a document with names or values that would change what the
  generated code means: operation IDs and paths with anything but plain characters,
  property and parameter names that cannot stand in a struct tag, and enum values and
  tags with control characters. A line break in an operation ID would otherwise end its
  comment and turn the rest into code.
- The job that fetches, generates, tests and runs oasdiff has a read-only token, which is
  not kept in the checkout. It hands its changes on as a patch.
- A second job, which can write, runs nothing from outside. It applies the patch, after
  checking that it touches only generated files and lock files, and opens the pull
  request.

The device check walks the documents' schemas itself. kin-openapi can load Teltonika's
documents, but its validation rejects them (default values outside their enums). It
would also bring 14 modules for what amounts to resolving local `$ref`s and walking
properties.

## Consequences

- A change reaches a pull request within a day, with evidence of what it breaks. Merging
  stays a person's decision.
- The checks depend on Teltonika's sites being up. The downloads retry, and a failure
  shows in the workflow.
