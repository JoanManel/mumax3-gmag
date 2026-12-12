//go:build !linux && !windows

package localdb

import (
	"errors"
	"os"
)

func lockFile(f *os.File) error { return errors.New("unsupported controller lock platform") }
