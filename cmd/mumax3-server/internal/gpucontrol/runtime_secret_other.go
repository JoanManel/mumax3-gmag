//go:build !linux && !windows

package gpucontrol

import "os"

func openPrivateCredential(string) (*os.File, error) { return nil, errPrivateCredential }
