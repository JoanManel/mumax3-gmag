//go:build !linux && !windows

package attemptfs

import "errors"

func installNoReplace(from,to string)error{return errors.New("unsupported publication platform")}
func syncDirectory(path string)error{return errors.New("unsupported publication platform")}
