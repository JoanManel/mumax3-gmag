// Package attemptfs maps a simulator's logical httpfs paths to one grant.
// It does not publish final results or confer process-level sandboxing.
package attemptfs

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var ErrScope = errors.New("file operation outside attempt scope")
var ErrConflict = errors.New("attempt file conflict")

const (
	OriginHeader = "X-GMAG-Origin"
	OperationHeader = "X-GMAG-Operation"
	GPUHeader = "X-GMAG-GPU"
	Route = "/gmag/v1/file"
)

func validID(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == 16 && hex.EncodeToString(b) == s
}

func portableName(s string) bool {
	if s == "" || !utf8.ValidString(s) || path.Clean(s) != s || strings.HasPrefix(s, "/") ||
		strings.ContainsAny(s, "\\%?#:<>|*\"") || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return false
	}
	for _, part := range strings.Split(s, "/") {
		if part == "." || part == ".." || strings.TrimSpace(part) != part || strings.HasSuffix(part, ".") {
			return false
		}
		base := strings.ToUpper(strings.TrimSpace(strings.SplitN(part, ".", 2)[0]))
		switch base {
		case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
			return false
		}
		if strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT") {
			switch base[3:] {
			case "1","2","3","4","5","6","7","8","9","¹","²","³":
				return false
			}
		}
	}
	return true
}

// Scope returns the staging-relative path, or identifies the exact input.
// The output root is represented by ".". Server-owned metadata is not exposed.
func Scope(job, action, name string) (rel string, input bool, err error) {
	if !portableName(job) || !strings.HasSuffix(job, ".mx3") || !strings.Contains(job, "/") {
		return "", false, ErrScope
	}
	if action == "prepare" && name == "" { return "", false, nil }
	if !portableName(name) { return "", false, ErrScope }
	if name == job && action == "read" { return job, true, nil }
	out := strings.TrimSuffix(job, ".mx3") + ".out"
	if name == out {
		if action == "ls" || action == "mkdir" { return ".", false, nil }
		return "", false, ErrScope
	}
	if !strings.HasPrefix(name, out+"/") { return "", false, ErrScope }
	rel = strings.TrimPrefix(name, out+"/")
	switch strings.ToLower(strings.SplitN(rel, "/", 2)[0]) {
	case "host", "start", "alive", "duration", "exitstatus", "stdout.txt", ".gmag-publication.json", provenanceName:
		return "", false, ErrScope
	}
	switch action {
	case "read", "ls", "mkdir", "touch", "put", "append", "rm":
		return rel, false, nil
	default:
		return "", false, ErrScope
	}
}

// Check every existing component. The private root must not have independent
// writers; os.Root additionally prevents escapes via symlink traversal.
func checkPath(root *os.Root, name string, allowMissingLeaf bool) (os.FileInfo, error) {
	if name == "." { return root.Lstat(".") }
	parts := strings.Split(name, "/")
	for i := range parts {
		info, e := root.Lstat(filepath.FromSlash(strings.Join(parts[:i+1], "/")))
		if e != nil {
			if allowMissingLeaf && i == len(parts)-1 && os.IsNotExist(e) { return nil, nil }
			return nil, e
		}
		if info.Mode()&os.ModeSymlink != 0 { return nil, ErrScope }
		if i == len(parts)-1 { return info, nil }
		if !info.IsDir() { return nil, ErrScope }
	}
	return nil, ErrScope
}

type Store struct { InputRoot, StageRoot string }

// Do serves one authenticated and serialized operation. dirty means a failed
// mutation may have affected staging and the caller must retain uncertainty.
// Request bodies are streamed; the caller sets network deadlines.
func (s Store) Do(w http.ResponseWriter, r *http.Request, job, op, action, name, size string) (dirty bool, err error) {
	rel, input, e := transportScope(job, action, name)
	if e != nil || !validID(op) { return false, ErrScope }
	if action != "append" && size != "" { return false, ErrScope }
	if action != "put" && action != "append" && r.ContentLength != 0 { return false, ErrScope }
	var expected int64 = -1
	if size != "" {
		expected,e=strconv.ParseInt(size,10,64)
		if e!=nil||expected<0||strconv.FormatInt(expected,10)!=size{return false,ErrScope}
	}
	if input {
		return false,s.readFrozen(w,job,op,rel)
	}
	staging,e:=os.OpenRoot(s.StageRoot);if e!=nil{return false,e};defer staging.Close()
	if action=="prepare" {
		if e=staging.Mkdir(op,0700);e!=nil{if os.IsExist(e){return false,ErrConflict};return false,e}
		e=s.freezeInputs(staging,job,op)
		return e!=nil,e
	}
	info,e:=checkPath(staging,op,false)
	if e!=nil{return false,e}
	if !info.IsDir(){return false,ErrScope}
	root,e:=staging.OpenRoot(op);if e!=nil{return false,e};defer root.Close()
	missingOK:=action=="mkdir"||action=="touch"||action=="put"||action=="rm"
	info,e=checkPath(root,rel,missingOK)
	if e!=nil{return false,e}
	native:=filepath.FromSlash(rel)
	switch action {
	case "read":
		return false,read(w,root,rel)
	case "ls":
		if info==nil||!info.IsDir(){return false,ErrScope}
		f,e:=root.Open(native);if e!=nil{return false,e}
		names,e:=f.Readdirnames(-1)
		e=errors.Join(e,f.Close());if e!=nil{return false,e}
		if names==nil{names=[]string{}}
		w.Header().Set("Content-Type","application/json")
		if e=json.NewEncoder(w).Encode(names);e!=nil{panic(http.ErrAbortHandler)}
		return false,nil
	case "mkdir":
		if rel=="." {return false,nil}
		if info!=nil{return false,ErrConflict}
		return false,root.Mkdir(native,0700)
	case "rm":
		if info==nil{return false,nil}
		if !info.Mode().IsRegular(){return false,ErrScope}
		e=root.Remove(native)
		return e!=nil,e
	case "touch","put","append":
		if info!=nil&&!info.Mode().IsRegular(){return false,ErrScope}
		if action=="append"&&info==nil{return false,ErrConflict}
		if action=="append"&&expected>=0&&info.Size()!=expected{return false,ErrConflict}
		flags:=os.O_WRONLY
		switch action{
		case "touch": flags|=os.O_CREATE|os.O_APPEND
		case "put": flags|=os.O_CREATE|os.O_TRUNC
		case "append": flags|=os.O_APPEND
		}
		f,e:=root.OpenFile(native,flags,0600)
		if e!=nil{return false,e}
		if action!="touch"{
			n,copyErr:=io.Copy(f,r.Body)
			if copyErr==nil&&r.ContentLength>=0&&n!=r.ContentLength{copyErr=io.ErrUnexpectedEOF}
			e=copyErr
		}
		e=errors.Join(e,f.Sync(),f.Close())
		return e!=nil,e
	default:
		return false,ErrScope
	}
}

func read(w http.ResponseWriter,root *os.Root,rel string)error{
	info,e:=checkPath(root,rel,false)
	if e!=nil{return e}
	if !info.Mode().IsRegular(){return ErrScope}
	f,e:=root.Open(filepath.FromSlash(rel));if e!=nil{return e}
	defer f.Close()
	w.Header().Set("Content-Length",strconv.FormatInt(info.Size(),10))
	w.Header().Set("Content-Type","application/octet-stream")
	n,e:=io.Copy(w,f)
	if e!=nil||n!=info.Size(){panic(http.ErrAbortHandler)}
	return nil
}

// ParseHTTPFS accepts the unchanged simulator's POST paths.
func ParseHTTPFS(r *http.Request,job string)(action,name,size string,err error){
	if r.Method!=http.MethodPost||!strings.HasPrefix(r.URL.Path,"/"){return "","","",ErrScope}
	action,name,ok:=strings.Cut(strings.TrimPrefix(r.URL.Path,"/"),"/")
	if !ok||action=="prepare"{return "","","",ErrScope}
	q,e:=url.ParseQuery(r.URL.RawQuery)
	if e!=nil{return "","","",ErrScope}
	for k,v:=range q{
		if k!="size"||action!="append"||len(v)!=1||v[0]==""{return "","","",ErrScope}
	}
	if _,_,e=transportScope(job,action,name);e!=nil{return "","","",e}
	return action,name,q.Get("size"),nil
}
