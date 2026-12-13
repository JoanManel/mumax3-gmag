package coordwire

import (
	"encoding/json"
	"reflect"
	"strings"
)

// Mapping is immutable: its canonical bytes are copied at construction and
// all projections return newly decoded values. It is not an authorization.
type Mapping struct{ canonical string }

func NewMapping(values []any) (Mapping, error) {
	b, e := MappingBytes(values)
	if e != nil {
		return Mapping{}, e
	}
	return Mapping{string(b)}, nil
}
func (m Mapping) Values() []any {
	var v []any
	if json.Unmarshal([]byte(m.canonical), &v) != nil {
		return nil
	}
	return v
}
func (m Mapping) Canonical() string { return m.canonical }
func (m Mapping) Digest() string    { return Digest([]byte(m.canonical)) }

// Matches checks the entire operation scope against independently established
// effective mapping, not merely a digest supplied by the requester.
func (m Mapping) Matches(o map[string]any) bool {
	if _, e := OperationBytes(o); e != nil {
		return false
	}
	v := m.Values()
	if len(v) != 6 {
		return false
	}
	scopes := []any{}
	for _, b := range v[5].([]any) {
		scopes = append(scopes, b.([]any)[0])
	}
	return o["recipient_id"] == v[1] && o["profile_id"] == v[2] && o["profile_revision"] == v[3] && o["mapping_digest"] == m.Digest() && reflect.DeepEqual(o["gpu_keys"], v[4]) && reflect.DeepEqual(o["scope"], scopes)
}

// LocalDevices verifies the current MuMax model: one admission scope per GPU,
// with all members on a single known host. Rejects aliases of one GPU.
func (m Mapping) LocalDevices(host string) ([]string, error) {
	v := m.Values()
	if len(v) != 6 || !matches(host, idPattern) {
		return nil, ErrWire
	}
	devices := []string{}
	seen := map[string]bool{}
	for _, b := range v[5].([]any) {
		keys := b.([]any)[1].([]any)
		if len(keys) != 1 {
			return nil, ErrWire
		}
		pair := keys[0].([]any)
		gpu := pair[1].(string)
		if pair[0] != host || seen[gpu] {
			return nil, ErrWire
		}
		seen[gpu] = true
	}
	for _, k := range v[4].([]any) {
		devices = append(devices, k.([]any)[1].(string))
	}
	return devices, nil
}

// UUIDHex and HexUUID preserve all 16 bytes, without generating a new ID.
func UUIDHex(s string) (string, error) {
	if !uid(s) {
		return "", ErrWire
	}
	return strings.ReplaceAll(s, "-", ""), nil
}
func HexUUID(s string) (string, error) {
	if len(s) != 32 {
		return "", ErrWire
	}
	w := s[:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:]
	if !uid(w) {
		return "", ErrWire
	}
	return w, nil
}
func ValidIdentifier(s string) bool { return matches(s, idPattern) }
func ValidUUID(s string) bool       { return uid(s) }
