package lenient

import (
	"encoding/json"
	"reflect"
	"testing"
)

type inner struct {
	Name string `json:"name"`
}

type self struct {
	ID  int64           `json:"id"`
	Raw json.RawMessage `json:"-"`
}

func (s *self) UnmarshalJSON(b []byte) error {
	type plain self
	if err := Unmarshal(b, (*plain)(s)); err != nil {
		return err
	}
	s.Raw = append(json.RawMessage(nil), b...)
	return nil
}

type embedded struct {
	Base int `json:"base"`
}

type target struct {
	embedded
	Int      int64            `json:"int"`
	Float    float64          `json:"float"`
	Bool     bool             `json:"bool"`
	Text     string           `json:"text"`
	Ptr      *int64           `json:"ptr"`
	List     []int            `json:"list"`
	Map      map[string]int   `json:"map"`
	Inner    inner            `json:"inner"`
	Any      any              `json:"any"`
	Raw      json.RawMessage  `json:"raw"`
	Self     self             `json:"self"`
	Selves   []self           `json:"selves"`
	Skipped  string           `json:"-"`
	Fold     string           // matched case-insensitively as "fold"
	Missing  string           `json:"missing"`
	Numbered []string         `json:"numbered"`
	Objects  map[string]inner `json:"objects"`
}

func TestUnmarshalForgivesMistypedScalars(t *testing.T) {
	in := `{
		"base": "3",
		"int": "42", "float": "1.5", "bool": 1, "text": 1100000001, "ptr": "7",
		"list": ["1", 2, 3.0], "map": [], "inner": [], "any": 5,
		"raw": {"a": [1, 2]}, "self": {"id": "9", "x": true}, "selves": [{"id": 1}, {"id": "2"}],
		"Skipped": "no", "FOLD": "yes", "numbered": {"1": "b", "0": "a"},
		"objects": {"x": {"name": 5}}
	}`
	var got target
	if err := Unmarshal([]byte(in), &got); err != nil {
		t.Fatal(err)
	}
	seven := int64(7)
	want := target{
		embedded: embedded{Base: 3},
		Int:      42, Float: 1.5, Bool: true, Text: "1100000001", Ptr: &seven,
		List: []int{1, 2, 3}, Map: map[string]int{}, Any: 5.0,
		Raw: json.RawMessage(`{"a":[1,2]}`), Fold: "yes", Numbered: []string{"a", "b"},
		Objects: map[string]inner{"x": {Name: "5"}},
	}
	if got.Self.ID != 9 || string(got.Self.Raw) == "" || len(got.Selves) != 2 || got.Selves[1].ID != 2 {
		t.Errorf("self-decoding types: %+v %+v", got.Self, got.Selves)
	}
	got.Self, got.Selves = self{}, nil
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestUnmarshalLeavesUnconvertibleValuesAtZero(t *testing.T) {
	var got struct {
		N    int64   `json:"n"`
		F    float64 `json:"f"`
		Obj  inner   `json:"obj"`
		List []int   `json:"list"`
	}
	if err := Unmarshal([]byte(`{"n": "N/A", "f": "", "obj": [1], "list": "x"}`), &got); err != nil {
		t.Fatal(err)
	}
	if got.N != 0 || got.F != 0 || got.Obj.Name != "" || got.List != nil {
		t.Errorf("got %+v", got)
	}
}

func TestUnmarshalRejectsAWrongShapeAtTheTop(t *testing.T) {
	var list []inner
	if err := Unmarshal([]byte(`{"name": "x"}`), &list); err == nil {
		t.Error("an object decoded into a list")
	}
	var obj inner
	if err := Unmarshal([]byte(`[{"name": "x"}]`), &obj); err == nil {
		t.Error("a list decoded into a struct")
	}
	if err := Unmarshal([]byte(`{`), &obj); err == nil {
		t.Error("broken JSON decoded")
	}
	if err := Unmarshal([]byte(`{}`), obj); err == nil {
		t.Error("a non-pointer was accepted")
	}
}

func TestUnmarshalKeepsLargeIntegers(t *testing.T) {
	var got struct {
		N int64 `json:"n"`
	}
	if err := Unmarshal([]byte(`{"n": 9007199254740993}`), &got); err != nil || got.N != 9007199254740993 {
		t.Errorf("got %d, %v", got.N, err)
	}
}

// An answer can hold keys that differ only by case, which name the same field. The
// outcome must not depend on the order in which Go walks a map.
func TestUnmarshalIsTheSameEveryTime(t *testing.T) {
	type device struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	for range 200 {
		var exact, folded device
		if err := Unmarshal([]byte(`{"id":1,"ID":2,"Id":3,"NAME":"upper","name":"exact"}`), &exact); err != nil {
			t.Fatal(err)
		}
		if exact.ID != 1 || exact.Name != "exact" {
			t.Fatalf("got %+v, want the keys that equal the fields' names", exact)
		}
		if err := Unmarshal([]byte(`{"Id":3,"ID":2}`), &folded); err != nil {
			t.Fatal(err)
		}
		if folded.ID != 2 {
			t.Fatalf("got %+v, want the first key in sorted order", folded)
		}
	}
}
