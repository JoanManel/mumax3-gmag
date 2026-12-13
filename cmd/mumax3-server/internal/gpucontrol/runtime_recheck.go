package gpucontrol

// Verify recomputes the effective enrollment from the actual descriptor and
// private credential file, not a caller-declared digest. It does not reload
// runtime settings or authorize a claim. Call before opening the authority
// and before new execution attempts; BeginClaim remains the final arbiter.
func (p *PreparedManagedWorker) Verify(w EffectiveWorker, o CoordinationOptions, inventory []Identity) error {
	fresh, err := PrepareManagedWorker(w, o, inventory)
	if err != nil {
		return err
	}
	return p.samePrepared(fresh)
}

func (p *PreparedManagedWorker) samePrepared(fresh *PreparedManagedWorker) error {
	if p == nil || fresh == nil || p.enrollment == nil || fresh.enrollment == nil || p.enrollment.canonical != fresh.enrollment.canonical {
		return ErrIdentity
	}
	return nil
}
