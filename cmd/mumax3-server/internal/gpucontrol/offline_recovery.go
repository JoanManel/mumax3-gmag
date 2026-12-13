package gpucontrol

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mumax/3/cmd/mumax3-server/internal/continuity"
)

// This inspector is deliberately separate from localdb.Open and Open.
// It accepts a detached, stable, operator-provided evidence snapshot only.
// No database recovery, runtime authority, GPU probe or network is started.
const maxOfflineDB = 64 * 1024 * 1024
const maxOfflineDevices = 128

type OfflineRecoveryReport struct {
	Protocol string
	Source string
	SchemaVersion int
	Revision, ControlRevision string
	ControllerDirty, RecoveryRequired bool
	TotalDevices int
	Truncated bool
	CheckpointDigest, Witness, PhysicalIdentity, ProcessEvidence, OriginEvidence string
	Devices []OfflineRecoveryDevice
 evidence RecoverySnapshot // private in-process evidence; never encoded
}

// EvidenceSnapshot returns a detached, unverified copy for the offline
// artifact inspector. This is not a runtime authority or a public projection.
func(r OfflineRecoveryReport) EvidenceSnapshot() RecoverySnapshot {
 s:=r.evidence
 s.Devices=append([]Status(nil),s.Devices...)
 return s
}

type OfflineRecoveryDevice struct {
	UUID string
	Slot int
	NativeEnabled, Managed, ExternalAllowed bool
	Activity Activity
	Uncertain, PeerRecorded, JobRecorded bool
	OperationID, Sequence string
}

// Fixed filenames prevent arbitrary SQL paths and URI parameters from the
// CLI. Reject all sidecars: immutable SQLite would otherwise ignore a journal.
func checkOfflineFiles(root string) (string,error) {
	if !filepath.IsAbs(root) {return "",errors.New("absolute snapshot directory required")}
	info,e:=os.Lstat(root)
	if e!=nil||!info.IsDir()||info.Mode()&os.ModeSymlink!=0{return "",errors.New("invalid snapshot directory")}
	path:=filepath.Join(root,"worker.sqlite3")
	info,e=os.Lstat(path)
	if e!=nil||!info.Mode().IsRegular()||info.Size()<100||info.Size()>maxOfflineDB{return "",errors.New("invalid or oversized snapshot database")}
	for _,suffix:=range []string{"-journal","-wal","-shm",".controller.lock"} {
		if _,e=os.Lstat(path+suffix);!os.IsNotExist(e){return "",errors.New("snapshot contains database sidecar or authority lock; preserve it and stop")}
	}
	// SQLite header read/write versions must both be rollback-journal mode.
	// An orphan copy of a WAL-mode database is not a coherent snapshot.
	f,e:=os.Open(path)
	if e!=nil{return "",errors.New("cannot read snapshot header")}
	var header [100]byte
	_,e=io.ReadFull(f,header[:])
	closeErr:=f.Close()
	if e!=nil||closeErr!=nil||string(header[:16])!="SQLite format 3\x00"||header[18]!=1||header[19]!=1{
		return "",errors.New("snapshot requires a rollback-journal SQLite database")
	}
	return path,nil
}

type offlineQuery struct {ctx context.Context; db *sql.DB}
func(q offlineQuery) Query(s string,a ...any)(*sql.Rows,error){return q.db.QueryContext(q.ctx,s,a...)}
func(q offlineQuery) QueryRow(s string,a ...any)*sql.Row{return q.db.QueryRowContext(q.ctx,s,a...)}

func inspectWitness(path string) (continuity.Record,string) {
	var zero continuity.Record
	info,e:=os.Lstat(path)
	if os.IsNotExist(e){return zero,"missing"}
	if e!=nil||!info.Mode().IsRegular()||info.Size()>8192{return zero,"invalid"}
	f,e:=os.Open(path);if e!=nil{return zero,"unavailable"}
	defer f.Close()
	raw,e:=io.ReadAll(io.LimitReader(f,8193))
	if e!=nil||len(raw)>8192{return zero,"invalid"}
	r,e:=continuity.DecodeRecord(raw)
	if e!=nil{return zero,"invalid"}
	return r,"parsed"
}

// InspectOfflineRecovery does not attest that the snapshot was copied
// correctly, or that its recorded original database identity is current.
func InspectOfflineRecovery(root string)(OfflineRecoveryReport,error){
	var out OfflineRecoveryReport
	path,e:=checkOfflineFiles(root);if e!=nil{return out,e}
	uriPath:=filepath.ToSlash(path)
	if !strings.HasPrefix(uriPath,"/"){uriPath="/"+uriPath}
	u:=url.URL{Scheme:"file",Path:uriPath}
	args:=u.Query()
	args.Set("mode","ro")
	args.Set("immutable","1")
	args.Add("_pragma","query_only(1)")
	args.Add("_pragma","trusted_schema(0)")
	u.RawQuery=args.Encode()
	db,e:=sql.Open("sqlite",u.String())
	if e!=nil{return out,errors.New("cannot open snapshot read-only")}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx,cancel:=context.WithTimeout(context.Background(),15*time.Second)
	defer cancel()
	q:=offlineQuery{ctx,db}
	// Keep engine error messages and stored arbitrary text out of CLI output.
	invalid:=errors.New("snapshot database invalid, unsupported or unreadable")
	var readOnly int
	if e=q.QueryRow("PRAGMA query_only").Scan(&readOnly);e!=nil||readOnly!=1{return out,invalid}
	var integrity string
	if e=q.QueryRow("PRAGMA quick_check").Scan(&integrity);e!=nil||integrity!="ok"{return out,invalid}
	// Validate the real schema object types before fixed queries. This is not
	// an import path for untrusted databases.
	for _,name:=range []string{"metadata","gpus","operations"} {
		var kind string
		if e=q.QueryRow("SELECT type FROM sqlite_schema WHERE name=?",name).Scan(&kind);e!=nil||kind!="table"{return out,invalid}
	}
	var fkTable string
	var fkRow sql.NullInt64
	var fkParent string
	var fkIndex int
	if e=q.QueryRow("PRAGMA foreign_key_check").Scan(&fkTable,&fkRow,&fkParent,&fkIndex);e!=sql.ErrNoRows{return out,invalid}
	var count int
	if e=q.QueryRow("SELECT count(*) FROM metadata").Scan(&count);e!=nil||count!=1{return out,invalid}
	var version int
	if e=q.QueryRow("SELECT schema_version FROM metadata WHERE singleton=1").Scan(&version);e!=nil|| (version!=1&&version!=5){return out,invalid}
	// Runtime schemas only; unpublished intermediate versions are not supported.
	control,permissions:="0","0,0"
	if version==5{control="control_revision";permissions="g.managed,g.external_allowed"}
	var id string
	var revision,controlRevision,sequence int64
	var dirty,recovery int
	if e=q.QueryRow("SELECT store_id,revision,"+control+",sequence,controller_dirty,recovery_required FROM metadata WHERE singleton=1").Scan(&id,&revision,&controlRevision,&sequence,&dirty,&recovery);e!=nil||
		!validID(id)||revision<0||controlRevision<0||controlRevision>revision||sequence<0||(dirty!=0&&dirty!=1)||(recovery!=0&&recovery!=1){return out,invalid}
	out=OfflineRecoveryReport{Protocol:"gmag-mumax-offline-recovery/1",Source:"detached_snapshot_unverified",
		SchemaVersion:version,Revision:strconv.FormatInt(revision,10),ControlRevision:strconv.FormatInt(controlRevision,10),
		ControllerDirty:dirty==1,RecoveryRequired:recovery==1,CheckpointDigest:"not_applicable",Witness:"not_applicable",
		PhysicalIdentity:"not_checked",ProcessEvidence:"not_checked",OriginEvidence:"not_checked",Devices:[]OfflineRecoveryDevice{}}
	out.evidence=RecoverySnapshot{StoreID:id,Revision:revision,ControlRevision:controlRevision,Managed:version==5,RecoveryRequired:dirty==1||recovery==1}
	if e=q.QueryRow("SELECT count(*) FROM gpus").Scan(&out.TotalDevices);e!=nil||out.TotalDevices<0{return out,invalid}
	out.Truncated=out.TotalDevices>maxOfflineDevices
	rows,e:=q.Query("SELECT g.uuid,g.slot,g.enabled,"+permissions+",o.operation_id,o.sequence,o.phase,o.uncertain,o.peer,o.job_id FROM gpus g LEFT JOIN operations o ON o.gpu_uuid=g.uuid ORDER BY g.uuid LIMIT ?",maxOfflineDevices)
	if e!=nil{return out,invalid}
	for rows.Next(){
		var d OfflineRecoveryDevice
		var enabled,managed,allowed int
		var peer,job sql.NullString
		var op,phase sql.NullString
		var seq,uncertain sql.NullInt64
		if e=rows.Scan(&d.UUID,&d.Slot,&enabled,&managed,&allowed,&op,&seq,&phase,&uncertain,&peer,&job);e!=nil||
			len(d.UUID)>256||strings.TrimSpace(d.UUID)!=d.UUID||d.UUID==""||d.Slot<0||enabled<0||enabled>1||managed<0||managed>1||allowed<0||allowed>managed{rows.Close();return out,invalid}
		d.NativeEnabled=enabled==1;d.Managed=managed==1;d.ExternalAllowed=allowed==1;d.Activity=Idle
		if op.Valid{
			if !validID(op.String)||!seq.Valid||seq.Int64<=0||seq.Int64>sequence||!phase.Valid||!uncertain.Valid||uncertain.Int64<0||uncertain.Int64>1||!peer.Valid||len(peer.String)>8192||len(job.String)>8192{rows.Close();return out,invalid}
			d.Activity=Activity(phase.String)
			if (d.Activity!=Claiming&&d.Activity!=Running&&d.Activity!=Finishing)||(d.Activity!=Claiming&&!job.Valid){rows.Close();return out,invalid}
			d.OperationID=op.String;d.Sequence=strconv.FormatInt(seq.Int64,10);d.Uncertain=uncertain.Int64==1;d.PeerRecorded=true;d.JobRecorded=job.Valid
		}
		out.Devices=append(out.Devices,d)
		if op.Valid{
		 out.evidence.Devices=append(out.evidence.Devices,Status{Identity:Identity{UUID:d.UUID,Slot:d.Slot},Enabled:d.NativeEnabled,Activity:d.Activity,Uncertain:d.Uncertain,Token:Token{UUID:d.UUID,OperationID:op.String,Sequence:uint64(seq.Int64)},Peer:peer.String,JobID:job.String})
		}
	}
	if e=rows.Err();e!=nil{rows.Close();return out,invalid}
	if e=rows.Close();e!=nil{return out,invalid}
	if len(out.Devices)!=min(out.TotalDevices,maxOfflineDevices){return out,invalid}
	if version==5{
		for _,name:=range []string{"continuity_checkpoint","effective_enrollment","external_receipts"} {
			var kind string
			if e=q.QueryRow("SELECT type FROM sqlite_schema WHERE name=?",name).Scan(&kind);e!=nil||kind!="table"{return out,invalid}
		}
		var checkpoint,digest string
		if e=q.QueryRow("SELECT checkpoint_id,digest FROM continuity_checkpoint WHERE singleton=1").Scan(&checkpoint,&digest);e!=nil||!validID(checkpoint)||!validDigest(digest){return out,invalid}
		out.evidence.RunningCheckpointID=checkpoint
		computed,e:=stateDigest(q)
		if e!=nil{return out,invalid}
		out.CheckpointDigest="differs_from_snapshot"
		if computed==digest{out.CheckpointDigest="matches_snapshot"}
		// During a running/dirty epoch the stored checkpoint is historical.
		// A mismatch in that case is not by itself evidence of corruption.
		r,status:=inspectWitness(filepath.Join(root,"continuity.json"))
		out.Witness=status
		if status=="parsed"{
			switch{
			case r.StoreID!=id||r.CheckpointID!=checkpoint||r.Digest!=digest:
				out.Witness="checkpoint_mismatch"
			case r.State=="running":
				out.Witness="running_checkpoint_recorded"
			case dirty!=0||recovery!=0||r.Revision!=revision||r.ControlRevision!=controlRevision||computed!=digest:
				out.Witness="clean_record_inconsistent"
			default:
				out.Witness="clean_record_matches_snapshot"
			}
		}
	}
	// An immutable connection assumes stable input. This final sidecar check
	// detects some misuse but does not certify the copy or exclude all races.
	if _,e=checkOfflineFiles(root);e!=nil{return OfflineRecoveryReport{},e}
	return out,nil
}

// Encode only the typed projection, never SQL rows or marker bytes.
func WriteOfflineRecovery(w io.Writer,root string)error{
	report,e:=InspectOfflineRecovery(root);if e!=nil{return e}
	var b bytes.Buffer
	enc:=json.NewEncoder(&b);enc.SetIndent("","  ")
	if e=enc.Encode(report);e!=nil{return e}
	_,e=w.Write(b.Bytes());return e
}
