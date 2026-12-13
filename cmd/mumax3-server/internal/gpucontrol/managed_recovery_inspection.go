package gpucontrol

import (
 "errors"
 "os"
 "sort"
 "strconv"

 "github.com/mumax/3/cmd/mumax3-server/internal/continuity"
 "github.com/mumax/3/cmd/mumax3-server/internal/coordwire"
 "github.com/mumax/3/cmd/mumax3-server/internal/localdb"
)

// This is an offline comparison report, deliberately NOT a coordination
// status response. It can never authorize admission or drainage.
type ManagedRecoveryInspection struct{
 Protocol, Result, AuthorityID, AuthorityLineage, RecipientID, RecipientLineage string
 Revision, ControlRevision, CheckpointRevision, CheckpointControlRevision string
 WitnessState, CheckpointRelation, StateDigest string
 ControllerDirty, RecoveryRequired bool
 ExternalContinuity, PhysicalEvidence string
 Profiles []ManagedRecoveryProfile
 Devices []ManagedRecoveryDevice
}
type ManagedRecoveryProfile struct{
 ProfileID, ProfileRevision, MappingDigest, LastAction string
 LastOperationID, ReservationID, LastControlRevision, ReceiptDigest string
}
type ManagedRecoveryDevice struct{
 UUID string
 Slot int
 NativeEnabled, ExternalAllowed, Uncertain bool
 Activity Activity
 OperationID string
}

// InspectRecovery never constructs a DurableManager, starts an epoch,
// publishes a witness, or exposes either runtime listener. Expected inventory
// and effective enrollment are from the prepared configuration, not a probe.
func(p *PreparedManagedWorker) InspectRecovery(verify func()error)(ManagedRecoveryInspection,error){
 var out ManagedRecoveryInspection
 invalid:=errors.New("managed state or effective enrollment cannot be verified")
 if verify==nil||verify()!=nil{return out,invalid}
 e:=localdb.InspectExisting(p.database,func(conn *localdb.DB)error{
  w,e:=continuity.Bind(p.database,p.marker);if e!=nil{return invalid}
  markerInfo,e:=os.Lstat(p.marker)
  if e!=nil||!markerInfo.Mode().IsRegular()||markerInfo.Size()>8192{return invalid}
  record,e:=w.Read();if e!=nil{return invalid}
  s:=&sqliteStore{db:conn.SQL,connection:conn,version:5,enrollment:p.enrollment,witness:w}
  // read validates integrity, effective enrollment and complete receipt ledger.
  state,e:=s.read();if e!=nil{return invalid}
  if len(state.devices)!=len(p.inventory)||len(state.devices)>128{return invalid}
  ids:=map[string]Identity{}
  for _,id:=range p.inventory{ids[id.UUID]=id}
  native:=map[string]bool{}
  for _,id:=range p.enrollment.nativeEnabled{native[id]=true}
  for _,d:=range state.devices{
   id,ok:=ids[d.Identity.UUID]
   if !ok||id!=d.Identity||!d.managed||(p.enrollment.nativeEnabled!=nil&&d.Enabled!=native[id.UUID]){return invalid}
  }
  var checkpoint,digest string
  if e=s.db.QueryRow("SELECT checkpoint_id,digest FROM continuity_checkpoint WHERE singleton=1").Scan(&checkpoint,&digest);e!=nil||
   record.StoreID!=s.storeID||record.CheckpointID!=checkpoint||record.Digest!=digest||record.Revision>state.revision||record.ControlRevision>state.controlRevision{return invalid}
  actual,e:=stateDigest(s.db);if e!=nil{return invalid}
  relation:="historical_running_checkpoint"
  if record.State=="clean"{
   if state.dirty||state.recovery||actual!=digest||record.Revision!=state.revision||record.ControlRevision!=state.controlRevision{return invalid}
   relation="clean_checkpoint_matches"
  }
  lineage,e:=coordwire.HexUUID(s.storeID);if e!=nil{return invalid}
  out=ManagedRecoveryInspection{Protocol:"gmag-mumax-managed-recovery-inspection/1",Result:"blocked_pending_joint_reconciliation",
   AuthorityID:p.enrollment.authorityID,AuthorityLineage:p.enrollment.authorityLineage,RecipientID:p.enrollment.recipientID,RecipientLineage:lineage,
   Revision:strconv.FormatInt(state.revision,10),ControlRevision:strconv.FormatInt(state.controlRevision,10),
   CheckpointRevision:strconv.FormatInt(record.Revision,10),CheckpointControlRevision:strconv.FormatInt(record.ControlRevision,10),
   WitnessState:record.State,CheckpointRelation:relation,StateDigest:actual,ControllerDirty:state.dirty,RecoveryRequired:state.recovery,
   ExternalContinuity:"not_verified",PhysicalEvidence:"not_checked",Profiles:[]ManagedRecoveryProfile{},Devices:[]ManagedRecoveryDevice{}}
  if relation=="clean_checkpoint_matches"{out.Result="clean_checkpoint_observed_no_recovery_performed"}
  profiles:=[]string{}
  for id:=range p.enrollment.profiles{profiles=append(profiles,id)};sort.Strings(profiles)
  for _,id:=range profiles{
   mapping:=p.enrollment.profiles[id]
   v:=mapping.Values()
   profile:=ManagedRecoveryProfile{ProfileID:id,ProfileRevision:v[3].(string),MappingDigest:mapping.Digest(),LastAction:"initial_deny"}
   last,found,e:=s.latestWire(id);if e!=nil{return invalid}
   if found{
    profile.LastAction=last["action"].(string)
    profile.LastOperationID=last["operation_id"].(string)
    profile.ReservationID=last["reservation_id"].(string)
    profile.LastControlRevision=last["new_control_revision"].(string)
    profile.ReceiptDigest=last["semantic_sha256"].(string)
   }
   out.Profiles=append(out.Profiles,profile)
  }
  for _,d:=range state.devices{
   out.Devices=append(out.Devices,ManagedRecoveryDevice{UUID:d.Identity.UUID,Slot:d.Identity.Slot,NativeEnabled:d.Enabled,
    ExternalAllowed:d.externalAllowed,Uncertain:d.Uncertain,Activity:d.Activity,OperationID:d.Token.OperationID})
  }
  if w.Verify(record)!=nil||verify()!=nil{return invalid}
  return nil
 })
 if e!=nil{return ManagedRecoveryInspection{},e}
 return out,nil
}
