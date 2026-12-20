package main

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

// The subset of OpenAPI 3.0 the generator reads. YAML and JSON documents both load
// through the YAML decoder, since JSON is YAML.

type Document struct {
	OpenAPI    string               `yaml:"openapi"`
	Info       Info                 `yaml:"info"`
	Paths      map[string]*PathItem `yaml:"paths"`
	Components Components           `yaml:"components"`
}

type Info struct {
	Title   string `yaml:"title"`
	Version string `yaml:"version"`
}

type Components struct {
	Schemas       map[string]*Schema      `yaml:"schemas"`
	Responses     map[string]*Response    `yaml:"responses"`
	Parameters    map[string]*Parameter   `yaml:"parameters"`
	RequestBodies map[string]*RequestBody `yaml:"requestBodies"`
}

type PathItem struct {
	Parameters []*Parameter `yaml:"parameters"`
	Get        *Operation   `yaml:"get"`
	Post       *Operation   `yaml:"post"`
	Put        *Operation   `yaml:"put"`
	Patch      *Operation   `yaml:"patch"`
	Delete     *Operation   `yaml:"delete"`
}

func (p *PathItem) operations() []struct {
	Method string
	Op     *Operation
} {
	var out []struct {
		Method string
		Op     *Operation
	}
	for _, m := range []struct {
		name string
		op   *Operation
	}{{"GET", p.Get}, {"POST", p.Post}, {"PUT", p.Put}, {"PATCH", p.Patch}, {"DELETE", p.Delete}} {
		if m.op != nil {
			out = append(out, struct {
				Method string
				Op     *Operation
			}{m.name, m.op})
		}
	}
	return out
}

type Operation struct {
	OperationID string               `yaml:"operationId"`
	Tags        []string             `yaml:"tags"`
	Summary     string               `yaml:"summary"`
	Description string               `yaml:"description"`
	Parameters  []*Parameter         `yaml:"parameters"`
	RequestBody *RequestBody         `yaml:"requestBody"`
	Responses   map[string]*Response `yaml:"responses"`
	Deprecated  bool                 `yaml:"deprecated"`
}

type Parameter struct {
	Ref         string  `yaml:"$ref"`
	Name        string  `yaml:"name"`
	In          string  `yaml:"in"`
	Required    bool    `yaml:"required"`
	Description string  `yaml:"description"`
	Schema      *Schema `yaml:"schema"`
	Style       string  `yaml:"style"`
	Explode     *bool   `yaml:"explode"`
}

type RequestBody struct {
	Ref      string                `yaml:"$ref"`
	Required bool                  `yaml:"required"`
	Content  map[string]*MediaType `yaml:"content"`
}

type Response struct {
	Ref         string                `yaml:"$ref"`
	Description string                `yaml:"description"`
	Content     map[string]*MediaType `yaml:"content"`
}

type MediaType struct {
	Schema *Schema `yaml:"schema"`
}

type Schema struct {
	Ref                  string             `yaml:"$ref"`
	Type                 string             `yaml:"type"`
	Format               any                `yaml:"format"`
	Description          string             `yaml:"description"`
	Properties           map[string]*Schema `yaml:"properties"`
	PropertyOrder        []string           `yaml:"-"`
	Required             []string           `yaml:"required"`
	Items                *Schema            `yaml:"items"`
	Enum                 []any              `yaml:"enum"`
	Nullable             bool               `yaml:"nullable"`
	AllOf                []*Schema          `yaml:"allOf"`
	OneOf                []*Schema          `yaml:"oneOf"`
	AnyOf                []*Schema          `yaml:"anyOf"`
	AdditionalProperties any                `yaml:"additionalProperties"`
	Deprecated           bool               `yaml:"deprecated"`
}

// UnmarshalYAML keeps the order the document lists properties in, so generated
// structs follow the documentation's order.
func (s *Schema) UnmarshalYAML(n *yaml.Node) error {
	type plain Schema
	if err := n.Decode((*plain)(s)); err != nil {
		return err
	}
	if n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value != "properties" || n.Content[i+1].Kind != yaml.MappingNode {
			continue
		}
		props := n.Content[i+1].Content
		for j := 0; j+1 < len(props); j += 2 {
			s.PropertyOrder = append(s.PropertyOrder, props[j].Value)
		}
	}
	return nil
}

// FormatString returns the format as text; some documents give a list of formats.
func (s *Schema) FormatString() string {
	switch f := s.Format.(type) {
	case string:
		return f
	case nil:
		return ""
	default:
		return fmt.Sprint(f)
	}
}

// Load reads an OpenAPI document from a file.
func Load(path string) (*Document, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var d Document
	if err := yaml.Unmarshal(b, &d); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return &d, nil
}

// refName returns the last element of a local reference such as
// "#/components/schemas/device".
func refName(ref string) string {
	return ref[strings.LastIndex(ref, "/")+1:]
}

// Resolution of local references. Chains of references are followed; a reference that
// points nowhere resolves to an empty value, so a broken document degrades to loose
// types instead of failing the build.

func (d *Document) schema(s *Schema) *Schema {
	for i := 0; s != nil && s.Ref != "" && i < 32; i++ {
		next, ok := d.Components.Schemas[refName(s.Ref)]
		if !ok {
			return &Schema{}
		}
		s = next
	}
	return s
}

func (d *Document) parameter(p *Parameter) *Parameter {
	for i := 0; p != nil && p.Ref != "" && i < 32; i++ {
		next, ok := d.Components.Parameters[refName(p.Ref)]
		if !ok {
			return &Parameter{}
		}
		p = next
	}
	return p
}

func (d *Document) response(r *Response) *Response {
	for i := 0; r != nil && r.Ref != "" && i < 32; i++ {
		next, ok := d.Components.Responses[refName(r.Ref)]
		if !ok {
			return &Response{}
		}
		r = next
	}
	return r
}

func (d *Document) requestBody(b *RequestBody) *RequestBody {
	for i := 0; b != nil && b.Ref != "" && i < 32; i++ {
		next, ok := d.Components.RequestBodies[refName(b.Ref)]
		if !ok {
			return &RequestBody{}
		}
		b = next
	}
	return b
}

// flatten merges allOf parts into one object schema and resolves references, so the
// caller sees one level of properties.
func (d *Document) flatten(s *Schema) *Schema {
	s = d.schema(s)
	if s == nil {
		return &Schema{}
	}
	if len(s.AllOf) == 0 {
		return s
	}
	out := &Schema{Type: "object", Properties: map[string]*Schema{}, Nullable: s.Nullable, Description: s.Description}
	add := func(part *Schema) {
		for _, name := range part.orderedProperties() {
			if _, seen := out.Properties[name]; !seen {
				out.PropertyOrder = append(out.PropertyOrder, name)
			}
			out.Properties[name] = part.Properties[name]
		}
		out.Required = append(out.Required, part.Required...)
		if part.Type != "" && part.Type != "object" && len(part.Properties) == 0 {
			out.Type = part.Type
			out.Items = part.Items
			out.Format = part.Format
			out.Enum = part.Enum
		}
	}
	for _, part := range s.AllOf {
		add(d.flatten(part))
	}
	if len(s.Properties) > 0 {
		add(s)
	}
	return out
}

// orderedProperties returns the property names in the document's order, with any the
// order missed sorted at the end.
func (s *Schema) orderedProperties() []string {
	seen := map[string]bool{}
	var out []string
	for _, n := range s.PropertyOrder {
		if _, ok := s.Properties[n]; ok && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	var rest []string
	for n := range s.Properties {
		if !seen[n] {
			rest = append(rest, n)
		}
	}
	sort.Strings(rest)
	return append(out, rest...)
}

func (s *Schema) isRequired(name string) bool {
	for _, r := range s.Required {
		if r == name {
			return true
		}
	}
	return false
}
