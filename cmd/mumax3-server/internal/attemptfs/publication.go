package attemptfs

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
)

const receiptName = ".gmag-publication.json"

type publicationReceipt struct {
	Version int
	Request origingrant.Request
	Job string
	Manifest origingrant.Manifest
	ExitStatus int
	Terminal origingrant.TerminalEvidence
}

func receipt(r origingrant.Record) []byte {
	// All fields are fixed comparable scalar values; no dynamic JSON values.
	b,_:=json.Marshal(publicationReceipt{2,r.Request,r.Job,r.Manifest,r.ExitStatus,r.Terminal})
	return append(b,'\n')
}

func existsAt(root *os.Root,name string)(bool,error){
	_,e:=root.Lstat(name)
	if os.IsNotExist(e){return false,nil}
	return e==nil,e
}

// Publish is serialized by the caller's attempt lock. It preserves all
// source and incomplete destination evidence. No automatic cleanup.
func(s Store) Publish(l *origingrant.Ledger,r origingrant.Record)(origingrant.Record,error){
	return s.publish(l,r,nil)
}

// afterInstall is a test-only crash boundary injection, never a network input.
func(s Store) publish(l *origingrant.Ledger,r origingrant.Record,afterInstall func()error)(origingrant.Record,error){
	if l==nil||!validID(r.Request.OperationID){return r,ErrScope}
	current,found,e:=l.Lookup(r.Request)
	if e!=nil{return r,e}
	if !found||current!=r{return r,origingrant.ErrState}
	if r.State!=origingrant.Sealed&&r.State!=origingrant.Installing&&r.State!=origingrant.Completed{return r,origingrant.ErrState}
	if _,_,e=Scope(r.Job,"prepare","");e!=nil{return r,e}
	if r.Manifest.SHA256==""||!r.Terminal.Valid(r.ExitStatus){return r,origingrant.ErrState}
	root,e:=os.OpenRoot(s.InputRoot);if e!=nil{return r,e}
	defer root.Close()
	parent,base:=filepath.Split(filepath.FromSlash(r.Job))
	parent=strings.TrimSuffix(parent,string(os.PathSeparator))
	info,e:=checkPath(root,filepath.ToSlash(parent),false)
	if e!=nil||!info.IsDir(){return r,errors.Join(ErrScope,e)}
	dest,e:=root.OpenRoot(parent);if e!=nil{return r,e}
	defer dest.Close()
	final:=strings.TrimSuffix(base,".mx3")+".out"
	temp:=".gmag-install-"+r.Request.OperationID+".out"
	hasFinal,e:=existsAt(dest,final);if e!=nil{return r,e}
	hasTemp,e:=existsAt(dest,temp);if e!=nil{return r,e}
	if r.State==origingrant.Completed{
		if !hasFinal||hasTemp{return r,ErrConflict}
		return r,verifyPublication(dest,final,r)
	}
	// Always verify staged source before a new installation or recovery.
	if e=s.VerifyWorkerLog(r.Request.OperationID,r.Terminal);e!=nil{return r,e}
	m,e:=s.Manifest(r.Job,r.Request.OperationID)
	if e!=nil||m!=r.Manifest{return r,errors.Join(ErrConflict,e)}
	if r.State==origingrant.Sealed{
		if hasFinal||hasTemp{return r,ErrConflict}
		r,e=l.BeginPublication(r.Request,r.Job,r.Manifest)
		if e!=nil{return r,e}
	}
	if hasFinal&&hasTemp{return r,ErrConflict}
	if !hasFinal{
		if !hasTemp{
			if e=s.copyForPublication(dest,temp,r);e!=nil{return r,e}
		}
		if e=verifyPublication(dest,temp,r);e!=nil{return r,e}
		if e=installNoReplace(filepath.Join(s.InputRoot,parent,temp),filepath.Join(s.InputRoot,parent,final));e!=nil{return r,e}
		if afterInstall!=nil{if e=afterInstall();e!=nil{return r,e}}
	}
	if e=verifyPublication(dest,final,r);e!=nil{return r,e}
	if e=syncDirectory(filepath.Join(s.InputRoot,parent));e!=nil{return r,e}
	return l.FinishPublication(r.Request,r.Job,r.Manifest)
}

func(s Store) copyForPublication(dest *os.Root,temp string,r origingrant.Record)error{
	stage,e:=os.OpenRoot(s.StageRoot);if e!=nil{return e};defer stage.Close()
	info,e:=checkPath(stage,r.Request.OperationID,false);if e!=nil{return e}
	if !info.IsDir(){return ErrScope}
	source,e:=stage.OpenRoot(r.Request.OperationID);if e!=nil{return e};defer source.Close()
	if e=dest.Mkdir(temp,0700);e!=nil{return e}
	target,e:=dest.OpenRoot(temp);if e!=nil{return e};defer target.Close()
	e=fs.WalkDir(source.FS(),".",func(name string,d fs.DirEntry,err error)error{
		if err!=nil{return err}
		if name=="."{return nil}
		if _,_,err=Scope(r.Job,"read",strings.TrimSuffix(r.Job,".mx3")+".out/"+name);err!=nil{return err}
		info,err:=checkPath(source,name,false);if err!=nil{return err}
		native:=filepath.FromSlash(name)
		if info.IsDir(){return target.Mkdir(native,0700)}
		if !info.Mode().IsRegular(){return ErrScope}
		in,err:=source.Open(native);if err!=nil{return err}
		out,err:=target.OpenFile(native,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600)
		if err!=nil{_ = in.Close();return err}
		n,err:=io.Copy(out,in)
		err=errors.Join(err,in.Close(),out.Sync(),out.Close())
		if n!=info.Size(){err=errors.Join(err,io.ErrUnexpectedEOF)}
		return err
	})
	if e!=nil{return e}
	m,e:=manifestRoot(target,r.Job,false)
	if e!=nil||m!=r.Manifest{return errors.Join(ErrConflict,e)}
	for _,meta:=range publicationMetadata(r){
		f,e:=target.OpenFile(meta.name,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600)
		if e!=nil{return e}
		n,e:=f.Write(meta.data)
		if n!=len(meta.data){e=errors.Join(e,io.ErrShortWrite)}
		if e=errors.Join(e,f.Sync(),f.Close());e!=nil{return e}
	}
	if e=s.copyWorkerLog(target,r);e!=nil{return e}
	// Sync nested directories before their parents. Windows uses native
	// write-through rename and file flush, not a claimed directory fsync.
	var dirs []string
	e=fs.WalkDir(target.FS(),".",func(name string,d fs.DirEntry,err error)error{
		if err==nil&&d.IsDir(){dirs=append(dirs,name)}
		return err
	})
	if e!=nil{return e}
	for i:=len(dirs)-1;i>=0;i--{
		if e=syncDirectory(filepath.Join(dest.Name(),temp,filepath.FromSlash(dirs[i])));e!=nil{return e}
	}
	return nil
}

func verifyPublication(parent *os.Root,name string,r origingrant.Record)error{
 return verifyPublicationBudget(parent,name,r,nil)
}
func verifyPublicationBudget(parent *os.Root,name string,r origingrant.Record,budget *observationBudget)error{
	info,e:=checkPath(parent,name,false);if e!=nil{return e}
	if !info.IsDir(){return ErrScope}
	root,e:=parent.OpenRoot(name);if e!=nil{return e}
	defer root.Close()
	metadata:=[]struct{name string;data []byte}{
  {"exitstatus",[]byte(strconv.Itoa(r.ExitStatus))},
  {receiptName,receipt(r)},
 }
 if budget!=nil{metadata=publicationMetadata(r)}
 for _,meta:=range metadata{
		info,e:=checkPath(root,meta.name,false)
		if e!=nil{return e}
		if !info.Mode().IsRegular()||info.Size()!=int64(len(meta.data)){return ErrConflict}
		f,e:=root.Open(meta.name);if e!=nil{return e}
		b,e:=io.ReadAll(io.LimitReader(f,int64(len(meta.data))+1))
		e=errors.Join(e,f.Close())
		if e!=nil||!bytes.Equal(b,meta.data){return errors.Join(ErrConflict,e)}
	}
	info,e=checkPath(root,"stdout.txt",false)
	if e!=nil{return e}
	if !info.Mode().IsRegular(){return ErrConflict}
	log,e:=root.Open("stdout.txt");if e!=nil{return e}
	if e=errors.Join(verifyLogReader(budget.reader(log),r.Terminal),log.Close());e!=nil{return e}
	m,e:=manifestRootBudget(root,r.Job,true,budget)
	if e!=nil||m!=r.Manifest{return errors.Join(ErrConflict,e)}
	return nil
}

func publicationMetadata(r origingrant.Record)[]struct{name string;data []byte}{
 return []struct{name string;data []byte}{
  {"exitstatus",[]byte(strconv.Itoa(r.ExitStatus))},
  {"duration",[]byte(strconv.FormatInt(r.Terminal.DurationNS,10))},
  {"start",[]byte(time.Unix(0,r.Terminal.StartNS).UTC().Format(time.UnixDate))},
  {receiptName,receipt(r)},
 }
}
