// Package continuity stores an independent lifecycle witness. The caller must
// hold the existing authority's lifetime lock and coordinate SQLite commits.
package continuity

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var ErrContinuity = errors.New("continuity witness unavailable or inconsistent")

const Protocol = "gmag-mumax-continuity/1"

type Record struct {
	Protocol        string `json:"protocol"`
	StoreID         string `json:"store_id"`
	CheckpointID    string `json:"checkpoint_id"`
	Revision        int64  `json:"revision"`
	ControlRevision int64  `json:"control_revision"`
	Digest          string `json:"digest"`
	DBIdentity      string `json:"db_identity"`
	State           string `json:"state"`
}

func validHex(s string, n int) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == n && hex.EncodeToString(b) == s
}
func canonical(r Record) ([]byte, error) {
	if r.Protocol != Protocol || !validHex(r.StoreID, 16) || r.StoreID == strings.Repeat("0", 32) || !validHex(r.CheckpointID, 16) || r.CheckpointID == strings.Repeat("0", 32) || r.Revision < 0 || r.ControlRevision < 0 || r.ControlRevision > r.Revision || !validHex(r.Digest, 32) || r.DBIdentity == "" || (r.State != "clean" && r.State != "running") {
		return nil, ErrContinuity
	}
	b, e := json.Marshal(r)
	if e != nil {
		return nil, e
	}
	return append(b, '\n'), nil
}

// DecodeRecord validates canonical witness bytes without asserting that the
// record belongs to the current physical database. Offline diagnostics use it.
func DecodeRecord(b []byte) (Record,error) {
 var r Record
 if e:=json.Unmarshal(b,&r);e!=nil{return Record{},ErrContinuity}
 c,e:=canonical(r)
 if e!=nil||!bytes.Equal(b,c){return Record{},ErrContinuity}
 return r,nil
}

type Witness struct {
	db, marker                       string
	dbInputParent, markerInputParent string
	dbID, dbParentID, markerParentID string
}

// Bind does not acquire a second lock or create files. Call only while holding
// the existing localdb lifetime lock; directories must be preprovisioned private
// on local durable storage and marker excluded from ordinary database backups.
func Bind(database, marker string) (*Witness, error) {
	if !filepath.IsAbs(database) || !filepath.IsAbs(marker) {
		return nil, ErrContinuity
	}
	db, marker := filepath.Clean(database), filepath.Clean(marker)
	dpInput, mpInput := filepath.Dir(db), filepath.Dir(marker)
	dp, e := filepath.EvalSymlinks(dpInput)
	if e != nil {
		return nil, fmt.Errorf("resolve database directory: %w", e)
	}
	mp, e := filepath.EvalSymlinks(mpInput)
	if e != nil {
		return nil, fmt.Errorf("resolve witness directory: %w", e)
	}
	// Windows may expand short names or normalize case. Bind the resolved
	// directory, as localdb does, and recheck the original resolution later.
	dp, mp = filepath.Clean(dp), filepath.Clean(mp)
	db, marker = filepath.Join(dp, filepath.Base(db)), filepath.Join(mp, filepath.Base(marker))
	rel, e := filepath.Rel(dp, mp)
	if e == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, ErrContinuity
	}
	did, e := identity(db, false)
	if e != nil {
		return nil, fmt.Errorf("database identity: %w", e)
	}
	dpid, e := identity(dp, true)
	if e != nil {
		return nil, fmt.Errorf("database directory identity: %w", e)
	}
	mpid, e := identity(mp, true)
	if e != nil {
		return nil, fmt.Errorf("witness directory identity: %w", e)
	}
	if dpid == mpid {
		return nil, ErrContinuity
	}
	w := &Witness{db: db, marker: marker, dbInputParent: dpInput, markerInputParent: mpInput, dbID: did, dbParentID: dpid, markerParentID: mpid}
	return w, nil
}
func (w *Witness) CheckPaths() error {
	for _, p := range []struct{ input, resolved string }{{w.dbInputParent, filepath.Dir(w.db)}, {w.markerInputParent, filepath.Dir(w.marker)}} {
		resolved, e := filepath.EvalSymlinks(p.input)
		if e != nil {
			return e
		}
		if filepath.Clean(resolved) != p.resolved {
			return fmt.Errorf("%w: directory resolution changed", ErrContinuity)
		}
	}
	for _, p := range []struct {
		path, id  string
		directory bool
	}{{w.db, w.dbID, false}, {filepath.Dir(w.db), w.dbParentID, true}, {filepath.Dir(w.marker), w.markerParentID, true}} {
		id, e := identity(p.path, p.directory)
		if e != nil {
			return e
		}
		if id != p.id {
			return ErrContinuity
		}
	}
	return nil
}
func (w *Witness) DatabaseIdentity() string { return w.dbID }
func (w *Witness) Read() (Record, error) {
	var r Record
	if e := w.CheckPaths(); e != nil {
		return r, e
	}
	id, e := identity(w.marker, false)
	if e != nil {
		return r, e
	}
	if id == w.dbID {
		return r, ErrContinuity
	}
	b, e := os.ReadFile(w.marker)
	if e != nil {
		return r, e
	}
	if e = json.Unmarshal(b, &r); e != nil {
		return Record{}, ErrContinuity
	}
	c, e := canonical(r)
	if e != nil || !bytes.Equal(b, c) || r.DBIdentity != w.dbID {
		return Record{}, ErrContinuity
	}
	return r, nil
}
func (w *Witness) Verify(expected Record) error {
	r, e := w.Read()
	if e != nil {
		return e
	}
	if r != expected {
		return ErrContinuity
	}
	return nil
}

// Publish performs a compare-and-replace of the expected witness. A nil prior
// is allowed only for a new marker. The database checkpoint must already have
// committed before publishing clean. Any error blocks activation/clean close;
// the caller must persist recovery if possible, never retry blindly.
func (w *Witness) Publish(prior *Record, next Record) error {
	if e := w.CheckPaths(); e != nil {
		return e
	}
	if next.DBIdentity != w.dbID {
		return ErrContinuity
	}
	b, e := canonical(next)
	if e != nil {
		return e
	}
	check := func() error {
		if prior == nil {
			if _, e := os.Lstat(w.marker); !os.IsNotExist(e) {
				return ErrContinuity
			}
			return nil
		}
		return w.Verify(*prior)
	}
	if prior == nil {
		if next.State != "running" {
			return ErrContinuity
		}
	} else {
		if prior.StoreID != next.StoreID {
			return ErrContinuity
		}
		if prior.State == "clean" && next.State == "running" {
			p := *prior
			p.State = "running"
			if p != next {
				return ErrContinuity
			}
		} else if prior.State == "running" && next.State == "clean" {
			if next.CheckpointID == prior.CheckpointID || next.Revision <= prior.Revision || next.ControlRevision < prior.ControlRevision {
				return ErrContinuity
			}
		} else {
			return ErrContinuity
		}
	}
	if e = check(); e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(w.marker), ".continuity-")
	if e != nil {
		return e
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, e = f.Write(b); e != nil {
		_ = f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		_ = f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	if e = w.CheckPaths(); e != nil {
		return e
	}
	if e = check(); e != nil {
		return e
	}
	if e = replaceDurable(tmp, w.marker); e != nil {
		return e
	}
	return w.Verify(next)
}
