package gpucontrol

import (
    "crypto/rand"
    "database/sql"
    _ "embed"
    "encoding/hex"
    "errors"
    "fmt"
    "math"
    "net/url"
    "os"
    "path/filepath"
    "strings"

    _ "modernc.org/sqlite"
)

//go:embed schema.sql
var schemaSQL string

var ErrPersistence = errors.New("GPU state persistence unavailable")

type sqliteStore struct {
    db *sql.DB
    lock *os.File
}

type storeState struct {
    revision int64
    sequence uint64
    dirty bool
    recovery bool
    devices []Status
}

// The state directory must be private and on a local filesystem. The lock
// file is never removed: closing its handle (including process death) releases
// the OS lock without introducing an unlink/recreate race.
func acquireStore(path string, initialize bool) (*sqliteStore, error) {
    if !filepath.IsAbs(path) {
        return nil, errors.New("absolute database path required")
    }
    parent, err := filepath.EvalSymlinks(filepath.Dir(path))
    if err != nil { return nil, err }
    path = filepath.Join(parent, filepath.Base(path))
    lockPath := path + ".controller.lock"
    if info, err := os.Lstat(lockPath); err == nil {
        if !info.Mode().IsRegular() { return nil, errors.New("invalid controller lock file") }
    } else if !os.IsNotExist(err) { return nil, err }
    lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
    if err != nil { return nil, err }
    ok := false
    defer func(){ if !ok { _ = lock.Close() } }()
    if err = lockFile(lock); err != nil { return nil, err }
    if initialize {
        f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
        if err != nil { return nil, err }
        if err = f.Close(); err != nil { return nil, err }
    }
    info, err := os.Lstat(path)
    if err != nil { return nil, err }
    if !info.Mode().IsRegular() { return nil, errors.New("invalid database file") }
    uriPath := filepath.ToSlash(path)
    if !strings.HasPrefix(uriPath, "/") { uriPath = "/" + uriPath }
    u := url.URL{Scheme: "file", Path: uriPath}
    q := u.Query()
    q.Set("mode", "rw")
    q.Add("_pragma", "busy_timeout(1000)")
    q.Add("_pragma", "foreign_keys(1)")
    q.Add("_pragma", "journal_mode(DELETE)")
    q.Add("_pragma", "synchronous(EXTRA)")
    u.RawQuery = q.Encode()
    db, err := sql.Open("sqlite", u.String())
    if err != nil { return nil, err }
    defer func(){ if !ok { _ = db.Close() } }()
    db.SetMaxOpenConns(1)
    db.SetMaxIdleConns(1)
    var mode string
    var foreignKeys, synchronous, busy int
    if err = db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil { return nil, err }
    if err = db.QueryRow("PRAGMA foreign_keys").Scan(&foreignKeys); err != nil { return nil, err }
    if err = db.QueryRow("PRAGMA synchronous").Scan(&synchronous); err != nil { return nil, err }
    if err = db.QueryRow("PRAGMA busy_timeout").Scan(&busy); err != nil { return nil, err }
    if mode != "delete" || foreignKeys != 1 || synchronous != 3 || busy != 1000 {
        return nil, errors.New("unexpected SQLite connection settings")
    }
    ok = true
    return &sqliteStore{db:db, lock:lock}, nil
}

func (s *sqliteStore) close() error {
    return errors.Join(s.db.Close(), s.lock.Close())
}

func (s *sqliteStore) initialize(core *Manager) error {
    var id [16]byte
    if _, err := rand.Read(id[:]); err != nil { return err }
    tx, err := s.db.Begin()
    if err != nil { return err }
    defer tx.Rollback()
    if _, err = tx.Exec(schemaSQL); err != nil { return err }
    if _, err = tx.Exec("INSERT INTO metadata VALUES (1,1,?,0,0,1,0)", hex.EncodeToString(id[:])); err != nil { return err }
    for _, d := range core.Snapshot() {
        if _, err = tx.Exec("INSERT INTO gpus(uuid,ordinal,enabled) VALUES (?,?,0)", d.Identity.UUID, d.Identity.Ordinal); err != nil { return err }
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
    if err := s.db.QueryRow("PRAGMA quick_check").Scan(&check); err != nil { return state, err }
    if check != "ok" { return state, fmt.Errorf("SQLite quick_check: %s", check) }
    // QueryRow returns ErrNoRows when there are no foreign-key violations.
    var table string
    var rowid sql.NullInt64
    var parent string
    var fkid int
    if err := s.db.QueryRow("PRAGMA foreign_key_check").Scan(&table,&rowid,&parent,&fkid); err != sql.ErrNoRows {
        if err != nil { return state, err }
        return state, errors.New("SQLite foreign key violation")
    }
    var version, dirty, recovery, count int
    var storeID string
    if err := s.db.QueryRow("SELECT count(*) FROM metadata").Scan(&count); err != nil { return state, err }
    if count != 1 { return state, errors.New("invalid metadata count") }
    if err := s.db.QueryRow("SELECT schema_version,store_id,revision,sequence,controller_dirty,recovery_required FROM metadata WHERE singleton=1").Scan(&version,&storeID,&state.revision,&state.sequence,&dirty,&recovery); err != nil { return state, err }
    if version != 1 || !validID(storeID) || state.revision < 0 || state.sequence > math.MaxInt64 || (dirty != 0 && dirty != 1) || (recovery != 0 && recovery != 1) {
        return state, errors.New("invalid SQLite metadata")
    }
    state.dirty = dirty == 1
    state.recovery = recovery == 1
    rows, err := s.db.Query("SELECT g.uuid,g.ordinal,g.enabled,o.operation_id,o.sequence,o.phase,o.peer,o.job_id,o.uncertain,o.diagnostic FROM gpus g LEFT JOIN operations o ON o.gpu_uuid=g.uuid ORDER BY g.uuid")
    if err != nil { return state, err }
    defer rows.Close()
    used := map[string]bool{}
    sequences := map[uint64]bool{}
    for rows.Next() {
        var d Status
        var enabled int
        var op, phase, peer, job, diag sql.NullString
        var sequence, uncertain sql.NullInt64
        if err := rows.Scan(&d.Identity.UUID,&d.Identity.Ordinal,&enabled,&op,&sequence,&phase,&peer,&job,&uncertain,&diag); err != nil { return state, err }
        if enabled != 0 && enabled != 1 { return state, ErrState }
        d.Enabled = enabled == 1
        d.Activity = Idle
        if op.Valid {
            if !validID(op.String) || used[op.String] || !sequence.Valid || sequence.Int64 <= 0 || uint64(sequence.Int64)>state.sequence || sequences[uint64(sequence.Int64)] || !phase.Valid || !peer.Valid || strings.TrimSpace(peer.String)=="" || !uncertain.Valid || (uncertain.Int64!=0 && uncertain.Int64!=1) || !diag.Valid {
                return state, ErrState
            }
            used[op.String] = true
            sequences[uint64(sequence.Int64)] = true
            d.Token = Token{UUID:d.Identity.UUID, Sequence:uint64(sequence.Int64), OperationID:op.String}
            d.Activity = Activity(phase.String)
            d.Peer, d.JobID, d.Diagnostic = peer.String, job.String, diag.String
            d.Uncertain = uncertain.Int64 == 1
            if (d.Activity != Claiming && d.Activity != Running && d.Activity != Finishing) || (d.Activity != Claiming && strings.TrimSpace(d.JobID)=="") || (job.Valid && strings.TrimSpace(d.JobID)=="") || (!d.Uncertain && d.Diagnostic!="") || (d.Uncertain && strings.TrimSpace(d.Diagnostic)=="") { return state, ErrState }
        }
        state.devices = append(state.devices,d)
    }
    return state, rows.Err()
}

// Commit one complete local snapshot. All writes, including the controller
// dirty flag and sequence, are part of the same transaction. The state machine
// remains the authority for legal transitions; the DB enforces constraints.
func (s *sqliteStore) save(core *Manager, revision int64, dirty, recovery bool) error {
    if revision == math.MaxInt64 || core.sequence > math.MaxInt64 { return ErrPersistence }
    tx, err := s.db.Begin()
    if err != nil { return err }
    defer tx.Rollback()
    result, err := tx.Exec("UPDATE metadata SET revision=revision+1,sequence=?,controller_dirty=?,recovery_required=? WHERE singleton=1 AND revision=?", core.sequence, dirty, recovery, revision)
    if err != nil { return err }
    n, err := result.RowsAffected()
    if err != nil { return err }
    if n != 1 { return errors.New("stale store revision") }
    if _, err = tx.Exec("DELETE FROM operations"); err != nil { return err }
    for _, d := range core.Snapshot() {
        result, err = tx.Exec("UPDATE gpus SET enabled=? WHERE uuid=? AND ordinal=?", d.Enabled, d.Identity.UUID, d.Identity.Ordinal)
        if err != nil { return err }
        n, err = result.RowsAffected()
        if err != nil { return err }
        if n != 1 { return ErrIdentity }
        if d.Activity == Idle { continue }
        var job any
        if d.JobID != "" { job = d.JobID }
        if _, err = tx.Exec("INSERT INTO operations(gpu_uuid,operation_id,sequence,phase,peer,job_id,uncertain,diagnostic) VALUES (?,?,?,?,?,?,?,?)",d.Identity.UUID,d.Token.OperationID,d.Token.Sequence,d.Activity,d.Peer,job,d.Uncertain,d.Diagnostic); err != nil { return err }
    }
    return tx.Commit()
}
