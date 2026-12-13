package protectedworker

import (
 "context"
 "encoding/json"
 "io"
 "path/filepath"
 "time"

 "github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
)

type OfflineArtifactReport struct {
 gpucontrol.OfflineRecoveryReport
 ArtifactSource string
 Artifacts []SpoolObservation
}

// InspectOfflineRecovery reads only the detached snapshot and optional copied
// spool. No live manager, configured credentials, kernel query or origin
// connection is created. Even matching historical evidence cannot authorize
// an operation against a restored or otherwise unverified lineage.
func InspectOfflineRecovery(dir string)(OfflineArtifactReport,error){
 base,e:=gpucontrol.InspectOfflineRecovery(dir)
 out:=OfflineArtifactReport{OfflineRecoveryReport:base,ArtifactSource:"detached_spool_unavailable",Artifacts:[]SpoolObservation{}}
 if e!=nil{return out,e}
 i:=RecoveryInspector{spool:filepath.Join(dir,"spool")}
 root:=i.openSpool()
 if root==nil{return out,nil}
 defer root.Close()
 out.ArtifactSource="detached_spool_unverified"
 s:=base.EvidenceSnapshot()
 ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second);defer cancel()
 for _,d:=range s.Devices{
  v:=SpoolObservation{Protocol:"gmag-mumax-offline-spool/1",UUID:d.Identity.UUID,OperationID:d.Token.OperationID,
   Result:"not_checked",Report:"not_checked",Log:"not_checked",Receipt:"not_checked",CrossCheck:"not_checked",
   ContainmentStart:"not_checked",ContainmentEmpty:"not_checked",ProcessEvidence:"unknown",OriginEvidence:"not_checked",PublicationEvidence:"not_checked"}
  if ctx.Err()!=nil{v.Result="budget_exhausted"}else if peer,ok:=parseRecoveryPeer(d.Peer);!ok||d.JobID==""{
   v.Result="snapshot_identity_unverified"
  }else{
   // Peer identity comes from the detached DB, not a live configuration.
   v=inspectSpoolArtifacts(ctx,root,s,d,peer,v)
   if v.ProcessEvidence=="historical_empty_tree_recorded"{v.ProcessEvidence="historical_empty_tree_record_consistent_with_snapshot"}
  }
  out.Artifacts=append(out.Artifacts,v)
 }
 return out,nil
}

func WriteOfflineRecovery(w io.Writer,dir string)error{
 r,e:=InspectOfflineRecovery(dir);if e!=nil{return e}
 enc:=json.NewEncoder(w);enc.SetIndent("","  ")
 return enc.Encode(r)
}
