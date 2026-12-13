package gpucontrol

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"

	"github.com/mumax/3/cmd/mumax3-server/internal/continuity"
)

type checkpointQuery interface {
	queryRow
	Query(string, ...any) (*sql.Rows, error)
}

// The digest covers all coordination and execution state, excluding only the
// checkpoint row itself. Stream ordered rows; no per-claim digest or fsync.
func stateDigest(q checkpointQuery) (string, error) {
	h := sha256.New()
	_, _ = io.WriteString(h, "gmag-mumax-checkpoint-state/1\n")
	queries := []struct{ name, sql string }{
		{"metadata", "SELECT singleton,schema_version,store_id,revision,sequence,controller_dirty,recovery_required,control_revision FROM metadata ORDER BY singleton"},
		{"gpus", "SELECT uuid,slot,enabled,managed,external_allowed FROM gpus ORDER BY uuid"},
		{"operations", "SELECT gpu_uuid,operation_id,sequence,phase,peer,job_id,uncertain,diagnostic FROM operations ORDER BY gpu_uuid"},
		{"enrollment", "SELECT singleton,canonical FROM effective_enrollment ORDER BY singleton"},
		{"receipts", "SELECT operation_id,recipient_id,digest,before_revision,after_revision,body FROM external_receipts ORDER BY after_revision"},
	}
	for _, p := range queries {
		_, _ = io.WriteString(h, p.name+"\n")
		rows, e := q.Query(p.sql)
		if e != nil {
			return "", e
		}
		cols, e := rows.Columns()
		if e != nil {
			rows.Close()
			return "", e
		}
		vals := make([]any, len(cols))
		dest := make([]any, len(cols))
		for i := range vals {
			dest[i] = &vals[i]
		}
		for rows.Next() {
			if e = rows.Scan(dest...); e != nil {
				rows.Close()
				return "", e
			}
			b, e := json.Marshal(vals)
			if e != nil {
				rows.Close()
				return "", e
			}
			h.Write(b)
			h.Write([]byte{'\n'})
		}
		if e = rows.Err(); e != nil {
			rows.Close()
			return "", e
		}
		if e = rows.Close(); e != nil {
			return "", e
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (s *sqliteStore) checkpointRecord(q checkpointQuery, id, digest, state string) (continuity.Record, error) {
	r := continuity.Record{Protocol: continuity.Protocol, CheckpointID: id, Digest: digest, DBIdentity: s.witness.DatabaseIdentity(), State: state}
	e := q.QueryRow("SELECT store_id,revision,control_revision FROM metadata WHERE singleton=1").Scan(&r.StoreID, &r.Revision, &r.ControlRevision)
	return r, e
}
func (s *sqliteStore) prepareCheckpoint(tx *sql.Tx, state string) (continuity.Record, error) {
	var id [16]byte
	if _, e := rand.Read(id[:]); e != nil {
		return continuity.Record{}, e
	}
	digest, e := stateDigest(tx)
	if e != nil {
		return continuity.Record{}, e
	}
	r, e := s.checkpointRecord(tx, hex.EncodeToString(id[:]), digest, state)
	if e != nil {
		return r, e
	}
	_, e = tx.Exec("INSERT INTO continuity_checkpoint VALUES (1,?,?) ON CONFLICT(singleton) DO UPDATE SET checkpoint_id=excluded.checkpoint_id,digest=excluded.digest", r.CheckpointID, r.Digest)
	return r, e
}
func (s *sqliteStore) readCheckpoint() (continuity.Record, error) {
	var id, digest string
	if e := s.db.QueryRow("SELECT checkpoint_id,digest FROM continuity_checkpoint WHERE singleton=1").Scan(&id, &digest); e != nil {
		return continuity.Record{}, e
	}
	computed, e := stateDigest(s.db)
	if e != nil {
		return continuity.Record{}, e
	}
	if computed != digest {
		return continuity.Record{}, ErrState
	}
	return s.checkpointRecord(s.db, id, digest, "clean")
}
func (s *sqliteStore) markRecovery(cause error) error {
	// A failed post-replacement flush may leave a readable clean marker. Mark
	// recovery in SQLite before releasing the lifetime lock if still safe.
	if e := s.connection.VerifyLock(); e != nil {
		return errors.Join(cause, e)
	}
	if e := s.witness.CheckPaths(); e != nil {
		return errors.Join(cause, e)
	}
	result, e := s.db.Exec("UPDATE metadata SET recovery_required=1,controller_dirty=1 WHERE singleton=1 AND schema_version=5 AND store_id=?", s.storeID)
	if e != nil {
		return errors.Join(cause, e)
	}
	n, e := result.RowsAffected()
	if e != nil || n != 1 {
		return errors.Join(cause, ErrState, e)
	}
	return cause
}
func (s *sqliteStore) publishRunning(prior *continuity.Record, r continuity.Record) error {
	if e := s.connection.VerifyLock(); e != nil {
		return e
	}
	r.State = "running"
	if e := s.witness.Publish(prior, r); e != nil {
		return s.markRecovery(e)
	}
	s.running = r
	return nil
}
func (s *sqliteStore) startEpoch(state storeState) error {
	if state.dirty || state.recovery {
		return s.markRecovery(ErrBlocked)
	}
	for _, d := range state.devices {
		if d.Activity != Idle || d.Uncertain || d.Token != (Token{}) {
			return s.markRecovery(ErrBlocked)
		}
	}
	r, e := s.readCheckpoint()
	if e != nil {
		return s.markRecovery(e)
	}
	if e = s.witness.Verify(r); e != nil {
		return s.markRecovery(e)
	}
	return s.publishRunning(&r, r)
}
func (s *sqliteStore) verifyRunning() error {
	if s.version != 5 {
		return nil
	}
	if s.witness == nil || s.running.State != "running" {
		return ErrBlocked
	}
	if e := s.connection.VerifyLock(); e != nil {
		return e
	}
	return s.witness.Verify(s.running)
}
