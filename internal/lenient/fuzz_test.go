package lenient

import (
	"encoding/json"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// strict has fields of the kinds the generated types use, where lenient decoding of
// an answer that encoding/json accepts must give what encoding/json gives.
type strict struct {
	ID    int64             `json:"id"`
	Count int               `json:"count"`
	Ratio float64           `json:"ratio"`
	On    bool              `json:"on"`
	Name  string            `json:"name"`
	Opt   *int64            `json:"opt"`
	OptB  *bool             `json:"opt_b"`
	Tags  []string          `json:"tags"`
	IDs   []int64           `json:"ids"`
	Inner inner             `json:"inner"`
	Items []inner           `json:"items"`
	Map   map[string]string `json:"map"`
	Addr  netip.Addr        `json:"addr"`
	Bytes []byte            `json:"bytes"`
	embedded
}

// loose adds the kinds whose decoded form may differ from encoding/json's: raw JSON,
// any, and types that decode themselves.
type loose struct {
	strict
	Any  any             `json:"any"`
	Raw  json.RawMessage `json:"raw"`
	Self *self           `json:"self"`
	List []any           `json:"list"`
}

var fuzzSeeds = []string{
	`{"id":"7","count":"3","on":1,"ratio":"1.5","tags":{"0":"a","1":"b"}}`,
	`{"inner":[],"items":{"1":{"name":"x"}},"map":{"a":1}}`,
	`{"ids":["1",2,"x"],"opt":"","opt_b":"true","base":"4"}`,
	`{"count":1e400,"ratio":"NaN","id":9223372036854775808}`,
	`{"self":{"id":"3"},"any":[1,{"a":null}],"raw":{"b":[]},"list":"x"}`,
	`[]`, `null`, `"text"`, `{"id":{}}`, `{"tags":[null,1,true]}`, `{"ID":5,"NAME":"x","Inner":{"Name":"y"}}`,
	`{"addr":"192.0.2.7","bytes":"aGk="}`, `{"addr":"","bytes":[1,2]}`, `{"addr":"x","bytes":"?"}`,
	`{"id":1,"id":"2","on":false,"on":true}`, `{"ratio":1e-400,"count":-0,"opt":null}`,
}

// FuzzUnmarshal checks that no input makes Unmarshal panic, and that input which
// encoding/json decodes without an error decodes to the same value leniently. Objects
// with keys that differ only by case are left out of the comparison: encoding/json
// takes the last such key in the input, whose order Unmarshal does not see.
func FuzzUnmarshal(f *testing.F) {
	for _, s := range fuzzSeeds {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		var l loose
		_ = Unmarshal(data, &l)

		var got, want strict
		if err := json.Unmarshal(data, &want); err != nil {
			return
		}
		var tree any
		if json.Unmarshal(data, &tree) != nil || hasFoldedDuplicates(tree) {
			return
		}
		if err := Unmarshal(data, &got); err != nil {
			t.Fatalf("encoding/json decodes %q, Unmarshal fails: %v", data, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("decoding %q\n got %+v\nwant %+v", data, got, want)
		}
	})
}

// hasFoldedDuplicates reports whether any object in v has two keys that differ only by
// case.
func hasFoldedDuplicates(v any) bool {
	switch x := v.(type) {
	case map[string]any:
		seen := make(map[string]bool, len(x))
		for k, e := range x {
			f := strings.ToLower(k)
			if seen[f] {
				return true
			}
			seen[f] = true
			if hasFoldedDuplicates(e) {
				return true
			}
		}
	case []any:
		if slices.ContainsFunc(x, hasFoldedDuplicates) {
			return true
		}
	}
	return false
}
