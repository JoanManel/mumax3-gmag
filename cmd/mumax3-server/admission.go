package main

import (
	"fmt"
	"net/http"
	"io"
	"net/url"
	"context"
	"time"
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
		if err != nil || (id != "" && !validLegacyJob(peer, id)) {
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

// A legacy grant is a job ID rooted at the responding peer. Reject malformed
// responses instead of launching a process with an untrusted target.
func validLegacyJob(peer, id string) bool {
	if strings.ContainsAny(id, "\r\n\t\\?#") || strings.TrimSpace(id) != id { return false }
	u, err := url.Parse("http://" + id)
	if err != nil || u.Host != peer || u.User != nil || u.RawQuery != "" || u.Fragment != "" { return false }
	parts := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")
	if len(parts) < 2 || !strings.HasSuffix(parts[len(parts)-1], ".mx3") { return false }
	for _, part := range parts { if part == "" || part == "." || part == ".." { return false } }
	return true
}

// Unlike the upstream generic GET client, a claim must not follow redirects
// or be automatically retried on a reused connection. Any failure is ambiguous.
func legacyClaimRPC(ctx context.Context, peer, node string) (string, error) {
	transport := &http.Transport{DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 2*time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	u := url.URL{Scheme:"http", Host:peer, Path:"/do/GiveJob/"+node}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil { return "", err }
	resp, err := client.Do(req)
	if err != nil { return "", err }
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK { return "", fmt.Errorf("claim HTTP status %d",resp.StatusCode) }
	const maxReply = 64*1024
	b, err := io.ReadAll(io.LimitReader(resp.Body,maxReply+1))
	if err != nil { return "",err }
	if len(b)>maxReply { return "",fmt.Errorf("claim reply exceeds limit") }
	return string(b),nil
}
