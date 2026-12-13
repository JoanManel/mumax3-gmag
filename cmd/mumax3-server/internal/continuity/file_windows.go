package continuity

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

// ACL isolation and local NTFS storage must be provisioned/verified by the
// operator; Unix permission bits do not describe Windows ACLs.
func identity(path string, directory bool) (string, error) {
	info, e := os.Lstat(path)
	if e != nil {
		return "", e
	}
	if (directory && !info.IsDir()) || (!directory && !info.Mode().IsRegular()) {
		return "", ErrContinuity
	}
	name, e := syscall.UTF16PtrFromString(path)
	if e != nil {
		return "", e
	}
	h, e := syscall.CreateFile(name, 0, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS|syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if e != nil {
		return "", e
	}
	defer syscall.CloseHandle(h)
	var data syscall.ByHandleFileInformation
	if e = syscall.GetFileInformationByHandle(h, &data); e != nil {
		return "", e
	}
	if data.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 || (!directory && data.NumberOfLinks != 1) {
		return "", ErrContinuity
	}
	return fmt.Sprintf("windows:%d:%d:%d", data.VolumeSerialNumber, data.FileIndexHigh, data.FileIndexLow), nil
}

var moveFileEx = syscall.NewLazyDLL("kernel32.dll").NewProc("MoveFileExW")

func replaceDurable(source, destination string) error {
	a, e := syscall.UTF16PtrFromString(source)
	if e != nil {
		return e
	}
	b, e := syscall.UTF16PtrFromString(destination)
	if e != nil {
		return e
	}
	// Same-directory move, no COPY_ALLOWED. The source has already been flushed.
	// MOVEFILE_REPLACE_EXISTING | MOVEFILE_WRITE_THROUGH; verify platform and
	// actual storage durability before activation (not a power-loss proof).
	result, _, callErr := moveFileEx.Call(uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(b)), 0x1|0x8)
	if result == 0 {
		return callErr
	}
	f, e := os.OpenFile(destination, os.O_RDWR, 0)
	if e != nil {
		return e
	}
	defer f.Close()
	return f.Sync()
}
