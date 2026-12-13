package attemptfs

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
)

// Manifest hashes a frozen staging tree. Caller holds the same attempt lock
// as every file mutation. The private root must exclude external writers.
// Include empty directories and paths as well as file contents. WalkDir's
// lexical order and JSON record encoding define manifest format v1.
func(s Store) Manifest(job,op string)(origingrant.Manifest,error){
	var result origingrant.Manifest
	if _,_,e:=Scope(job,"prepare","");e!=nil||!validID(op){return result,ErrScope}
	staging,e:=os.OpenRoot(s.StageRoot);if e!=nil{return result,e}
	defer staging.Close()
	info,e:=checkPath(staging,op,false);if e!=nil{return result,e}
	if !info.IsDir(){return result,ErrScope}
	root,e:=staging.OpenRoot(op);if e!=nil{return result,e}
	defer root.Close()
	return manifestRoot(root,job,false)
}

func manifestRoot(root *os.Root,job string,published bool)(origingrant.Manifest,error){
 return manifestRootBudget(root,job,published,nil)
}
func manifestRootBudget(root *os.Root,job string,published bool,budget *observationBudget)(origingrant.Manifest,error){
	var result origingrant.Manifest
	h:=sha256.New()
	_,_=io.WriteString(h,"GMAG-MANIFEST-V1\n")
	enc:=json.NewEncoder(h)
	type entry struct{
		Path,Kind,SHA256 string
		Bytes int64
	}
	seen:=map[string]bool{}
	e:=fs.WalkDir(root.FS(),".",func(name string,d fs.DirEntry,err error)error{
		if err!=nil{return err}
		if err=budget.entry();err!=nil{return err}
		if name=="."{return nil}
		if published&&(name=="exitstatus"||name=="duration"||name=="start"||name=="stdout.txt"||name==receiptName){if d.IsDir(){return ErrScope};return nil}
		if err=publicationPath(job,name);err!=nil{return err}
		key:=strings.ToLower(name)
		if seen[key]{return ErrConflict}
		seen[key]=true
		info,err:=checkPath(root,name,false);if err!=nil{return err}
		if name==provenanceName&&!info.Mode().IsRegular(){return ErrScope}
		if info.IsDir(){return enc.Encode(entry{Path:name,Kind:"directory"})}
		if !info.Mode().IsRegular(){return ErrScope}
		f,err:=root.Open(filepath.FromSlash(name));if err!=nil{return err}
		ch:=sha256.New()
		n,err:=io.Copy(ch,budget.reader(f))
		err=errors.Join(err,f.Close())
		if err!=nil{return err}
		if n!=info.Size(){return errors.New("staged file size changed")}
		if result.Files==math.MaxInt64||n>math.MaxInt64-result.Bytes{return errors.New("manifest counters overflow")}
		result.Files++
		result.Bytes+=n
		return enc.Encode(entry{Path:name,Kind:"file",SHA256:hex.EncodeToString(ch.Sum(nil)),Bytes:n})
	})
	if e!=nil{return origingrant.Manifest{},e}
	result.SHA256=hex.EncodeToString(h.Sum(nil))
	return result,nil
}
