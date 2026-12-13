package gpucontrol

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/mumax/3/cmd/mumax3-server/internal/coordwire"
)

const testCoordAddress = "127.0.0.1:8123"

// Fixed synthetic test credential only. Never a real deployment secret.
var testCoordToken = strings.Repeat("ab", 32)

func testPolicy(access ...profileAccess) *coordinationPolicy {
	b, _ := hex.DecodeString(testCoordToken)
	d := sha256.Sum256(b)
	return &coordinationPolicy{TokenSHA256: hex.EncodeToString(d[:]), Profiles: access}
}
func TestCoordinationPolicy(t *testing.T) {
	ids, s := wireFixture()
	s.Control = testPolicy(profileAccess{"Profile-A", false, true})
	e, err := validateEnrollment(s, ids)
	require(t, err)
	if !e.control.authenticate("Bearer "+testCoordToken) || e.control.authenticate("Bearer "+strings.Repeat("cd", 32)) || e.control.authenticate("Bearer "+strings.ToUpper(testCoordToken)) || strings.Contains(e.canonical, testCoordToken) {
		t.Fatal("credential binding")
	}
	o := map[string]any{"profile_id": "Profile-A", "scope": []any{"Scope-A", "Scope-B"}, "action": "deny"}
	if !e.authorizes(o) {
		t.Fatal("deny not authorized")
	}
	o["action"] = "grant"
	if e.authorizes(o) {
		t.Fatal("unexpected grant")
	}
	o["action"] = "deny"
	o["scope"] = []any{"Scope-A"}
	if e.authorizes(o) {
		t.Fatal("partial scope")
	}
	s.Control.Profiles[0].Grant = true
	if e.control.access["Profile-A"].Grant {
		t.Fatal("mutable ACL")
	}
	other, err := validateEnrollment(s, ids)
	require(t, err)
	if other.canonical == e.canonical {
		t.Fatal("policy not persisted")
	}
	s.Control.Profiles = append(s.Control.Profiles, s.Control.Profiles[0])
	_, err = validateEnrollment(s, ids)
	expect(t, err, ErrIdentity)
	for _, a := range []string{"localhost:1", "192.168.1.1:1", "127.0.0.1:0", "[::]:1", "127.0.0.1:65536"} {
		if loopbackAddress(a) {
			t.Fatal(a)
		}
	}
	if !loopbackAddress("[::1]:8000") || !loopbackAddress(testCoordAddress) {
		t.Fatal("loopback rejected")
	}
}
func coordRequest(h http.Handler, method, path, token string, body []byte, remote string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://"+testCoordAddress+path, bytes.NewReader(body))
	r.RemoteAddr = remote
	r.Header.Set("Content-Type", "application/json")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func coordCall(t *testing.T, h http.Handler, method, path, token string, body []byte, want int) []byte {
	t.Helper()
	w := coordRequest(h, method, path, token, body, "127.0.0.1:1234")
	if w.Code != want {
		t.Fatalf("%s %s: got %d want %d %s", method, path, w.Code, want, w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("missing no-store")
	}
	return w.Body.Bytes()
}
func statusProfile(t *testing.T, h http.Handler) map[string]any {
	t.Helper()
	var status map[string]any
	require(t, json.Unmarshal(coordCall(t, h, "GET", coordinationPrefix+"status", testCoordToken, nil, 200), &status))
	if status["protocol"] != coordinationProtocol || status["authority_state"] != "healthy" {
		t.Fatal(status)
	}
	p := status["profiles"].([]any)
	if len(p) != 1 {
		t.Fatal(status)
	}
	return p[0].(map[string]any)
}
func TestCoordinationHTTPProtected(t *testing.T) {
	path, marker := protectedPaths(t)
	ids, s := wireFixture()
	s.Control = testPolicy(profileAccess{"Profile-A", true, true})
	m, err := initializeProtected(path, marker, ids, s)
	require(t, err)
	defer func() { _ = m.Close() }()
	h, err := newCoordinationHandler(m, testCoordAddress, 8192, 128)
	require(t, err)
	status := coordinationPrefix + "status"
	permission := coordinationPrefix + "permission"
	lookup := coordinationPrefix + "operations/"
	coordCall(t, h, "GET", status, "", nil, 401)
	coordCall(t, h, "GET", status, strings.Repeat("cd", 32), nil, 401)
	if w := coordRequest(h, "GET", status, testCoordToken, nil, "192.0.2.1:1234"); w.Code != 403 {
		t.Fatal(w.Code)
	}
	coordCall(t, h, "POST", "/control/v1/permission", testCoordToken, []byte(`{}`), 404)
	coordCall(t, h, "POST", permission, testCoordToken, []byte(`{`), 400)
	coordCall(t, h, "POST", permission, testCoordToken, []byte(`{}`), 422)
	coordCall(t, h, "POST", permission, testCoordToken, bytes.Repeat([]byte(" "), 8193), 422)
	if p := statusProfile(t, h); p["logical_drained"] != true || p["last_operation_id"] != nil {
		t.Fatal(p)
	}
	require(t, m.SetEnabled(wireA, true))
	require(t, m.SetEnabled(wireB, true))
	grant := wireOp(t, m, "grant", "33333333-4444-5555-6666-777777777777", "2")
	partial := wireOp(t, m, "grant", grant["operation_id"].(string), "2")
	partial["scope"] = []any{"Scope-A"}
	coordCall(t, h, "POST", permission, testCoordToken, wireRaw(t, partial), 403)
	bad := wireOp(t, m, "grant", grant["operation_id"].(string), "2")
	bad["authority_lineage"] = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	coordCall(t, h, "POST", permission, testCoordToken, wireRaw(t, bad), 409)
	body := coordCall(t, h, "POST", permission, testCoordToken, wireRaw(t, grant), 200)
	if _, err := coordwire.ParseReceipt(body); err != nil {
		t.Fatal(err)
	}
	if p := statusProfile(t, h); p["logical_drained"] != false {
		t.Fatal(p)
	}
	token, err := m.BeginClaim(wireA, "peer")
	require(t, err)
	deny := wireOp(t, m, "deny", "44444444-5555-6666-7777-888888888888", "3")
	coordCall(t, h, "POST", permission, testCoordToken, wireRaw(t, deny), 200)
	if p := statusProfile(t, h); p["logical_drained"] != false {
		t.Fatal("active claim", p)
	}
	require(t, m.ResolveClaim(token, NoGrant, ""))
	if p := statusProfile(t, h); p["logical_drained"] != true {
		t.Fatal(p)
	}
	replay := coordCall(t, h, "POST", permission, testCoordToken, wireRaw(t, grant), 200)
	got := coordCall(t, h, "GET", lookup+grant["operation_id"].(string), testCoordToken, nil, 200)
	if !bytes.Equal(body, replay) || !bytes.Equal(body, got) || m.Snapshot()[0].Eligible() {
		t.Fatal("replay effect")
	}
	grant["reservation_id"] = "55555555-6666-7777-8888-999999999999"
	coordCall(t, h, "POST", permission, testCoordToken, wireRaw(t, grant), 409)
	coordCall(t, h, "GET", lookup+"55555555-6666-7777-8888-999999999999", testCoordToken, nil, 404)
	h.stop()
	coordCall(t, h, "GET", status, testCoordToken, nil, 423)
	require(t, m.Close())
	m, err = openProtected(path, marker, ids, s)
	require(t, err)
	h, err = newCoordinationHandler(m, testCoordAddress, 8192, 128)
	require(t, err)
	if got = coordCall(t, h, "GET", lookup+grant["operation_id"].(string), testCoordToken, nil, 200); !bytes.Equal(body, got) {
		t.Fatal("receipt lost")
	}
	require(t, os.Remove(marker))
	coordCall(t, h, "GET", status, testCoordToken, nil, 503)
	coordCall(t, h, "GET", lookup+grant["operation_id"].(string), testCoordToken, nil, 503)
	expect(t, m.Close(), ErrPersistence)
}
func TestCoordinationHTTPProjectionAndPolicy(t *testing.T) {
	path, marker := protectedPaths(t)
	ids, s := wireFixture()
	a, b := []any{"Host-A", wireA}, []any{"Host-A", wireB}
	s.Profiles = [][]any{{"gmag-gpu-mapping/1", s.RecipientID, "Profile-A", "1", []any{a}, []any{[]any{"Scope-A", []any{a}}}}, {"gmag-gpu-mapping/1", s.RecipientID, "Profile-B", "1", []any{b}, []any{[]any{"Scope-B", []any{b}}}}}
	s.Control = testPolicy(profileAccess{"Profile-A", false, true})
	m, err := initializeProtected(path, marker, ids, s)
	require(t, err)
	defer func() { _ = m.Close() }()
	h, err := newCoordinationHandler(m, testCoordAddress, 8192, 128)
	require(t, err)
	p := statusProfile(t, h)
	if p["profile_id"] != "Profile-A" {
		t.Fatal(p)
	}
	o := wireOp(t, m, "grant", "33333333-4444-5555-6666-777777777777", "0")
	o["scope"] = []any{"Scope-A"}
	coordCall(t, h, "POST", coordinationPrefix+"permission", testCoordToken, wireRaw(t, o), 403)
	// The private native authority can create a synthetic historical receipt
	// outside the HTTP ACL in this test, to exercise non-disclosure at lookup.
	bmap := m.store.enrollment.profiles["Profile-B"]
	v := bmap.Values()
	o["profile_id"] = v[2]
	o["profile_revision"] = v[3]
	o["mapping_digest"] = bmap.Digest()
	o["gpu_keys"] = v[4]
	o["scope"] = []any{"Scope-B"}
	o["action"] = "deny"
	_, err = m.wirePermission(wireRaw(t, o))
	require(t, err)
	absent := coordCall(t, h, "GET", coordinationPrefix+"operations/44444444-5555-6666-7777-888888888888", testCoordToken, nil, 404)
	hidden := coordCall(t, h, "GET", coordinationPrefix+"operations/"+o["operation_id"].(string), testCoordToken, nil, 404)
	if !bytes.Equal(absent, hidden) {
		t.Fatal("receipt existence leak")
	}
	coordCall(t, h, "POST", coordinationPrefix+"permission", testCoordToken, wireRaw(t, o), 403)
	require(t, m.Close())
	s.Control = testPolicy(profileAccess{"Profile-A", true, true})
	_, err = openProtected(path, marker, ids, s)
	expect(t, err, ErrPersistence)
}
