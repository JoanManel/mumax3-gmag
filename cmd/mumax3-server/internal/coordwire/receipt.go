package coordwire

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

var receiptFields = []string{"semantic_sha256", "previous_control_revision", "new_control_revision", "result", "code", "event_id", "committed_at"}

// BuildReceipt prepares the immutable result to commit together with the
// permission and revision. The caller must not expose it before commit.
func BuildReceipt(operation map[string]any, eventID string, committed time.Time) ([]byte, error) {
	b, e := OperationBytes(operation)
	if e != nil {
		return nil, e
	}
	rev, _ := strconv.ParseInt(operation["expected_control_revision"].(string), 10, 64)
	if rev == math.MaxInt64 || eventID == "" || !utf8.ValidString(eventID) || committed.IsZero() {
		return nil, ErrWire
	}
	o := map[string]any{}
	for k, v := range operation {
		o[k] = v
	}
	o["semantic_sha256"] = Digest(b)
	o["previous_control_revision"] = strconv.FormatInt(rev, 10)
	o["new_control_revision"] = strconv.FormatInt(rev+1, 10)
	o["result"] = "committed"
	o["code"] = "applied"
	o["event_id"] = eventID
	o["committed_at"] = committed.UTC().Format(time.RFC3339Nano)
	raw, e := json.Marshal(o)
	if e != nil {
		return nil, e
	}
	if _, e = ParseReceipt(raw); e != nil {
		return nil, e
	}
	return raw, nil
}

// ParseReceipt checks the complete normative receipt independently of its
// storage. Successful validation does not establish current permission.
func ParseReceipt(raw []byte) (map[string]any, error) {
	o, e := parseObject(raw)
	if e != nil {
		return nil, e
	}
	if len(o) != len(fields)+len(receiptFields) {
		return nil, ErrWire
	}
	op := map[string]any{}
	for _, k := range fields {
		op[k] = o[k]
	}
	b, e := OperationBytes(op)
	if e != nil {
		return nil, e
	}
	if o["semantic_sha256"] != Digest(b) || o["previous_control_revision"] != op["expected_control_revision"] || !revision(o["new_control_revision"]) || o["result"] != "committed" || o["code"] != "applied" {
		return nil, ErrWire
	}
	prev, _ := strconv.ParseInt(op["expected_control_revision"].(string), 10, 64)
	next, _ := strconv.ParseInt(o["new_control_revision"].(string), 10, 64)
	if prev == math.MaxInt64 || next != prev+1 {
		return nil, ErrWire
	}
	id, ok := o["event_id"].(string)
	if !ok || id == "" {
		return nil, ErrWire
	}
	ts, ok := o["committed_at"].(string)
	if !ok || !strings.HasSuffix(ts, "Z") {
		return nil, ErrWire
	}
	if _, e = time.Parse(time.RFC3339Nano, ts); e != nil {
		return nil, ErrWire
	}
	return o, nil
}
