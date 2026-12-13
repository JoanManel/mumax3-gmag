// Package coordwire implements syntax and canonical bytes for G0.3 v1.
// It does not authenticate, enroll, resolve mapping or authorize effects.
package coordwire

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var ErrWire = errors.New("invalid G0.3 wire value")
var fields = strings.Fields("protocol action operation_id reservation_id authority_id authority_lineage recipient_id recipient_lineage expected_control_revision profile_id profile_revision mapping_digest gpu_keys scope")
var idPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]*$`)

const uuidPattern = `[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`

var uuidRE = regexp.MustCompile(`^` + uuidPattern + `$`)
var gpuRE = regexp.MustCompile(`^GPU-` + uuidPattern + `$`)
var revRE = regexp.MustCompile(`^(0|[1-9][0-9]{0,18})$`)
var digestRE = regexp.MustCompile(`^[0-9a-f]{64}$`)

func matches(v any, pattern *regexp.Regexp) bool {
	s, ok := v.(string)
	return ok && pattern.MatchString(s)
}
func uid(v any) bool { return matches(v, uuidRE) && v != "00000000-0000-0000-0000-000000000000" }
func revision(v any) bool {
	if !matches(v, revRE) {
		return false
	}
	_, err := strconv.ParseInt(v.(string), 10, 64)
	return err == nil
}
func keys(v any) (map[string]bool, error) {
	a, ok := v.([]any)
	if !ok || len(a) == 0 {
		return nil, ErrWire
	}
	result := map[string]bool{}
	prev := ""
	for _, item := range a {
		p, ok := item.([]any)
		if !ok || len(p) != 2 || !matches(p[0], idPattern) || !matches(p[1], gpuRE) {
			return nil, ErrWire
		}
		key := p[0].(string) + "\x00" + p[1].(string)
		if key <= prev {
			return nil, ErrWire
		}
		prev = key
		result[key] = true
	}
	return result, nil
}

// ParseOperation rejects duplicate keys, unknown fields and trailing JSON.
// A transport caller must impose configured message and identifier limits.
func parseObject(raw []byte) (map[string]any, error) {
	if !utf8.Valid(raw) {
		return nil, ErrWire
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	t, e := d.Token()
	if e != nil || t != json.Delim('{') {
		return nil, ErrWire
	}
	o := map[string]any{}
	for d.More() {
		t, e = d.Token()
		if e != nil {
			return nil, ErrWire
		}
		k, ok := t.(string)
		if !ok {
			return nil, ErrWire
		}
		if _, ok = o[k]; ok {
			return nil, ErrWire
		}
		var v any
		if d.Decode(&v) != nil {
			return nil, ErrWire
		}
		o[k] = v
	}
	t, e = d.Token()
	if e != nil || t != json.Delim('}') {
		return nil, ErrWire
	}
	if _, e = d.Token(); e != io.EOF {
		return nil, ErrWire
	}
	return o, nil
}

func ParseOperation(raw []byte) (map[string]any, error) {
	o, e := parseObject(raw)
	if e != nil {
		return nil, e
	}
	if _, e = OperationBytes(o); e != nil {
		return nil, e
	}
	return o, nil
}

func OperationBytes(o map[string]any) ([]byte, error) {
	if len(o) != len(fields) {
		return nil, ErrWire
	}
	vals := make([]any, 0, len(fields))
	for _, f := range fields {
		v, ok := o[f]
		if !ok {
			return nil, ErrWire
		}
		vals = append(vals, v)
	}
	if o["protocol"] != "gmag-gpu-control/1" || (o["action"] != "grant" && o["action"] != "deny") {
		return nil, ErrWire
	}
	for _, f := range []string{"operation_id", "reservation_id", "authority_lineage", "recipient_lineage"} {
		if !uid(o[f]) {
			return nil, ErrWire
		}
	}
	for _, f := range []string{"authority_id", "recipient_id", "profile_id"} {
		if !matches(o[f], idPattern) {
			return nil, ErrWire
		}
	}
	if !revision(o["expected_control_revision"]) || !revision(o["profile_revision"]) || !matches(o["mapping_digest"], digestRE) {
		return nil, ErrWire
	}
	if _, e := keys(o["gpu_keys"]); e != nil {
		return nil, e
	}
	a, ok := o["scope"].([]any)
	if !ok || len(a) == 0 {
		return nil, ErrWire
	}
	prev := ""
	for _, v := range a {
		if !matches(v, idPattern) || v.(string) <= prev {
			return nil, ErrWire
		}
		prev = v.(string)
	}
	return json.Marshal(vals)
}

func MappingBytes(v []any) ([]byte, error) {
	if len(v) != 6 || v[0] != "gmag-gpu-mapping/1" || !matches(v[1], idPattern) || !matches(v[2], idPattern) || !revision(v[3]) {
		return nil, ErrWire
	}
	union, e := keys(v[4])
	if e != nil {
		return nil, e
	}
	a, ok := v[5].([]any)
	if !ok || len(a) == 0 {
		return nil, ErrWire
	}
	covered := map[string]bool{}
	prev := ""
	for _, item := range a {
		b, ok := item.([]any)
		if !ok || len(b) != 2 || !matches(b[0], idPattern) || b[0].(string) <= prev {
			return nil, ErrWire
		}
		prev = b[0].(string)
		ks, e := keys(b[1])
		if e != nil {
			return nil, e
		}
		for k := range ks {
			if !union[k] {
				return nil, ErrWire
			}
			covered[k] = true
		}
	}
	if len(covered) != len(union) {
		return nil, ErrWire
	}
	return json.Marshal(v)
}
func Digest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
