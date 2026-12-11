package gpucontrol

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

var ErrPersistence = errors.New("GPU state persistence unavailable")

type journalState struct {
	Version  int
	Revision uint64
	Sequence uint64
	Devices  []Status
}

type journalRecord struct {
	State json.RawMessage
	Hash  [32]byte
}

// A journal has exactly one writer. The lock is intentionally not reclaimed
// automatically after a crash. The directory must be private and pre-existing.
type journal struct {
	file *os.File
	lock string
}

func syncDirectory(path string) error {
	d, err := os.Open(path)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

func acquireJournal(path string, initialize bool) (*journal, error) {
	// Directory durability and exclusive ownership have only been designed for
	// local Linux filesystems so far. Do not silently weaken them on Windows.
	if runtime.GOOS != "linux" {
		return nil, fmt.Errorf("%w: journal backend currently requires Linux", ErrPersistence)
	}
	if !filepath.IsAbs(path) {
		return nil, fmt.Errorf("%w: absolute journal path required", ErrPersistence)
	}
	lock := path + ".lock"
	l, err := os.OpenFile(lock, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, err
	}
	if err = l.Close(); err != nil {
		return nil, err
	}
	if err = syncDirectory(filepath.Dir(path)); err != nil {
		return nil, err // retain lock if durability is uncertain
	}
	flags := os.O_RDWR | os.O_APPEND
	if initialize {
		flags |= os.O_CREATE | os.O_EXCL
	}
	f, err := os.OpenFile(path, flags, 0600)
	if err != nil {
		// No journal mutation was performed by this failed open.
		_ = os.Remove(lock)
		_ = syncDirectory(filepath.Dir(path))
		return nil, err
	}
	return &journal{file: f, lock: lock}, nil
}

func (j *journal) append(state journalState) error {
	payload, err := json.Marshal(state)
	if err != nil {
		return err
	}
	record, err := json.Marshal(journalRecord{State: payload, Hash: sha256.Sum256(payload)})
	if err != nil {
		return err
	}
	record = append(record, '\n')
	n, err := j.file.Write(record)
	if err != nil {
		return err
	}
	if n != len(record) {
		return io.ErrShortWrite
	}
	return j.file.Sync()
}

func decodeStrict(data []byte, target any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return errors.New("extra JSON data")
	}
	return nil
}

func (j *journal) read() (journalState, error) {
	if _, err := j.file.Seek(0, io.SeekStart); err != nil {
		return journalState{}, err
	}
	r := bufio.NewReader(j.file)
	var last journalState
	for {
		line, err := r.ReadBytes('\n')
		if err == io.EOF && len(line) == 0 {
			break
		}
		if err != nil {
			return journalState{}, fmt.Errorf("incomplete journal record: %w", err)
		}
		var rec journalRecord
		var s journalState
		if err := decodeStrict(line, &rec); err != nil {
			return journalState{}, err
		}
		if rec.Hash != sha256.Sum256(rec.State) {
			return journalState{}, errors.New("journal checksum mismatch")
		}
		if err := decodeStrict(rec.State, &s); err != nil {
			return journalState{}, err
		}
		if s.Version != 1 || s.Revision == 0 || s.Revision != last.Revision+1 || s.Sequence < last.Sequence {
			return journalState{}, errors.New("invalid journal version or ordering")
		}
		if err := validateState(s); err != nil {
			return journalState{}, err
		}
		last = s
	}
	if last.Revision == 0 {
		return journalState{}, errors.New("empty journal")
	}
	return last, nil
}

func validateState(s journalState) error {
	ids := make([]Identity, 0, len(s.Devices))
	sequences := make(map[uint64]bool)
	for _, d := range s.Devices {
		ids = append(ids, d.Identity)
		if d.Activity == Idle {
			if d.Token != (Token{}) || d.Peer != "" || d.JobID != "" || d.Uncertain || d.Diagnostic != "" {
				return ErrState
			}
			continue
		}
		if d.Activity != Claiming && d.Activity != Running && d.Activity != Finishing {
			return ErrState
		}
		if d.Token.UUID != d.Identity.UUID || d.Token.Sequence == 0 || d.Token.Sequence > s.Sequence || sequences[d.Token.Sequence] || strings.TrimSpace(d.Peer) == "" {
			return ErrState
		}
		sequences[d.Token.Sequence] = true
		if d.Activity != Claiming && strings.TrimSpace(d.JobID) == "" {
			return ErrState
		}
		if d.Uncertain != (strings.TrimSpace(d.Diagnostic) != "") {
			return ErrState
		}
	}
	_, err := New(ids)
	return err
}

// Close releases ownership only after a healthy close. On fault the durable
// lock stays behind for explicit operator investigation.
func (j *journal) close(release bool) error {
	if err := j.file.Close(); err != nil {
		return err
	}
	if !release {
		return nil
	}
	if err := os.Remove(j.lock); err != nil {
		return err
	}
	return syncDirectory(filepath.Dir(j.lock))
}
