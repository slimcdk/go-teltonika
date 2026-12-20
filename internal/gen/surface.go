package main

import (
	"fmt"
	"sort"
	"strings"
)

// surfaceLines lists every operation of the document with its parameters, request
// fields and answer fields, as facts: names, places, types and whether they are
// required. Descriptions are left out.
func surfaceLines(doc *Document) []string {
	var lines []string
	paths := make([]string, 0, len(doc.Paths))
	for p := range doc.Paths {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		item := doc.Paths[p]
		for _, mo := range item.operations() {
			op := mo.Op
			head := mo.Method + " " + p
			if op.OperationID != "" {
				head += "  (" + op.OperationID + ")"
			}
			if op.Deprecated {
				head += "  deprecated"
			}
			lines = append(lines, head)
			if len(op.Tags) > 0 {
				lines = append(lines, "  tags "+strings.Join(op.Tags, ", "))
			}
			var params []string
			for _, list := range [][]*Parameter{item.Parameters, op.Parameters} {
				for _, prm := range list {
					prm = doc.parameter(prm)
					if prm == nil || prm.Name == "" {
						continue
					}
					params = append(params, fmt.Sprintf("  param %s %s %s%s", prm.In, prm.Name, typeText(doc, prm.Schema), req(prm.Required)))
				}
			}
			sort.Strings(params)
			lines = append(lines, params...)
			if rb := doc.requestBody(op.RequestBody); rb != nil {
				cts := make([]string, 0, len(rb.Content))
				for ct := range rb.Content {
					cts = append(cts, ct)
				}
				sort.Strings(cts)
				for _, ct := range cts {
					lines = append(lines, "  body "+ct+req(rb.Required))
					lines = append(lines, schemaLines(doc, rb.Content[ct].Schema, "    ", "", 0)...)
				}
			}
			codes := make([]string, 0, len(op.Responses))
			for c := range op.Responses {
				codes = append(codes, c)
			}
			sort.Strings(codes)
			for _, c := range codes {
				r := doc.response(op.Responses[c])
				cts := make([]string, 0)
				if r != nil {
					for ct := range r.Content {
						cts = append(cts, ct)
					}
				}
				sort.Strings(cts)
				lines = append(lines, "  answer "+c+" "+strings.Join(cts, ", "))
				if strings.HasPrefix(c, "2") && r != nil {
					for _, ct := range cts {
						lines = append(lines, schemaLines(doc, r.Content[ct].Schema, "    ", "", 0)...)
					}
				}
			}
		}
	}
	return lines
}

func req(required bool) string {
	if required {
		return " required"
	}
	return ""
}

func typeText(doc *Document, s *Schema) string {
	s = doc.flatten(s)
	if s == nil {
		return "any"
	}
	t := s.Type
	if t == "" {
		if len(s.Properties) > 0 {
			t = "object"
		} else {
			t = "any"
		}
	}
	if t == "array" {
		t = "array of " + typeText(doc, s.Items)
	}
	if f := s.FormatString(); f != "" {
		t += " (" + f + ")"
	}
	if s.Nullable {
		t += " nullable"
	}
	if len(s.Enum) > 0 {
		vals := make([]string, 0, len(s.Enum))
		for _, v := range s.Enum {
			vals = append(vals, fmt.Sprint(v))
		}
		t += " [" + strings.Join(vals, "|") + "]"
	}
	return t
}

func schemaLines(doc *Document, s *Schema, indent, prefix string, depth int) []string {
	s = doc.flatten(s)
	if s == nil || depth > 8 {
		return nil
	}
	if s.Type == "array" {
		return schemaLines(doc, s.Items, indent, prefix+"[]", depth+1)
	}
	var out []string
	for _, name := range s.orderedProperties() {
		ps := doc.flatten(s.Properties[name])
		path := prefix + name
		if prefix != "" && !strings.HasSuffix(prefix, "[]") {
			path = prefix + "." + name
		} else if strings.HasSuffix(prefix, "[]") {
			path = prefix + "." + name
		}
		out = append(out, indent+path+" "+typeText(doc, ps)+req(s.isRequired(name)))
		if ps.Type == "array" {
			if it := doc.flatten(ps.Items); it != nil && len(it.Properties) > 0 {
				out = append(out, schemaLines(doc, it, indent, path+"[]", depth+1)...)
			}
		} else if len(ps.Properties) > 0 {
			out = append(out, schemaLines(doc, ps, indent, path, depth+1)...)
		}
	}
	return out
}
