# 0004. Decode answers leniently and keep the raw JSON

- Status: Accepted
- Date: 2026-12-20

## Context

RMS and the device API often answer with other JSON types than their documents describe:

- numbers sent as text, and text sent as numbers;
- booleans sent as 0 and 1;
- an empty list where an object belongs;
- objects with numbered keys where a list belongs.

`encoding/json` fails the whole answer over one such field, so a single documentation
error would break a call.

## Decision

`internal/lenient` decodes like `encoding/json` but converts these mismatches. A value it
cannot convert leaves the field at its zero value instead of failing the answer. The
generated types keep the whole object in `Raw`.

When live tests show that the document is wrong, the fix goes into the model in
`internal/gen/rmsconfig.go` (`FieldTypes`, `ListResults`). The lenient decoder only keeps
calls working until then.

## Consequences

- A call does not fail over a documentation error. A field can end up silently zero,
  which is why `Raw` is there.
- A fuzz test checks that input `encoding/json` accepts decodes to the same value, and
  that no input makes the decoder panic.
