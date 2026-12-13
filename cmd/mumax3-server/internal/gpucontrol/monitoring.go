package gpucontrol

// ExternalPermission is a projection of the retained native record, not
// evidence of current external connectivity or a new allocation decision.
func(s DurableStatus) ExternalPermission()(allowed,managed bool){
 return s.externalAllowed,s.managed
}

// LocalDrainObserved is per-device logical drainage, not a grouped
// coordination acknowledgement or a certificate of physical availability.
func(s DurableStatus) LocalDrainObserved()bool{
 if s.quiescing{return false}
 if s.managed{return s.externalDrained()}
 return s.Drained()
}
