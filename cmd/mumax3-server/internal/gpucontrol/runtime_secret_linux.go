package gpucontrol

import (
	"os"
	"path/filepath"
	"syscall"
)

func privateCredentialInfo(s os.FileInfo, dir bool) bool {
	st, ok := s.Sys().(*syscall.Stat_t)
	return ok && st.Uid == uint32(os.Geteuid()) && s.Mode().Perm()&0077 == 0 && ((dir && s.IsDir()) || (!dir && s.Mode().IsRegular() && st.Nlink == 1))
}
func openPrivateCredential(path string) (*os.File, error) {
	parent := filepath.Dir(path)
	resolved, err := filepath.EvalSymlinks(parent)
	if err != nil || resolved != parent {
		return nil, errPrivateCredential
	}
	before, err := os.Lstat(parent)
	if err != nil || !privateCredentialInfo(before, true) {
		return nil, errPrivateCredential
	}
	original, err := os.Lstat(path)
	if err != nil || !privateCredentialInfo(original, false) {
		return nil, errPrivateCredential
	}
	// Nonblocking prevents a FIFO substitution from delaying validation.
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, errPrivateCredential
	}
	f := os.NewFile(uintptr(fd), path)
	opened, err := f.Stat()
	if err != nil || !privateCredentialInfo(opened, false) || !os.SameFile(original, opened) {
		f.Close()
		return nil, errPrivateCredential
	}
	current, err := os.Lstat(path)
	if err != nil || !privateCredentialInfo(current, false) || !os.SameFile(opened, current) {
		f.Close()
		return nil, errPrivateCredential
	}
	after, err := os.Lstat(parent)
	if err != nil || !privateCredentialInfo(after, true) || !os.SameFile(before, after) {
		f.Close()
		return nil, errPrivateCredential
	}
	return f, nil
}
