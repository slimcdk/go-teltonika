package main

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"
)

// The generator writes names and values from the document into Go source: operation IDs
// and paths into comments, property names into struct tags, enum values into comments
// and constants. checkDocument rejects the ones that could change what that source
// means, such as a line break in an operation ID, which would end its comment and turn
// the rest into code. The daily workflow compiles and runs what the generator writes.

var (
	pathPattern        = regexp.MustCompile(`^/[A-Za-z0-9_.~/{}-]*$`)
	operationIDPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]*$`)
)

// checkDocument returns an error that names what the generator will not write into
// source, or nil.
func checkDocument(data []byte) error {
	var root any
	if err := yaml.Unmarshal(data, &root); err != nil {
		return fmt.Errorf("read the document: %w", err)
	}
	var bad []string
	note := func(what, s string) { bad = append(bad, fmt.Sprintf("%s %q", what, s)) }

	var walk func(v any, key string)
	object := func(get func(string) (any, bool), each func(func(key string, v any))) {
		if _, isParameter := get("in"); isParameter {
			if name, ok := get("name"); ok && !validName(fmt.Sprint(name)) {
				note("the parameter name", fmt.Sprint(name))
			}
		}
		if id, ok := get("operationId"); ok && !operationIDPattern.MatchString(fmt.Sprint(id)) {
			note("the operation ID", fmt.Sprint(id))
		}
		each(func(key string, v any) { walk(v, key) })
	}
	names := func(key string, each func(func(key string, v any))) {
		each(func(name string, _ any) {
			switch {
			case key == "properties" && !validName(name):
				note("the property name", name)
			case key == "paths" && !pathPattern.MatchString(name):
				note("the path", name)
			}
		})
	}
	walk = func(v any, key string) {
		switch x := v.(type) {
		case map[string]any:
			each := func(f func(string, any)) {
				for k, e := range x {
					f(k, e)
				}
			}
			names(key, each)
			object(func(k string) (any, bool) { e, ok := x[k]; return e, ok }, each)
		case map[any]any:
			// The YAML decoder gives this for a mapping with keys that are not text,
			// such as the status codes of an operation's answers.
			each := func(f func(string, any)) {
				for k, e := range x {
					f(fmt.Sprint(k), e)
				}
			}
			names(key, each)
			object(func(k string) (any, bool) { e, ok := x[k]; return e, ok }, each)
		case []any:
			for _, e := range x {
				if s, isText := e.(string); isText && (key == "enum" || key == "tags") && !clean(s) {
					note(map[string]string{"enum": "the enum value", "tags": "the tag"}[key], s)
				}
				walk(e, key)
			}
		}
	}
	walk(root, "")
	if len(bad) == 0 {
		return nil
	}
	sort.Strings(bad)
	bad = slices.Compact(bad)
	more := ""
	if len(bad) > 1 {
		more = fmt.Sprintf(", and %d more", len(bad)-1)
	}
	return fmt.Errorf("the document holds %s%s, which the generator does not write into Go source", bad[0], more)
}

// validName reports whether a property or parameter name can stand in a struct tag: the
// characters encoding/json accepts there, which leaves out quotes, the backquote, the
// backslash, the comma and control characters.
func validName(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r):
		case strings.ContainsRune("!#$%&()*+-./:;<=>?@[]^_{|}~ ", r):
		default:
			return false
		}
	}
	return true
}

// clean reports whether text can stand in a line comment: it has no control
// characters, so no line break.
func clean(s string) bool {
	return !strings.ContainsFunc(s, unicode.IsControl)
}
