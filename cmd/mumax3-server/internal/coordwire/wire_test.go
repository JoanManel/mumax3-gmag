package coordwire

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

type vectors struct {
	Mapping struct {
		Values            []any
		Canonical, Sha256 string
	}
	Operation map[string]any
	Positive  []struct {
		Name              string
		Override          map[string]any
		Canonical, Sha256 string
	}
	InvalidOperations [][]any    `json:"invalid_operations"`
	InvalidJSON       []string   `json:"invalid_json_cases"`
	InvalidMappings   []string   `json:"invalid_mappings"`
	UUIDConversion    [][]string `json:"uuid_conversion"`
}

func load(t *testing.T) vectors {
	t.Helper()
	b, e := os.ReadFile("vectors.json")
	if e != nil {
		t.Fatal(e)
	}
	var v vectors
	if e = json.Unmarshal(b, &v); e != nil {
		t.Fatal(e)
	}
	return v
}
func obj(base, overrides map[string]any) map[string]any {
	m := map[string]any{}
	for k, v := range base {
		m[k] = v
	}
	for k, v := range overrides {
		m[k] = v
	}
	return m
}
func raw(v any) []byte {
	b, e := json.Marshal(v)
	if e != nil {
		panic(e)
	}
	return b
}
func TestWireVectors(t *testing.T) {
	v := load(t)
	for _, c := range v.Positive {
		t.Run(c.Name, func(t *testing.T) {
			o, e := ParseOperation(raw(obj(v.Operation, c.Override)))
			if e != nil {
				t.Fatal(e)
			}
			b, e := OperationBytes(o)
			if e != nil || string(b) != c.Canonical || Digest(b) != c.Sha256 {
				t.Fatal(string(b), e)
			}
		})
	}
	for _, c := range v.InvalidOperations {
		t.Run(c[0].(string), func(t *testing.T) {
			if _, e := ParseOperation(raw(obj(v.Operation, map[string]any{c[0].(string): c[1]}))); e == nil {
				t.Fatal(c)
			}
		})
	}
	b := string(raw(v.Operation))
	missing := obj(v.Operation, nil)
	delete(missing, "action")
	cases := map[string]string{"duplicate_key": b[:len(b)-1] + `,"action":"deny"}`, "unknown_key": string(raw(obj(v.Operation, map[string]any{"extra": 0}))), "missing_key": string(raw(missing)), "trailing_value": b + " null", "null_root": "null", "array_root": "[]", "broken_json": "{"}
	for _, name := range v.InvalidJSON {
		t.Run(name, func(t *testing.T) {
			s, ok := cases[name]
			if !ok {
				t.Fatal(name)
			}
			if _, e := ParseOperation([]byte(s)); e == nil {
				t.Fatal(name)
			}
		})
	}
}
func TestMappingVectors(t *testing.T) {
	v := load(t)
	b, e := MappingBytes(v.Mapping.Values)
	if e != nil || string(b) != v.Mapping.Canonical || Digest(b) != v.Mapping.Sha256 || Digest(b) != v.Operation["mapping_digest"] {
		t.Fatal(string(b), e)
	}
	for _, name := range v.InvalidMappings {
		t.Run(name, func(t *testing.T) {
			m := load(t).Mapping.Values
			keys := m[4].([]any)
			bs := m[5].([]any)
			switch name {
			case "unsorted_scope_bindings":
				bs[0], bs[1] = bs[1], bs[0]
			case "duplicate_scope_binding":
				m[5] = append([]any{bs[0]}, bs...)
			case "unsorted_gpu_keys":
				keys[0], keys[2] = keys[2], keys[0]
			case "duplicate_gpu_key":
				m[4] = append([]any{keys[0]}, keys...)
			case "empty_scope_gpu_keys":
				bs[0].([]any)[1] = []any{}
			case "scope_gpu_not_in_union":
				m[4] = keys[:len(keys)-1]
			case "union_gpu_not_in_scope":
				s := bs[0].([]any)
				s[1] = s[1].([]any)[:1]
			default:
				t.Fatal(name)
			}
			if _, e := MappingBytes(m); e == nil {
				t.Fatal(name)
			}
		})
	}
}
func TestUUIDVectors(t *testing.T) {
	for _, c := range load(t).UUIDConversion {
		if !uid(c[0]) || strings.ReplaceAll(c[0], "-", "") != c[1] {
			t.Fatal(c)
		}
		h := c[1]
		if h[:8]+"-"+h[8:12]+"-"+h[12:16]+"-"+h[16:20]+"-"+h[20:] != c[0] {
			t.Fatal(c)
		}
	}
}
