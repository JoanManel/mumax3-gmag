package gpucontrol

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivateCredentialLinux(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "private")
	require(t, os.Mkdir(dir, 0700))
	path := filepath.Join(dir, "token")
	token := strings.Repeat("ab", 32)
	require(t, os.WriteFile(path, []byte(token+"\n"), 0600))
	got, e := ReadCoordinationCredential(path)
	require(t, e)
	if got != token {
		t.Fatal("wrong token")
	}
	for _, bad := range []string{token + "\r", token + "\n\n", strings.ToUpper(token), token + " ", token[:63], token + "a"} {
		require(t, os.WriteFile(path, []byte(bad), 0600))
		if _, e = ReadCoordinationCredential(path); e == nil {
			t.Fatal("accepted malformed token")
		}
	}
	require(t, os.WriteFile(path, []byte(token+"\r\n"), 0600))
	got, e = ReadCoordinationCredential(path)
	require(t, e)
	if got != token {
		t.Fatal("wrong token")
	}
	require(t, os.Chmod(path, 0644))
	if _, e = ReadCoordinationCredential(path); e == nil {
		t.Fatal("public file")
	}
	require(t, os.Chmod(path, 0600))
	require(t, os.Chmod(dir, 0755))
	if _, e = ReadCoordinationCredential(path); e == nil {
		t.Fatal("public directory")
	}
	require(t, os.Chmod(dir, 0700))
	link := filepath.Join(dir, "link")
	require(t, os.Symlink(path, link))
	if _, e = ReadCoordinationCredential(link); e == nil {
		t.Fatal("symlink")
	}
	hard := filepath.Join(dir, "hard")
	require(t, os.Link(path, hard))
	if _, e = ReadCoordinationCredential(path); e == nil {
		t.Fatal("hardlink")
	}
	if _, e = ReadCoordinationCredential("token"); e == nil {
		t.Fatal("relative path")
	}
}
