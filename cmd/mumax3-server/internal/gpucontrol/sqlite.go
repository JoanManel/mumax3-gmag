package gpucontrol

import (
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/mumax/3/cmd/mumax3-server/internal/localdb"
)

//go:embed schema.sql
var schemaSQL string

//go:embed schema_v2.sql
var schemaV2SQL string

func schemaVersion(managed []string) int {
	if len(managed) > 0 {
		return 2
	}
	return 1
}

var ErrPersistence = errors.New("GPU state persistence unavailable")

type sqliteStore struct {
	db         *sql.DB
	connection *localdb.DB
	version    int
}

type storeState struct {
	revision int64
	sequence uint64
	dirty    bool
	recovery bool
	devices  []Status
}

func acquireStore(path string, initialize bool, version int) (*sqliteStore, error) {
	conn, err := localdb.Open(path, initialize)
	if err != nil {
		return nil, err
	}
	return &sqliteStore{db: conn.SQL, connection: conn, version: version}, nil
}

func (s *sqliteStore) close() error { return s.connection.Close() }

func (s *sqliteStore) initialize(core *Manager) error {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(schemaSQL); err != nil {
		return err
	}
	if s.version == 2 {
		if _, err = tx.Exec(schemaV2SQL); err != nil {
			return err
		}
	}
	if _, err = tx.Exec("INSERT INTO metadata VALUES (1,?,?,0,0,1,0)", s.version, hex.EncodeToString(id[:])); err != nil {
		return err
	}
	for _, d := range core.Snapshot() {
		if s.version == 2 {
			_, err = tx.Exec("INSERT INTO gpus(uuid,slot,enabled,managed,external_allowed) VALUES (?,?,0,?,0)", d.Identity.UUID, d.Identity.Slot, d.managed)
		} else {
			_, err = tx.Exec("INSERT INTO gpus(uuid,slot,enabled) VALUES (?,?,0)", d.Identity.UUID, d.Identity.Slot)
		}
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func validID(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == 16 && hex.EncodeToString(b) == s
}

func (s *sqliteStore) read() (storeState, error) {
	var state storeState
	var check string
	if err := s.db.QueryRow("PRAGMA quick_check").Scan(&check); err != nil {
		return state, err
	}
	if check != "ok" {
		return state, fmt.Errorf("SQLite quick_check: %s", check)
	}
	// QueryRow returns ErrNoRows when there are no foreign-key violations.
	var table string
	var rowid sql.NullInt64
	var parent string
	var fkid int
	if err := s.db.QueryRow("PRAGMA foreign_key_check").Scan(&table, &rowid, &parent, &fkid); err != sql.ErrNoRows {
		if err != nil {
			return state, err
		}
		return state, errors.New("SQLite foreign key violation")
	}
	var version, dirty, recovery, count int
	var storeID string
	if err := s.db.QueryRow("SELECT count(*) FROM metadata").Scan(&count); err != nil {
		return state, err
	}
	if count != 1 {
		return state, errors.New("invalid metadata count")
	}
	if err := s.db.QueryRow("SELECT schema_version,store_id,revision,sequence,controller_dirty,recovery_required FROM metadata WHERE singleton=1").Scan(&version, &storeID, &state.revision, &state.sequence, &dirty, &recovery); err != nil {
		return state, err
	}
	if version != s.version || !validID(storeID) || state.revision < 0 || state.sequence > math.MaxInt64 || (dirty != 0 && dirty != 1) || (recovery != 0 && recovery != 1) {
		return state, errors.New("invalid SQLite metadata")
	}
	state.dirty = dirty == 1
	state.recovery = recovery == 1
	permissions := "0,0"
	if s.version == 2 {
		permissions = "g.managed,g.external_allowed"
	}
	rows, err := s.db.Query("SELECT g.uuid,g.slot,g.enabled," + permissions + ",o.operation_id,o.sequence,o.phase,o.peer,o.job_id,o.uncertain,o.diagnostic FROM gpus g LEFT JOIN operations o ON o.gpu_uuid=g.uuid ORDER BY g.uuid")
	if err != nil {
		return state, err
	}
	defer rows.Close()
	used := map[string]bool{}
	sequences := map[uint64]bool{}
	for rows.Next() {
		var d Status
		var enabled, managed, externalAllowed int
		var op, phase, peer, job, diag sql.NullString
		var sequence, uncertain sql.NullInt64
		if err := rows.Scan(&d.Identity.UUID, &d.Identity.Slot, &enabled, &managed, &externalAllowed, &op, &sequence, &phase, &peer, &job, &uncertain, &diag); err != nil {
			return state, err
		}
		if (enabled != 0 && enabled != 1) || (managed != 0 && managed != 1) || (externalAllowed != 0 && externalAllowed != 1) || externalAllowed > managed {
			return state, ErrState
		}
		d.Enabled = enabled == 1
		d.managed = managed == 1
		d.externalAllowed = externalAllowed == 1
		d.Activity = Idle
		if op.Valid {
			if !validID(op.String) || used[op.String] || !sequence.Valid || sequence.Int64 <= 0 || uint64(sequence.Int64) > state.sequence || sequences[uint64(sequence.Int64)] || !phase.Valid || !peer.Valid || strings.TrimSpace(peer.String) == "" || !uncertain.Valid || (uncertain.Int64 != 0 && uncertain.Int64 != 1) || !diag.Valid {
				return state, ErrState
			}
			used[op.String] = true
			sequences[uint64(sequence.Int64)] = true
			d.Token = Token{UUID: d.Identity.UUID, Sequence: uint64(sequence.Int64), OperationID: op.String}
			d.Activity = Activity(phase.String)
			d.Peer, d.JobID, d.Diagnostic = peer.String, job.String, diag.String
			d.Uncertain = uncertain.Int64 == 1
			if (d.Activity != Claiming && d.Activity != Running && d.Activity != Finishing) || (d.Activity != Claiming && strings.TrimSpace(d.JobID) == "") || (job.Valid && strings.TrimSpace(d.JobID) == "") || (!d.Uncertain && d.Diagnostic != "") || (d.Uncertain && strings.TrimSpace(d.Diagnostic) == "") {
				return state, ErrState
			}
		}
		state.devices = append(state.devices, d)
	}
	return state, rows.Err()
}

// Commit one complete local snapshot. All writes, including the controller
// dirty flag and sequence, are part of the same transaction. The state machine
// remains the authority for legal transitions; the DB enforces constraints.
func (s *sqliteStore) save(core *Manager, revision int64, dirty, recovery bool) error {
	if revision == math.MaxInt64 || core.sequence > math.MaxInt64 {
		return ErrPersistence
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.Exec("UPDATE metadata SET revision=revision+1,sequence=?,controller_dirty=?,recovery_required=? WHERE singleton=1 AND revision=? AND schema_version=?", core.sequence, dirty, recovery, revision, s.version)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("stale store revision")
	}
	if _, err = tx.Exec("DELETE FROM operations"); err != nil {
		return err
	}
	for _, d := range core.Snapshot() {
		if s.version == 2 {
			// The configured managed mapping is fixed for this authority.
			result, err = tx.Exec("UPDATE gpus SET enabled=?,external_allowed=? WHERE uuid=? AND slot=? AND managed=?", d.Enabled, d.externalAllowed, d.Identity.UUID, d.Identity.Slot, d.managed)
		} else {
			if d.managed || d.externalAllowed {
				return ErrState
			}
			result, err = tx.Exec("UPDATE gpus SET enabled=? WHERE uuid=? AND slot=?", d.Enabled, d.Identity.UUID, d.Identity.Slot)
		}
		if err != nil {
			return err
		}
		n, err = result.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrIdentity
		}
		if d.Activity == Idle {
			continue
		}
		var job any
		if d.JobID != "" {
			job = d.JobID
		}
		if _, err = tx.Exec("INSERT INTO operations(gpu_uuid,operation_id,sequence,phase,peer,job_id,uncertain,diagnostic) VALUES (?,?,?,?,?,?,?,?)", d.Identity.UUID, d.Token.OperationID, d.Token.Sequence, d.Activity, d.Peer, job, d.Uncertain, d.Diagnostic); err != nil {
			return err
		}
	}
	return tx.Commit()
}
