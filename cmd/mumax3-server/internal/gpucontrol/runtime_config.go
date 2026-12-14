package gpucontrol

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

// EffectiveWorker describes the already validated values the controlled worker
// will actually use. It is not a user-provided fingerprint. The caller must
// use these exact paths, origin settings and environment and must not reload
// them inside an admitted epoch. No plaintext credential is persisted.
type EffectiveWorker struct {
	Database, NvidiaSMI, Executable, WorkDir, SpoolDir, Cache, CgroupRoot string
	AdminListen, AdminToken                                               string
	UUIDs, Environment                                                    []string
	Origins                                                               []EffectiveOrigin
	ProbeTimeout, RequestTimeout, HeartbeatInterval, PollInterval         time.Duration
 BulkTimeout time.Duration
 SimulationGUI bool
 SimulationKill bool
 SimulationGUIRemote []string
}
type EffectiveOrigin struct {
	Address, OriginID, Worker, Credential string
	CA                                    []byte
}
type CoordinationOptions struct {
	Marker, Listen, CredentialFile                     string
	AuthorityID, AuthorityLineage, RecipientID, HostID string
	Profiles                                           [][]any
	Access                                             []CoordinationProfileAccess
	// Explicit native safety eligibility at fresh initialization; nil is legacy deny-only.
	NativeEnabledUUIDs                                 []string
	MaxBodyBytes                                       int64
	MaxIdentifierBytes                                 int
}
type CoordinationProfileAccess struct {
	ProfileID   string
	Grant, Deny bool
}

// Managed runtime uses a stable explicit child environment, not volatile
// process/session variables inherited from a service manager. Windows must
// provide SystemRoot explicitly (Go otherwise adds it at process launch).
func NormalizeWorkerEnvironment(env []string) ([]string, error) {
	if env == nil {
		return nil, ErrIdentity
	}
	out := append([]string{}, env...)
	seen := map[string]bool{}
	for _, entry := range out {
		key, value, ok := strings.Cut(entry, "=")
		if !ok || key == "" || strings.ContainsRune(entry, 0) {
			return nil, ErrIdentity
		}
		if runtime.GOOS == "windows" {
			key = strings.ToUpper(key)
			if key == "SYSTEMROOT" && value == "" {
				return nil, ErrIdentity
			}
		}
		if seen[key] {
			return nil, ErrIdentity
		}
		seen[key] = true
	}
	if runtime.GOOS == "windows" && !seen["SYSTEMROOT"] {
		return nil, ErrIdentity
	}
	sort.Strings(out)
	return out, nil
}
func credentialFingerprint(token string) (string, error) {
	raw, e := hex.DecodeString(token)
	if e != nil || len(raw) != 32 || hex.EncodeToString(raw) != token {
		return "", ErrIdentity
	}
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:]), nil
}
func hashBytes(raw []byte) string { h := sha256.Sum256(raw); return hex.EncodeToString(h[:]) }
func directoryIdentity(path string, optional bool) (string, error) {
	if optional && path == "" {
		return "", nil
	}
	if !filepath.IsAbs(path) {
		return "", ErrIdentity
	}
	resolved, e := filepath.EvalSymlinks(path)
	if e != nil {
		return "", ErrIdentity
	}
	info, e := os.Stat(resolved)
	if e != nil || !info.IsDir() {
		return "", ErrIdentity
	}
	return resolved, nil
}
func statePath(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", ErrIdentity
	}
	parent, e := directoryIdentity(filepath.Dir(path), false)
	if e != nil {
		return "", e
	}
	return filepath.Join(parent, filepath.Base(path)), nil
}
func binaryFingerprint(path string) ([]string, error) {
	if !filepath.IsAbs(path) {
		return nil, ErrIdentity
	}
	resolved, e := filepath.EvalSymlinks(path)
	if e != nil {
		return nil, ErrIdentity
	}
	info, e := os.Stat(resolved)
	if e != nil || !info.Mode().IsRegular() {
		return nil, ErrIdentity
	}
	f, e := os.Open(resolved)
	if e != nil {
		return nil, ErrIdentity
	}
	defer f.Close()
	opened, e := f.Stat()
	if e != nil || !os.SameFile(info, opened) {
		return nil, ErrIdentity
	}
	h := sha256.New()
	n, e := io.Copy(h, f)
	if e != nil || n != opened.Size() {
		return nil, ErrIdentity
	}
	after, e := os.Stat(resolved)
	if e != nil || !os.SameFile(opened, after) || after.Size() != opened.Size() || !after.ModTime().Equal(opened.ModTime()) {
		return nil, ErrIdentity
	}
	return []string{filepath.Clean(path), resolved, hex.EncodeToString(h.Sum(nil))}, nil
}

// nativeEligibility validates the explicitly configured initial native permission.
// An empty (non-nil) list is a deliberate native veto for every GPU.
func nativeEligibility(o CoordinationOptions, inventory []Identity) ([]string, error) {
	if o.NativeEnabledUUIDs == nil {
		return nil, nil
	}
	known := make(map[string]bool, len(inventory))
	for _, id := range inventory {
		known[id.UUID] = true
	}
	out := append([]string{}, o.NativeEnabledUUIDs...)
	sort.Strings(out)
	for i, uuid := range out {
		if !known[uuid] || (i > 0 && out[i-1] == uuid) {
			return nil, ErrIdentity
		}
	}
	return out, nil
}

func effectiveFingerprint(w EffectiveWorker, o CoordinationOptions, inventory []Identity, token string) (string, error) {
	if !loopbackAddress(w.AdminListen) || !loopbackAddress(o.Listen) || o.MaxBodyBytes <= 0 || o.MaxIdentifierBytes <= 0 || w.ProbeTimeout <= 0 || w.RequestTimeout <= 0 || w.BulkTimeout < 0 || (w.BulkTimeout != 0 && w.BulkTimeout < w.RequestTimeout) || w.HeartbeatInterval <= 0 || w.PollInterval < time.Second || len(w.Origins) == 0 || len(w.UUIDs) != len(inventory) || len(inventory) == 0 {
		return "", ErrIdentity
	}
	_, ap, _ := net.SplitHostPort(w.AdminListen)
	_, cp, _ := net.SplitHostPort(o.Listen)
	a, _ := strconv.Atoi(ap)
	c, _ := strconv.Atoi(cp)
	if a == c {
		return "", ErrIdentity
	}
	if _, e := New(inventory); e != nil {
		return "", e
	}
	for _, id := range inventory {
		if id.Slot >= len(w.UUIDs) || w.UUIDs[id.Slot] != id.UUID {
			return "", ErrIdentity
		}
	}
	db, e := statePath(w.Database)
	if e != nil {
		return "", e
	}
	marker, e := statePath(o.Marker)
	if e != nil {
		return "", e
	}
	rel, e := filepath.Rel(filepath.Dir(db), filepath.Dir(marker))
	if e == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", ErrIdentity
	}
	if !filepath.IsAbs(o.CredentialFile) {
		return "", ErrIdentity
	}
	probe, e := binaryFingerprint(w.NvidiaSMI)
	if e != nil {
		return "", e
	}
	exe, e := binaryFingerprint(w.Executable)
	if e != nil {
		return "", e
	}
	dirs := []any{}
	for i, p := range []string{w.WorkDir, w.SpoolDir, w.Cache, w.CgroupRoot} {
		v, e := directoryIdentity(p, i >= 2)
		if e != nil {
			return "", e
		}
		dirs = append(dirs, []string{p, v})
	}
	env, e := NormalizeWorkerEnvironment(w.Environment)
	if e != nil {
		return "", e
	}
	envRaw, e := json.Marshal(env)
	if e != nil {
		return "", e
	}
	admin, e := credentialFingerprint(w.AdminToken)
	if e != nil {
		return "", e
	}
	coord, e := credentialFingerprint(token)
	if e != nil || coord == admin {
		return "", ErrIdentity
	}
	origins := []any{}
	seen := map[string]bool{}
	for _, origin := range w.Origins {
		secret, e := credentialFingerprint(origin.Credential)
		if e != nil || secret == coord || secret == admin || !validID(origin.OriginID) || seen[origin.OriginID] || origin.Worker == "" || strings.TrimSpace(origin.Worker) != origin.Worker {
			return "", ErrIdentity
		}
		host, port, e := net.SplitHostPort(origin.Address)
		ip := net.ParseIP(host)
		n, pe := strconv.Atoi(port)
		if e != nil || pe != nil || n <= 0 || n > 65535 || strconv.Itoa(n) != port || ip == nil || ip.IsUnspecified() || (!ip.IsLoopback() && len(origin.CA) == 0) {
			return "", ErrIdentity
		}
		seen[origin.OriginID] = true
		origins = append(origins, []any{origin.Address, origin.OriginID, origin.Worker, secret, hashBytes(origin.CA)})
	}
	// Fixed field order, hashes of binaries, trust bundles, credentials and
	// environment; exact origin/slot order matters for scheduling. Only the
	// resulting digest is stored with enrollment, not this descriptor.
	native, e := nativeEligibility(o, inventory)
	if e != nil {
		return "", e
	}
	// Preserve the fingerprint of legacy deny-only configurations. Explicit
	// native eligibility, including an empty list, creates a distinct enrollment.
	var initialNative any = ""
	if native != nil {
		initialNative = native
	}
	descriptor := []any{"gmag-mumax-effective-worker/1", runtime.GOOS, runtime.GOARCH, db, marker, filepath.Clean(o.CredentialFile), probe, exe, dirs, w.UUIDs, origins, hashBytes(envRaw), w.AdminListen, admin, o.Listen, o.MaxBodyBytes, o.MaxIdentifierBytes, int64(w.ProbeTimeout), int64(w.RequestTimeout), int64(w.HeartbeatInterval), int64(w.PollInterval), true, initialNative}
 // Preserve old enrollment when the effective timeout is unchanged.
 if w.BulkTimeout!=0&&w.BulkTimeout!=w.RequestTimeout{descriptor=append(descriptor,[]any{"bulk-timeout",int64(w.BulkTimeout)})}
 if w.SimulationGUI{descriptor=append(descriptor,[]any{"simulation-gui","loopback-gateway-v1"})}
 if w.SimulationKill{
  if !w.SimulationGUI{return "",ErrIdentity}
  descriptor=append(descriptor,[]any{"operator-kill","explicit-native-termination-retain-v1"})
 }
 if len(w.SimulationGUIRemote)>0{
  if !w.SimulationGUI{return "",ErrIdentity}
  descriptor=append(descriptor,[]any{"simulation-gui-remote-v1",w.SimulationGUIRemote})
 }
 raw,e:=json.Marshal(descriptor)
	if e != nil {
		return "", ErrIdentity
	}
	return hashBytes(raw), nil
}

// PreparedManagedWorker freezes the verified desired configuration before any
// DB operation. No handler or listener is constructed during preparation.
type PreparedManagedWorker struct {
	database, marker, address string
	inventory                 []Identity
	enrollment                *effectiveEnrollment
	maxBody                   int64
	maxIdentifier             int
}

func PrepareManagedWorker(w EffectiveWorker, o CoordinationOptions, inventory []Identity) (*PreparedManagedWorker, error) {
	token, e := ReadCoordinationCredential(o.CredentialFile)
	if e != nil {
		return nil, e
	}
	return prepareManagedWorker(w, o, inventory, token)
}
func prepareManagedWorker(w EffectiveWorker, o CoordinationOptions, inventory []Identity, token string) (*PreparedManagedWorker, error) {
	fingerprint, e := effectiveFingerprint(w, o, inventory, token)
	if e != nil {
		return nil, e
	}
	digest, e := credentialFingerprint(token)
	if e != nil {
		return nil, e
	}
	policy := &coordinationPolicy{TokenSHA256: digest}
	for _, a := range o.Access {
		// Grant-capable enrollment requires explicit native eligibility.
		if a.Grant && o.NativeEnabledUUIDs == nil {
			return nil, ErrBlocked
		}
		policy.Profiles = append(policy.Profiles, profileAccess{a.ProfileID, a.Grant, a.Deny})
	}
	enrollment, e := validateEnrollment(enrollmentSpec{AuthorityID: o.AuthorityID, AuthorityLineage: o.AuthorityLineage, RecipientID: o.RecipientID, HostID: o.HostID, ConfigDigest: fingerprint, Profiles: o.Profiles, Control: policy}, inventory)
	if e != nil {
		return nil, e
	}
	if len(enrollment.devices) != len(inventory) || len(enrollment.control.access) != len(enrollment.profiles) {
		return nil, ErrIdentity
	}
	enrollment.nativeEnabled, e = nativeEligibility(o, inventory)
	if e != nil {
		return nil, e
	}
	return &PreparedManagedWorker{database: w.Database, marker: o.Marker, address: o.Listen, inventory: append([]Identity(nil), inventory...), enrollment: enrollment, maxBody: o.MaxBodyBytes, maxIdentifier: o.MaxIdentifierBytes}, nil
}
func (p *PreparedManagedWorker) Initialize() error {
	if p.enrollment.nativeEnabled == nil {
		return ErrIdentity
	}
	for _, path := range []string{p.database, p.marker} {
		if _, e := os.Lstat(path); !os.IsNotExist(e) {
			return ErrIdentity
		}
	}
	m, e := initializeMode(p.database, p.inventory, p.enrollment.devices, p.enrollment, p.marker)
	if e != nil {
		return e
	}
	return m.Close()
}
func (p *PreparedManagedWorker) Open(verify func() error) (*ManagedWorkerRuntime, error) {
	if verify == nil {
		return nil, ErrIdentity
	}
	if e := verify(); e != nil {
		return nil, e
	}
	m, e := openMode(p.database, p.inventory, p.enrollment.devices, p.enrollment, p.marker)
	if e != nil {
		return nil, e
	}
	// Freeze the allocation control plane before exposing any runtime caller.
	m.manualReadOnly = true
	m.configGuard = verify
	h, e := newCoordinationHandler(m, p.address, p.maxBody, p.maxIdentifier)
	if e != nil {
		return nil, errors.Join(e, m.Close())
	}
	return &ManagedWorkerRuntime{m, h}, nil
}

// ManagedWorkerRuntime owns the protected manager and separate handler. The
// executable mounts it explicitly. The caller must join the worker loop and
// stop listeners before Close; unfinished work prevents a clean checkpoint.
type ManagedWorkerRuntime struct {
	manager *DurableManager
	handler *coordinationHandler
}

func (r *ManagedWorkerRuntime) VerifyConfiguration() error {
	r.manager.mu.Lock()
	defer r.manager.mu.Unlock()
	return r.manager.checkConfigLocked()
}

func (r *ManagedWorkerRuntime) Manager() *DurableManager { return r.manager }
func (r *ManagedWorkerRuntime) Handler() http.Handler    { return r.handler }
func (r *ManagedWorkerRuntime) Quiesce() error           { e := r.manager.Quiesce(); r.handler.stop(); return e }
func (r *ManagedWorkerRuntime) Close() error             { return errors.Join(r.Quiesce(), r.manager.Close()) }
