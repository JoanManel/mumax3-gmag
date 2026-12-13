//go:build !linux && !windows

package continuity

func identity(string, bool) (string, error) { return "", ErrContinuity }
func replaceDurable(string, string) error   { return ErrContinuity }
