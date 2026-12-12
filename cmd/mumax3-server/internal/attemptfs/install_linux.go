package attemptfs

import (
 "errors"
 "os"
 "golang.org/x/sys/unix"
)

func installNoReplace(from,to string)error{
 return unix.Renameat2(unix.AT_FDCWD,from,unix.AT_FDCWD,to,unix.RENAME_NOREPLACE)
}
func syncDirectory(path string)error{
 f,e:=os.Open(path);if e!=nil{return e}
 return errors.Join(f.Sync(),f.Close())
}
