package gpucontrol

import (
	"encoding/json"
	"sort"

	"github.com/mumax/3/cmd/mumax3-server/internal/coordwire"
)

// EnrollmentSpec is an internal, operator-provisioned configuration, not a
// request body. No runtime entry point consumes it yet. ConfigDigest binds the
// effective worker configuration, in addition to the GPU inventory and profiles.
type enrollmentSpec struct {
	AuthorityID      string
	AuthorityLineage string
	RecipientID      string
	HostID           string
	ConfigDigest     string
	Profiles         [][]any
	Control          *coordinationPolicy
}
type effectiveEnrollment struct {
	canonical                                  string
	authorityID, authorityLineage, recipientID string
	profiles                                   map[string]coordwire.Mapping
	devices                                    []string
	control                                    *effectivePolicy
	// Runtime-only initial native eligibility, bound by ConfigDigest.
	nativeEnabled                              []string
}

func validateEnrollment(s enrollmentSpec, inventory []Identity) (*effectiveEnrollment, error) {
	if !coordwire.ValidIdentifier(s.AuthorityID) || !coordwire.ValidUUID(s.AuthorityLineage) || !coordwire.ValidIdentifier(s.RecipientID) || !coordwire.ValidIdentifier(s.HostID) || !validDigest(s.ConfigDigest) || len(s.Profiles) == 0 {
		return nil, ErrIdentity
	}
	if _, err := New(inventory); err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, id := range inventory {
		known[id.UUID] = true
	}
	e := &effectiveEnrollment{authorityID: s.AuthorityID, authorityLineage: s.AuthorityLineage, recipientID: s.RecipientID, profiles: map[string]coordwire.Mapping{}}
	seenScope := map[string]bool{}
	seenGPU := map[string]bool{}
	ordered := []any{}
	prev := ""
	for _, p := range s.Profiles {
		m, err := coordwire.NewMapping(p)
		if err != nil {
			return nil, err
		}
		v := m.Values()
		profile := v[2].(string)
		if v[1] != s.RecipientID || profile <= prev {
			return nil, ErrIdentity
		}
		prev = profile
		ds, err := m.LocalDevices(s.HostID)
		if err != nil {
			return nil, err
		}
		for _, gpu := range ds {
			if !known[gpu] || seenGPU[gpu] {
				return nil, ErrIdentity
			}
			seenGPU[gpu] = true
			e.devices = append(e.devices, gpu)
		}
		for _, b := range v[5].([]any) {
			scope := b.([]any)[0].(string)
			if seenScope[scope] {
				return nil, ErrIdentity
			}
			seenScope[scope] = true
		}
		e.profiles[profile] = m
		ordered = append(ordered, v)
	}
	sort.Strings(e.devices)
	// Canonical encoding includes configuration digest and exact UUID/slot inventory.
	ids := append([]Identity(nil), inventory...)
	sort.Slice(ids, func(i, j int) bool { return ids[i].UUID < ids[j].UUID })
	values := []any{"gmag-mumax-enrollment/1", s.AuthorityID, s.AuthorityLineage, s.RecipientID, s.HostID, s.ConfigDigest, ids, ordered}
	if s.Control != nil {
		policy, err := validatePolicy(*s.Control, e)
		if err != nil {
			return nil, err
		}
		e.control = policy
		values = append(values, policy.canonical)
	}
	raw, err := json.Marshal(values)
	if err != nil {
		return nil, err
	}
	e.canonical = string(raw)
	return e, nil
}

func (e *effectiveEnrollment) identityMatches(o map[string]any, storeID string) bool {
	lineage, err := coordwire.HexUUID(storeID)
	return err == nil && o["authority_id"] == e.authorityID && o["authority_lineage"] == e.authorityLineage && o["recipient_id"] == e.recipientID && o["recipient_lineage"] == lineage
}
