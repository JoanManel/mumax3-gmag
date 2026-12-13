package simprocess

import (
 "os"
 "path/filepath"

 "golang.org/x/sys/unix"
)

// ObserveRetainedContainment reports the current populated flag only for a
// matching same-boot kernel directory. It does not create, remove, migrate or
// signal processes, and cannot certify a past launch or future emptiness.
func ObserveRetainedContainment(root,op string,expected ContainmentIdentity)string{
 if expected.Kind!="linux-cgroup-v2"||!validOperation(op)||!filepath.IsAbs(root){return "identity_unverified"}
 canonical,e:=filepath.EvalSymlinks(root);if e!=nil{return "authority_unavailable"}
 parent,e:=unix.Open(canonical,unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW,0)
 if e!=nil{return "authority_unavailable"}
 defer unix.Close(parent)
 var fs unix.Statfs_t
 if e=unix.Fstatfs(parent,&fs);e!=nil||fs.Type!=unix.CGROUP2_SUPER_MAGIC{return "authority_unavailable"}
 name:="gmag-"+op
 fd,e:=unix.Openat(parent,name,unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW,0)
 if e!=nil{return "authority_unavailable"}
 f:=os.NewFile(uintptr(fd),name);defer f.Close()
 if e=unix.Fstatfs(fd,&fs);e!=nil||fs.Type!=unix.CGROUP2_SUPER_MAGIC{return "authority_unavailable"}
 // Only borrow the descriptor. Calling authority.close would remove the
 // cgroup, which is expressly forbidden for diagnostic observations.
 a:=&linuxAuthority{fd:f}
 identity,e:=a.identity()
 if e!=nil||identity!=expected{return "identity_unverified"}
 empty,e:=a.empty()
 if e!=nil{return "authority_unavailable"}
 again,e:=a.identity()
 if e!=nil||again!=expected{return "identity_unverified"}
 var held,named unix.Stat_t
 if e=unix.Fstat(fd,&held);e!=nil{return "authority_unavailable"}
 if e=unix.Fstatat(parent,name,&named,unix.AT_SYMLINK_NOFOLLOW);e!=nil||
  held.Dev!=named.Dev||held.Ino!=named.Ino||named.Mode&unix.S_IFMT!=unix.S_IFDIR{return "identity_unverified"}
 // Check that the configured parent still refers to the same directory.
 var parentHeld,parentNamed unix.Stat_t
 if e=unix.Fstat(parent,&parentHeld);e!=nil{return "authority_unavailable"}
 if e=unix.Stat(root,&parentNamed);e!=nil||parentHeld.Dev!=parentNamed.Dev||parentHeld.Ino!=parentNamed.Ino{return "identity_unverified"}
 if empty{return "matching_cgroup_empty_at_query"}
 return "matching_cgroup_populated_at_query"
}
