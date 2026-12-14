package protectedworker

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"

	"github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
	"github.com/mumax/3/cmd/mumax3-server/internal/peertransport"
)

const maxRecoveryDevices = 128

// RecoveryReport contains observations only. No value in this report is a
// permission, a drain acknowledgement or a proof of process-tree absence.
type RecoveryReport struct {
	Protocol string
	Mode string
	Revision, ControlRevision string
	RecoveryRequired, FaultObserved, Closed, Quiescing, ConfigurationMismatch bool
	TotalDevices int
	Truncated, StateChanged bool
	Continuity, OriginEvidence, ProcessEvidence, PublicationEvidence string
	Devices []RecoveryDevice
}

type RecoveryDevice struct {
	UUID string
	Slot int
	Activity gpucontrol.Activity
	Uncertain, NativeEnabled, JobRecorded bool
	OperationID, Sequence string
	PeerMatch string
	OriginID string
	Log, Report, Receipt, ContainmentStart, ContainmentEmpty string
 AbortIntent, AbortObservation string
}

// RecoveryInspector retains frozen configured origin credentials in memory for
// explicitly requested queries. Credentials,
// arbitrary persisted peer JSON, diagnostic text and private paths are never
// returned. Inspect itself does no networking, probes or file-content reads.
type RecoveryInspector struct {
	manager *gpucontrol.DurableManager
	spool string
	peers []peerDescriptor
	origins []Config
	querySlot chan struct{}
}

func NewRecoveryInspector(m *gpucontrol.DurableManager, spool string, origins []Config) *RecoveryInspector {
	i := &RecoveryInspector{manager: m, spool: spool, querySlot:make(chan struct{},1)}
	for _, cfg := range origins {
		i.origins=append(i.origins,Config{Origin:cfg.Origin,OriginID:cfg.OriginID,Worker:cfg.Worker,Credential:cfg.Credential,CAPEM:append([]byte(nil),cfg.CAPEM...),RequestTimeout:cfg.RequestTimeout,BulkTimeout:cfg.BulkTimeout,Contain:cfg.Contain,CgroupRoot:cfg.CgroupRoot})
		scheme := "http"
		if len(cfg.CAPEM) != 0 { scheme = "https" }
		i.peers = append(i.peers, peerDescriptor{Protocol:"protected-v1", Address:cfg.Origin,
			OriginID:cfg.OriginID, Worker:cfg.Worker, Scheme:scheme, TrustSHA256:peertransport.Digest(cfg.CAPEM)})
	}
	return i
}

func (i *RecoveryInspector) peerMatch(raw string) (string, string) {
	peer,ok:=parseRecoveryPeer(raw)
	if !ok{return "invalid",""}
	matches := 0
	for _, known := range i.peers {
		if peer == known { matches++ }
	}
	if matches != 1 { return "not_configured", "" }
	return "configured", peer.OriginID
}

// Only metadata for the exact operation-derived basename is inspected. A
// regular file is merely present_unverified, not a valid report or receipt.
func artifact(root *os.Root, name string) string {
	if root == nil { return "unavailable" }
	info, err := root.Lstat(name)
	if os.IsNotExist(err) { return "missing" }
	if err != nil { return "unavailable" }
	if !info.Mode().IsRegular() { return "invalid_type" }
	return "present_unverified"
}

func (i *RecoveryInspector) Inspect() RecoveryReport {
	before := i.manager.ObserveRecovery()
	out := RecoveryReport{
		Protocol:"gmag-mumax-recovery-diagnostics/1", Mode:"standalone",
		Revision:strconv.FormatInt(before.Revision,10), ControlRevision:strconv.FormatInt(before.ControlRevision,10),
		RecoveryRequired:before.RecoveryRequired, FaultObserved:before.FaultObserved, Closed:before.Closed,
		Quiescing:before.Quiescing, ConfigurationMismatch:before.ConfigurationMismatch,
		TotalDevices:len(before.Devices), Truncated:len(before.Devices)>maxRecoveryDevices,
		Continuity:"not_checked", OriginEvidence:"not_checked", ProcessEvidence:"not_checked", PublicationEvidence:"not_checked",
		Devices:[]RecoveryDevice{},
	}
	if before.Managed { out.Mode = "managed" }
	root := i.openSpool()
	if root != nil { defer root.Close() }
	for n,s := range before.Devices {
		if n >= maxRecoveryDevices { break }
		d := RecoveryDevice{UUID:s.Identity.UUID, Slot:s.Identity.Slot, Activity:s.Activity,
			Uncertain:s.Uncertain, NativeEnabled:s.Enabled, JobRecorded:s.JobID!="",
			PeerMatch:"not_applicable", Log:"not_applicable", Report:"not_applicable", Receipt:"not_applicable", ContainmentStart:"not_applicable", ContainmentEmpty:"not_applicable",AbortIntent:"not_applicable",AbortObservation:"not_applicable"}
		if s.Token != (gpucontrol.Token{}) {
			if s.Token.UUID != s.Identity.UUID || s.Token.Sequence == 0 || !validHex(s.Token.OperationID,16) {
				d.PeerMatch = "invalid_token"
				d.Log,d.Report,d.Receipt = "not_checked","not_checked","not_checked"
				d.ContainmentStart,d.ContainmentEmpty="not_checked","not_checked"
 d.AbortIntent,d.AbortObservation="not_checked","not_checked"
			} else {
				d.OperationID = s.Token.OperationID
				d.Sequence = strconv.FormatUint(s.Token.Sequence,10)
				d.PeerMatch,d.OriginID = i.peerMatch(s.Peer)
				d.Log = artifact(root,d.OperationID+".log")
				d.Report = artifact(root,d.OperationID+".report.json")
				d.Receipt = artifact(root,d.OperationID+".receipt.json")
				d.ContainmentStart=artifact(root,d.OperationID+".containment-start.json")
				d.ContainmentEmpty=artifact(root,d.OperationID+".containment-empty.json")
 d.AbortIntent=artifact(root,d.OperationID+".abort-intent.json")
 d.AbortObservation=artifact(root,d.OperationID+".abort-observation.json")
			}
		}
		out.Devices = append(out.Devices,d)
	}
	out.StateChanged = !reflect.DeepEqual(before,i.manager.ObserveRecovery())
	return out
}

func (i *RecoveryInspector) openSpool() *os.Root {
	var root *os.Root
	// Do not inspect an arbitrary supplied path or follow a replaced root
	// symlink. The configured private directory is an operator trust boundary.
	if filepath.IsAbs(i.spool) {
		if info,err := os.Lstat(i.spool); err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
			if candidate,err := os.OpenRoot(i.spool); err == nil {
				if opened,err := candidate.Stat("."); err == nil && os.SameFile(info,opened) {
					root = candidate
				} else { _ = candidate.Close() }
			}
		}
	}
	return root
}

func parseRecoveryPeer(raw string)(peerDescriptor,bool){
	if len(raw) == 0 || len(raw) > 8192 { return peerDescriptor{},false }
	d := json.NewDecoder(bytes.NewBufferString(raw))
	d.DisallowUnknownFields()
	var peer peerDescriptor
	if d.Decode(&peer) != nil || d.Decode(new(any)) != io.EOF { return peerDescriptor{},false }
	// The production descriptor is canonical json.Marshal output. Reject
	// duplicate keys, alternate casing, trailing whitespace and other forms
	// rather than accepting an ambiguous identity from persistent state.
	canonical, err := json.Marshal(peer)
	if err != nil || string(canonical) != raw || peer.Protocol != "protected-v1" ||
		!validHex(peer.OriginID,16) || peer.Worker == "" || peer.Address == "" {
		return peerDescriptor{},false
	}
	return peer,true
}
