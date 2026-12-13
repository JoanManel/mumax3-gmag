package gpucontrol

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"reflect"
	"strings"

	"github.com/mumax/3/cmd/mumax3-server/internal/coordwire"
)

// The credential's digest and explicit profile/action ACL are immutable
// enrollment data. Secrets are provisioned outside Git, not stored in SQLite.
// A credential covers entire disjoint profiles, never a partial GPU scope.
type profileAccess struct {
	ProfileID   string
	Grant, Deny bool
}
type coordinationPolicy struct {
	TokenSHA256 string
	Profiles    []profileAccess
}
type effectivePolicy struct {
	canonical []any
	digest    [32]byte
	access    map[string]profileAccess
}

func validatePolicy(p coordinationPolicy, e *effectiveEnrollment) (*effectivePolicy, error) {
	if !validDigest(p.TokenSHA256) || len(p.Profiles) == 0 {
		return nil, ErrIdentity
	}
	d, _ := hex.DecodeString(p.TokenSHA256)
	out := &effectivePolicy{access: map[string]profileAccess{}}
	copy(out.digest[:], d)
	prev := ""
	values := []any{}
	for _, a := range p.Profiles {
		if _, ok := e.profiles[a.ProfileID]; !ok || a.ProfileID <= prev {
			return nil, ErrIdentity
		}
		prev = a.ProfileID
		out.access[a.ProfileID] = a
		values = append(values, []any{a.ProfileID, a.Grant, a.Deny})
	}
	out.canonical = []any{"gmag-mumax-control-policy/1", p.TokenSHA256, values}
	return out, nil
}
func (p *effectivePolicy) authenticate(header string) bool {
	if p == nil || !strings.HasPrefix(header, "Bearer ") {
		return false
	}
	secret := strings.TrimPrefix(header, "Bearer ")
	b, e := hex.DecodeString(secret)
	if e != nil || len(b) != 32 || hex.EncodeToString(b) != secret {
		return false
	}
	h := sha256.Sum256(b)
	return subtle.ConstantTimeCompare(h[:], p.digest[:]) == 1
}
func profileScope(p coordwire.Mapping) []any {
	scopes := []any{}
	for _, b := range p.Values()[5].([]any) {
		scopes = append(scopes, b.([]any)[0])
	}
	return scopes
}
func (e *effectiveEnrollment) scopeAuthorized(o map[string]any) bool {
	if e.control == nil {
		return false
	}
	id, ok := o["profile_id"].(string)
	if !ok {
		return false
	}
	if _, ok = e.control.access[id]; !ok {
		return false
	}
	return reflect.DeepEqual(o["scope"], profileScope(e.profiles[id]))
}
func (e *effectiveEnrollment) authorizes(o map[string]any) bool {
	if !e.scopeAuthorized(o) {
		return false
	}
	a := e.control.access[o["profile_id"].(string)]
	action := o["action"]
	return action == "grant" && a.Grant || action == "deny" && a.Deny
}
