package continuity

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

func identity(path string, directory bool) (string, error) {
	info, e := os.Lstat(path)
	if e != nil {
		return "", e
	}
	if (directory && !info.IsDir()) || (!directory && !info.Mode().IsRegular()) || info.Mode().Perm()&0077 != 0 {
		return "", ErrContinuity
	}
	s, ok := info.Sys().(*syscall.Stat_t)
	if !ok || s.Uid != uint32(os.Geteuid()) || (!directory && s.Nlink != 1) {
		return "", ErrContinuity
	}
	return fmt.Sprintf("linux:%d:%d", s.Dev, s.Ino), nil
}
func replaceDurable(source, destination string) error {
	if e := os.Rename(source, destination); e != nil {
		return e
	}
	d, e := os.Open(filepath.Dir(destination))
	if e != nil {
		return e
	}
	defer d.Close()
	return d.Sync()
}
