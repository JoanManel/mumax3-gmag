package localdb

import (
	"errors"
	"os"
)

// VerifyLock detects accidental removal or replacement of the lock pathname.
// This complements, and never replaces, the lifetime OS lock itself.
func (s *DB) VerifyLock() error {
	if s.lock == nil {
		return errors.New("controller lock unavailable")
	}
	held, e := s.lock.Stat()
	if e != nil {
		return e
	}
	current, e := os.Lstat(s.lock.Name())
	if e != nil {
		return e
	}
	if !current.Mode().IsRegular() || !os.SameFile(held, current) {
		return errors.New("controller lock replaced")
	}
	return nil
}
