package coordwire

import (
	"encoding/json"
	"testing"
	"time"
)

func TestEffectiveMapping(t *testing.T) {
	v := load(t)
	m, e := NewMapping(v.Mapping.Values)
	if e != nil || !m.Matches(v.Operation) {
		t.Fatal(e)
	}
	// The digest alone must not authorize a partial or different scope.
	for _, change := range []map[string]any{{"scope": []any{"Scope.A"}}, {"gpu_keys": v.Operation["gpu_keys"].([]any)[:1]}, {"profile_revision": "1"}, {"profile_id": "Other"}, {"recipient_id": "Other"}} {
		if m.Matches(obj(v.Operation, change)) {
			t.Fatal(change)
		}
	}
	v.Mapping.Values[1] = "changed"
	m.Values()[1] = "changed"
	if !m.Matches(v.Operation) {
		t.Fatal("mapping alias changed immutable state")
	}
	if _, e = m.LocalDevices("Host-A"); e == nil {
		t.Fatal("multi-host admitted")
	}
	keys := v.Operation["gpu_keys"].([]any)[:2]
	local, e := NewMapping([]any{"gmag-gpu-mapping/1", "MuMax.A", "P", "1", keys, []any{[]any{"A", []any{keys[0]}}, []any{"B", []any{keys[1]}}}})
	if e != nil {
		t.Fatal(e)
	}
	ds, e := local.LocalDevices("Host-A")
	if e != nil || len(ds) != 2 {
		t.Fatal(ds, e)
	}
	alias, e := NewMapping([]any{"gmag-gpu-mapping/1", "MuMax.A", "P", "1", keys[:1], []any{[]any{"A", keys[:1]}, []any{"B", keys[:1]}}})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = alias.LocalDevices("Host-A"); e == nil {
		t.Fatal("scope alias admitted")
	}
}
func TestCompleteReceipt(t *testing.T) {
	v := load(t)
	o := obj(v.Operation, nil)
	now := time.Date(2026, 12, 12, 22, 0, 0, 123, time.FixedZone("local", 3600))
	b, e := BuildReceipt(o, "event-1", now)
	if e != nil {
		t.Fatal(e)
	}
	r, e := ParseReceipt(b)
	if e != nil {
		t.Fatal(e)
	}
	if r["semantic_sha256"] != v.Positive[0].Sha256 || r["previous_control_revision"] != "0" || r["new_control_revision"] != "1" || r["committed_at"] != "2026-12-12T21:00:00.000000123Z" || r["event_id"] != "event-1" {
		t.Fatal(r)
	}
	for _, change := range []map[string]any{{"semantic_sha256": "bad"}, {"action": "grant"}, {"new_control_revision": "2"}, {"previous_control_revision": "1"}, {"committed_at": "2026-12-12T22:00:00+01:00"}, {"event_id": ""}, {"result": "rejected"}, {"code": "other"}, {"extra": 1}} {
		raw, _ := json.Marshal(obj(r, change))
		if _, e = ParseReceipt(raw); e == nil {
			t.Fatal(change)
		}
	}
	missing := obj(r, nil)
	delete(missing, "reservation_id")
	if _, e = ParseReceipt(raw(missing)); e == nil {
		t.Fatal("missing field")
	}
	dup := append(append([]byte(nil), b[:len(b)-1]...), []byte(",\"code\":\"applied\"}")...)
	if _, e = ParseReceipt(dup); e == nil {
		t.Fatal("duplicate field")
	}
	o["expected_control_revision"] = "9223372036854775807"
	if _, e = BuildReceipt(o, "event-1", now); e == nil {
		t.Fatal("revision overflow")
	}
}
func TestUUIDHelpers(t *testing.T) {
	for _, c := range load(t).UUIDConversion {
		h, e := UUIDHex(c[0])
		if e != nil || h != c[1] {
			t.Fatal(h, e)
		}
		w, e := HexUUID(h)
		if e != nil || w != c[0] {
			t.Fatal(w, e)
		}
	}
	if _, e := HexUUID("00000000000000000000000000000000"); e == nil {
		t.Fatal("nil")
	}
}
