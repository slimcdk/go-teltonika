# 0002. Generate the RMS client from Teltonika's OpenAPI document, with our own generator

- Status: Accepted
- Date: 2026-12-20

## Context

Teltonika describes the RMS API in an OpenAPI document of 263 operations. The document
changes without notice, and it carries no license. The API has traits that a generic
client describes poorly:

- Answers wrap the result in an envelope, with paging totals and status channels in
  `meta`.
- Lists page with `offset` and `limit`.
- Actions run in the background and report through status channels.
- Some operations answer 207 when they succeed for only some of the entries.
- The document's types are sometimes wrong (see [0004](0004-lenient-decoding.md)).

We looked at oapi-codegen, ogen and openapi-generator. They would give one flat client
that exposes the envelope as types. ogen decodes strictly, so the mistyped fields would
fail at run time. Jobs, paging iterators, partial success and readable names would need
custom templates or a hand-written layer on top.

## Decision

`internal/gen` reads the document and writes the `rms` package:

- services grouped by the document's tags, with names chosen by hand in
  `internal/gen/rmsconfig.go`;
- the envelope handled once, in the client's core;
- an iterator for every paged list, and a `Job` for every background action.

The document is never committed:

- `spec.lock` records its address and hash, and `.cache/` holds it locally.
- `api-surface.txt` lists its operations, parameters and fields, as facts only, so that
  a change shows up as a readable diff.
- Generated doc comments state facts and link to the operation in Teltonika's API
  reference instead of copying its descriptions.

## Consequences

- We maintain the generator. In return, naming and the shape of the API are ours.
- A change to the document becomes a regenerated diff in a pull request
  ([0008](0008-check-against-teltonikas-documents.md)).
- The generator also writes a call of every operation
  (`rms/operations_gen_test.go`). The calls are checked against the method, path and
  parameter names in the document, so a generator mistake fails the tests.
