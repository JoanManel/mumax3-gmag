package gpucontrol

import (
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

var credentialAdvapi = syscall.NewLazyDLL("advapi32.dll")
var credentialSecurityInfo = credentialAdvapi.NewProc("GetSecurityInfo")
var credentialDescriptorControl = credentialAdvapi.NewProc("GetSecurityDescriptorControl")
var credentialACLInfo = credentialAdvapi.NewProc("GetAclInformation")
var credentialACE = credentialAdvapi.NewProc("GetAce")
var credentialValidSID = credentialAdvapi.NewProc("IsValidSid")

type credentialACLSize struct{ Count, Used, Free uint32 }
type credentialACEHeader struct {
	Type, Flags uint8
	Size        uint16
}

// Conservative ACL policy: explicit protected, non-null DACL, ordinary allow
// ACEs only, trusted service user/SYSTEM/Administrators. Reject more complex
// ACLs rather than trying to infer effective privileges. The threat model
// excludes hostile administrators. This is not a local-volume durability test.
func privateCredentialACL(h syscall.Handle) error {
	t, err := syscall.OpenCurrentProcessToken()
	if err != nil {
		return errPrivateCredential
	}
	defer t.Close()
	u, err := t.GetTokenUser()
	if err != nil {
		return errPrivateCredential
	}
	user, err := u.User.Sid.String()
	if err != nil {
		return errPrivateCredential
	}
	trusted := func(s *syscall.SID) bool {
		if s == nil {
			return false
		}
		v, e := s.String()
		return e == nil && (v == user || v == "S-1-5-18" || v == "S-1-5-32-544")
	}
	var owner *syscall.SID
	var dacl, sd uintptr
	// SE_FILE_OBJECT=1, OWNER_SECURITY_INFORMATION|DACL_SECURITY_INFORMATION=5.
	result, _, _ := credentialSecurityInfo.Call(uintptr(h), 1, 5, uintptr(unsafe.Pointer(&owner)), 0, uintptr(unsafe.Pointer(&dacl)), 0, uintptr(unsafe.Pointer(&sd)))
	if sd != 0 {
		defer syscall.LocalFree(syscall.Handle(sd))
	}
	if result != 0 || sd == 0 || dacl == 0 || !trusted(owner) {
		return errPrivateCredential
	}
	var control uint16
	var revision uint32
	ok, _, _ := credentialDescriptorControl.Call(sd, uintptr(unsafe.Pointer(&control)), uintptr(unsafe.Pointer(&revision)))
	// SE_DACL_PRESENT=4, SE_DACL_PROTECTED=0x1000.
	if ok == 0 || control&0x1004 != 0x1004 {
		return errPrivateCredential
	}
	var size credentialACLSize
	ok, _, _ = credentialACLInfo.Call(dacl, uintptr(unsafe.Pointer(&size)), unsafe.Sizeof(size), 2)
	if ok == 0 || size.Count == 0 {
		return errPrivateCredential
	}
	for i := uint32(0); i < size.Count; i++ {
		var ace unsafe.Pointer
		ok, _, _ = credentialACE.Call(dacl, uintptr(i), uintptr(unsafe.Pointer(&ace)))
		if ok == 0 || ace == nil {
			return errPrivateCredential
		}
		a := (*credentialACEHeader)(ace)
		// ACCESS_ALLOWED_ACE: 4-byte header, 4-byte mask, then SID (>=8 bytes).
		if a.Type != 0 || a.Flags&0x10 != 0 || a.Size < 16 {
			return errPrivateCredential
		}
		sid := (*syscall.SID)(unsafe.Add(ace, 8))
		// SID length is 8+4*SubAuthorityCount. Check bounds before native validation.
		count := *(*uint8)(unsafe.Add(ace, 9))
		if 8+4*int(count) > int(a.Size)-8 {
			return errPrivateCredential
		}
		ok, _, _ = credentialValidSID.Call(uintptr(unsafe.Pointer(sid)))
		if ok == 0 || !trusted(sid) {
			return errPrivateCredential
		}
	}
	return nil
}
func credentialHandle(path string, dir bool) (syscall.Handle, error) {
	name, e := syscall.UTF16PtrFromString(path)
	if e != nil {
		return syscall.InvalidHandle, errPrivateCredential
	}
	access := uint32(0x00020000) // READ_CONTROL
	flags := uint32(syscall.FILE_FLAG_OPEN_REPARSE_POINT)
	if dir {
		flags |= syscall.FILE_FLAG_BACKUP_SEMANTICS
	} else {
		access |= syscall.GENERIC_READ
	}
	// No concurrent write/delete via another ordinary handle during validation.
	h, e := syscall.CreateFile(name, access, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, flags, 0)
	if e != nil {
		return syscall.InvalidHandle, errPrivateCredential
	}
	var data syscall.ByHandleFileInformation
	if e = syscall.GetFileInformationByHandle(h, &data); e != nil || data.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 || ((data.FileAttributes&syscall.FILE_ATTRIBUTE_DIRECTORY != 0) != dir) || (!dir && data.NumberOfLinks != 1) || privateCredentialACL(h) != nil {
		syscall.CloseHandle(h)
		return syscall.InvalidHandle, errPrivateCredential
	}
	return h, nil
}
func openPrivateCredential(path string) (*os.File, error) {
	parent := filepath.Dir(path)
	// Native handles accept normal short-name/case aliases. Reject reparse
	// points at the configured parent and file handles. No broadening ACLs.
	ph, e := credentialHandle(parent, true)
	if e != nil {
		return nil, e
	}
	defer syscall.CloseHandle(ph)
	h, e := credentialHandle(path, false)
	if e != nil {
		return nil, e
	}
	f := os.NewFile(uintptr(h), path)
	if f == nil {
		syscall.CloseHandle(h)
		return nil, errPrivateCredential
	}
	return f, nil
}
