package attemptfs

import "golang.org/x/sys/windows"

func installNoReplace(from,to string)error{
 a,e:=windows.UTF16PtrFromString(from);if e!=nil{return e}
 b,e:=windows.UTF16PtrFromString(to);if e!=nil{return e}
 return windows.MoveFileEx(a,b,windows.MOVEFILE_WRITE_THROUGH)
}
// No portable directory-flush guarantee is asserted on Windows.
func syncDirectory(path string)error{return nil}
