package gpucontrol

import (
	"database/sql"
	"strconv"

	"github.com/mumax/3/cmd/mumax3-server/internal/coordwire"
)

type queryRow interface{ QueryRow(string, ...any) *sql.Row }

func (s *sqliteStore) checkEnrollment(q queryRow) error {
	if s.enrollment == nil {
		return ErrState
	}
	var v string
	if err := q.QueryRow("SELECT canonical FROM effective_enrollment WHERE singleton=1").Scan(&v); err != nil {
		return err
	}
	if v != s.enrollment.canonical {
		return ErrIdentity
	}
	return nil
}
func (s *sqliteStore) validateWireReceipt(r externalReceipt) error {
	o, err := coordwire.ParseReceipt([]byte(r.Wire))
	if err != nil {
		return err
	}
	oid, err := coordwire.UUIDHex(o["operation_id"].(string))
	if err != nil {
		return err
	}
	if s.enrollment == nil || !s.enrollment.identityMatches(o, s.storeID) || r.RecipientID != s.storeID || r.OperationID != oid || o["semantic_sha256"] != r.Digest || o["previous_control_revision"] != strconv.FormatInt(r.Before, 10) || o["new_control_revision"] != strconv.FormatInt(r.After, 10) {
		return ErrState
	}
	return nil
}
func (s *sqliteStore) latestWire(profile string) (map[string]any, bool, error) {
	// The immutable receipt itself supplies the profile; do not trust a second
	// mutable projection. SQLite JSON is supported by the pinned driver.
	var id string
	err := s.db.QueryRow("SELECT operation_id FROM external_receipts WHERE json_extract(body,'$.profile_id')=? ORDER BY after_revision DESC LIMIT 1", profile).Scan(&id)
	if err == sql.ErrNoRows {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	r, found, err := s.receipt(id)
	if err != nil || !found {
		if err == nil {
			err = ErrState
		}
		return nil, false, err
	}
	o, err := coordwire.ParseReceipt([]byte(r.Wire))
	return o, err == nil, err
}

// Verify the entire committed ledger on reopen, not on each simulation turn.
// Mapping changes are not supported in this fresh-enrollment slice.
func (s *sqliteStore) validateWireLedger(state storeState) error {
	rows, err := s.db.Query("SELECT operation_id,recipient_id,digest,before_revision,after_revision,body FROM external_receipts ORDER BY after_revision")
	if err != nil {
		return err
	}
	defer rows.Close()
	latest := map[string]bool{}
	for rows.Next() {
		var r externalReceipt
		if err := rows.Scan(&r.OperationID, &r.RecipientID, &r.Digest, &r.Before, &r.After, &r.Wire); err != nil {
			return err
		}
		if err := s.validateWireReceipt(r); err != nil {
			return err
		}
		o, err := coordwire.ParseReceipt([]byte(r.Wire))
		if err != nil {
			return err
		}
		profile, ok := s.enrollment.profiles[o["profile_id"].(string)]
		if !ok {
			return ErrState
		}
		for _, field := range []string{"semantic_sha256", "previous_control_revision", "new_control_revision", "result", "code", "event_id", "committed_at"} {
			delete(o, field)
		}
		if !profile.Matches(o) {
			return ErrState
		}
		for _, key := range o["gpu_keys"].([]any) {
			latest[key.([]any)[1].(string)] = o["action"] == "grant"
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, d := range state.devices {
		if d.externalAllowed != latest[d.Identity.UUID] {
			return ErrState
		}
	}
	return nil
}
