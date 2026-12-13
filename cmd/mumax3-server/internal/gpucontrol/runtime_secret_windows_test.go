package gpucontrol

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestPrivateCredentialWindows(t *testing.T) {
	tkn, e := syscall.OpenCurrentProcessToken()
	require(t, e)
	defer tkn.Close()
	u, e := tkn.GetTokenUser()
	require(t, e)
	sid, e := u.User.Sid.String()
	require(t, e)
	dir := filepath.Join(t.TempDir(), "private")
	require(t, os.Mkdir(dir, 0700))
	path := filepath.Join(dir, "token")
	token := strings.Repeat("ab", 32)
	require(t, os.WriteFile(path, []byte(token+"\r\n"), 0600))
	acl := func(name string, args ...string) {
		t.Helper()
		cmd := exec.Command("icacls", append([]string{name}, args...)...)
		if out, e := cmd.CombinedOutput(); e != nil {
			t.Fatalf("ACL test setup failed: %v %s", e, out)
		}
	}
	// Explicit restricted DACLs on test files only; never modify a real secret.
	acl(dir, "/inheritance:r", "/grant:r", "*"+sid+":(F)")
	acl(path, "/inheritance:r", "/grant:r", "*"+sid+":(F)")
	got, e := ReadCoordinationCredential(path)
	require(t, e)
	if got != token {
		t.Fatal("wrong token")
	}
	acl(path, "/grant", "*S-1-1-0:(R)")
	if _, e = ReadCoordinationCredential(path); e == nil {
		t.Fatal("Everyone file ACE accepted")
	}
	acl(path, "/remove:g", "*S-1-1-0")
	acl(dir, "/grant", "*S-1-1-0:(R)")
	if _, e = ReadCoordinationCredential(path); e == nil {
		t.Fatal("Everyone directory ACE accepted")
	}
	acl(dir, "/remove:g", "*S-1-1-0")
	require(t, os.WriteFile(path, []byte(strings.ToUpper(token)), 0600))
	if _, e = ReadCoordinationCredential(path); e == nil {
		t.Fatal("noncanonical token")
	}
}
