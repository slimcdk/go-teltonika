// Package lenient decodes JSON into Go values like encoding/json, but forgives the
// type mismatches that Teltonika's APIs make in practice: numbers sent as text, text
// sent as numbers, booleans sent as 0 and 1, an empty list where an object belongs,
// and objects with numbered keys where a list belongs.
//
// A value that cannot be converted at all leaves the target at its zero value instead
// of failing the whole answer; the generated types keep the raw JSON for such cases.
package lenient

import (
	"bytes"
	"encoding"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Unmarshal decodes data into v, which must be a non-nil pointer.
func Unmarshal(data []byte, v any) error {
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return errors.New("lenient: Unmarshal needs a non-nil pointer")
	}
	if u, ok := v.(json.Unmarshaler); ok {
		// The type decodes itself, usually through Unmarshal on a plain copy of it.
		return u.UnmarshalJSON(data)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var x any
	if err := dec.Decode(&x); err != nil {
		return err
	}
	return assign(rv.Elem(), x, true)
}

var unmarshalerType = reflect.TypeFor[json.Unmarshaler]()

// assign stores the decoded JSON value x in dst. top is true for the value Unmarshal
// was called with, where a mismatch of shape is an error rather than a zero value.
func assign(dst reflect.Value, x any, top bool) error {
	if !top && dst.CanAddr() && dst.Addr().Type().Implements(unmarshalerType) {
		b, err := json.Marshal(x)
		if err != nil {
			return err
		}
		return dst.Addr().Interface().(json.Unmarshaler).UnmarshalJSON(b)
	}
	if x == nil {
		dst.SetZero()
		return nil
	}
	if s, ok := x.(string); ok && dst.CanAddr() {
		// Such as a netip.Addr.
		if u, ok := reflect.TypeAssert[encoding.TextUnmarshaler](dst.Addr()); ok {
			if u.UnmarshalText([]byte(s)) != nil {
				dst.SetZero()
			}
			return nil
		}
	}
	switch dst.Kind() {
	case reflect.Pointer:
		if dst.IsNil() {
			dst.Set(reflect.New(dst.Type().Elem()))
		}
		return assign(dst.Elem(), x, false)
	case reflect.Interface:
		dst.Set(reflect.ValueOf(plain(x)))
		return nil
	case reflect.String:
		dst.SetString(text(x))
		return nil
	case reflect.Bool:
		dst.SetBool(truth(x))
		return nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		// Whole numbers first, which keeps integers beyond float64's precision exact.
		if i, err := strconv.ParseInt(strings.TrimSpace(text(x)), 10, 64); err == nil {
			if !dst.OverflowInt(i) {
				dst.SetInt(i)
			}
			return nil
		}
		if f, ok := number(x); ok && !dst.OverflowInt(int64(f)) {
			dst.SetInt(int64(f))
		}
		return nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if f, ok := number(x); ok && f >= 0 && !dst.OverflowUint(uint64(f)) {
			dst.SetUint(uint64(f))
		}
		return nil
	case reflect.Float32, reflect.Float64:
		if f, ok := number(x); ok {
			dst.SetFloat(f)
		}
		return nil
	case reflect.Slice:
		if s, ok := x.(string); ok && dst.Type().Elem().Kind() == reflect.Uint8 {
			b, err := base64.StdEncoding.DecodeString(s) // as encoding/json reads and writes bytes
			if err != nil {
				b = nil
			}
			dst.SetBytes(b)
			return nil
		}
		items, ok := list(x)
		if !ok {
			if top {
				return fmt.Errorf("lenient: cannot decode %s into %s", kind(x), dst.Type())
			}
			dst.SetZero()
			return nil
		}
		s := reflect.MakeSlice(dst.Type(), len(items), len(items))
		for i, it := range items {
			if err := assign(s.Index(i), it, false); err != nil {
				return err
			}
		}
		dst.Set(s)
		return nil
	case reflect.Map:
		obj, ok := x.(map[string]any)
		if !ok {
			if a, isList := x.([]any); isList && len(a) == 0 {
				// PHP sends an empty object as [].
				dst.Set(reflect.MakeMap(dst.Type()))
				return nil
			}
			if top {
				return fmt.Errorf("lenient: cannot decode %s into %s", kind(x), dst.Type())
			}
			dst.SetZero()
			return nil
		}
		m := reflect.MakeMapWithSize(dst.Type(), len(obj))
		kt := dst.Type().Key()
		for k, v := range obj {
			key := reflect.New(kt).Elem()
			if err := assign(key, k, false); err != nil {
				return err
			}
			val := reflect.New(dst.Type().Elem()).Elem()
			if err := assign(val, v, false); err != nil {
				return err
			}
			m.SetMapIndex(key, val)
		}
		dst.Set(m)
		return nil
	case reflect.Struct:
		obj, ok := x.(map[string]any)
		if !ok {
			if a, isList := x.([]any); isList && len(a) == 0 {
				dst.SetZero()
				return nil
			}
			if top {
				return fmt.Errorf("lenient: cannot decode %s into %s", kind(x), dst.Type())
			}
			dst.SetZero()
			return nil
		}
		fields := fieldsOf(dst.Type())
		// Keys that differ only by case name the same field. The key that equals the
		// field's name wins, and otherwise the first in sorted order, so that the
		// result does not depend on the order in which Go walks a map.
		keys := make([]string, 0, len(obj))
		for k := range obj {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		chosen := make(map[*field]string, len(keys))
		for _, k := range keys {
			f := fields.find(k)
			if f == nil {
				continue
			}
			if cur, ok := chosen[f]; !ok || (k == f.name && cur != f.name) {
				chosen[f] = k
			}
		}
		for _, k := range keys {
			f := fields.find(k)
			if f == nil || chosen[f] != k {
				continue
			}
			fv, err := fieldByIndex(dst, f.index)
			if err != nil {
				return err
			}
			if err := assign(fv, obj[k], false); err != nil {
				return err
			}
		}
		return nil
	}
	if top {
		return fmt.Errorf("lenient: cannot decode into %s", dst.Type())
	}
	return nil
}

func kind(x any) string {
	switch x.(type) {
	case map[string]any:
		return "an object"
	case []any:
		return "a list"
	case string:
		return "text"
	case bool:
		return "a boolean"
	}
	return "a number"
}

// plain converts json.Number to float64 for values stored in interfaces, as
// encoding/json does.
func plain(x any) any {
	switch v := x.(type) {
	case json.Number:
		f, _ := v.Float64()
		return f
	case []any:
		for i := range v {
			v[i] = plain(v[i])
		}
	case map[string]any:
		for k := range v {
			v[k] = plain(v[k])
		}
	}
	return x
}

func text(x any) string {
	switch v := x.(type) {
	case string:
		return v
	case json.Number:
		return string(v)
	case bool:
		return strconv.FormatBool(v)
	}
	b, _ := json.Marshal(x)
	return string(b)
}

func truth(x any) bool {
	switch v := x.(type) {
	case bool:
		return v
	case json.Number:
		f, err := v.Float64()
		return err == nil && f != 0
	case string:
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "1", "true", "yes", "on", "enabled":
			return true
		}
	}
	return false
}

func number(x any) (float64, bool) {
	switch v := x.(type) {
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	case bool:
		if v {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

// list returns the entries of a JSON list, or of an object with numbered keys, which
// PHP sends for a list that has lost entries.
func list(x any) ([]any, bool) {
	switch v := x.(type) {
	case []any:
		return v, true
	case map[string]any:
		if len(v) == 0 {
			return nil, true
		}
		keys := make([]int, 0, len(v))
		for k := range v {
			n, err := strconv.Atoi(k)
			if err != nil {
				return nil, false
			}
			keys = append(keys, n)
		}
		sort.Ints(keys)
		out := make([]any, len(keys))
		for i, k := range keys {
			out[i] = v[strconv.Itoa(k)]
		}
		return out, true
	}
	return nil, false
}

// Struct fields by JSON name, following encoding/json's rules: the tag's name, else the
// field's name; "-" skips; embedded structs without a name lend their fields.

type field struct {
	name  string
	index []int
}

type fieldSet struct {
	exact map[string]*field
	fold  map[string]*field
}

func (s *fieldSet) find(name string) *field {
	if f, ok := s.exact[name]; ok {
		return f
	}
	return s.fold[strings.ToLower(name)]
}

var cache sync.Map // reflect.Type → *fieldSet

func fieldsOf(t reflect.Type) *fieldSet {
	if s, ok := cache.Load(t); ok {
		return s.(*fieldSet)
	}
	s := &fieldSet{exact: map[string]*field{}, fold: map[string]*field{}}
	var walk func(t reflect.Type, index []int, depth int)
	walk = func(t reflect.Type, index []int, depth int) {
		for i := range t.NumField() {
			sf := t.Field(i)
			tag := sf.Tag.Get("json")
			if tag == "-" {
				continue
			}
			name, _, _ := strings.Cut(tag, ",")
			idx := append(append([]int(nil), index...), i)
			ft := sf.Type
			if sf.Anonymous && name == "" {
				if ft.Kind() == reflect.Pointer {
					ft = ft.Elem()
				}
				if ft.Kind() == reflect.Struct {
					walk(ft, idx, depth+1)
					continue
				}
			}
			if !sf.IsExported() {
				continue
			}
			if name == "" {
				name = sf.Name
			}
			f := &field{name: name, index: idx}
			// A shallower field wins, as in encoding/json.
			if prev, ok := s.exact[name]; !ok || len(prev.index) > len(idx) {
				s.exact[name] = f
			}
			if prev, ok := s.fold[strings.ToLower(name)]; !ok || len(prev.index) > len(idx) {
				s.fold[strings.ToLower(name)] = f
			}
		}
	}
	walk(t, nil, 0)
	actual, _ := cache.LoadOrStore(t, s)
	return actual.(*fieldSet)
}

// fieldByIndex returns a struct's field by index, allocating nil embedded pointers.
func fieldByIndex(v reflect.Value, index []int) (reflect.Value, error) {
	for i, x := range index {
		if i > 0 && v.Kind() == reflect.Pointer {
			if v.IsNil() {
				if !v.CanSet() {
					return reflect.Value{}, fmt.Errorf("lenient: cannot set embedded pointer of %s", v.Type())
				}
				v.Set(reflect.New(v.Type().Elem()))
			}
			v = v.Elem()
		}
		v = v.Field(x)
	}
	return v, nil
}
