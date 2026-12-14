package main

import (
	"fmt"
	"strings"

	"github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
)

// claimLegacy checks permission separately for each peer. Any RPC error is
// ambiguous: the remote GiveJob may already have assigned work. No retry
// against another peer is allowed until the operation is reconciled.
func claimLegacy(m *gpucontrol.Manager, uuid string, peers []string, call func(string) (string, error)) (string, gpucontrol.Token, error) {
	for _, peer := range peers {
		token, err := m.BeginClaim(uuid, peer)
		if err != nil { return "", gpucontrol.Token{}, err }
		id, err := call(peer)
		if err != nil || (id != "" && strings.TrimSpace(id) != id) {
			if e := m.ResolveClaim(token, gpucontrol.Ambiguous, ""); e != nil { return "", token, e }
			return "", token, fmt.Errorf("legacy claim outcome uncertain: %v", err)
		}
		if id == "" {
			if err := m.ResolveClaim(token, gpucontrol.NoGrant, ""); err != nil { return "", token, err }
			continue
		}
		if err := m.ResolveClaim(token, gpucontrol.Granted, id); err != nil { return "", token, err }
		return id, token, nil
	}
	return "", gpucontrol.Token{}, nil
}
