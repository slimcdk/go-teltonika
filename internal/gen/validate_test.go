package main

import (
	"strings"
	"testing"
)

const goodDocument = `
openapi: 3.0.0
paths:
  /devices/{id}/hotspots/{index}/users:
    get:
      operationId: deviceHotspotUsers
      tags: [device hotspots]
      parameters:
        - {name: id, in: path, schema: {type: integer}}
        - {name: "filter[status]", in: query, schema: {type: string, enum: [online, "not online"]}}
      responses:
        200:
          content:
            application/json:
              schema:
                type: object
                properties:
                  data:
                    type: object
                    properties:
                      last_connection_at: {type: string}
                      tx/rx: {type: integer}
`

func TestCheckDocumentAcceptsOrdinaryNames(t *testing.T) {
	if err := checkDocument([]byte(goodDocument)); err != nil {
		t.Fatal(err)
	}
}

// Each change puts something into the document that would change the meaning of the
// generated source, were it written there.
func TestCheckDocumentRejectsWhatWouldChangeTheSource(t *testing.T) {
	for name, tc := range map[string]struct{ old, new, want string }{
		"a line break in an operation ID": {
			"operationId: deviceHotspotUsers", `operationId: "x\nfunc init() { panic(1) }\n//"`, "operation ID"},
		"a line break in a path": {
			"/devices/{id}/hotspots/{index}/users:", `"/devices/{id}\nfunc init() {}":`, "path"},
		"a backquote in a property name": {
			"last_connection_at:", "\"a`b\":", "property name"},
		"a quote in a property name under a numeric status code": {
			"tx/rx:", `'a"b':`, "property name"},
		"a comma in a property name": {
			"last_connection_at:", `"id,string":`, "property name"},
		"a backquote in a parameter name": {
			`name: "filter[status]"`, "name: \"a`b\"", "parameter name"},
		"a line break in an enum value": {
			`"not online"`, `"not\nonline"`, "enum value"},
		"a line break in a tag": {
			"tags: [device hotspots]", `tags: ["device\nhotspots"]`, "tag"},
	} {
		doc := strings.Replace(goodDocument, tc.old, tc.new, 1)
		if doc == goodDocument {
			t.Fatalf("%s: the document has no %q", name, tc.old)
		}
		err := checkDocument([]byte(doc))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want one about the %s", name, err, tc.want)
		}
	}
}
